package web

import "slices"

// RouteMap collects an App's mounts in declaration order. Its zero value is ready to use.
type RouteMap struct {
	groups []RouteGroup
}

// Group scopes mounts to a literal path prefix.
func (m *RouteMap) Group(prefix string) MountScope {
	return MountScope{routes: m, prefix: prefix}
}

// Mount adds controller routes at the root of the App.
func (m *RouteMap) Mount(routes ...[]Route) {
	m.Group("").Mount(routes...)
}

// Groups returns the ordered route groups for serving and inspection.
func (m *RouteMap) Groups() []RouteGroup {
	return slices.Clone(m.groups)
}

// MountScope associates a prefix and middleware with mounts on one RouteMap.
type MountScope struct {
	routes     *RouteMap
	prefix     string
	middleware []Middleware
}

// With derives an independent scope whose middleware follows its parent's middleware.
func (s MountScope) With(middleware ...Middleware) MountScope {
	s.middleware = slices.Concat(s.middleware, middleware)
	return s
}

// Mount attaches controller route sets in argument order with this scope's middleware.
func (s MountScope) Mount(routes ...[]Route) {
	s.routes.groups = append(s.routes.groups, NewRouteGroup(s.prefix, slices.Concat(routes...), s.middleware...))
}
