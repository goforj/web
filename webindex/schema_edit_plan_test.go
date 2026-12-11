package webindex

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"golang.org/x/tools/go/packages"
)

// TestOnlyNamedFieldUses prevents tag edits from bypassing assignments, type inference or promoted field access.
func TestOnlyNamedFieldUses(t *testing.T) {
	fs := token.NewFileSet()
	dep, err := parser.ParseFile(fs, "shared.go", "package shared\ntype Meta struct {Name string}", 0)
	if err != nil {
		t.Fatal(err)
	}
	config := types.Config{}
	shared, err := config.Check("example.com/shared", fs, []*ast.File{dep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	config.Importer = typedSchemaIncrementalImporter(func(string) (*types.Package, error) { return shared, nil })
	target := shared.Scope().Lookup("Meta").(*types.TypeName)
	const header = "package app\nimport \"example.com/shared\"\ntype Wrapper struct {Payload shared.Meta; ID string}\n"
	for _, tc := range []struct {
		name, source string
		ok           bool
	}{
		{"named field", "var _=Wrapper{ID:\"hello\"}", true},
		{"field read", "func Use(v Wrapper){_=v.Payload}", false},
		{"keyed assignment", "var _=Wrapper{Payload:struct{Name string}{}}", false},
		{"positional assignment", "var _=Wrapper{struct{Name string}{},\"\"}", false},
		{"embedding", "type Outer struct{shared.Meta}", false},
		{"promoted access", "type Outer struct{Wrapper};func Use(v Outer){_=v.Payload}", false},
		{"type comparison", "var _ struct{Name string}=shared.Meta{}", false},
		{"generic inference", "func Id[T any](v T)T{return v};var _=Id(Wrapper{})", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := parser.ParseFile(fs, "app.go", header+tc.source, 0)
			if err != nil {
				t.Fatal(err)
			}
			info := newTypedSchemaIncrementalTypesInfo()
			p, err := config.Check("example.com/app", fs, []*ast.File{f}, info)
			if err != nil {
				t.Fatal(err)
			}
			if got := onlyNamedFieldUses(&packages.Package{Syntax: []*ast.File{f}, Types: p, TypesInfo: info}, target); got != tc.ok {
				t.Fatalf("eligible = %v, want %v", got, tc.ok)
			}
		})
	}
}

// TestComponentLocation verifies that earlier route edits preserve offsets while stale or ambiguous components decline reuse.
func TestComponentLocation(t *testing.T) {
	key, old := []byte("field:"), []byte("{value}")
	loc, ok := locateComponent([]byte("routes field:{value} end"), key, old)
	if !ok {
		t.Fatal("unique component missing")
	}
	patched, ok := loc.patch([]byte("longer routes field:{value} end"), old, []byte("{replacement}"))
	if !ok || string(patched) != "longer routes field:{replacement} end" {
		t.Fatalf("unexpected patched document %q", patched)
	}
	if _, ok := loc.patch([]byte("routes field:{other} end"), old, nil); ok {
		t.Fatal("accepted a stale component")
	}
	if _, ok := locateComponent([]byte("field:{value} field:{value}"), key, old); ok {
		t.Fatal("accepted indistinguishable components")
	}
}

// TestCaptureSchemaEditsRequiresCheckedPackages declines reuse when the Go loader returned partial type information.
func TestCaptureSchemaEditsRequiresCheckedPackages(t *testing.T) {
	partial := []*packages.Package{{ID: "partial"}}
	if len(captureSchemaEdits(nil, partial, nil)) != 0 {
		t.Fatal("incomplete packages produced a shared schema edit plan")
	}
}

// TestComponentPatchBounds declines a splice whose retained or replacement bytes exceed the private cache limit.
func TestComponentPatchBounds(t *testing.T) {
	large := make([]byte, indexCacheMaximumSize+1)
	loc := componentLocation{}
	if _, ok := loc.patch(large, nil, nil); ok {
		t.Fatal("accepted oversized retained data")
	}
	if _, ok := loc.patch(large[:1], nil, large[:indexCacheMaximumSize]); ok {
		t.Fatal("accepted oversized result")
	}
}

// TestSharedSchemaEditEligibility checks the boundary between a portable tag edit and a full package recheck.
func TestSharedSchemaEditEligibility(t *testing.T) {
	const model = "type Meta struct { Name string `json:\"name\"` }"
	props := map[string]any{"name": "string"}
	for _, tc := range []struct {
		name, source string
		allowed      bool
	}{
		{"plain", model, true},
		{"syntax error", "type Meta struct {", false},
		{"method", model + "\nfunc (Meta) String() string {return \"\"}", false},
		{"alias", "type Meta = struct { Name string `json:\"name\"` }", false},
		{"multiple declarations", model + "\ntype Other struct{}", false},
		{"generic", "type Meta[T any] struct { Name T `json:\"name\"` }", false},
		{"untagged", "type Meta struct { Name string }", false},
		{"hidden", "type Meta struct { name string `json:\"name\"` }", false},
		{"tag options", "type Meta struct { Name string `json:\"name,omitempty\"` }", false},
		{"duplicate key", "type Meta struct { A string `json:\"name\"`; B string `json:\"name\"` }", false},
		{"missing property", "type Meta struct{}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := indexCacheFileDigest{path: "model.go", data: []byte("package model\n" + tc.source)}
			name, fields := singleTaggedStruct(f, props)
			if tc.allowed {
				if name != "Meta" || len(fields) != 1 || string(f.data[fields[0].From:fields[0].To]) != "name" {
					t.Fatalf("incorrect property location: %q, %+v", name, fields)
				}
			} else if name != "" || len(fields) != 0 {
				t.Fatal("unexpectedly accepted schema edit")
			}
		})
	}
}

