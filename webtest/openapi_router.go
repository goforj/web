package webtest

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// minimumIndexedContractPaths avoids building a prefix index for small documents.
const minimumIndexedContractPaths = 64

// contractPrefixRouter narrows serverless route matching to one literal path prefix where possible.
type contractPrefixRouter struct {
	prefixes map[string]routers.Router
	fallback routers.Router
}

// newContractRouter retains the OpenAPI router's server matching and path precedence.
func newContractRouter(document *openapi3.T) (routers.Router, error) {
	if len(document.Servers) > 0 || document.Paths.Len() < minimumIndexedContractPaths {
		return gorillamux.NewRouter(document)
	}

	groups := make(map[string]*openapi3.Paths)
	for path, item := range document.Paths.Map() {
		if len(item.Servers) > 0 {
			return gorillamux.NewRouter(document)
		}
		prefix, _, _ := strings.Cut(path, "{")
		group := groups[prefix]
		if group == nil {
			group = openapi3.NewPaths()
			groups[prefix] = group
		}
		group.Set(path, item)
	}
	if len(groups) == 1 {
		return gorillamux.NewRouter(document)
	}

	index := &contractPrefixRouter{prefixes: make(map[string]routers.Router, len(groups))}
	for prefix, group := range groups {
		candidate := *document
		candidate.Paths = group
		router, err := gorillamux.NewRouter(&candidate)
		if err != nil {
			return nil, err
		}
		index.prefixes[prefix] = router
	}
	// Only overlapping prefixes can require the original global ordering.
	for prefix := range groups {
		for i := 0; i < len(prefix); i++ {
			if _, overlap := groups[prefix[:i]]; overlap {
				router, err := gorillamux.NewRouter(document)
				if err != nil {
					return nil, err
				}
				index.fallback = router
				return index, nil
			}
		}
	}
	return index, nil
}

// FindRoute uses the general router when more than one prefix can match the request.
func (r *contractPrefixRouter) FindRoute(request *http.Request) (*routers.Route, map[string]string, error) {
	path := request.URL.EscapedPath()
	var match routers.Router
	for i := 0; i <= len(path); i++ {
		if router, ok := r.prefixes[path[:i]]; ok {
			if match != nil {
				return r.fallback.FindRoute(request)
			}
			match = router
		}
	}
	if match == nil {
		return nil, nil, routers.ErrPathNotFound
	}
	return match.FindRoute(request)
}

// operationServerRouters applies operation-level server overrides that the generic router only supports at path level.
func operationServerRouters(document *openapi3.T) (map[string]routers.Router, error) {
	paths := document.Paths.Map()
	overrides := make(map[string]map[string]openapi3.Servers)
	for path, item := range paths {
		for method, operation := range item.Operations() {
			if servers := operation.Servers; servers != nil && len(*servers) > 0 {
				if overrides[method] == nil {
					overrides[method] = make(map[string]openapi3.Servers)
				}
				overrides[method][path] = *servers
			}
		}
	}
	if len(overrides) == 0 {
		return nil, nil
	}

	methodRouters := make(map[string]routers.Router, len(overrides))
	for method, byPath := range overrides {
		candidate := *document
		candidate.Paths = openapi3.NewPathsWithCapacity(len(paths))
		for path, item := range paths {
			if servers, ok := byPath[path]; ok {
				withServers := *item
				withServers.Servers = servers
				item = &withServers
			}
			candidate.Paths.Set(path, item)
		}
		router, err := newContractRouter(&candidate)
		if err != nil {
			return nil, fmt.Errorf("match OpenAPI routes for %s: %w", method, err)
		}
		methodRouters[method] = router
	}
	return methodRouters, nil
}
