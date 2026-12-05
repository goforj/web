package webtest

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"go.yaml.in/yaml/v4"
)

// OpenAPIContract checks HTTP responses against an OpenAPI document.
type OpenAPIContract struct {
	router        routers.Router
	methodRouters map[string]routers.Router
}

// NewOpenAPIContract loads and validates a self-contained OpenAPI JSON or YAML document.
// The returned contract can be reused across tests.
// @group Testing
func NewOpenAPIContract(spec []byte) (*OpenAPIContract, error) {
	loader := openapi3.NewLoader()
	document, err := loader.LoadFromData(spec)
	if err != nil {
		return nil, fmt.Errorf("load OpenAPI contract: %w", err)
	}
	if document.OpenAPIMajorMinor() == "" || strings.Count(document.OpenAPI, ".") != 2 {
		return nil, fmt.Errorf("invalid or unsupported OpenAPI version %q", document.OpenAPI)
	}
	// Inspect the original shape before the loader's null-to-empty path normalization can hide an invalid path.
	var raw struct {
		Paths map[string]yaml.Node
	}
	if err := yaml.Unmarshal(spec, &raw); err != nil {
		return nil, fmt.Errorf("load OpenAPI path items: %w", err)
	}
	for _, path := range document.Paths.Keys() {
		item := raw.Paths[path]
		if item.Kind != 0 && item.ShortTag() == "!!null" {
			return nil, fmt.Errorf("OpenAPI path %q must be an object", path)
		}
	}
	if err := document.Validate(loader.Context); err != nil {
		return nil, fmt.Errorf("validate OpenAPI contract: %w", err)
	}
	router, err := newContractRouter(document)
	if err != nil {
		return nil, fmt.Errorf("match OpenAPI routes: %w", err)
	}
	methodRouters, err := operationServerRouters(document)
	if err != nil {
		return nil, err
	}
	return &OpenAPIContract{router: router, methodRouters: methodRouters}, nil
}

// ValidateResponse checks the documented status, headers, media type, and body schema.
// Pass the request that produced the response, using a server URL from the document when one is declared.
// HEAD and 304 responses are checked for status and headers. When validation reads a body successfully,
// it closes the original stream and replaces it with a readable copy. Pass a decoded body when you are
// testing an encoded response. Each call requires its own response.
// @group Testing
func (c *OpenAPIContract) ValidateResponse(request *http.Request, response *http.Response) error {
	if request == nil || request.URL == nil {
		return errors.New("validate OpenAPI response: request URL is required")
	}
	if response == nil {
		return errors.New("validate OpenAPI response: response is required")
	}
	router := c.router
	if methodRouter, ok := c.methodRouters[request.Method]; ok {
		router = methodRouter
	}
	route, pathParams, err := router.FindRoute(request)
	if err != nil {
		return fmt.Errorf("OpenAPI contract for %s %s: %w", request.Method, request.URL.EscapedPath(), err)
	}

	status := response.StatusCode
	responses := route.Operation.Responses
	documented := responses.Status(status)
	if documented == nil {
		documented = responses.Default()
	}
	if documented == nil {
		return fmt.Errorf("OpenAPI contract for %s %s: undocumented response status %d", request.Method, route.Path, status)
	}

	body := response.Body
	if body == nil {
		body = http.NoBody
	}
	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request:    request,
			PathParams: pathParams,
			Route:      route,
		},
		Status: status,
		Header: response.Header,
		Body:   body,
	}
	allowResponseValidation(input, documented)
	err = openapi3filter.ValidateResponse(request.Context(), input)
	if response.Body != nil {
		response.Body = input.Body
		if response.Body == nil {
			response.Body = http.NoBody
		}
	}
	if err != nil {
		return fmt.Errorf("OpenAPI contract for %s %s, response %d: %w", request.Method, route.Path, status, err)
	}
	return nil
}

// allowResponseValidation preserves header validation for responses the underlying filter skips altogether.
func allowResponseValidation(input *openapi3filter.ResponseValidationInput, documented *openapi3.ResponseRef) {
	requestInput := input.RequestValidationInput
	head := requestInput.Request.Method == http.MethodHead
	switch input.Status {
	case http.StatusNotModified, http.StatusMovedPermanently, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		if !head {
			return
		}
	}

	// The operation and response are already selected. Give the filter a private view of that response
	// under a status and method it will validate, without changing the caller's request or contract.
	route := *requestInput.Route
	operation := *route.Operation
	operation.Responses = openapi3.NewResponsesWithCapacity(1)
	operation.Responses.Set("200", documented)
	route.Operation = &operation
	requestInput.Route = &route
	input.Options = &openapi3filter.Options{ExcludeResponseBody: head || input.Status == http.StatusNotModified}
	input.Status = http.StatusOK
	if head {
		request := *requestInput.Request
		request.Method = http.MethodGet
		requestInput.Request = &request
	}
}
