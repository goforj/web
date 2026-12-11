package webindex

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/synctest"
)

// TestRunCachedBuild verifies build reports and repaired artifacts against an independent cold index.
func TestRunCachedBuild(t *testing.T) {
	root, handler := writeTypedSchemaFixture(t)
	opts := indexCacheIntegrationOptions(root, t.TempDir())
	cold := indexCacheIntegrationOptions(root, t.TempDir())
	cache := indexCachePathForTest(opts)
	files := BuildCache{AnalysisPath: cache, EditsPath: cache + ".edits"}
	check := func() {
		t.Helper()
		manifest, err := Run(t.Context(), cold)
		if err != nil {
			t.Fatal(err)
		}
		got, err := RunCachedBuild(t.Context(), opts, files)
		if err != nil {
			t.Fatal(err)
		}
		want := Summary{Operations: len(manifest.Operations), Schemas: len(manifest.Schemas), Diagnostics: len(manifest.Diagnostics)}
		if got.Summary != want {
			t.Fatalf("summary = %+v, want %+v", got, want)
		}
		if !reflect.DeepEqual(readIndexCacheIntegrationArtifacts(t, opts), readIndexCacheIntegrationArtifacts(t, cold)) {
			t.Fatal("published artifacts differ from cold index")
		}
	}
	check()
	if plan := readContractEdits(files.EditsPath); plan == nil {
		t.Fatal("missing persisted contract generation")
	}
	check()
	for _, path := range []string{opts.OutPath, opts.DiagnosticsPath, opts.OpenAPIPath} {
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		check()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		check()
	}
	data, err := os.ReadFile(handler)
	if err != nil {
		t.Fatal(err)
	}
	edit := bytes.Replace(data, []byte(`json:"first"`), []byte(`json:"primary"`), 1)
	if bytes.Equal(edit, data) {
		t.Fatal("fixture response field missing")
	}
	if err := os.WriteFile(handler, edit, 0600); err != nil {
		t.Fatal(err)
	}
	check()
	if err := os.WriteFile(files.EditsPath, []byte("invalid header"), 0600); err != nil {
		t.Fatal(err)
	}
	check()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := RunCachedBuild(ctx, opts, BuildCache{AnalysisPath: cache}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled call returned %v", err)
	}
	if _, err := RunCachedBuild(t.Context(), opts, BuildCache{AnalysisPath: filepath.Clean(opts.OutPath)}); err == nil {
		t.Fatal("accepted cache aliasing output")
	}
}

// TestBuildResultVerifyArtifacts exercises both sources of canonical evidence and the full-index fallback.
func TestBuildResultVerifyArtifacts(t *testing.T) {
	roles := [3][]byte{[]byte("{}"), []byte("[]"), []byte("{\"paths\":{}}")}
	r := BuildResult{verified: roles}
	if ok, err := r.VerifyArtifacts(roles[0], roles[1], roles[2]); !ok || err != nil {
		t.Fatalf("canonical artifacts: %v, %v", ok, err)
	}
	for i := range roles {
		replaced := roles
		replaced[i] = []byte("null")
		if ok, err := r.VerifyArtifacts(replaced[0], replaced[1], replaced[2]); ok || err == nil {
			t.Fatalf("accepted changed role %d", i)
		}
	}
	if ok, err := (BuildResult{}).VerifyArtifacts(roles[0], roles[1], roles[2]); ok || err != nil {
		t.Fatalf("absent evidence = %v, %v", ok, err)
	}
}

