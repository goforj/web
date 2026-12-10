package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/goforj/web"
	"github.com/goforj/web/adapter/echoweb"
)

// BenchmarkAppMounts isolates App composition, router startup, and dispatch over the same endpoints.
func BenchmarkAppMounts(b *testing.B) {
	for _, count := range []int{2, 16, 128} {
		sets := make([][]web.Route, count)
		for i := range sets {
			for j := range 4 {
				path := fmt.Sprintf("/c%d/r%d", i, j)
				sets[i] = append(sets[i], web.NewRoute(http.MethodGet, path, func(c web.Context) error {
					return c.NoContent(http.StatusNoContent)
				}))
			}
		}
		middleware := func(next web.Handler) web.Handler {
			return func(c web.Context) error {
				if c.Request().Header.Get("X-Bench-Access") != "allowed" {
					return c.NoContent(http.StatusUnauthorized)
				}
				return next(c)
			}
		}
		for _, style := range []string{"legacy", "scoped"} {
			b.Run(fmt.Sprintf("%d/%s", count, style), func(b *testing.B) {
				compose := func() []web.RouteGroup {
					public, private := sets[:count/2], sets[count/2:]
					if style == "legacy" {
						var groups []web.RouteGroup
						groups = append(groups, web.NewRouteGroup("/api/v1", slices.Concat(public...)))
						return append(groups, web.NewRouteGroup("/api/v1", slices.Concat(private...), middleware))
					}
					var routes web.RouteMap
					api := routes.Group("/api/v1")
					for _, set := range public {
						api.Mount(set)
					}
					protected := api.With(middleware)
					for _, set := range private {
						protected.Mount(set)
					}
					return routes.Groups()
				}
				b.Run("compose", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						compose()
					}
				})
				b.Run("startup", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						if _, err := echoweb.NewServer(echoweb.ServerConfig{RouteGroups: compose()}); err != nil {
							b.Fatal(err)
						}
					}
				})
				b.Run("dispatch", func(b *testing.B) {
					server, err := echoweb.NewServer(echoweb.ServerConfig{RouteGroups: compose()})
					if err != nil {
						b.Fatal(err)
					}
					req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/c%d/r0", count-1), nil)
					denied := httptest.NewRecorder()
					server.ServeHTTP(denied, req)
					if denied.Code != http.StatusUnauthorized {
						b.Fatalf("unprotected benchmark endpoint: %d", denied.Code)
					}
					req.Header.Set("X-Bench-Access", "allowed")
					res := httptest.NewRecorder()
					server.ServeHTTP(res, req)
					if res.Code != http.StatusNoContent {
						b.Fatalf("unexpected response: %d", res.Code)
					}
					b.ReportAllocs()
					for b.Loop() {
						server.ServeHTTP(res, req)
					}
				})
			})
		}
	}
}
