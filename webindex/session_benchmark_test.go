package webindex

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// BenchmarkSession5000Routes measures the complete resident Web refresh and checks each generation against the full index.
func BenchmarkSession5000Routes(b *testing.B) {
	benchmark5000RouteRefresh(b, false)
}

// BenchmarkCachedBuild5000Routes uses only disk state between invocations and checks each edit against the cold index.
func BenchmarkCachedBuild5000Routes(b *testing.B) {
	benchmark5000RouteRefresh(b, true)
}

// benchmark5000RouteRefresh gives resident and disk-only refreshes the same sources, edits and cold reference bytes.
func benchmark5000RouteRefresh(b *testing.B, persisted bool) {
	b.Setenv("GOWORK", "off")
	b.Setenv("GOPACKAGESDRIVER", "off")
	root := b.TempDir()
	const shared = "package contracts\ntype Meta struct { Name string `json:\"name\"` }\n"
	files := map[string]string{"go.mod": "module example.com/bench\n\ngo 1.26.0\n\nrequire goforj.dev/web v0.0.0\nreplace goforj.dev/web => " + filepath.ToSlash(typedFixtureWebRoot(b)) + "\n", "contracts/meta.go": shared}
	for area := range 50 {
		pkg := fmt.Sprintf("area%02d", area)
		var routes strings.Builder
		fmt.Fprintf(&routes, "package %s\nimport \"goforj.dev/web\"\ntype Controller struct{}\nfunc (c *Controller) Routes() []web.Route {return []web.Route{\n", pkg)
		var models strings.Builder
		fmt.Fprintf(&models, "package %s\nimport \"example.com/bench/contracts\"\n", pkg)
		for i := range 5 {
			fmt.Fprintf(&models, "type Request%d struct { Name string };type Response%d struct { ID string; Meta contracts.Meta }\n", i, i)
		}
		files[pkg+"/models.go"] = models.String()
		for group := range 10 {
			var handlers strings.Builder
			fmt.Fprintf(&handlers, "package %s\nimport \"goforj.dev/web\"\n", pkg)
			for slot := range 10 {
				n := group*10 + slot
				fmt.Fprintf(&routes, "web.NewRoute(\"POST\",\"/%s/item%d/:id\",c.Handle%d),\n", pkg, n, n)
				fmt.Fprintf(&handlers, "func (c *Controller) Handle%d(ctx web.Context)error{\n", n)
				if n%2 != 0 {
					fmt.Fprintf(&handlers, "var in Request%d;if err:=ctx.Bind(&in);err!=nil{return ctx.Text(400,\"invalid request\")}\n", n%5)
				}
				fmt.Fprintf(&handlers, "return ctx.JSON(200,Response%d{ID:ctx.Param(\"id\")})}\n", n%5)
			}
			files[fmt.Sprintf("%s/handlers%d.go", pkg, group)] = handlers.String()
		}
		files[pkg+"/routes.go"] = routes.String() + "}}\n"
	}
	writeTypedFixtureFiles(b, root, files)
	opts := IndexOptions{Root: root, Strict: true, OutPath: filepath.Join(root, "build", "index.json"), OpenAPIPath: filepath.Join(root, "build", "openapi.json"), DiagnosticsPath: filepath.Join(root, "build", "diagnostics.json")}
	for _, scenario := range []struct{ name, file, before, after, kind string }{
		{"unchanged", "area00/handlers0.go", "", "", "unchanged"},
		{"response", "area00/handlers0.go", "Response0{", "Response1{", "response"},
		{"shared", "contracts/meta.go", "json:\"name\"", "json:\"label\"", "schema"},
	} {
		b.Run(scenario.name, func(b *testing.B) {
			path := filepath.Join(root, scenario.file)
			contents := [][]byte{[]byte(files[scenario.file]), []byte(strings.Replace(files[scenario.file], scenario.before, scenario.after, 1))}
			write := func(data []byte) {
				b.Helper()
				if err := os.WriteFile(path, data, 0644); err != nil {
					b.Fatal(err)
				}
			}
			defer write(contents[0])
			digest := func() [3][sha256.Size]byte {
				b.Helper()
				var result [3][sha256.Size]byte
				for i, path := range []string{opts.OutPath, opts.DiagnosticsPath, opts.OpenAPIPath} {
					data, err := os.ReadFile(path)
					if err != nil {
						b.Fatal(err)
					}
					result[i] = sha256.Sum256(data)
				}
				return result
			}
			var oracle [2][3][sha256.Size]byte
			var fullIndex [2]time.Duration
			for i, data := range contents {
				write(data)
				start := time.Now()
				m, err := Run(b.Context(), opts)
				fullIndex[i] = time.Since(start)
				if err != nil || len(m.Operations) != 5000 || len(m.Schemas) != 501 || len(m.Diagnostics) != 0 {
					b.Fatalf("full index returned %d routes, %d schemas, %d diagnostics, %v", len(m.Operations), len(m.Schemas), len(m.Diagnostics), err)
				}
				oracle[i] = digest()
			}
			write(contents[0])
			var session Session
			refresh := func() (string, error) {
				mode, _, err := session.refresh(b.Context(), opts)
				return mode, err
			}
			var cache BuildCache
			if persisted {
				dir := b.TempDir()
				cache = BuildCache{AnalysisPath: filepath.Join(dir, "analysis"), EditsPath: filepath.Join(dir, "edits"), EmbedCandidate: filepath.Join(dir, "embed.json")}
				refresh = func() (string, error) {
					result, err := RunCachedBuild(b.Context(), opts, cache)
					if err != nil || result.verified[0] == nil {
						return "full", err
					}
					if !result.EmbedPrepared {
						return "unchanged", nil
					}
					return scenario.kind, nil
				}
			}
			if _, err := refresh(); err != nil {
				b.Fatal(err)
			}
			if persisted && scenario.kind == "unchanged" {
				checkUnchangedArtifacts(b, opts.OutPath, opts.DiagnosticsPath, opts.OpenAPIPath, cache.AnalysisPath, cache.EditsPath)
			}
			durations := make([]time.Duration, b.N)
			b.ResetTimer()
			b.StopTimer()
			for i := range b.N {
				n := 1 - i%2
				if !bytes.Equal(contents[0], contents[1]) {
					write(contents[n])
				}
				b.StartTimer()
				start := time.Now()
				mode, err := refresh()
				durations[i] = time.Since(start)
				b.StopTimer()
				if err != nil || mode != scenario.kind || digest() != oracle[n] {
					b.Fatalf("refresh used %q, expected %q and full-index artifacts: %v", mode, scenario.kind, err)
				}
				if persisted && mode != "unchanged" {
					embed, err := os.ReadFile(cache.EmbedCandidate)
					if err != nil || sha256.Sum256(embed) != oracle[n][2] {
						b.Fatalf("compiler input differs from full OpenAPI output on iteration %d: %v", i, err)
					}
				}
			}
			p95 := reportRefreshLatency(b, durations)
			if persisted && b.N >= 20 {
				checkCachedBuildLatency(b, p95, min(fullIndex[0], fullIndex[1]))
			}
		})
	}
}

