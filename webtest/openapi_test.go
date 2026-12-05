package webtest

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// testOpenAPIContract includes a templated path and a response schema shared through a local reference.
const testOpenAPIContract = `{
  "openapi":"3.0.3",
  "info":{"title":"Users","version":"1.0"},
  "paths":{
    "/users/{id}":{
      "parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],
      "get":{"responses":{
        "200":{"description":"User","content":{"application/json":{"schema":{"$ref":"#/components/schemas/User"}}}},
        "4XX":{"description":"Client error"}
      }},
      "head":{"responses":{"200":{"description":"User exists"}}}
    },
    "/status":{"get":{"responses":{"default":{"description":"Status"}}}}
  },
  "components":{"schemas":{
    "User":{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}
  }}
}`

// TestOpenAPIContractValidateResponse checks executed HTTP responses against the matched operation.
func TestOpenAPIContractValidateResponse(t *testing.T) {
	contract, err := NewOpenAPIContract([]byte(testOpenAPIContract))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name        string
		method      string
		path        string
		status      int
		contentType string
		body        string
		want        string
	}{
		{name: "valid JSON", method: http.MethodGet, path: "/users/42?full=1", status: 200, contentType: "application/json; charset=utf-8", body: `{"id":"42"}`},
		{name: "required property missing", method: http.MethodGet, path: "/users/42", status: 200, contentType: "application/json", body: `{}`, want: "id"},
		{name: "incorrect property type", method: http.MethodGet, path: "/users/42", status: 200, contentType: "application/json", body: `{"id":42}`, want: "string"},
		{name: "wrong media type", method: http.MethodGet, path: "/users/42", status: 200, contentType: "text/plain", body: "42", want: "text/plain"},
		{name: "missing status", method: http.MethodGet, path: "/users/42", status: 201, want: "undocumented response status 201"},
		{name: "undocumented redirect", method: http.MethodGet, path: "/users/42", status: 307, want: "undocumented response status 307"},
		{name: "undocumented HEAD status", method: http.MethodHead, path: "/users/42", status: 204, want: "undocumented response status 204"},
		{name: "status range", method: http.MethodGet, path: "/users/42", status: 404},
		{name: "default status", method: http.MethodGet, path: "/status", status: 503},
		{name: "missing path", method: http.MethodGet, path: "/missing", status: 200, want: "GET /missing"},
		{name: "missing method", method: http.MethodPost, path: "/users/42", status: 200, want: "POST /users/42"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request := httptest.NewRequest(test.method, test.path, nil)
			recorder := httptest.NewRecorder()
			handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if test.contentType != "" {
					w.Header().Set("Content-Type", test.contentType)
				}
				w.WriteHeader(test.status)
				if test.body != "" {
					if _, err := w.Write([]byte(test.body)); err != nil {
						t.Fatal(err)
					}
				}
			})
			handler.ServeHTTP(recorder, request)

			response := recorder.Result()
			err := contract.ValidateResponse(request, response)
			if test.want == "" {
				if err != nil {
					t.Fatalf("validate response: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validate response error = %v, want %q", err, test.want)
			}
			body, readErr := io.ReadAll(response.Body)
			if readErr != nil || string(body) != test.body {
				t.Fatalf("response body = %q, error = %v, want %q", body, readErr, test.body)
			}
		})
	}
}

