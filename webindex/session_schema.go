package webindex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

// sharedSchemaState retains immutable syntax and the contract expressions checked in that generation.
type sharedSchemaState struct {
	sources  map[string][sha256.Size]byte
	packages []*packages.Package
	roots    map[*packages.Package][]ast.Expr
	explicit map[*packages.Package][]string
}

// captureSharedContracts indexes expressions by physical byte range so syntax from the Go compiler matches the route scanner.
func captureSharedContracts(inputs indexCacheInputIdentities, loaded []*packages.Package, selection []typedSourceRange) sharedSchemaState {
	s := sharedSchemaState{sources: map[string][sha256.Size]byte{}, packages: uniqueTypedPackages(loaded), roots: map[*packages.Package][]ast.Expr{}}
	for _, file := range inputs.packageFiles {
		s.sources[file.path] = file.sum
	}
	type span struct{ from, to int }
	wanted := map[string]map[span]bool{}
	for _, r := range selection {
		if wanted[r.File] == nil {
			wanted[r.File] = map[span]bool{}
		}
		wanted[r.File][span{r.StartOffset, r.EndOffset}] = true
	}
	for _, pkg := range s.packages {
		if pkg.TypesInfo == nil || pkg.Types == nil {
			return sharedSchemaState{}
		}
		for _, file := range pkg.Syntax {
			tf := pkg.Fset.File(file.Pos())
			ranges := wanted[tf.Name()]
			if len(ranges) == 0 {
				continue
			}
			ast.Inspect(file, func(n ast.Node) bool {
				expr, ok := n.(ast.Expr)
				if !ok {
					return true
				}
				key := span{tf.Offset(expr.Pos()), tf.Offset(expr.End())}
				if ranges[key] {
					s.roots[pkg] = append(s.roots[pkg], expr)
					delete(ranges, key)
				}
				return true
			})
		}
	}
	for _, missing := range wanted {
		if len(missing) != 0 {
			return sharedSchemaState{}
		}
	}
	s.explicit = map[*packages.Package][]string{}
	for _, pkg := range s.packages {
		if names, ok := explicitContractTypes(pkg, s.roots[pkg]); ok {
			s.explicit[pkg] = names
		}
	}
	return s
}

// explicitContractTypes recognizes package-level type names fixed by the source of a composite literal or a variable declaration.
func explicitContractTypes(pkg *packages.Package, roots []ast.Expr) ([]string, bool) {
	explicitVars := map[types.Object]types.Object{}
	for _, file := range pkg.Syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			id, ok := spec.Type.(*ast.Ident)
			if !ok {
				return false
			}
			for _, name := range spec.Names {
				explicitVars[pkg.TypesInfo.Defs[name]] = pkg.TypesInfo.Uses[id]
			}
			return false
		})
	}
	names := map[string]bool{}
	for _, expr := range roots {
		var obj types.Object
		switch e := expr.(type) {
		case *ast.CompositeLit:
			if id, ok := e.Type.(*ast.Ident); ok {
				obj = pkg.TypesInfo.Uses[id]
			}
		case *ast.Ident:
			obj = explicitVars[pkg.TypesInfo.Uses[e]]
		}
		named, ok := pkg.TypesInfo.TypeOf(expr).(*types.Named)
		if !ok || named.TypeArgs().Len() != 0 || obj == nil || named.Obj() != obj || pkg.Types.Scope().Lookup(obj.Name()) != obj {
			return nil, false
		}
		if _, ok := named.Underlying().(*types.Struct); !ok {
			return nil, false
		}
		names[obj.Name()] = true
	}
	return sortedMapKeys(names), true
}

