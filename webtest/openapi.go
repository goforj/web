package webtest

import (
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// OpenAPIContract checks recorded HTTP responses against an OpenAPI document.
type OpenAPIContract struct {
	router routers.Router
}

// NewOpenAPIContract validates a self-contained OpenAPI document and prepares it for reuse across tests.
// @group Testing
func NewOpenAPIContract(spec []byte) (*OpenAPIContract, error) {
	loader := openapi3.NewLoader()
	document, err := loader.LoadFromData(spec)
	if err != nil {
		return nil, fmt.Errorf("load OpenAPI contract: %w", err)
	}
	if err := document.Validate(loader.Context); err != nil {
		return nil, fmt.Errorf("validate OpenAPI contract: %w", err)
	}
	router, err := gorillamux.NewRouter(document)
	if err != nil {
		return nil, fmt.Errorf("match OpenAPI routes: %w", err)
	}
	return &OpenAPIContract{router: router}, nil
}

// ValidateResponse checks a response recorded after the request ran through the handler under test.
// It checks the status against exact, range, and default responses. For ordinary responses it also
// checks documented headers, media type, and body schema. HEAD, 301, 304, 307, and 308 use status
// validation only. Callers can still use the recorder for their own assertions.
// @group Testing
func (c *OpenAPIContract) ValidateResponse(request *http.Request, recorder *httptest.ResponseRecorder) error {
	route, pathParams, err := c.router.FindRoute(request)
	if err != nil {
		return fmt.Errorf("OpenAPI contract for %s %s: %w", request.Method, request.URL.EscapedPath(), err)
	}

	response := recorder.Result()
	status := response.StatusCode
	responses := route.Operation.Responses
	// The filter skips HEAD and some redirects before checking whether the status is documented.
	if responses.Status(status) == nil && responses.Default() == nil {
		return fmt.Errorf("OpenAPI contract for %s %s: undocumented response status %d", request.Method, route.Path, status)
	}

	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request:    request,
			PathParams: pathParams,
			Route:      route,
		},
		Status: status,
		Header: response.Header,
	}
	var body []byte
	if recorder.Body != nil {
		body = recorder.Body.Bytes()
	}
	input.SetBodyBytes(body)
	if err := openapi3filter.ValidateResponse(request.Context(), input); err != nil {
		return fmt.Errorf("OpenAPI contract for %s %s, response %d: %w", request.Method, route.Path, status, err)
	}
	return nil
}
