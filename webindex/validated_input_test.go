package webindex

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// TestValidatedInputBody checks the public keys, required fields, and server-owned field exclusion.
func TestValidatedInputBody(t *testing.T) {
	fs := token.NewFileSet()
	model, err := parser.ParseFile(fs, "app/model.go", "package app\nimport (clock \"time\"; other \"example.org/clock\")\ntype Post struct { ID int; Start clock.Time; End *clock.Time; Other other.Time; Subtitle string; Title string `json:\"title\"`; Minutes *int `json:\"minutes\"` }", 0)
	if err != nil {
		t.Fatal(err)
	}
	controller, err := parser.ParseFile(fs, "app/controller.go", `package app
import ("github.com/goforj/web"; "goforj.dev/validation/input")
var create = input.Define(func(p *Post, r *input.Rules) {
	r.Field(&p.Title).NotBlank()
 r.Field(&p.Start)
 r.Field(&p.End).Optional().After(&p.Start)
 r.Field(&p.Other)
	r.Field(&p.Subtitle).RequiredWhen(&p.Title,"Notice").Message("Add a subtitle")
	r.Field(&p.Minutes).Optional().Range(1,120)
})
var dynamic = input.Define(func(p *Post, r *input.Rules) {
	if includeTitle() { r.Field(&p.Title) }
})
func store(c web.Context) error {
	_,err:=web.BindValid(c,create)
	return err
}`, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkgs := validatedInputs([]*parsedFile{{Path: "app/model.go", File: model}, {Path: "app/controller.go", File: controller}})
	ctx := handlerSchemaContext{Inputs: pkgs["app"], Imports: sourceImportPathsByAlias(controller)}
	out := analyzeHandlerWithTypes(controller.Decls[3].(*ast.FuncDecl), ctx)
	if out.Body == nil {
		t.Fatal("missing create input")
	}
	raw, _ := json.Marshal(out.Body.Schema)
	if got, want := string(raw), `{"properties":{"End":{"format":"date-time","type":"string"},"Other":{},"Start":{"format":"date-time","type":"string"},"Subtitle":{"type":"string"},"minutes":{"type":"integer"},"title":{"type":"string"}},"required":["title","Start","Other"],"type":"object"}`; got != want {
		t.Fatalf("body = %s, want %s", got, want)
	}
	dynamic := pkgs["app"].inputBody(ast.NewIdent("dynamic"))
	raw, _ = json.Marshal(dynamic.Schema)
	if string(raw) != `{"type":"object"}` || dynamic.Confidence != "low" {
		t.Fatalf("dynamic rule selection advertised as static: %+v", dynamic)
	}
}

// TestInputSchemaFallbacks keeps unsupported selectors from widening the inferred write contract.
func TestInputSchemaFallbacks(t *testing.T) {
	model, rules := ast.NewIdent("p"), ast.NewIdent("r")
	for _, source := range []string{"helper()", "field", "r.Field()", "other.Field(&p.ID)", "r.Field(p.ID)", "r.Field(&id)", "r.Field(&other.ID)"} {
		expr, err := parser.ParseExpr(source)
		if err != nil {
			t.Fatal(err)
		}
		if field, _ := selectedInputField(expr, model, rules); field != "" {
			t.Errorf("%s selected %s", source, field)
		}
	}
	src := "package app\nimport input \"github.com/goforj/validation/input\"\ntype Model struct { Flag bool; Score float64; Hidden int `json:\"-\"` }; var rules = input.Define(func(p *Model, r *input.Rules){r.Field(&p.Flag); r.Field(&p.Score)})"
	file, err := parser.ParseFile(token.NewFileSet(), "app/input.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg := validatedInputs([]*parsedFile{{Path: "app/input.go", File: file}})["app"]
	body := pkg.inputBody(ast.NewIdent("rules"))
	data, _ := json.Marshal(body.Schema)
	if string(data) != `{"properties":{"Flag":{"type":"boolean"},"Score":{"type":"number"}},"required":["Flag","Score"],"type":"object"}` {
		t.Fatal(string(data))
	}
	for _, source := range []string{"r.Field(&p.Hidden)", "r.Field(&p.Other)", "helper()"} {
		expr, err := parser.ParseExpr(source)
		if err != nil {
			t.Fatal(err)
		}
		pkg.definitions["rules"].Body.List = []ast.Stmt{&ast.ExprStmt{X: expr}}
		if got := pkg.inputBody(ast.NewIdent("rules")); got.Confidence != "low" {
			t.Errorf("%s inferred %+v", source, got)
		}
	}
	shadow := ast.NewIdent("rules")
	shadow.Obj = &ast.Object{Decl: &ast.AssignStmt{}}
	if got := pkg.inputBody(shadow); got.Confidence != "low" {
		t.Errorf("shadowed definition inferred %+v", got)
	}
}
