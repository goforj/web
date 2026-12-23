package webindex

import (
	"path/filepath"
	"testing"
)

// TestMountedProviderPackages checks that only selected dependencies contribute routes
// and that neither a cache hit nor an edited replacement changes the selected scope.
func TestMountedProviderPackages(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	const dependency = "example.org/provider"
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": "module example.org/app\n\ngo 1.26\nrequire example.org/provider v0.0.0\nreplace example.org/provider => ../provider\n",
		"app/routes.go": `package app
import (
 "example.org/provider"
 "goforj.dev/web"
)
func ProvideRoutes(c *provider.Controller) []web.RouteGroup {
 var routes web.RouteMap
 api:=routes.Group("/api")
 api.Mount(c.PublicRoutes())
 return routes.Groups()
}`,
	})
	dir := filepath.Join(root, "..", "provider")
	writeFixtureFiles(t, dir, map[string]string{
		"go.mod": "module example.org/provider\n\ngo 1.26\n",
		"controller.go": `package provider
import "goforj.dev/web"
type Controller struct{}
func (c *Controller) PublicRoutes() []web.Route {
 return []web.Route{web.NewRoute("GET","/hello",c.Hello)}
}
func (c *Controller) PrivateRoutes() []web.Route {
 return []web.Route{web.NewRoute("GET","/private",c.Hello)}
}
func (c *Controller) Hello(r web.Context) error {return r.Text(200,"hello")}`,
	})
	opts := IndexOptions{Root: root, RouteCompositionPath: "app/routes.go", Strict: true,
		ProviderPackages: []string{"example.org/unused", dependency, dependency}}
	cache := filepath.Join(root, "build", "cache")
	for i := 0; i < 2; i++ {
		m, err := RunCached(t.Context(), opts, cache)
		if err != nil || len(m.Operations) != 1 {
			t.Fatalf("run %d: %v %+v", i, err, m.Diagnostics)
		}
		op := m.Operations[0]
		if op.Path != "/api/hello" || op.Handler.File != dependency+"/controller.go" || op.Handler.ImportPath != dependency {
			t.Fatalf("provider operation: %+v", op)
		}
	}
	opts.ProviderPackages = nil
	if _, err := RunCached(t.Context(), opts, cache); err == nil {
		t.Fatal("unselected provider resolved from cache")
	}
	opts.DiscoverProviders = true
	for i := 0; i < 2; i++ {
		m, err := RunCached(t.Context(), opts, cache)
		if err != nil || len(m.Operations) != 1 || m.Operations[0].Path != "/api/hello" {
			t.Fatalf("discovery run %d: %v %+v", i, err, m.Operations)
		}
	}
	opts.DiscoverProviders = false
	if _, err := RunCached(t.Context(), opts, cache); err == nil {
		t.Fatal("automatic discovery leaked into allowlist mode")
	}
	opts.DiscoverProviders = true
	writeFixtureFiles(t, dir, map[string]string{"controller.go": "package provider\nfunc ("})
	if _, err := RunCached(t.Context(), opts, cache); err == nil {
		t.Fatal("invalid replacement was ignored")
	}
}

// TestDiscoverMountedDependencies keeps identically named controllers separate across modules.
func TestDiscoverMountedDependencies(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "project")
	writeFixtureFiles(t, root, map[string]string{
		"go.mod": `module example.org/app

go 1.26
require (
 example.org/news/v2 v2.0.0
 example.org/archive/news v0.0.0
)
replace example.org/news/v2 => ../news
replace example.org/archive/news => ../archive
`,
		"app/routes.go": `package app
import (
 "example.org/news/v2"
 archive "example.org/archive/news"
 "goforj.dev/web"
)
func ProvideRoutes(current *news.Controller, older *archive.Controller) []web.RouteGroup {
 var routes web.RouteMap
 api:=routes.Group("/api")
 api.Mount(current.Routes())
 api.Mount(older.Routes())
 return routes.Groups()
}`,
	})
	writeProvider := func(folder, module, route string) {
		t.Helper()
		writeFixtureFiles(t, filepath.Join(dir, folder), map[string]string{
			"go.mod": "module " + module + "\n\ngo 1.26\n",
			"controller.go": `package news
import "goforj.dev/web"
type Controller struct{}
func (c *Controller) Routes() []web.Route {
 return []web.Route{web.NewRoute("GET","/` + route + `",c.List)}
}
func (c *Controller) List(r web.Context) error {return r.Text(200,"news")}`,
		})
	}
	writeProvider("archive", "example.org/archive/news", "archive")
	opts := IndexOptions{Root: root, RouteCompositionPath: "app/routes.go", Strict: true, DiscoverProviders: true}
	for _, route := range []string{"latest", "updated"} {
		writeProvider("news", "example.org/news/v2", route)
		m, err := RunCached(t.Context(), opts, filepath.Join(root, "build", "cache"))
		if err != nil || len(m.Operations) != 2 {
			t.Fatalf("index %s: %v %+v", route, err, m.Diagnostics)
		}
		got := map[string]string{}
		for _, op := range m.Operations {
			got[op.Path] = op.Handler.ImportPath
		}
		if got["/api/"+route] != "example.org/news/v2" || got["/api/archive"] != "example.org/archive/news" {
			t.Fatalf("index %s: %v", route, got)
		}
	}
}
