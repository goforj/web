package webtest

import (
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

			err := contract.ValidateResponse(request, recorder)
			if test.want == "" {
				if err != nil {
					t.Fatalf("validate response: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validate response error = %v, want %q", err, test.want)
			}
			if recorder.Body.String() != test.body {
				t.Fatalf("recorded body = %q, want %q", recorder.Body.String(), test.body)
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
		{name: "parse", spec: "{", want: "load OpenAPI contract"},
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
