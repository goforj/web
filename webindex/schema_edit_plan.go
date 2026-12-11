package webindex

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

// schemaFieldEdit locates the JSON property name inside a plain Go struct tag.
type schemaFieldEdit struct {
	From, To int
	Name     string
}

// schemaEditPlan retains a component referenced exclusively through named fields in its direct importers.
type schemaEditPlan struct {
	Manifest, OpenAPI componentLocation
	Schema            []byte
	Fields            []schemaFieldEdit
}

// componentLocation counts from the end so edits to earlier routes preserve component positions.
type componentLocation struct{ Tail, Size int }

// locateComponent matches an exact, uniquely qualified object during full indexing.
func locateComponent(data, prefix, value []byte) (componentLocation, bool) {
	needle := append(append([]byte(nil), prefix...), value...)
	at := bytes.Index(data, needle)
	if at < 0 || bytes.Contains(data[at+len(needle):], needle) {
		return componentLocation{}, false
	}
	return componentLocation{Tail: len(data) - at - len(needle), Size: len(value)}, true
}

// patch verifies the old component and preserves all bytes outside its recorded range.
func (loc componentLocation) patch(data, old, next []byte) ([]byte, bool) {
	if loc.Size != len(old) || loc.Tail < 0 || loc.Tail > len(data)-len(old) {
		return nil, false
	}
	end := len(data) - loc.Tail
	start := end - len(old)
	if !bytes.Equal(data[start:end], old) {
		return nil, false
	}
	unchanged := len(data) - len(old)
	if unchanged > indexCacheMaximumSize || len(next) > indexCacheMaximumSize-unchanged {
		return nil, false
	}
	patched := make([]byte, 0, unchanged+len(next))
	patched = append(patched, data[:start]...)
	patched = append(patched, next...)
	return append(patched, data[end:]...), true
}

// captureSchemaEdits checks use sites before a process may reuse contracts across a shared tag edit.
func captureSchemaEdits(cache *indexCacheSession, loaded []*packages.Package, g *sessionGeneration) map[string]*schemaEditPlan {
	out := map[string]*schemaEditPlan{}
	loaded = uniqueTypedPackages(loaded)
	for _, pkg := range loaded {
		if pkg.Types == nil || pkg.TypesInfo == nil {
			return out
		}
	}
	for _, op := range g.manifest.Operations {
		if b := op.Inputs.Body; b != nil && b.Source != "web.Bind" {
			return out
		}
	}
	byDir := map[string][]indexCacheFileDigest{}
	for _, f := range cache.packageFiles {
		if filepath.Ext(f.path) == ".go" {
			dir := filepath.Dir(f.path)
			byDir[dir] = append(byDir[dir], f)
		}
	}
	components, _ := g.document.Components["schemas"].(map[string]any)
	module := cacheModulePath(cache, cache.root)
	byPkg := map[string][]Schema{}
	for _, s := range g.schemas {
		byPkg[s.Package] = append(byPkg[s.Package], s)
	}
	for path, schemas := range byPkg {
		if len(schemas) != 1 || !strings.HasPrefix(path, module+"/") {
			continue
		}
		files := byDir[filepath.Join(cache.root, filepath.FromSlash(strings.TrimPrefix(path, module+"/")))]
		if len(files) != 1 {
			continue
		}
		original, consumers, ok := directSchemaConsumers(loaded, path)
		if !ok {
			continue
		}
		s := schemas[0]
		def, ok := s.Definition.(map[string]any)
		if !ok || len(def) != 2 || def["type"] != "object" || !reflect.DeepEqual(components[s.Name], def) {
			continue
		}
		props, ok := def["properties"].(map[string]any)
		if !ok {
			continue
		}
		parsed, fields := singleTaggedStruct(files[0], props)
		if parsed == "" || s.Identity != path+"."+parsed {
			continue
		}
		target, ok := original.Scope().Lookup(parsed).(*types.TypeName)
		if !ok || target.IsAlias() {
			continue
		}
		safe := true
		for _, consumer := range consumers {
			if !onlyNamedFieldUses(consumer, target) {
				safe = false
				break
			}
		}
		if !safe {
			continue
		}
		data, err := json.Marshal(s)
		if err != nil {
			continue
		}
		m, err := json.MarshalIndent(s, "    ", "  ")
		if err != nil {
			continue
		}
		spec, err := json.MarshalIndent(def, "      ", "  ")
		if err != nil {
			continue
		}
		key, _ := json.Marshal(s.Name)
		mLoc, ok := locateComponent(g.artifacts[0].data, nil, m)
		if !ok {
			continue
		}
		sLoc, ok := locateComponent(g.artifacts[2].data, append(key, ':', ' '), spec)
		if !ok {
			continue
		}
		out[files[0].path] = &schemaEditPlan{Schema: data, Fields: fields, Manifest: mLoc, OpenAPI: sLoc}
	}
	return out
}

