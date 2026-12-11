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