// TestBuildCacheRejectsAliasedDestinations prevents an optional compiler copy or edit cache replacing protected data.
func TestBuildCacheRejectsAliasedDestinations(t *testing.T) {
	root, opts := writeIndexCacheInputFixture(t)
	analysis := indexCachePathForTest(opts)
	edits := analysis + ".edits"
	for _, files := range []BuildCache{
		{AnalysisPath: analysis, EditsPath: analysis},
		{AnalysisPath: analysis, EditsPath: edits, EmbedCandidate: analysis},
		{AnalysisPath: analysis, EditsPath: edits, EmbedCandidate: edits},
		{AnalysisPath: analysis, EditsPath: edits, EmbedCandidate: opts.OpenAPIPath},
		{AnalysisPath: analysis, EditsPath: edits, EmbedCandidate: filepath.Join(root, "go.mod")},
		{AnalysisPath: analysis, EditsPath: edits, EmbedCandidate: "relative"},
	} {
		if _, err := RunCachedBuild(t.Context(), opts, files); err == nil {
			t.Fatalf("accepted %+v", files)
		}
	}
}

// TestBuildArtifactRollback covers a failed validation and a failed last rename after all five candidates were staged.
func TestBuildArtifactRollback(t *testing.T) {
	for _, stage := range []string{"validate", "rename"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			var artifacts []encodedJSONArtifact
			var prior [][]byte
			for _, name := range []string{"manifest", "diagnostics", "spec", "plan", "embed"} {
				path := filepath.Join(dir, name)
				old := []byte("old " + name)
				if err := os.WriteFile(path, old, 0600); err != nil {
					t.Fatal(err)
				}
				artifacts = append(artifacts, encodedJSONArtifact{path: path, data: []byte("new " + name)})
				prior = append(prior, old)
			}
			fail := errors.New("injected publication failure")
			rename := func(from, to string) error {
				if stage == "rename" && to == artifacts[4].path {
					return fail
				}
				return os.Rename(from, to)
			}
			validate := func(context.Context) error {
				if stage == "validate" {
					return fail
				}
				return nil
			}
			changed, err := publishJSONFromSnapshots(t.Context(), artifacts, prior[:3], rename, validate)
			if changed || !errors.Is(err, fail) {
				t.Fatalf("published = %v, error = %v", changed, err)
			}
			for i, artifact := range artifacts {
				data, err := os.ReadFile(artifact.path)
				if err != nil || !bytes.Equal(data, prior[i]) {
					t.Fatalf("%s after rollback = %q, %v", artifact.path, data, err)
				}
			}
		})
	}
}

// TestDurableCandidateVerificationErrors makes sure a failed flush or validation prevents publication and releases every worker.
func TestDurableCandidateVerificationErrors(t *testing.T) {
	disk, source := errors.New("disk failure"), errors.New("source changed")
	for _, trial := range []struct {
		flush, verify error
	}{{disk, nil}, {nil, source}, {disk, source}} {
		err := verifyDurableCandidates(t.Context(), func() error { return trial.flush }, func(context.Context) error { return trial.verify })
		for _, want := range []error{trial.flush, trial.verify} {
			if want != nil && !errors.Is(err, want) {
				t.Fatalf("verification lost %v in %v", want, err)
			}
		}
	}
	if err := verifyDurableCandidates(t.Context(), func() error { return disk }, nil); !errors.Is(err, disk) {
		t.Fatalf("unvalidated publication lost flush error: %v", err)
	}
}

// TestDurableCandidatesRecheckAfterSlowFlush prevents a change during storage writeback from publishing an outdated generation.
func TestDurableCandidatesRecheckAfterSlowFlush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		done := make(chan error, 1)
		checks := 0
		go func() {
			done <- verifyDurableCandidates(t.Context(), func() error {
				<-release
				return nil
			}, func(context.Context) error {
				checks++
				if checks == 2 {
					return errIndexCacheInputsChanged
				}
				return nil
			})
		}()
		synctest.Wait()
		if checks != 1 {
			t.Fatalf("checked inputs %d times before durability", checks)
		}
		close(release)
		if err := <-done; !errors.Is(err, errIndexCacheInputsChanged) || checks != 2 {
			t.Fatalf("late storage completion: %d checks, %v", checks, err)
		}
	})
}