// singleTaggedStruct excludes methods, aliases, embedding and validation tags that can affect other schemas.
func singleTaggedStruct(f indexCacheFileDigest, props map[string]any) (string, []schemaFieldEdit) {
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, f.path, f.data, parser.SkipObjectResolution)
	if err != nil {
		return "", nil
	}
	name := ""
	var tags []schemaFieldEdit
	seen := map[string]bool{}
	for _, d := range file.Decls {
		decl, ok := d.(*ast.GenDecl)
		if !ok {
			return "", nil
		}
		if decl.Tok == token.IMPORT {
			continue
		}
		if name != "" || decl.Tok != token.TYPE || len(decl.Specs) != 1 {
			return "", nil
		}
		sp := decl.Specs[0].(*ast.TypeSpec)
		st, ok := sp.Type.(*ast.StructType)
		if !ok || sp.TypeParams != nil || sp.Assign.IsValid() {
			return "", nil
		}
		name = sp.Name.Name
		for _, field := range st.Fields.List {
			if len(field.Names) != 1 || !field.Names[0].IsExported() || field.Tag == nil {
				return "", nil
			}
			raw := field.Tag.Value
			key := simpleJSONName([]byte(raw))
			if !token.IsIdentifier(key) || raw != "`json:\""+key+"\"`" || seen[key] || props[key] == nil {
				return "", nil
			}
			start := fs.File(field.Tag.Pos()).Offset(field.Tag.Pos()) + len("`json:\"")
			tags = append(tags, schemaFieldEdit{start, start + len(key), key})
			seen[key] = true
		}
	}
	if len(tags) == 0 || len(tags) != len(props) {
		return "", nil
	}
	return name, tags
}

// onlyNamedFieldUses verifies that the dependency is observable exclusively as the nominal type of a struct field.
// Reading or initializing such a field can compare its underlying struct tags, so those packages use full analysis.
func onlyNamedFieldUses(p *packages.Package, target *types.TypeName) bool {
	// Generic inference can observe a nested field type without an explicit selector.
	if p.TypesInfo == nil || len(p.TypesInfo.Instances) != 0 || len(p.Errors) != 0 || len(p.Syntax) == 0 {
		return false
	}
	allowed := map[*ast.Ident]bool{}
	for _, file := range p.Syntax {
		for _, d := range file.Decls {
			decl, ok := d.(*ast.GenDecl)
			if !ok || decl.Tok != token.TYPE {
				continue
			}
			for _, sp := range decl.Specs {
				s := sp.(*ast.TypeSpec)
				st, ok := s.Type.(*ast.StructType)
				if !ok || s.TypeParams != nil || s.Assign.IsValid() {
					continue
				}
				for _, f := range st.Fields.List {
					if len(f.Names) == 0 || (f.Tag != nil && simpleJSONName([]byte(f.Tag.Value)) == "") {
						continue
					}
					switch typ := f.Type.(type) {
					case *ast.Ident:
						allowed[typ] = true
					case *ast.SelectorExpr:
						allowed[typ.Sel] = true
					}
				}
			}
		}
	}
	for id, obj := range p.TypesInfo.Uses {
		if obj == target && !allowed[id] {
			return false
		}
		if field, ok := obj.(*types.Var); ok && field.IsField() && types.Identical(field.Type(), target.Type()) {
			return false
		}
	}
	for expr, tv := range p.TypesInfo.Types {
		if tv.IsValue() && types.Identical(tv.Type, target.Type()) {
			return false
		}
		lit, ok := expr.(*ast.CompositeLit)
		if !ok || len(lit.Elts) == 0 || tv.Type == nil {
			continue
		}
		if _, ok := tv.Type.Underlying().(*types.Struct); !ok {
			continue
		}
		if _, keyed := lit.Elts[0].(*ast.KeyValueExpr); !keyed {
			return false
		}
	}
	return true
}

