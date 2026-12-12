package webtest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Client exercises a complete HTTP handler in memory, including its router and middleware.
type Client struct {
	t       testing.TB
	handler http.Handler
}

// NewClient binds requests to the lifetime of the test. The client does not follow redirects or retain cookies.
// @group Testing
func NewClient(t testing.TB, handler http.Handler) *Client {
	return &Client{t: t, handler: handler}
}

// Get sends a GET through the handler without opening a network connection.
// @group Testing
func (c *Client) Get(target string) *Result {
	c.t.Helper()
	return c.Do(httptest.NewRequestWithContext(c.t.Context(), http.MethodGet, target, nil))
}

// PostJSON encodes body as JSON and sets the request content type.
// @group Testing
func (c *Client) PostJSON(target string, body any) *Result {
	c.t.Helper()
	req := httptest.NewRequestWithContext(c.t.Context(), http.MethodPost, target, nil)
	data, err := json.Marshal(body)
	if err != nil {
		c.t.Fatalf("POST %s: encode JSON: %v", req.URL.Path, err)
	}
	req.Body = io.NopCloser(bytes.NewReader(data))
	req.ContentLength = int64(len(data))
	req.Header.Set("Content-Type", "application/json")
	return c.Do(req)
}

// Do runs a custom request with its original context and headers.
// Like an HTTP server, Do closes the request body when the handler returns.
// @group Testing
func (c *Client) Do(req *http.Request) *Result {
	c.t.Helper()
	if req.Body != nil {
		defer req.Body.Close()
	}
	result := &Result{Recorder: httptest.NewRecorder(), t: c.t, method: req.Method, path: req.URL.Path}
	c.handler.ServeHTTP(result.Recorder, req)
	return result
}

// Result keeps the recorded response available for assertions beyond status and JSON.
type Result struct {
	Recorder     *httptest.ResponseRecorder
	t            testing.TB
	method, path string
}

// AssertStatus stops the test before an unexpected error response can be decoded as success.
// @group Testing
func (r *Result) AssertStatus(want int) *Result {
	r.t.Helper()
	if r.Recorder.Code != want {
		r.t.Fatalf("%s %s: status %d, want %d", r.method, r.path, r.Recorder.Code, want)
	}
	return r
}

// DecodeJSON decodes a single JSON value into dst without consuming the recorded response.
// @group Testing
func (r *Result) DecodeJSON(dst any) {
	r.t.Helper()
	if err := json.Unmarshal(r.Recorder.Body.Bytes(), dst); err != nil {
		r.t.Fatalf("%s %s: decode JSON: %v", r.method, r.path, err)
	}
}
