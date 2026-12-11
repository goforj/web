package webindex

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestSessionRefreshMatchesFullIndex compares every generation against an independent full run, including strict errors.
func TestSessionRefreshMatchesFullIndex(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPACKAGESDRIVER", "off")
	root := t.TempDir()
	const source = `package posts
import "goforj.dev/web"
import "example.com/session/common"
type Controller struct{}
type Post struct{ Title string; Meta common.Meta }
type Longer struct{ Title string; Meta common.Meta }
type Shadow struct{ Title string }
func (c *Controller) Routes() []web.Route {return []web.Route{
web.NewRoute("GET","/one",c.One),web.NewRoute("GET","/two",c.Two),web.NewRoute("GET","/three",c.Three),web.NewRoute("GET","/four",c.Four),
}}
func (c *Controller) One(ctx web.Context) error {
 type Shadow struct{ Value int }
 return ctx.JSON(200, Post{Title:"one"})
}
func (c *Controller) Two(ctx web.Context) error {return ctx.JSON(200,Post{Title:"two"})}
func (c *Controller) Three(ctx web.Context) error {return ctx.JSON(200,Longer{})}
func (c *Controller) Four(ctx web.Context) error {return ctx.JSON(200,Shadow{})}
`
	const shared = "package common\ntype Meta struct { Name string `json:\"name\"` }\n"
	writeTypedFixtureFiles(t, root, map[string]string{
		"common/meta.go": shared,
		"go.mod":         "module example.com/session\n\ngo 1.26\n\nrequire goforj.dev/web v0.0.0\nreplace goforj.dev/web => ./stub\n",
		"stub/go.mod":    "module goforj.dev/web\n\ngo 1.26\n",
		"stub/web.go":    "package web\ntype Route struct{}\ntype Context interface{ JSON(int,any) error }\nfunc NewRoute(string,string,func(Context)error) Route{return Route{}}\n",
		"handler.go":     source,
	})
	opts := IndexOptions{Root: root, Strict: true, OutPath: filepath.Join(root, "build", "manifest.json"), OpenAPIPath: filepath.Join(root, "build", "openapi.json"), DiagnosticsPath: filepath.Join(root, "build", "diagnostics.json")}
	oracle := opts
	directory := t.TempDir()
	oracle.OutPath, oracle.OpenAPIPath, oracle.DiagnosticsPath = filepath.Join(directory, "manifest.json"), filepath.Join(directory, "openapi.json"), filepath.Join(directory, "diag.json")
	disk := indexCacheIntegrationOptions(root, t.TempDir())
	disk.Strict = true
	diskCache := BuildCache{AnalysisPath: filepath.Join(t.TempDir(), "cache"), EditsPath: filepath.Join(t.TempDir(), "edits"), EmbedCandidate: filepath.Join(t.TempDir(), "embed.json")}
	var session Session
	check := func(want string, bad bool) {
		t.Helper()
		got, _, err := session.refresh(t.Context(), opts)
		_, oracleErr := Run(t.Context(), oracle)
		report, diskErr := RunCachedBuild(t.Context(), disk, diskCache)
		if want == "response" || want == "schema" {
			if !report.EmbedPrepared {
				t.Fatalf("eligible %s edit bypassed the persistent splice", want)
			}
			embed, err := os.ReadFile(diskCache.EmbedCandidate)
			if err != nil {
				t.Fatal(err)
			}
			expected, err := os.ReadFile(oracle.OpenAPIPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(embed, expected) {
				t.Fatal("compiler candidate differs from the cold projection")
			}
		}
		if (diskErr != nil) != (oracleErr != nil) || (diskErr != nil && diskErr.Error() != oracleErr.Error()) {
			t.Fatalf("persistent edit diagnostics = %v, cold = %v", diskErr, oracleErr)
		}
		if !reflect.DeepEqual(readIndexCacheIntegrationArtifacts(t, disk), readIndexCacheIntegrationArtifacts(t, oracle)) {
			t.Fatal("persistent edit artifacts differ from cold index")
		}
		if bad {
			var worker, full *DiagnosticsError
			if !errors.As(err, &worker) || !errors.As(oracleErr, &full) || worker.Error() != full.Error() {
				t.Fatalf("diagnostics: session %v, full %v", err, oracleErr)
			}
		} else if err != nil || oracleErr != nil {
			t.Fatalf("session %v, full %v", err, oracleErr)
		}
		if got != want {
			t.Fatalf("refresh used %q, want %q", got, want)
		}
		for _, pair := range [][2]string{{opts.OutPath, oracle.OutPath}, {opts.OpenAPIPath, oracle.OpenAPIPath}, {opts.DiagnosticsPath, oracle.DiagnosticsPath}} {
			a, err := os.ReadFile(pair[0])
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(pair[1])
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(a, b) {
				t.Fatalf("session differs from full run for %s", pair[0])
			}
		}
	}
	edit := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "handler.go"), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	check("full", false)
	if err := os.Remove(opts.OpenAPIPath); err != nil {
		t.Fatal(err)
	}
	check("unchanged", false)
	edit(strings.Replace(source, "Post{Title:\"one\"}", "Longer{Title:\"one\"}", 1))
	check("response", false)
	edit(source)
	check("response", false)
	edit(strings.Replace(source, "Post{Title:\"one\"}", "Shadow{Title:\"one\"}", 1))
	check("full", true)
	edit(strings.Replace(source, "Post{Title:\"one\"}", "map[string]any{\"count\":3}", 1))
	check("full", false)
	multiple := strings.Replace(source, `return ctx.JSON(200, Post{Title:"one"})`, `if len(ctxName())>0{return ctx.JSON(200,map[string]any{"count":int64(9007199254740993)})};return ctx.JSON(200,Longer{})`, 1) + "\nfunc ctxName() string {return \"ok\"}\n"
	edit(multiple)
	check("full", false)
	edit(source)
	check("full", false)
	edit(strings.Replace(source, "ctx.JSON(200, Post", "ctx.JSON(201, Post", 1))
	check("full", false)
	putShared := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "common", "meta.go"), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	renamed := strings.Replace(shared, "name", "label", 1)
	putShared(renamed)
	check("schema", false)
	putShared(shared)
	check("schema", false)
	changedField := strings.Replace(shared, "Name string", "Name []int", 1)
	putShared(changedField)
	check("full", false)
	putShared(shared)
	check("full", false)
	// Assignment to an unnamed struct makes the tag part of the consumer's Go type contract.
	edit(source + "\nvar _ struct { Name string `json:\"name\"` } = common.Meta{}\n")
	check("full", false)
	putShared(renamed)
	check("full", true)
	putShared(shared)
	check("unchanged", false)
	// A freshly chosen staging directory must receive the complete previously checked generation.
	staged := t.TempDir()
	opts.OutPath, opts.DiagnosticsPath, opts.OpenAPIPath = filepath.Join(staged, "index.json"), filepath.Join(staged, "diag.json"), filepath.Join(staged, "openapi.json")
	check("unchanged", false)
	summary, err := session.Refresh(t.Context(), opts)
	if err != nil || summary.Operations != 4 || summary.Schemas != 4 || summary.Diagnostics != 0 {
		t.Fatalf("refresh summary %+v, %v", summary, err)
	}
	// The final environment check must reject a guess made before a persistent Go setting changed.
	goenv := filepath.Join(t.TempDir(), "go.env")
	if err := os.WriteFile(goenv, []byte("GOFLAGS=-tags=staging\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", goenv)
	check("full", false)
	// A multi-file change requires full analysis. The immediately following edit must have fresh scopes.
	nextSource := source + "\n// Multiple files changed.\n"
	edit(nextSource)
	putShared(shared + "\n// Shared package changed.\n")
	check("full", false)
	edit(strings.Replace(nextSource, `Post{Title:"one"}`, `Longer{Title:"one"}`, 1))
	check("response", false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := session.Refresh(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled refresh = %v", err)
	}
}

// TestSessionRechecksLocalContractEdits verifies that incomplete watcher events cannot hide invalid Go source.
func TestSessionRechecksLocalContractEdits(t *testing.T) {
	fixture := writeRepresentativeScaleFixture(t)
	options := fixture.cachedOptions()
	oracle := options
	directory := t.TempDir()
	oracle.OutPath = filepath.Join(directory, "manifest.json")
	oracle.DiagnosticsPath = filepath.Join(directory, "diagnostics.json")
	oracle.OpenAPIPath = filepath.Join(directory, "openapi.json")
	var session Session
	check := func(want string, invalid bool, hints ...string) {
		t.Helper()
		mode, _, err := session.refresh(t.Context(), options, hints...)
		_, expected := Run(t.Context(), oracle)
		if mode != want || (err != nil) != invalid || (expected != nil) != invalid {
			t.Fatalf("refresh returned %q, %v; full index returned %v", mode, err, expected)
		}
		if invalid && err.Error() != expected.Error() {
			t.Fatalf("refresh: %v; full index: %v", err, expected)
		}
		for _, paths := range [][2]string{{options.OutPath, oracle.OutPath}, {options.DiagnosticsPath, oracle.DiagnosticsPath}, {options.OpenAPIPath, oracle.OpenAPIPath}} {
			got, e := os.ReadFile(paths[0])
			if e != nil {
				t.Fatal(e)
			}
			want, e := os.ReadFile(paths[1])
			if e != nil {
				t.Fatal(e)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("refresh differs from full index for %s", paths[0])
			}
		}
	}
	check("full", false)
	rel, err := filepath.Rel(fixture.root, fixture.mutableContract)
	if err != nil {
		t.Fatal(err)
	}
	writeRepresentativeScaleContract(t, fixture.mutableContract, 0, 1)
	check("schema", false, rel)
	writeRepresentativeScaleContract(t, fixture.mutableContract, 0, 2)
	check("schema", false, "unreported.go")
	// Go checks every file of the handler's package, including files absent from the event batch.
	handler := filepath.Join(filepath.Dir(fixture.mutableContract), "handler_00.go")
	source, err := os.ReadFile(handler)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(handler, append(source, []byte("\nvar _ = missingContractSymbol\n")...), 0644); err != nil {
		t.Fatal(err)
	}
	writeRepresentativeScaleContract(t, fixture.mutableContract, 0, 3)
	check("full", true, rel)
	if err = os.WriteFile(handler, source, 0644); err != nil {
		t.Fatal(err)
	}
	check("schema", false, rel)
}
