package webtest_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"goforj.dev/web/webtest"
)

// TestClient exercises middleware, JSON requests and direct access to the recorded response.
func TestClient(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /posts/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Context() != t.Context() {
			t.Error("request lost test context")
		}
		w.Header().Set("X-ID", r.PathValue("id"))
		fmt.Fprint(w, `{"active":false}`)
	})
	mux.HandleFunc("POST /posts", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			t.Error("missing JSON content type")
		}
		w.WriteHeader(http.StatusCreated)
		if data, err := io.ReadAll(r.Body); err != nil || string(data) != `{"id":123}` {
			t.Errorf("body %s: %v", data, err)
		}
	})
	mux.HandleFunc("DELETE /posts", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != "provided" {
			t.Error("missing custom header")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	client := webtest.NewClient(t, mux)
	result := client.Get("/posts/42").AssertStatus(http.StatusOK)
	var post struct{ Active bool }
	post.Active = true
	result.DecodeJSON(&post)
	if post.Active || result.Recorder.Header().Get("X-ID") != "42" || result.Recorder.Body.Len() == 0 {
		t.Fatal("unexpected response")
	}
	client.PostJSON("/posts", map[string]int{"id": 123}).AssertStatus(http.StatusCreated)
	req := httptest.NewRequest(http.MethodDelete, "/posts", nil)
	req.Header.Set("X-Token", "provided")
	client.Do(req).AssertStatus(http.StatusNoContent)
}

// failedAssertion captures fatal failures without failing the parent test.
type failedAssertion struct{ testing.TB }

// Fatalf stops a failed assertion just as testing.T would.
func (f failedAssertion) Fatalf(format string, args ...any) { panic(fmt.Sprintf(format, args...)) }

// TestClientFailures checks that failure reports identify the request and omit sensitive query strings.
func TestClientFailures(t *testing.T) {
	for _, failure := range []string{"encode JSON", "status 200, want 201", "decode JSON"} {
		t.Run(failure, func(t *testing.T) {
			defer func() {
				text, ok := recover().(string)
				if !ok || !strings.Contains(text, failure) || strings.Contains(text, "private") || !strings.Contains(text, "/posts") {
					t.Errorf("unexpected failure %q", text)
				}
			}()
			client := webtest.NewClient(failedAssertion{t}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "{}{}") }))
			switch failure {
			case "encode JSON":
				client.PostJSON("/posts", make(chan int))
			case "decode JSON":
				client.Get("/posts?token=private").DecodeJSON(new(any))
			default:
				client.Get("/posts?token=private").AssertStatus(201)
			}
		})
	}
}

// trackedBody records the server-side close of a custom request body.
type trackedBody struct {
	io.Reader
	closed bool
}

// Close exposes whether the test client released the request body.
func (body *trackedBody) Close() error {
	body.closed = true
	return nil
}

// TestClientRequestOwnership checks the server boundary when middleware rewrites the request.
func TestClientRequestOwnership(t *testing.T) {
	body := &trackedBody{Reader: strings.NewReader("data")}
	req := httptest.NewRequest(http.MethodPut, "/original?token=private", body)
	client := webtest.NewClient(failedAssertion{t}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Method = http.MethodGet
		r.URL.Path = "/rewritten"
		r.Body = http.NoBody
		w.WriteHeader(http.StatusNoContent)
	}))
	result := client.Do(req)
	if !body.closed {
		t.Error("original body left open")
	}
	defer func() {
		if got := recover(); got != "PUT /original: status 204, want 201" {
			t.Errorf("unexpected diagnostic: %v", got)
		}
	}()
	result.AssertStatus(http.StatusCreated)
}
