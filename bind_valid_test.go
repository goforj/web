package web_test

import (
	"context"
	"errors"
	"io"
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

// unavailableInput simulates an operational failure outside JSON validation.
type unavailableInput struct{ cause error }

// Decode returns the operational failure to exercise error propagation.
func (s unavailableInput) Decode(context.Context, io.Reader) (*string, error) { return nil, s.cause }

// TestBindValidPropagatesErrors keeps application failures distinct from malformed payloads.
func TestBindValidPropagatesErrors(t *testing.T) {
	want := errors.New("reader unavailable")
	app := echoweb.New()
	app.Router().POST("/posts", func(ctx web.Context) error {
		if _, err := web.BindValid(ctx, unavailableInput{want}); err != want {
			t.Fatalf("operational error = %v", err)
		}
		ctx.Request().Body = nil
		_, err := web.BindValid(ctx, unavailableInput{want})
		if !errors.Is(err, io.EOF) || err.Error() != "invalid_payload" {
			t.Fatalf("missing body error = %v", err)
		}
		return ctx.NoContent(http.StatusNoContent)
	})
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/posts", strings.NewReader("{}")))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("handler response = %d", rec.Code)
	}
}
