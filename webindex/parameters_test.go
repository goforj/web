package webindex

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// TestTypedParameterCalls keeps the HTTP contract visible when an App replaces manual parsing.
func TestTypedParameterCalls(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "handler.go", `package app
 import ("goforj.dev/web";"example.org/other")
 func read(r web.Context,key string){
 const page="page"
 web.ParamInt64(r,"id")
 web.QueryInt(r,page,1)
 web.QueryBool(r,"active",true)
 web.QueryInt(r,key,0)
 other.QueryInt(r,"notWeb",1)
 web.QueryInt(other.Request,"wrongContext",0)
 r.Query("page")
 }`, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := analyzeHandlerWithTypes(f.Decls[1].(*ast.FuncDecl), handlerSchemaContext{Imports: sourceImportPathsByAlias(f)})
	if len(out.PathParams) != 1 || out.PathParams[0].Name != "id" || !out.PathParams[0].Required {
		t.Fatal(out.PathParams)
	}
	if len(out.QueryParams) != 2 || out.QueryParams[0].Name != "active" || out.QueryParams[1].Name != "page" || out.QueryParams[1].Required {
		t.Fatal(out.QueryParams)
	}
	if len(out.Dynamic) != 1 || out.Dynamic[0].Kind != "query" || out.Dynamic[0].Expr != "key" {
		t.Fatal(out.Dynamic)
	}
}