// applySchemaEdit replaces one canonical component after proving the source edit is confined to a property name.
func (p *contractEditPlan) applySchemaEdit(file int, data []byte, artifacts []encodedJSONArtifact) bool {
	f := &p.Files[file]
	s := f.Schema
	if s == nil {
		return false
	}
	for i, tag := range s.Fields {
		site := responseEditSite{From: tag.From, To: tag.To, Name: tag.Name}
		name, ok := site.editedName(f, data)
		if !ok {
			continue
		}
		var before Schema
		decoder := json.NewDecoder(bytes.NewReader(s.Schema))
		decoder.UseNumber()
		if decoder.Decode(&before) != nil {
			return false
		}
		def, ok := before.Definition.(map[string]any)
		if !ok {
			return false
		}
		props, ok := def["properties"].(map[string]any)
		if !ok || props[tag.Name] == nil || props[name] != nil {
			return false
		}
		nextProps := cloneSchemaMap(props)
		nextProps[name] = nextProps[tag.Name]
		delete(nextProps, tag.Name)
		after := before
		nextDef := cloneSchemaMap(def)
		nextDef["properties"] = nextProps
		after.Definition = nextDef
		if !reflect.DeepEqual(cleanOpenAPISchema(nextDef), nextDef) || len(openAPISchemaProblems("component", nextDef)) != 0 {
			return false
		}
		saved, err := json.Marshal(after)
		if err != nil {
			return false
		}
		var next [3][]byte
		var patches sync.WaitGroup
		for _, op := range []struct {
			index    int
			loc      componentLocation
			old, new any
			indent   string
		}{
			{0, s.Manifest, before, after, "    "}, {2, s.OpenAPI, def, nextDef, "      "},
		} {
			patches.Go(func() {
				old, err := json.MarshalIndent(op.old, op.indent, "  ")
				if err != nil {
					return
				}
				updated, err := json.MarshalIndent(op.new, op.indent, "  ")
				if err != nil {
					return
				}
				b, ok := op.loc.patch(artifacts[op.index].data, old, updated)
				if ok {
					next[op.index] = b
					p.Digests[op.index] = sha256.Sum256(b)
				}
			})
		}
		patches.Wait()
		if next[0] == nil || next[2] == nil {
			return false
		}
		moveM := len(next[0]) - len(artifacts[0].data)
		moveS := len(next[2]) - len(artifacts[2].data)
		for j := range p.Files {
			other := p.Files[j].Schema
			if other == nil || other == s {
				continue
			}
			if other.Manifest.Tail > s.Manifest.Tail {
				other.Manifest.Tail += moveM
			}
			if other.OpenAPI.Tail > s.OpenAPI.Tail {
				other.OpenAPI.Tail += moveS
			}
		}
		s.Manifest.Size += moveM
		s.OpenAPI.Size += moveS
		delta := len(data) - f.Size
		for j := range s.Fields {
			if s.Fields[j].From > tag.From {
				s.Fields[j].From += delta
				s.Fields[j].To += delta
			}
		}
		s.Fields[i].To += delta
		s.Fields[i].Name = name
		s.Schema = saved
		f.Size = len(data)
		f.Digest = sha256.Sum256(data)
		artifacts[0].data = next[0]
		artifacts[2].data = next[2]
		return true
	}
	return false
}
