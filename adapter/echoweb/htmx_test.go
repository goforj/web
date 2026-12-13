package echoweb

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"goforj.dev/web"
	"goforj.dev/web/webtest"
)

// TestHTMX verifies the same request and response contract for runtime and test handlers.
func TestHTMX(t *testing.T) {
	for _, adapter := range []string{"echo", "webtest"} {
		t.Run(adapter, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/posts", nil)
			rec := httptest.NewRecorder()
			var r web.Context
			if adapter == "echo" {
				r = acquireContextAdapter(echo.New().NewContext(req, rec))
			} else {
				r = webtest.NewContext(req, rec, "/posts", nil)
			}
			if r.IsHTMX() || r.IsHTMXHistoryRestore() || r.HTMXTarget() != "" {
				t.Fatal("unexpected htmx headers on ordinary GET")
			}
			req.Header.Set("HX-Target", "posts")
			req.Header.Set("HX-Request", "false")
			if r.IsHTMXTarget("posts") || r.HTMXTarget() != "posts" {
				t.Fatal("a target alone must not select a fragment")
			}
			req.Header.Set("HX-Request", "TRUE")
			if !r.IsHTMX() || !r.IsHTMXTarget("posts") || r.IsHTMXTarget("Posts") {
				t.Fatal("expected an exact element ID match")
			}
			req.Header.Set("HX-History-Restore-Request", "True")
			if !r.IsHTMXHistoryRestore() || r.IsHTMXTarget("posts") {
				t.Fatal("history requires a full page")
			}
			r.SetRequest(httptest.NewRequest(http.MethodGet, "/", nil))
			r.Request().Header.Set("HX-Request", "true")
			if r.IsHTMXTarget("") || r.IsHTMXHistoryRestore() || r.HTMXTarget() != "" {
				t.Fatal("a replaced request must not reuse previous headers or match an empty ID")
			}
			if err := r.HTMXRedirect("/login"); err != nil {
				t.Fatal(err)
			}
			if rec.Code != http.StatusNoContent || rec.Header().Get("HX-Redirect") != "/login" || rec.Body.Len() != 0 {
				t.Fatalf("unexpected redirect response %v", rec)
			}
		})
	}
}

// BenchmarkHTMX isolates the cost of opting into request checks.
func BenchmarkHTMX(b *testing.B) {
	req := httptest.NewRequest(http.MethodGet, "/posts", nil)
	var r web.Context = acquireContextAdapter(echo.New().NewContext(req, httptest.NewRecorder()))
	b.Run("ordinary", func(b *testing.B) {
		for b.Loop() {
			r.IsHTMX()
		}
	})
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Target", "posts")
	b.Run("request", func(b *testing.B) {
		for b.Loop() {
			r.IsHTMX()
		}
	})
	b.Run("target", func(b *testing.B) {
		for b.Loop() {
			r.IsHTMXTarget("posts")
		}
	})
}
