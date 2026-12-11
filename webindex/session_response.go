package webindex

import (
	"bytes"
	"context"
	"encoding/json"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"

	"golang.org/x/tools/go/packages"
)

// responseSite ties an artifact response to its original compiler scope even when earlier edits move its byte offset.
type responseSite struct {
	pkg                 *packages.Package
	pos                 token.Pos
	arg                 types.Type
	from, to            int
	operation, response int
	name                string
}

// indexResponseSites retains only standalone JSON returns with one unambiguous route and one named response.
func (g *sessionGeneration) indexResponseSites(root string, loaded []*packages.Package) {
	type location struct {
		file string
		line int
	}
	ops := map[location][]int{}
	g.schemas = map[string]Schema{}
	g.consumers = map[string]int{}
	g.projectedConsumers = map[string]int{}
	for _, path := range g.document.Paths {
		for _, op := range path {
			for ref := range directResponseReferences(op) {
				g.projectedConsumers[ref]++
			}
		}
	}
	g.sites = map[string][]responseSite{}
	for _, schema := range g.manifest.Schemas {
		g.schemas[schema.Identity] = schema
	}
	for i, op := range g.manifest.Operations {
		key := location{filepath.Join(root, op.Handler.File), op.Handler.Line}
		ops[key] = append(ops[key], i)
		for _, response := range op.Outputs.Responses {
			if ref := responseReference(response); ref != "" {
				g.consumers[ref]++
			}
		}
	}
	for _, pkg := range uniqueTypedPackages(loaded) {
		if pkg.TypesInfo == nil || pkg.Types == nil || pkg.Fset == nil || len(pkg.Errors) > 0 {
			continue
		}
		for _, file := range pkg.Syntax {
			for _, d := range file.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				p := pkg.Fset.PositionFor(fn.Pos(), false)
				indices := ops[location{p.Filename, p.Line}]
				if len(indices) != 1 {
					continue
				}
				i := indices[0]
				op := g.manifest.Operations[i]
				if op.Handler.Function != fn.Name.Name || op.Handler.ImportPath != pkg.PkgPath || op.Handler.Receiver != receiverName(fn) || pkg.Fset.PositionFor(fn.Pos(), true) != p {
					continue
				}
				site, ok := checkedResponseSite(pkg, fn)
				if !ok {
					continue
				}
				schema, ok := g.schemas[pkg.PkgPath+"."+site.name]
				if !ok {
					continue
				}
				ref := "#/components/schemas/" + schema.Name
				r := -1
				for j, v := range op.Outputs.Responses {
					if v.Source == "web.JSON" && v.TypeName == site.name && responseReference(v) == ref {
						if r >= 0 {
							r = -1
							break
						}
						r = j
					}
				}
				if r < 0 {
					continue
				}
				site.operation, site.response = i, r
				g.sites[p.Filename] = append(g.sites[p.Filename], site)
			}
		}
	}
}

// checkedResponseSite records the lexical scope and argument constraint for a single direct JSON return.
func checkedResponseSite(pkg *packages.Package, fn *ast.FuncDecl) (responseSite, bool) {
	var site responseSite
	calls := 0
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		if call, ok := node.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "JSON" {
				calls++
			}
		}
		ret, ok := node.(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			return true
		}
		c, ok := ret.Results[0].(*ast.CallExpr)
		if !ok || len(c.Args) != 2 {
			return true
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "JSON" {
			return true
		}
		lit, ok := c.Args[1].(*ast.CompositeLit)
		if !ok {
			return true
		}
		id, ok := lit.Type.(*ast.Ident)
		if !ok {
			return true
		}
		obj, ok := pkg.TypesInfo.Uses[id].(*types.TypeName)
		if !ok || obj.Parent() != pkg.Types.Scope() || obj.IsAlias() {
			return true
		}
		signature, ok := pkg.TypesInfo.TypeOf(c.Fun).(*types.Signature)
		if !ok || signature.Variadic() || signature.Params().Len() != 2 {
			return true
		}
		tf := pkg.Fset.File(id.Pos())
		site = responseSite{pkg: pkg, pos: id.Pos(), arg: signature.Params().At(1).Type(), from: tf.Offset(id.Pos()), to: tf.Offset(id.End()), name: id.Name}
		return true
	})
	return site, site.pkg != nil && calls == 1
}

// responseReference accepts only the canonical direct reference shape emitted for a named component.
func responseReference(response ResponseShape) string {
	m, ok := response.Schema.(map[string]any)
	if !ok || len(m) != 1 {
		return ""
	}
	ref, _ := m["$ref"].(string)
	return ref
}

// replacementName accepts an edit confined to the complete identifier token, including changes of length.
func (site responseSite) replacementName(old, data []byte) (string, bool) {
	end := site.to + len(data) - len(old)
	if site.from < 0 || site.to > len(old) || end <= site.from || end > len(data) || !bytes.Equal(old[:site.from], data[:site.from]) || !bytes.Equal(old[site.to:], data[end:]) {
		return "", false
	}
	name := string(data[site.from:end])
	if name == site.name || !token.IsIdentifier(name) {
		return "", false
	}
	return name, true
}