// BenchmarkSessionRepresentativeContractEdit verifies each measured edit against a full run after collecting the warm timings.
func BenchmarkSessionRepresentativeContractEdit(b *testing.B) {
	fixture := writeRepresentativeScaleFixture(b)
	opts := fixture.options()
	var session Session
	if _, err := session.Refresh(b.Context(), opts); err != nil {
		b.Fatal(err)
	}
	digest := func(options IndexOptions) (result [3][sha256.Size]byte) {
		b.Helper()
		for i, path := range []string{options.OutPath, options.OpenAPIPath, options.DiagnosticsPath} {
			data, err := os.ReadFile(path)
			if err != nil {
				b.Fatal(err)
			}
			result[i] = sha256.Sum256(data)
		}
		return result
	}
	edit := func(i int) {
		b.Helper()
		writeRepresentativeScaleTraceField(b, fixture.mutableContract, 0, fmt.Sprintf("trace_%d", i))
	}
	durations := make([]time.Duration, b.N)
	artifacts := make([][3][sha256.Size]byte, b.N)
	b.ResetTimer()
	b.StopTimer()
	for i := range b.N {
		edit(i)
		b.StartTimer()
		start := time.Now()
		_, err := session.Refresh(b.Context(), opts, fixture.mutableContract)
		durations[i] = time.Since(start)
		b.StopTimer()
		if err != nil {
			b.Fatal(err)
		}
		artifacts[i] = digest(opts)
	}
	for i, expected := range artifacts {
		edit(i)
		if _, err := Run(b.Context(), opts); err != nil {
			b.Fatal(err)
		}
		if digest(opts) != expected {
			b.Fatalf("edit %d differs from full index", i)
		}
	}
	reportRefreshLatency(b, durations)
}

// checkUnchangedArtifacts catches redundant replacements even when the output bytes are identical.
func checkUnchangedArtifacts(b *testing.B, paths ...string) {
	b.Helper()
	for _, path := range paths {
		before, err := os.Stat(path)
		if err != nil {
			b.Fatal(err)
		}
		b.Cleanup(func() {
			after, err := os.Stat(path)
			if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
				b.Errorf("unchanged build rewrote or removed %s", path)
			}
		})
	}
}

// reportRefreshLatency keeps fixture edits and correctness checks outside the measured refresh.
func reportRefreshLatency(b *testing.B, durations []time.Duration) time.Duration {
	slices.Sort(durations)
	p95 := durations[(len(durations)*95-1)/100]
	b.ReportMetric(float64(p95)/float64(time.Millisecond), "ms/p95")
	b.ReportMetric(float64(durations[len(durations)-1])/float64(time.Millisecond), "ms/max")
	return p95
}

// checkCachedBuildLatency compares against the same runner's full index on shared CI hardware.
// Local maintainers can also enforce an absolute budget on a quiet machine.
func checkCachedBuildLatency(b *testing.B, p95, full time.Duration) {
	b.Helper()
	b.ReportMetric(float64(full)/float64(time.Millisecond), "ms/full")
	budget := full / 10
	if value := os.Getenv("WEBINDEX_P95"); value != "" {
		limit, err := time.ParseDuration(value)
		if err != nil || limit <= 0 {
			b.Fatalf("WEBINDEX_P95 must be a positive duration, got %q", value)
		}
		budget = min(budget, limit)
	}
	if p95 >= budget {
		b.Fatalf("cached build p95 %s exceeds budget of %s over %d samples (full index %s)", p95, budget, b.N, full)
	}
}