// TestNewOpenAPIContractRejectsInvalidDocument verifies load, validation, and route compilation failures.
func TestNewOpenAPIContractRejectsInvalidDocument(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{name: "version", spec: strings.Replace(testOpenAPIContract, "3.0.3", "3.99.0", 1), want: "OpenAPI version"},
		{name: "shorthand version", spec: strings.Replace(testOpenAPIContract, "3.0.3", "3.0", 1), want: "OpenAPI version"},
		{name: "parse", spec: "{", want: "load OpenAPI contract"},
		{name: "null JSON path item", spec: `{"openapi":"3.0.3","info":{"title":"Users","version":"1"},"paths":{"/users":null}}`, want: `path "/users" must be an object`},
		{name: "null YAML path item", spec: "openapi: 3.0.3\ninfo: {title: Users, version: '1'}\npaths: {/users: ~}\n", want: `path "/users" must be an object`},
		{name: "external reference", spec: strings.Replace(testOpenAPIContract, "#/components/schemas/User", "external.json", 1), want: "external"},
		{name: "validate", spec: strings.Replace(testOpenAPIContract, `"title":"Users",`, "", 1), want: "validate OpenAPI contract"},
		{name: "route compilation", spec: strings.Replace(testOpenAPIContract, `"paths":`, `"servers":[{"url":"http://[invalid"}],"paths":`, 1), want: "match OpenAPI routes"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			contract, err := NewOpenAPIContract([]byte(test.spec))
			if contract != nil || err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("contract = %v, error = %v, want %q", contract, err, test.want)
			}
		})
	}
}

// TestOpenAPIContractChecksBodylessAndRedirectResponses verifies the matched response still supplies its header contract.
func TestOpenAPIContractChecksBodylessAndRedirectResponses(t *testing.T) {
	spec := []byte(`openapi: 3.0.3
info: {title: Redirects, version: "1"}
paths:
  /items:
    head:
      responses:
        "200":
          description: OK
          headers:
            ETag: {required: true, schema: {type: string}}
          content:
            application/json: {schema: {type: object}}
    get:
      responses:
        "304":
          description: Cached
          headers:
            ETag: {required: true, schema: {type: string}}
        "307":
          description: Moved
          headers:
            Location: {required: true, schema: {type: string}}
          content:
            application/json: {schema: {type: string}}
`)
	contract, err := NewOpenAPIContract(spec)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		method string
		status int
		header string
		body   string
		want   string
	}{
		{method: http.MethodHead, status: 200, want: "ETag"},
		{method: http.MethodHead, status: 200, header: "ETag"},
		{method: http.MethodGet, status: 304, want: "ETag"},
		{method: http.MethodGet, status: 304, header: "ETag"},
		{method: http.MethodGet, status: 307, want: "Location"},
		{method: http.MethodGet, status: 307, header: "Location", body: `{"moved":true}`, want: "doesn't match schema"},
		{method: http.MethodGet, status: 307, header: "Location", body: `"moved"`},
	}
	for _, test := range tests {
		request := httptest.NewRequest(test.method, "/items", nil)
		response := &http.Response{StatusCode: test.status, Header: make(http.Header)}
		if test.header != "" {
			response.Header.Set(test.header, "/new-items")
		}
		if test.body != "" {
			response.Header.Set("Content-Type", "application/json")
			response.Body = io.NopCloser(strings.NewReader(test.body))
		}
		err := contract.ValidateResponse(request, response)
		if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
			t.Errorf("%s %d with %q and %q returned %v, want %q", test.method, test.status, test.header, test.body, err, test.want)
		}
		if request.Method != test.method || response.StatusCode != test.status {
			t.Fatal("validation changed the request method or response status")
		}
	}
}

// TestOpenAPIContractUsesOperationServers verifies that method-specific URL overrides do not affect other methods.
func TestOpenAPIContractUsesOperationServers(t *testing.T) {
	spec := []byte(`openapi: 3.0.3
info: {title: Items, version: "1"}
servers: [{url: "https://example.test/api"}]
paths:
  /items:
    servers: [{url: "https://example.test/read"}]
    get:
      responses:
        "204": {description: OK}
    post:
      servers: [{url: "https://write.example.test/v2"}]
      responses:
        "204": {description: OK}
`)
	contract, err := NewOpenAPIContract(spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		method string
		url    string
		valid  bool
	}{
		{method: http.MethodGet, url: "https://example.test/read/items", valid: true},
		{method: http.MethodPost, url: "https://write.example.test/v2/items", valid: true},
		{method: http.MethodPost, url: "https://example.test/read/items"},
		{method: http.MethodGet, url: "https://write.example.test/v2/items"},
	} {
		request := httptest.NewRequest(test.method, test.url, nil)
		err := contract.ValidateResponse(request, &http.Response{StatusCode: http.StatusNoContent})
		if (err == nil) != test.valid {
			t.Errorf("%s %s returned %v, expected valid = %t", test.method, test.url, err, test.valid)
		}
	}
}