// accepts asks the Go checker to resolve the new name in the original lexical scope and validate the unchanged literal and call.
func (site responseSite) accepts(name string) bool {
	checked, err := types.Eval(site.pkg.Fset, site.pkg.Types, site.pos, name)
	if err != nil || !checked.IsType() {
		return false
	}
	newType, ok := checked.Type.(*types.Named)
	if !ok || newType.Obj() != site.pkg.Types.Scope().Lookup(name) || newType.TypeParams().Len() != 0 {
		return false
	}
	oldType := site.pkg.Types.Scope().Lookup(site.name).Type()
	_, structType := oldType.Underlying().(*types.Struct)
	return structType && types.Identical(oldType.Underlying(), newType.Underlying()) && types.AssignableTo(newType, site.arg)
}

// updateResponse substitutes only a retained component and publishes all artifact roles through the normal transaction.
func (g *sessionGeneration) updateResponse(ctx context.Context, cache *indexCacheSession, path string, old, data []byte) (bool, error) {
	if g.changedSchema != "" {
		return false, nil
	}
	sites := g.sites[path]
	for i, site := range sites {
		name, ok := site.replacementName(old, data)
		if !ok {
			continue
		}
		target, ok := g.schemas[site.pkg.PkgPath+"."+name]
		if !ok || !site.accepts(name) {
			return false, nil
		}
		before := g.manifest.Operations[site.operation]
		response := before.Outputs.Responses[site.response]
		oldRef := responseReference(response)
		if g.consumers[oldRef] < 2 {
			return false, nil
		}
		nextRef := "#/components/schemas/" + target.Name
		if g.projectedConsumers[oldRef] < 2 || g.projectedConsumers[nextRef] < 1 {
			return false, nil
		}
		after := before
		after.Outputs.Responses = append([]ResponseShape(nil), before.Outputs.Responses...)
		response.TypeName = name
		response.Schema = map[string]any{"$ref": nextRef}
		after.Outputs.Responses[site.response] = response
		projection := openAPIProjectionCandidates([]Operation{before})
		if len(projection) != 1 {
			return false, nil
		}
		key := projection[0]
		original, ok := g.document.Paths[key.Path][key.Method]
		if !ok {
			return false, nil
		}
		projected := original
		projected.Responses = toOpenAPIResponses(after.Outputs)
		manifest, ok := replaceArtifactObject(g.artifacts[0].data, before, after, "    ")
		if !ok {
			return false, nil
		}
		spec, ok := replaceArtifactObject(g.artifacts[2].data, original, projected, "      ")
		if !ok {
			return false, nil
		}
		artifacts := append([]encodedJSONArtifact(nil), g.artifacts...)
		artifacts[0].data, artifacts[2].data = manifest, spec
		if _, err := publishIndexCacheArtifacts(ctx, cache, artifacts); err != nil {
			return false, err
		}
		g.artifacts = artifacts
		g.manifest.Operations[site.operation] = after
		g.document.Paths[key.Path][key.Method] = projected
		for ref := range directResponseReferences(original) {
			g.projectedConsumers[ref]--
		}
		for ref := range directResponseReferences(projected) {
			g.projectedConsumers[ref]++
		}
		g.consumers[oldRef]--
		g.consumers[nextRef]++
		delta := len(data) - len(old)
		for j := range sites {
			if sites[j].from > site.from {
				sites[j].from += delta
				sites[j].to += delta
			}
		}
		sites[i].name = name
		sites[i].to += delta
		return true, nil
	}
	return false, nil
}

// replaceArtifactObject uses the canonical JSON encoder and requires the complete old object to appear exactly once.
func replaceArtifactObject(data []byte, old, next any, indent string) ([]byte, bool) {
	before, err := json.MarshalIndent(old, indent, "  ")
	if err != nil {
		return nil, false
	}
	offset := bytes.Index(data, before)
	if offset < 0 || bytes.Contains(data[offset+len(before):], before) {
		return nil, false
	}
	after, err := json.MarshalIndent(next, indent, "  ")
	if err != nil {
		return nil, false
	}
	return bytes.Join([][]byte{data[:offset], after, data[offset+len(before):]}, nil), true
}

// directResponseReferences counts projected operations independently because OpenAPI prunes unreachable components.
func directResponseReferences(op OpenAPIOp) map[string]bool {
	refs := map[string]bool{}
	for _, res := range op.Responses {
		visitOpenAPIContentSchemas(res["content"], func(schema any) {
			obj, _ := schema.(map[string]any)
			if ref, ok := obj["$ref"].(string); ok {
				refs[ref] = true
			}
		})
	}
	return refs
}
