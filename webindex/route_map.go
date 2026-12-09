package webindex

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
)

// indexedMountScope retains the effective policy of a scope at the statement that created it.
type indexedMountScope struct {
	root       bool
	prefix     string
	middleware []string
}

// routeMapComposition evaluates straight-line mounts on a local web.RouteMap.
// Unsupported statements invalidate the whole composition, including mounts already visited.
func routeMapComposition(pf *parsedFile, scope routeScope) ([]scopedRouteGroup, []Diagnostic, bool) {
	imports := sourceImportPathsByAlias(pf.File)
	for _, decl := range pf.File.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "ProvideRoutes" || fn.Body == nil || len(fn.Body.List) == 0 {
			continue
		}
		root := declaredRouteMap(fn.Body.List[0], imports)
		if root == nil {
			continue
		}
		groups, err := evaluateRouteMounts(pf, fn, root, scope, imports)
		if err != nil {
			return nil, []Diagnostic{{Severity: "error", Code: "route_composition_unsupported_mount", Message: err.Error(), File: pf.Path}}, true
		}
		return groups, nil, true
	}
	return nil, nil, false
}

// declaredRouteMap binds the zero-value declaration to the library's exact imported type.
func declaredRouteMap(stmt ast.Stmt, imports map[string]string) *ast.Ident {
	decl, ok := stmt.(*ast.DeclStmt)
	if !ok {
		return nil
	}
	gen, ok := decl.Decl.(*ast.GenDecl)
	if !ok || gen.Tok != token.VAR || len(gen.Specs) != 1 {
		return nil
	}
	spec, ok := gen.Specs[0].(*ast.ValueSpec)
	if !ok || len(spec.Names) != 1 || len(spec.Values) != 0 {
		return nil
	}
	path, name, ok := importedSelector(spec.Type, imports)
	if !ok || path != webFrameworkImportPath || name != "RouteMap" {
		return nil
	}
	return spec.Names[0]
}

// evaluateRouteMounts follows local scope declarations and mounts in runtime order.
func evaluateRouteMounts(pf *parsedFile, fn *ast.FuncDecl, root *ast.Ident, scope routeScope, imports map[string]string) ([]scopedRouteGroup, error) {
	scopes := map[string]indexedMountScope{root.Name: {root: true}}
	params := routeParamProviders(pf, fn, scope)
	var groups []scopedRouteGroup
	for index, statement := range fn.Body.List[1:] {
		switch stmt := statement.(type) {
		case *ast.AssignStmt:
			if stmt.Tok == token.DEFINE && len(stmt.Lhs) == 1 && len(stmt.Rhs) == 1 {
				name, ok := stmt.Lhs[0].(*ast.Ident)
				value, valid := resolveMountScope(stmt.Rhs[0], scopes)
				if ok && valid && !value.root && name.Name != "_" {
					scopes[name.Name] = value
					continue
				}
			}
		case *ast.ExprStmt:
			call, method, receiver := mountMethod(stmt.X)
			if method == "Mount" && call.Ellipsis == token.NoPos {
				value, valid := resolveMountScope(receiver, scopes)
				if !valid {
					break
				}
				group := scopedRouteGroup{Prefix: value.prefix, Middlewares: value.middleware, MiddlewareSource: middlewareSource{File: pf.Path, Function: fn.Name.Name}, CallPos: call.Pos()}
				for _, arg := range call.Args {
					if !routeCompositionRoutesExprSupported(arg, params, nil, imports) {
						return nil, fmt.Errorf("cannot resolve mounted route expression %s", exprString(arg))
					}
					group.Providers = append(group.Providers, routeProvidersFromExpr(arg, params, nil, imports)...)
					group.ProviderOccurrences = append(group.ProviderOccurrences, routeProviderOccurrencesFromExpr(arg, params, nil, imports)...)
					group.ProviderCalls = append(group.ProviderCalls, routeProviderCallsFromExpr(arg, params, nil, nil, imports)...)
					for pos, count := range routeCallsOrEmpty(arg, params, nil, imports) {
						if group.InlineCallCounts == nil {
							group.InlineCallCounts = routeCallSet{}
						}
						group.InlineCallCounts[pos] += count
					}
				}
				group.InlineCalls = routeCallSetValues(group.InlineCallCounts)
				groups = append(groups, group)
				continue
			}
		case *ast.ReturnStmt:
			if len(stmt.Results) == 1 && index == len(fn.Body.List)-2 {
				call, method, receiver := mountMethod(stmt.Results[0])
				id, ok := receiver.(*ast.Ident)
				if ok && id.Name == root.Name && method == "Groups" && len(call.Args) == 0 {
					return groups, nil
				}
			}
		}
		return nil, fmt.Errorf("cannot statically resolve statement %d in the route map", index+2)
	}
	return nil, fmt.Errorf("route map composition must return %s.Groups()", root.Name)
}

// mountMethod separates the receiver from a concrete method invocation.
func mountMethod(expr ast.Expr) (*ast.CallExpr, string, ast.Expr) {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil, "", nil
	}
	method, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, "", nil
	}
	return call, method.Sel.Name, method.X
}

// resolveMountScope follows only calls rooted in the declared route map or its derived scopes.
func resolveMountScope(expr ast.Expr, scopes map[string]indexedMountScope) (indexedMountScope, bool) {
	if id, ok := expr.(*ast.Ident); ok {
		scope, known := scopes[id.Name]
		return scope, known
	}
	call, method, receiver := mountMethod(expr)
	if call == nil || call.Ellipsis != token.NoPos {
		return indexedMountScope{}, false
	}
	parent, ok := resolveMountScope(receiver, scopes)
	if !ok {
		return indexedMountScope{}, false
	}
	if parent.root && method == "Group" && len(call.Args) == 1 {
		prefix, ok := staticStringLiteral(call.Args[0])
		return indexedMountScope{prefix: prefix}, ok
	}
	if !parent.root && method == "With" {
		parent.middleware = slices.Concat(parent.middleware, middlewareExprsForCall(call, 0))
		return parent, true
	}
	return indexedMountScope{}, false
}