// changedJSONTag admits one exported field's plain JSON name change in an otherwise byte-identical source file.
func changedJSONTag(path string, old, data []byte) (*token.FileSet, *ast.File, string, string, string, bool) {
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, path, data, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil, "", "", "", false
	}
	tf := fs.File(file.Pos())
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, sp := range gd.Specs {
			ts := sp.(*ast.TypeSpec)
			st, ok := ts.Type.(*ast.StructType)
			if !ok || ts.Assign.IsValid() || ts.TypeParams != nil {
				continue
			}
			for _, field := range st.Fields.List {
				if field.Tag == nil || len(field.Names) != 1 || !field.Names[0].IsExported() {
					continue
				}
				start, end := tf.Offset(field.Tag.Pos()), tf.Offset(field.Tag.End())
				priorEnd := end + len(old) - len(data)
				if priorEnd <= start || priorEnd > len(old) || !bytes.Equal(old[:start], data[:start]) || !bytes.Equal(old[priorEnd:], data[end:]) {
					continue
				}
				before, after := simpleJSONName(old[start:priorEnd]), simpleJSONName(data[start:end])
				if before != "" && after != "" && before != after {
					return fs, file, ts.Name.Name, before, after, true
				}
			}
		}
	}
	return nil, nil, "", "", "", false
}

// simpleJSONName limits the shortcut to field renames that leave every encoding and validation option intact.
func simpleJSONName(raw []byte) string {
	tag, err := strconv.Unquote(string(raw))
	if err != nil {
		return ""
	}
	name := reflect.StructTag(tag).Get("json")
	if name == "" || name == "-" || strings.Contains(name, ",") || tag != "json:"+strconv.Quote(name) {
		return ""
	}
	return name
}

// schemaPackageDependency memoizes the import closure shared by all selected handler packages.
func schemaPackageDependency(path string) func(*types.Package) bool {
	memo := map[*types.Package]bool{}
	var depends func(*types.Package) bool
	depends = func(pkg *types.Package) bool {
		if pkg.Path() == path {
			return true
		}
		if found, ok := memo[pkg]; ok {
			return found
		}
		for _, imp := range pkg.Imports() {
			if depends(imp) {
				memo[pkg] = true
				return true
			}
		}
		memo[pkg] = false
		return false
	}
	return depends
}

// directSchemaConsumers rejects transitive import chains or multiple versions which require a complete dependency reload.
func directSchemaConsumers(loaded []*packages.Package, path string) (*types.Package, []*packages.Package, bool) {
	depends := schemaPackageDependency(path)
	var original *types.Package
	var consumers []*packages.Package
	for _, pkg := range loaded {
		if pkg.PkgPath == path {
			return nil, nil, false
		}
		for _, imp := range pkg.Types.Imports() {
			if !depends(imp) {
				continue
			}
			if imp.Path() != path || (original != nil && original != imp) {
				return nil, nil, false
			}
			original = imp
			consumers = append(consumers, pkg)
		}
	}
	return original, consumers, original != nil
}

// checkSchemaPackage checks current syntax against the same imports and machine sizes as the full load.
func checkSchemaPackage(fs *token.FileSet, files []*ast.File, original *types.Package, replacement *types.Package, sizes types.Sizes, version string, info *types.Info) (*types.Package, error) {
	imports := map[string]*types.Package{}
	for _, imp := range original.Imports() {
		imports[imp.Path()] = imp
	}
	if replacement != nil {
		imports[replacement.Path()] = replacement
	}
	config := types.Config{GoVersion: version, Sizes: sizes, Importer: typedSchemaIncrementalImporter(func(path string) (*types.Package, error) {
		if p := imports[path]; p != nil {
			return p, nil
		}
		return nil, fmt.Errorf("import %q was absent from the checked package", path)
	})}
	return config.Check(original.Path(), fs, files, info)
}