// TestLocalSchemaRecheckDeclinesIncompletePackages keeps partial syntax and changed imports on the full analysis path.
func TestLocalSchemaRecheckDeclinesIncompletePackages(t *testing.T) {
	fs := token.NewFileSet()
	const source = "package model\ntype Meta struct{ Name string }"
	astFile, err := parser.ParseFile(fs, "model.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	model := types.NewPackage("example.com/model", "model")
	pkg := &packages.Package{PkgPath: model.Path(), Types: model, Fset: fs, Syntax: []*ast.File{astFile}}
	for _, tc := range []struct {
		name, path, src string
		loaded          []*packages.Package
		roots           []ast.Expr
	}{
		{"missing package", "model.go", source, nil, nil},
		{"ambiguous package", "model.go", source, []*packages.Package{pkg, pkg}, nil},
		{"unknown file", "other.go", source, []*packages.Package{pkg}, nil},
		{"edited contract expression", "model.go", source, []*packages.Package{pkg}, []ast.Expr{astFile.Name}},
		{"invalid syntax", "model.go", "package model\ntype", []*packages.Package{pkg}, nil},
		{"new import", "model.go", "package model\nimport _ \"example.com/unseen\"", []*packages.Package{pkg}, nil},
		{"invalid type", "model.go", "package model\ntype Meta Missing", []*packages.Package{pkg}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := sessionGeneration{shared: sharedSchemaState{packages: tc.loaded, roots: map[*packages.Package][]ast.Expr{pkg: tc.roots}}}
			if _, _, ok := g.localSchemaPackage(tc.path, model.Path(), "go1.26", []byte(tc.src)); ok {
				t.Fatal("accepted an incomplete package recheck")
			}
		})
	}
}

// TestDirectSchemaConsumersRejectsIndirectOrConflictingTypes requires one checked identity for every importer.
func TestDirectSchemaConsumersRejectsIndirectOrConflictingTypes(t *testing.T) {
	const path = "example.com/shared"
	shared := types.NewPackage(path, "shared")
	importer := func(name string, dep *types.Package) *packages.Package {
		p := types.NewPackage("example.com/"+name, name)
		p.SetImports([]*types.Package{dep})
		return &packages.Package{PkgPath: p.Path(), Types: p}
	}
	direct := importer("direct", shared)
	for _, group := range [][]*packages.Package{
		{importer("indirect", direct.Types)},
		{direct, importer("other", types.NewPackage(path, "shared"))},
		{{PkgPath: path, Types: shared}},
	} {
		if _, _, ok := directSchemaConsumers(group, path); ok {
			t.Fatal("accepted unsupported import graph")
		}
	}
}
