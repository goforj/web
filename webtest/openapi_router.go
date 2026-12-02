package webtest

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// minimumIndexedContractPaths avoids building a prefix index for small documents.
const minimumIndexedContractPaths = 64

// contractPrefixRouter narrows route matching to one literal path prefix where possible.
type contractPrefixRouter struct {
	prefixes map[string]routers.Router
	fallback routers.Router
}

// newContractRouter retains the OpenAPI router's server matching and path precedence.
func newContractRouter(document *openapi3.T) (routers.Router, error) {
	if document.Paths.Len() < minimumIndexedContractPaths {
		return gorillamux.NewRouter(document)
	}
	defaultBases, static := literalServerPaths(document.Servers)
	if !static {
		return gorillamux.NewRouter(document)
	}

	groups := make(map[string]*openapi3.Paths)
	prefixGroups := make(map[string]*openapi3.Paths)
	for path, item := range document.Paths.Map() {
		bases := defaultBases
		if len(item.Servers) > 0 {
			bases, static = literalServerPaths(item.Servers)
			if !static {
				return gorillamux.NewRouter(document)
			}
		}
		pathPrefix, _, _ := strings.Cut(path, "{")
		group := groups[pathPrefix]
		if group == nil {
			group = openapi3.NewPaths()
			groups[pathPrefix] = group
		}
		group.Set(path, item)
		for _, base := range bases {
			prefix := base + pathPrefix
			if existing := prefixGroups[prefix]; existing != nil && existing != group {
				return gorillamux.NewRouter(document)
			}
			prefixGroups[prefix] = group
		}
	}
	if len(groups) == 1 {
		return gorillamux.NewRouter(document)
	}

	// A route group can serve several base paths without recompiling its server alternatives.
	routersByGroup := make(map[*openapi3.Paths]routers.Router, len(groups))
	for _, group := range groups {
		candidate := *document
		candidate.Paths = group
		router, err := gorillamux.NewRouter(&candidate)
		if err != nil {
			return nil, err
		}
		routersByGroup[group] = router
	}
	index := &contractPrefixRouter{prefixes: make(map[string]routers.Router, len(prefixGroups))}
	for prefix, group := range prefixGroups {
		index.prefixes[prefix] = routersByGroup[group]
	}
	// Only overlapping prefixes can require the original global ordering.
	for prefix := range prefixGroups {
		for i := 0; i < len(prefix); i++ {
			if _, overlap := prefixGroups[prefix[:i]]; overlap {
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

// literalServerPaths mirrors the router's static base paths while leaving server variables to its general matcher.
func literalServerPaths(servers openapi3.Servers) ([]string, bool) {
	if len(servers) == 0 {
		return []string{""}, true
	}
	paths := make([]string, 0, len(servers))
	for _, server := range servers {
		if strings.ContainsRune(server.URL, '{') {
			return nil, false
		}
		parsed, err := url.Parse(server.URL)
		if err != nil {
			return nil, false
		}
		paths = append(paths, strings.TrimSuffix(parsed.EscapedPath(), "/"))
	}
	return paths, true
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
