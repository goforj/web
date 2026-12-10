package webindex

import (
	"go/parser"
	"go/token"
	"testing"
)

// TestRouteMapComposition resolves exact import aliases, middleware inheritance, and root mounts.
func TestRouteMapComposition(t *testing.T) {
	parse := func(body string) ([]scopedRouteGroup, []Diagnostic, bool) {
		t.Helper()
		file, err := parser.ParseFile(token.NewFileSet(), "routes.go", "package app\nimport w \"github.com/goforj/web\"\nfunc ProvideRoutes(c *Controller) []w.RouteGroup {"+body+"}", 0)
		if err != nil {
			t.Fatal(err)
		}
		return routeMapComposition(&parsedFile{Path: "routes.go", File: file}, routeScope{})
	}
	const start = "var r w.RouteMap; api := r.Group(\"/api\"); "
	const end = "; return r.Groups()"
	groups, diagnostics, ok := parse(start + "p := api.With(first).With(second); p.Mount(c.PrivateRoutes()); api.Mount(c.PublicRoutes()); r.Mount(c.PageRoutes())" + end)
	if !ok || len(diagnostics) != 0 || len(groups) != 3 || groups[0].Providers[0].Method != "PrivateRoutes" || groups[0].Prefix != "/api" || len(groups[0].Middlewares) != 2 || groups[0].Middlewares[0] != "first" || len(groups[1].Middlewares) != 0 || groups[2].Prefix != "" {
		t.Fatalf("mount index: %+v, %+v", groups, diagnostics)
	}
	for _, body := range []string{
		"r.Group(dynamic).Mount(c.Routes())", "if enabled { api.Mount(c.Routes()) }", "custom.Mount(c.Routes())",
		"api.Mount(unknown())", "api.Mount(sets...)", "copy := r", "api = api.With(auth)", "api.With(mw...).Mount(c.Routes())", "unknown(r)",
	} {
		groups, diags, recognized := parse(start + "api.Mount(c.Routes()); " + body + end)
		if !recognized || len(groups) != 0 || len(diags) != 1 {
			t.Errorf("unsupported %q yielded %v, %v", body, groups, diags)
		}
	}
	for _, body := range []string{"var r w.RouteMap; return unrelated.Groups()", "var r w.RouteMap; r.Mount(c.Routes())"} {
		if _, diags, _ := parse(body); len(diags) != 1 {
			t.Errorf("invalid result accepted: %s", body)
		}
	}
	if _, _, ok := parse("var r custom.RouteMap; return r.Groups()"); ok {
		t.Fatal("unrelated type recognized")
	}
}
