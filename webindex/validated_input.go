package webindex

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
)

// inputPackage holds the source needed to describe local input.Define declarations.
type inputPackage struct {
	models      map[string]*ast.StructType
	definitions map[string]*ast.FuncLit
}

// validatedInputs indexes only packages importing the model input DSL.
func validatedInputs(files []*parsedFile) map[string]*inputPackage {
	packages := make(map[string]*inputPackage)
	for _, file := range files {
		dir := filepath.Dir(file.Path)
		imports := sourceImportPathsByAlias(file.File)
		for _, decl := range file.File.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok || group.Tok != token.VAR {
				continue
			}
			for _, spec := range group.Specs {
				value := spec.(*ast.ValueSpec)
				if len(value.Names) != 1 || len(value.Values) != 1 {
					continue
				}
				call, ok := value.Values[0].(*ast.CallExpr)
				if !ok || !packageCall(call, imports, "github.com/goforj/validation/input", "Define") || len(call.Args) != 1 {
					continue
				}
				fn, ok := call.Args[0].(*ast.FuncLit)
				if !ok {
					continue
				}
				if packages[dir] == nil {
					packages[dir] = &inputPackage{models: map[string]*ast.StructType{}, definitions: map[string]*ast.FuncLit{}}
				}
				packages[dir].definitions[value.Names[0].Name] = fn
			}
		}
	}
	if len(packages) == 0 {
		return packages
	}
	for _, file := range files {
		pkg := packages[filepath.Dir(file.Path)]
		if pkg == nil {
			continue
		}
		for _, decl := range file.File.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok || group.Tok != token.TYPE {
				continue
			}
			for _, spec := range group.Specs {
				t := spec.(*ast.TypeSpec)
				if st, ok := t.Type.(*ast.StructType); ok {
					pkg.models[t.Name.Name] = st
				}
			}
		}
	}
	return packages
}

// packageCall requires an imported package qualifier rather than a similarly named local method.
func packageCall(call *ast.CallExpr, imports map[string]string, pkg, method string) bool {
	path, name, ok := importedSelector(call.Fun, imports)
	return ok && name == method && canonicalForjImport(path) == canonicalForjImport(pkg)
}

// canonicalForjImport lets the index read Apps throughout the public module path migration.
func canonicalForjImport(path string) string {
	if module, ok := strings.CutPrefix(path, "github.com/goforj/"); ok {
		return "goforj.dev/" + module
	}
	return path
}

// inputBody projects only unconditional field selections and otherwise leaves the JSON object open.
func (pkg *inputPackage) inputBody(expr ast.Expr) BodyShape {
	body := BodyShape{Source: "web.BindValid", Confidence: "low", Schema: map[string]any{"type": "object"}}
	id, ok := expr.(*ast.Ident)
	if !ok || pkg == nil {
		return body
	}
	fn := pkg.definitions[id.Name]
	if fn == nil || (id.Obj != nil && id.Obj.Decl != nil && !packageDefinitionMatches(id, fn)) || len(fn.Type.Params.List) != 2 {
		return body
	}
	model, rules := fn.Type.Params.List[0], fn.Type.Params.List[1]
	if len(model.Names) != 1 || len(rules.Names) != 1 {
		return body
	}
	ptr, ok := model.Type.(*ast.StarExpr)
	if !ok {
		return body
	}
	typ, ok := ptr.X.(*ast.Ident)
	if !ok || pkg.models[typ.Name] == nil {
		return body
	}
	properties := map[string]any{}
	var required []string
	for _, stmt := range fn.Body.List {
		s, ok := stmt.(*ast.ExprStmt)
		if !ok {
			return body
		}
		field, optional := selectedInputField(s.X, model.Names[0], rules.Names[0])
		if field == "" {
			return body
		}
		name, property := inputProperty(pkg.models[typ.Name], field)
		if name == "" {
			return body
		}
		properties[name] = property
		if !optional {
			required = append(required, name)
		}
	}
	schema := map[string]any{"type": "object", "properties": properties}
	if len(required) > 0 {
		schema["required"] = required
	}
	body.Schema = schema
	body.Confidence = "medium"
	return body
}

// packageDefinitionMatches excludes a handler-local variable shadowing a package definition.
func packageDefinitionMatches(id *ast.Ident, fn *ast.FuncLit) bool {
	spec, ok := id.Obj.Decl.(*ast.ValueSpec)
	if !ok || len(spec.Values) != 1 {
		return false
	}
	call, ok := spec.Values[0].(*ast.CallExpr)
	return ok && len(call.Args) == 1 && call.Args[0] == fn
}

// selectedInputField follows a fluent declaration to its Field selector.
func selectedInputField(expr ast.Expr, model, rules *ast.Ident) (string, bool) {
	optional := false
	for {
		call, ok := expr.(*ast.CallExpr)
		if !ok {
			return "", false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return "", false
		}
		if sel.Sel.Name == "Field" {
			if len(call.Args) != 1 {
				return "", false
			}
			owner, ok := sel.X.(*ast.Ident)
			if !ok || owner.Name != rules.Name {
				return "", false
			}
			ref, ok := call.Args[0].(*ast.UnaryExpr)
			if !ok || ref.Op != token.AND {
				return "", false
			}
			member, ok := ref.X.(*ast.SelectorExpr)
			if !ok {
				return "", false
			}
			root, ok := member.X.(*ast.Ident)
			if !ok || root.Name != model.Name {
				return "", false
			}
			return member.Sel.Name, optional
		}
		optional = optional || sel.Sel.Name == "Optional" || sel.Sel.Name == "RequiredWhen"
		expr = sel.X
	}
}

// inputProperty reads the model's public key and primitive wire type without exposing undeclared columns.
func inputProperty(st *ast.StructType, field string) (string, map[string]any) {
	for _, f := range st.Fields.List {
		for _, id := range f.Names {
			if id.Name != field {
				continue
			}
			var tag string
			if f.Tag != nil {
				tag, _ = strconv.Unquote(f.Tag.Value)
			}
			name, skip, _ := jsonFieldName(id.Name, reflect.StructTag(tag))
			if skip {
				return "", nil
			}
			t := f.Type
			if ptr, ok := t.(*ast.StarExpr); ok {
				t = ptr.X
			}
			property := map[string]any{}
			if typ, ok := t.(*ast.Ident); ok {
				switch typ.Name {
				case "string":
					property["type"] = "string"
				case "bool":
					property["type"] = "boolean"
				case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
					property["type"] = "integer"
				case "float32", "float64":
					property["type"] = "number"
				}
			}
			return name, property
		}
	}
	return "", nil
}
