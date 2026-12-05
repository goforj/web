package webindex

import (
	"go/ast"
	"go/parser"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRunIndexesAdaptedIngressHandler checks that an ingress adapter preserves the route contract.
func TestRunIndexesAdaptedIngressHandler(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"go.mod":         "module example.com/ingress\n\ngo 1.26\n\nrequire github.com/goforj/web v0.0.0\nreplace github.com/goforj/web => ./webstub\n",
		"webstub/go.mod": "module github.com/goforj/web\n\ngo 1.26\n",
		"webstub/web.go": `package web
type Context interface {
	Param(string) string
	JSON(int, any) error
}
type Handler func(Context) error
type Route struct{}
type RouteGroup struct{}
func NewRoute(string, string, Handler) Route { return Route{} }
func NewRouteGroup(string, []Route) RouteGroup { return RouteGroup{} }
`,
		"app/routes.go": `package app
import (
	"github.com/goforj/web"
	server "example.com/ingress/internal/http"
)
func ProvideRoutes(resources server.Resources) []web.RouteGroup {
	return []web.RouteGroup{web.NewRouteGroup("/api", []web.Route{
		web.NewRoute("GET", "/status/:id", server.AdaptHandler(status, resources)),
	})}
}
type Result struct { Ready bool }
func status(r *server.Request) error {
	_ = r.Param("id")
	return r.JSON(server.StatusOK, Result{Ready: true})
}
`,
		"internal/http/ingress_request_gen.go": `package http
import "github.com/goforj/web"
const StatusOK = 200
type Request struct { web.Context }
type Resources struct{}
func AdaptHandler(f func(*Request) error, _ Resources) web.Handler {
	return func(ctx web.Context) error { return f(&Request{Context: ctx}) }
}
`,
	})

	manifest, err := Run(t.Context(), IndexOptions{Root: root, RouteCompositionPath: "app/routes.go", Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	op := operationByPath(t, manifest, "/api/status/:id")
	if op.Handler.Function != "status" || len(op.Inputs.PathParams) != 1 ||
		len(op.Outputs.Responses) != 1 || op.Outputs.Responses[0].StatusCode != 200 || op.Outputs.Responses[0].TypeName != "Result" || op.Outputs.Responses[0].Schema == nil {
		t.Fatalf("adapted route lost its handler contract: %+v", op)
	}

	routeFile := filepath.Join(root, "app/routes.go")
	source, err := os.ReadFile(routeFile)
	if err != nil {
		t.Fatal(err)
	}
	shadowed := strings.Replace(string(source), "return []web.RouteGroup", "server := localAdapter{}\n\treturn []web.RouteGroup", 1)
	shadowed += "\ntype localAdapter struct{}\n" +
		"func (localAdapter) AdaptHandler(func(*server.Request) error, server.Resources) web.Handler { return nil }\n"
	if err := os.WriteFile(routeFile, []byte(shadowed), 0600); err != nil {
		t.Fatal(err)
	}
	manifest, err = Run(t.Context(), IndexOptions{Root: root, RouteCompositionPath: "app/routes.go", Strict: true})
	if err == nil || len(manifest.Diagnostics) != 1 || manifest.Diagnostics[0].Code != "handler_not_found" {
		t.Fatalf("shadowed adapter should fail strict indexing: %v, %+v", err, manifest.Diagnostics)
	}
	op = operationByPath(t, manifest, "/api/status/:id")
	if len(op.Outputs.Responses) != 0 {
		t.Fatalf("shadowed adapter published another handler's response: %+v", op.Outputs)
	}
}

// TestUnwrapIngressHandler verifies that arbitrary calls retain their original identity.
func TestUnwrapIngressHandler(t *testing.T) {
	const projectHTTP = "example.com/ingress/internal/http"
	cases := []struct {
		name       string
		expr       string
		module     string
		importPath string
		locals     map[string]string
		want       bool
	}{
		{name: "adapter", expr: "h.AdaptHandler(show, resources)", module: "example.com/ingress", importPath: projectHTTP, want: true},
		{name: "different module", expr: "h.AdaptHandler(show, resources)", module: "example.com/other", importPath: projectHTTP},
		{name: "missing module", expr: "h.AdaptHandler(show, resources)", importPath: projectHTTP},
		{name: "local receiver", expr: "h.AdaptHandler(show, resources)", module: "example.com/ingress", importPath: projectHTTP, locals: map[string]string{"h": "Custom"}},
		{name: "other method", expr: "h.Wrap(show, resources)", module: "example.com/ingress", importPath: projectHTTP},
		{name: "other arity", expr: "h.AdaptHandler(show)", module: "example.com/ingress", importPath: projectHTTP},
		{name: "bare call", expr: "AdaptHandler(show, resources)", module: "example.com/ingress", importPath: projectHTTP},
		{name: "computed selector", expr: "provider().AdaptHandler(show, resources)", module: "example.com/ingress", importPath: projectHTTP},
		{name: "direct handler", expr: "show", module: "example.com/ingress", importPath: projectHTTP},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expr, err := parser.ParseExpr(tc.expr)
			if err != nil {
				t.Fatal(err)
			}
			handler, importPath := unwrapIngressHandler(expr, map[string]string{"h": tc.importPath}, tc.module, tc.locals)
			if !tc.want {
				if handler != expr || importPath != "" {
					t.Fatalf("unexpected unwrap: %v, %q", handler, importPath)
				}
				return
			}
			ident, ok := handler.(*ast.Ident)
			if !ok || ident.Name != "show" || importPath != projectHTTP {
				t.Fatalf("expected show and the project HTTP package, got %v, %q", handler, importPath)
			}
		})
	}
}
