package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/goforj/validation/input"
	"github.com/goforj/web"
	"github.com/goforj/web/adapter/echoweb"
)

// TestBindValid exercises the default adapter error renderer and the body limit during reads.
func TestBindValid(t *testing.T) {
	type post struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
	}
	createPost := input.Define(func(p *post, r *input.Rules) { r.Field(&p.Title).NotBlank() })
	app := echoweb.New()
	app.Router().POST("/posts", func(ctx web.Context) error {
		req := ctx.Request()
		req.Body = http.MaxBytesReader(ctx.ResponseWriter(), req.Body, 60)
		p, err := web.BindValid(ctx, createPost)
		if err != nil {
			return err
		}
		return ctx.JSON(http.StatusCreated, p)
	})
	for _, test := range []struct {
		body   string
		status int
		want   string
	}{
		{`{"id":42,"title":"hi"}`, 201, `{"id":0,"title":"hi"}`},
		{`{`, 400, `{"error":"invalid_payload"}`},
		{`{"title":" "}`, 422, `{"error":"validation_failed","fields":{"title":"not_blank"}}`},
		{strings.Repeat(" ", 61), 413, `{"error":"payload_too_large"}`},
	} {
		req := httptest.NewRequest(http.MethodPost, "/posts", strings.NewReader(test.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != test.status || strings.TrimSpace(rec.Body.String()) != test.want {
			t.Errorf("response = %d %s", rec.Code, rec.Body)
		}
	}
}
