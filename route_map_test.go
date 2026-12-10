package web_test

import (
	"net/http"
	"testing"

	"github.com/goforj/web"
)

// TestRouteMapMountOrderAndIsolation covers root mounts, derived middleware, and independent siblings.
func TestRouteMapMountOrderAndIsolation(t *testing.T) {
	handler := func(web.Context) error { return nil }
	middleware := func(next web.Handler) web.Handler { return next }
	first := []web.Route{web.NewRoute(http.MethodGet, "/one", handler)}
	second := []web.Route{web.NewRoute(http.MethodGet, "/two", handler)}
	var routes web.RouteMap
	routes.Mount(first)
	api := routes.Group("/api")
	private := api.With(middleware)
	private.With(middleware).Mount(first, second)
	private.Mount(second)
	api.Mount(first)
	groups := routes.Groups()
	if len(groups) != 4 || groups[0].RoutePrefix() != "" || groups[1].RoutePrefix() != "/api" || groups[1].Routes()[1].Path() != "/two" {
		t.Fatalf("unexpected mount order: %+v", groups)
	}
	for index, want := range []int{0, 2, 1, 0} {
		if got := len(groups[index].Middlewares()); got != want {
			t.Fatalf("group %d has %d middleware, want %d", index, got, want)
		}
	}
	groups[0] = groups[1]
	if routes.Groups()[0].RoutePrefix() != "" {
		t.Fatal("modified original route map")
	}
}