// recheckSchemaConsumers proves the edited tag preserves program validity and the identity of every direct handler contract.
func (s *sharedSchemaState) recheckSchemaConsumers(ctx context.Context, consumers []*packages.Package, changed *types.Package, version string) ([]types.Type, bool) {
	results := make([][]types.Type, len(consumers))
	jobs := make(chan int, len(consumers))
	for i := range consumers {
		jobs <- i
	}
	close(jobs)
	var group sync.WaitGroup
	for range min(len(consumers), runtime.GOMAXPROCS(0), 12) {
		group.Add(1)
		go func() {
			defer group.Done()
			for i := range jobs {
				p := consumers[i]
				names, explicit := s.explicit[p]
				var info *types.Info
				if !explicit {
					info = &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
				}
				if ctx.Err() != nil {
					continue
				}
				checked, err := checkSchemaPackage(p.Fset, p.Syntax, p.Types, changed, p.TypesSizes, version, info)
				if err != nil {
					continue
				}
				if explicit {
					result := make([]types.Type, 0, len(names))
					for _, name := range names {
						result = append(result, checked.Scope().Lookup(name).Type())
					}
					results[i] = result
					continue
				}
				roots := map[*types.Named]bool{}
				valid := true
				for _, expr := range s.roots[p] {
					before, after := p.TypesInfo.TypeOf(expr), info.TypeOf(expr)
					if before == nil || after == nil {
						valid = false
						break
					}
					next, ok := after.(*types.Named)
					if !ok || next.TypeArgs().Len() != 0 {
						valid = false
						break
					}
					prior, ok := before.(*types.Named)
					if !ok || prior.TypeArgs().Len() != 0 || prior.Obj().Pkg() == nil || next.Obj().Pkg() == nil || prior.Obj().Pkg().Path() != next.Obj().Pkg().Path() || prior.Obj().Name() != next.Obj().Name() || prior.Obj().Parent() != prior.Obj().Pkg().Scope() || next.Obj().Parent() != next.Obj().Pkg().Scope() {
						valid = false
						break
					}
					if _, ok := next.Underlying().(*types.Struct); !ok {
						valid = false
						break
					}
					roots[next] = true
				}
				if valid {
					results[i] = make([]types.Type, 0, len(roots))
					for v := range roots {
						results[i] = append(results[i], v)
					}
				}
			}
		}()
	}
	group.Wait()
	var all []types.Type
	for _, result := range results {
		if result == nil {
			return nil, false
		}
		all = append(all, result...)
	}
	return all, true
}

// errSharedContractsChanged returns a privately staged edit to full analysis when any importer observes a different contract.
var errSharedContractsChanged = errors.New("shared contract requires full indexing")

// schemaRegistry retains the component names assigned across the complete checked project.
func (g *sessionGeneration) schemaRegistry(root string) *typedSchemaRegistry {
	registry := &typedSchemaRegistry{root: root, componentNames: map[string]string{}, componentsByID: map[string]*typedSchemaComponent{}, diagnosticKeys: map[string]struct{}{}}
	for _, sc := range g.schemas {
		registry.componentNames[sc.Identity] = sc.Name
	}
	return registry
}

// verifySharedContracts checks the importers and their reachable schemas before a tentative field rename becomes visible.
func (g *sessionGeneration) verifySharedContracts(ctx context.Context, root, path, version string, checked *types.Package, consumers []*packages.Package, expected Schema, roots []types.Type) bool {
	ok := true
	if len(consumers) > 0 {
		roots, ok = g.shared.recheckSchemaConsumers(ctx, consumers, checked, version)
	}
	if !ok || ctx.Err() != nil {
		return false
	}
	r := g.schemaRegistry(root)
	for _, typ := range roots {
		r.schemaForType(typ, typedSourceRange{File: path})
	}
	if len(r.diagnostics) != 0 || r.componentsByID[expected.Identity] == nil {
		return false
	}
	for id, component := range r.componentsByID {
		want, ok := g.schemas[id]
		if id == expected.Identity {
			want = expected
		}
		if !ok || !reflect.DeepEqual(component.Schema, want.Definition) {
			return false
		}
	}
	return true
}