// TestOpenAPIContractHandlesMissingInputsAndReadFailure checks common errors returned to standalone callers.
func TestOpenAPIContractHandlesMissingInputsAndReadFailure(t *testing.T) {
	contract, err := NewOpenAPIContract([]byte(testOpenAPIContract))
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	if err := contract.ValidateResponse(nil, nil); err == nil || !strings.Contains(err.Error(), "request URL is required") {
		t.Fatalf("missing request error = %v", err)
	}
	if err := contract.ValidateResponse(request, nil); err == nil || !strings.Contains(err.Error(), "response is required") {
		t.Fatalf("missing response error = %v", err)
	}
	want := errors.New("test reader failure")
	response := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(failingOpenAPIReader{err: want}),
	}
	if err := contract.ValidateResponse(request, response); !errors.Is(err, want) {
		t.Fatalf("read error = %v, want %v", err, want)
	}
	if response.Body != http.NoBody {
		t.Fatal("failed read left a closed response body")
	}
}

// failingOpenAPIReader simulates an error returned by a real HTTP response stream.
type failingOpenAPIReader struct {
	err error
}

// Read returns the configured failure before consuming any response bytes.
func (r failingOpenAPIReader) Read([]byte) (int, error) {
	return 0, r.err
}

// TestOpenAPIContractPreservesRoutingPrecedenceAtScale checks overlapping, indexed, and missing routes in a large document.
func TestOpenAPIContractPreservesRoutingPrecedenceAtScale(t *testing.T) {
	const parameter = `[{"name":"id","in":"path","required":true,"schema":{"type":"string"}}]`
	const pathItem = `{"parameters":` + parameter + `,"get":{"responses":{"204":{"description":"OK"}}}}`
	var paths strings.Builder
	paths.WriteString(`"/users/{id}":` + pathItem + `,"/users/current":{"get":{"responses":{"202":{"description":"Accepted"}}}}`)
	for i := range minimumIndexedContractPaths {
		fmt.Fprintf(&paths, `,"/groups/%d/{id}":%s`, i, pathItem)
	}
	for _, server := range []struct {
		name        string
		declaration string
		base        string
	}{
		{name: "no server"},
		{name: "literal server", declaration: `,"servers":[{"url":"https://example.test/api/"},{"url":"https://staging.example.test/v2"}]`, base: "https://example.test/api"},
		{name: "alternate server", declaration: `,"servers":[{"url":"https://example.test/api/"},{"url":"https://staging.example.test/v2"}]`, base: "https://staging.example.test/v2"},
		{name: "variable server", declaration: `,"servers":[{"url":"https://example.test/{version}","variables":{"version":{"default":"v1"}}}]`, base: "https://example.test/v1"},
	} {
		t.Run(server.name, func(t *testing.T) {
			spec := `{"openapi":"3.0.3","info":{"title":"Test","version":"1"},"paths":{` + paths.String() + `}` + server.declaration + `}`
			contract, err := NewOpenAPIContract([]byte(spec))
			if err != nil {
				t.Fatal(err)
			}
			for _, test := range []struct {
				path   string
				method string
				status int
				valid  bool
			}{
				{path: "/users/current", method: http.MethodGet, status: 202, valid: true},
				{path: "/users/current", method: http.MethodGet, status: 204},
				{path: "/users/another", method: http.MethodGet, status: 204, valid: true},
				{path: "/groups/0/42", method: http.MethodGet, status: 204, valid: true},
				{path: "/groups/0/42", method: http.MethodPost, status: 204},
				{path: "/missing", method: http.MethodGet, status: 204},
			} {
				request := httptest.NewRequest(test.method, server.base+test.path, nil)
				err := contract.ValidateResponse(request, &http.Response{StatusCode: test.status})
				if (err == nil) != test.valid {
					t.Errorf("%s %s %d returned %v, expected valid = %t", test.method, test.path, test.status, err, test.valid)
				}
			}
		})
	}
}
