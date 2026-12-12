package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"goforj.dev/web"
	"goforj.dev/web/adapter/echoweb"
)

// TestTypedParameters verifies that defaults and client errors survive the adapter boundary.
func TestTypedParameters(t *testing.T) {
	app := echoweb.New()
	app.Router().GET("/users/:id", func(r web.Context) error {
		id, err := web.ParamInt64(r, "id")
		if err != nil {
			return err
		}
		page, err := web.QueryInt(r, "page", 1)
		if err != nil {
			return err
		}
		active, err := web.QueryBool(r, "active", true)
		if err != nil {
			return err
		}
		return r.JSON(http.StatusOK, []any{id, page, active})
	})
	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/users/42", 200, "[42,1,true]"},
		{"/users/42?page=0&active=false", 200, "[42,0,false]"},
		{"/users/42?page=-1&active=1", 200, "[42,-1,true]"},
		{"/users/nope", 400, `{"error":"invalid_parameter","fields":{"id":"integer"}}`},
		{"/users/9223372036854775808", 400, `{"error":"invalid_parameter","fields":{"id":"integer"}}`},
		{"/users/1?page=", 400, `{"error":"invalid_parameter","fields":{"page":"integer"}}`},
		{"/users/1?page=9000000000000000000000", 400, `{"error":"invalid_parameter","fields":{"page":"integer"}}`},
		{"/users/1?page=1&page=2", 400, `{"error":"invalid_parameter","fields":{"page":"multiple_values"}}`},
		{"/users/1?active=private", 400, `{"error":"invalid_parameter","fields":{"active":"boolean"}}`},
		{"/users/1?active=%zz", 400, `{"error":"invalid_query"}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if w.Code != tc.status || strings.TrimSpace(w.Body.String()) != tc.body {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
}
