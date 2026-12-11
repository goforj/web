package webindex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// editEnvironment describes the Go command's inexpensive query for a previously verified toolchain.
// Custom compiler flags and nonstandard launchers continue through the complete Go environment probe.
type editEnvironment struct {
	Names    []string
	Defaults map[string]string
	Settings [32]byte
}

// costlyGoSetting identifies variables for which go env starts its compiler-flag probing machinery.
func costlyGoSetting(name string) bool {
	switch name {
	case "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_FFLAGS", "CGO_LDFLAGS", "PKG_CONFIG":
		return true
	}
	return false
}

// captureEditEnvironment retains only toolchain defaults after checking where the Go configuration came from.
func captureEditEnvironment(env map[string]string) *editEnvironment {
	settings, ok := editEnvironmentSettings(env)
	if !ok {
		return nil
	}
	query := &editEnvironment{Defaults: make(map[string]string), Settings: settings}
	for key, value := range env {
		if costlyGoSetting(key) {
			expected := "-O2 -g"
			switch key {
			case "CGO_CPPFLAGS":
				expected = ""
			case "PKG_CONFIG":
				expected = "pkg-config"
			}
			if value != expected {
				return nil
			}
			query.Defaults[key] = value
		} else {
			query.Names = append(query.Names, key)
		}
	}
	if len(query.Defaults) != 6 {
		return nil
	}
	sort.Strings(query.Names)
	return query
}

// editEnvironmentSettings binds inferred defaults to the Go executable and both of its configuration files.
// Reading file contents catches go env -w changes across processes even when the timestamp is preserved.
func editEnvironmentSettings(env map[string]string) ([32]byte, bool) {
	var none [32]byte
	root := env["GOROOT"]
	if root == "" || env["GOENV"] == "" {
		return none, false
	}
	exe, err := exec.LookPath("go")
	if err != nil {
		return none, false
	}
	info, err := os.Stat(exe)
	if err != nil {
		return none, false
	}
	effective, err := os.Stat(filepath.Join(root, "bin", filepath.Base(exe)))
	if err != nil || !os.SameFile(info, effective) {
		return none, false
	}
	build, err := buildinfo.ReadFile(exe)
	if err != nil || build.Path != "cmd/go" || build.GoVersion != env["GOVERSION"] {
		return none, false
	}
	digest := sha256.New()
	exeFile, err := os.Open(exe)
	if err != nil {
		return none, false
	}
	id, ok := readGoExecutableBuildIDFromFile(exeFile)
	_ = exeFile.Close()
	if !ok {
		return none, false
	}
	writeIndexCacheHashString(digest, id)
	writeIndexCacheHashString(digest, build.String())
	for _, input := range []string{filepath.Join(root, "go.env"), env["GOENV"]} {
		if input == "off" {
			continue
		}
		f, err := readIndexCacheInputFile(input)
		if err != nil {
			return none, false
		}
		writeIndexCacheInputFileState(digest, f)
		for _, line := range bytes.Split(f.data, []byte{'\n'}) {
			key, _, _ := strings.Cut(string(line), "=")
			if costlyGoSetting(strings.TrimSpace(key)) {
				return none, false
			}
		}
	}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if costlyGoSetting(key) {
			return none, false
		}
	}
	return [32]byte(digest.Sum(nil)), true
}

// resolve queries all ordinary effective settings and restores compiler defaults only for the same configuration.
func (q *editEnvironment) resolve(ctx context.Context, root string) map[string]string {
	if q == nil || len(q.Names) == 0 || len(q.Names) > 256 {
		return nil
	}
	args := []string{"env", "-json"}
	for _, name := range q.Names {
		if !validGoSettingName(name) || costlyGoSetting(name) || name == "GOGCCFLAGS" {
			return nil
		}
		args = append(args, name)
	}
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = root
	output, err := cmd.Output()
	values := map[string]string{}
	if err != nil || json.Unmarshal(output, &values) != nil || len(values) != len(q.Names) {
		return nil
	}
	settings, ok := editEnvironmentSettings(values)
	if !ok || settings != q.Settings {
		return nil
	}
	for name, value := range q.Defaults {
		if !costlyGoSetting(name) {
			return nil
		}
		values[name] = value
	}
	return values
}

// validGoSettingName restricts cached query arguments to the environment keys emitted by the Go command.
func validGoSettingName(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}