// updateShared rebuilds component definitions from checked Go types when every affected contract still names the same type.
func (g *sessionGeneration) updateShared(ctx context.Context, cache *indexCacheSession, inputs indexCacheInputIdentities, path string, old, data []byte) (bool, error) {
	if len(g.shared.packages) == 0 || len(g.sites[path]) != 0 {
		return false, nil
	}
	fs, file, name, from, to, ok := changedJSONTag(path, old, data)
	if !ok {
		return false, nil
	}
	rel, err := filepath.Rel(cache.root, filepath.Dir(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, nil
	}
	pkgPath := cacheModulePath(cache, cache.root)
	if rel != "." {
		pkgPath += "/" + filepath.ToSlash(rel)
	}
	identity := pkgPath + "." + name
	prior, ok := g.schemas[identity]
	if !ok {
		return false, nil
	}
	for _, f := range inputs.packageFiles {
		if f.path == path {
			continue
		}
		if g.shared.sources[f.path] != f.sum {
			return false, nil
		}
	}
	version := cacheGoVersion(cache, cache.root)
	original, consumers, external := directSchemaConsumers(g.shared.packages, pkgPath)
	var checked *types.Package
	var localRoots []types.Type
	if external {
		for _, f := range inputs.packageFiles {
			if f.path != path && strings.HasSuffix(f.path, ".go") && filepath.Dir(f.path) == filepath.Dir(path) {
				return false, nil
			}
		}
		checked, err = checkSchemaPackage(fs, []*ast.File{file}, original, nil, consumers[0].TypesSizes, version, nil)
		if err != nil {
			return false, nil
		}
	} else {
		checked, localRoots, ok = g.localSchemaPackage(path, pkgPath, version, data)
		if !ok {
			return false, nil
		}
	}
	registry := g.schemaRegistry(cache.root)
	object := checked.Scope().Lookup(name)
	if object == nil {
		return false, nil
	}
	registry.schemaForType(object.Type(), typedSourceRange{File: path})
	if len(registry.diagnostics) != 0 {
		return false, nil
	}
	component := registry.componentsByID[identity]
	if component == nil || !sameRenamedProperties(prior.Definition, component.Schema, from, to) {
		return false, nil
	}
	next := prior
	next.Definition = component.Schema
	if !reflect.DeepEqual(cleanOpenAPISchema(next.Definition), next.Definition) || len(openAPISchemaProblems("component", next.Definition)) != 0 {
		return false, nil
	}
	// Candidate files stay private while the Go checker verifies every importing handler package.
	proofContext, cancel := context.WithCancel(ctx)
	ready := make(chan struct{})
	var valid bool
	go func() {
		defer close(ready)
		valid = g.verifySharedContracts(proofContext, cache.root, path, version, checked, consumers, next, localRoots)
	}()
	defer func() { cancel(); <-ready }()
	manifest, ok := replaceArtifactObject(g.artifacts[0].data, prior, next, "    ")
	if !ok {
		return false, nil
	}
	schemas, ok := g.document.Components["schemas"].(map[string]any)
	if !ok || !reflect.DeepEqual(schemas[prior.Name], prior.Definition) {
		return false, nil
	}
	spec, ok := replaceSchemaMember(g.artifacts[2].data, prior.Name, prior.Definition, next.Definition)
	if !ok {
		return false, nil
	}
	artifacts := append([]encodedJSONArtifact(nil), g.artifacts...)
	artifacts[0].data, artifacts[2].data = manifest, spec
	validate := func(ctx context.Context) error {
		if err := cache.validatePublication(ctx); err != nil {
			return err
		}
		select {
		case <-ready:
			if !valid {
				return errSharedContractsChanged
			}
			return nil
		default:
			// A slow importer must not extend the interval between the last source check and publication.
			<-ready
			if err := ctx.Err(); err != nil {
				return err
			}
			if !valid {
				return errSharedContractsChanged
			}
			return cache.validatePublication(ctx)
		}
	}
	if _, err := publishIndexCacheArtifactsValidated(ctx, artifacts, os.Rename, validate); err != nil {
		if err == errSharedContractsChanged {
			return false, nil
		}
		return false, err
	}
	g.artifacts = artifacts
	g.changedSchema = path
	if sha256.Sum256(data) == g.shared.sources[path] {
		g.changedSchema = ""
	}
	schemas[prior.Name] = next.Definition
	g.schemas[identity] = next
	for i := range g.manifest.Schemas {
		if g.manifest.Schemas[i].Identity == identity {
			g.manifest.Schemas[i] = next
			break
		}
	}
	return true, nil
}

// sameRenamedProperties prevents losing a component through JSON field-name collisions or embedding.
func sameRenamedProperties(a, b any, from, to string) bool {
	props := func(def any) map[string]any {
		obj, _ := def.(map[string]any)
		v, _ := obj["properties"].(map[string]any)
		return v
	}
	left, right := props(a), props(b)
	if len(left) != len(right) || left[from] == nil || left[to] != nil || right[from] != nil {
		return false
	}
	for k, v := range left {
		if k == from {
			k = to
		}
		if !reflect.DeepEqual(v, right[k]) {
			return false
		}
	}
	return true
}

// replaceSchemaMember includes the component key so equivalent definitions in unrelated packages remain distinct.
func replaceSchemaMember(data []byte, name string, old, next any) ([]byte, bool) {
	key, err := json.Marshal(name)
	if err != nil {
		return nil, false
	}
	member := func(v any) ([]byte, error) {
		value, err := json.MarshalIndent(v, "      ", "  ")
		return bytes.Join([][]byte{key, []byte(": "), value}, nil), err
	}
	a, err := member(old)
	if err != nil || bytes.Count(data, a) != 1 {
		return nil, false
	}
	b, err := member(next)
	if err != nil {
		return nil, false
	}
	return bytes.Replace(data, a, b, 1), true
}

// localSchemaPackage rechecks the handler package when a tag belongs to its own model file.
// Importers outside that package need an independent check and therefore use full analysis.
func (g *sessionGeneration) localSchemaPackage(path, pkgPath, version string, data []byte) (*types.Package, []types.Type, bool) {
	var target *packages.Package
	importsTarget := schemaPackageDependency(pkgPath)
	for _, p := range g.shared.packages {
		if p.PkgPath == pkgPath {
			if target != nil {
				return nil, nil, false
			}
			target = p
		} else if importsTarget(p.Types) {
			return nil, nil, false
		}
	}
	if target == nil {
		return nil, nil, false
	}
	files := append([]*ast.File(nil), target.Syntax...)
	fs := token.NewFileSet()
	for _, file := range files {
		fs.AddExistingFiles(target.Fset.File(file.Pos()))
	}
	found := false
	for i, f := range files {
		if fs.PositionFor(f.Pos(), false).Filename == path {
			if found {
				return nil, nil, false
			}
			found = true
			for _, expr := range g.shared.roots[target] {
				if expr.Pos() >= f.Pos() && expr.End() <= f.End() {
					return nil, nil, false
				}
			}
			var err error
			files[i], err = parser.ParseFile(fs, path, data, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				return nil, nil, false
			}
		}
	}
	if !found {
		return nil, nil, false
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	checked, err := checkSchemaPackage(fs, files, target.Types, nil, target.TypesSizes, version, info)
	if err != nil {
		return nil, nil, false
	}
	roots := map[*types.Named]bool{}
	for _, expr := range g.shared.roots[target] {
		before, ok := target.TypesInfo.TypeOf(expr).(*types.Named)
		if !ok {
			return nil, nil, false
		}
		after, ok := info.TypeOf(expr).(*types.Named)
		if !ok || before.TypeArgs().Len() != 0 || after.TypeArgs().Len() != 0 || before.Obj().Pkg() != target.Types || after.Obj().Pkg() != checked || before.Obj().Parent() != target.Types.Scope() || after.Obj().Parent() != checked.Scope() || before.Obj().Name() != after.Obj().Name() {
			return nil, nil, false
		}
		roots[after] = true
	}
	var result []types.Type
	for typ := range roots {
		result = append(result, typ)
	}
	return checked, result, true
}
