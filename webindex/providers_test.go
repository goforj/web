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
	selected := opts.ProviderPackages
	opts.ProviderPackages = nil
	if _, err := RunCached(t.Context(), opts, cache); err == nil {
		t.Fatal("unselected provider resolved from cache")
	}
	opts.ProviderPackages = selected
	writeFixtureFiles(t, dir, map[string]string{"controller.go": "package provider\nfunc ("})
	if _, err := RunCached(t.Context(), opts, cache); err == nil {
		t.Fatal("invalid replacement was ignored")
	}
}
