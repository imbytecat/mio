package mihomotest

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Source is the source code of the same version as the program. It says what
// there is in a config: Mio writes it down in tables of its own, and tests
// compare the two. So a new version of Mihomo comes with a list of what is new.
type Source struct {
	t        testing.TB
	dir      string
	packages map[string]*goPackage
}

const module = "github.com/metacubex/mihomo"

// Code downloads the source code. It is no module Mio depends on.
func Code(t testing.TB) *Source {
	t.Helper()
	said, err := exec.Command(Program(t), "-v").Output()
	version := regexp.MustCompile(`\bv\d+\.\d+\.\d+\b`).Find(said)
	if err != nil || version == nil {
		t.Fatalf("no version in %q: %v", said, err)
	}
	cmd := exec.Command("go", "mod", "download", "-json", module+"@"+string(version))
	// Anywhere but in the module of Mio, which is none the wiser.
	cmd.Dir = t.TempDir()
	out, err := cmd.Output()
	var found struct{ Dir, Error string }
	if json.Unmarshal(out, &found) != nil || err != nil || found.Dir == "" {
		t.Fatalf("no source of Mihomo %s: %v %s", version, err, found.Error)
	}
	return &Source{t, found.Dir, map[string]*goPackage{}}
}

type goPackage struct {
	types     map[string]goType
	functions map[string]*ast.FuncDecl
	// reads has the types with a method that reads them from a text.
	reads map[string]bool
}

type goType struct {
	expr ast.Expr
	// imports are those of the file it is in, by the names they have there.
	imports map[string]string
}

func (s *Source) load(in string) *goPackage {
	if p := s.packages[in]; p != nil {
		return p
	}
	p := &goPackage{map[string]goType{}, map[string]*ast.FuncDecl{}, map[string]bool{}}
	files, _ := filepath.Glob(filepath.Join(s.dir, in, "*.go"))
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			s.t.Fatal(err)
		}
		imports := map[string]string{}
		for _, i := range file.Imports {
			from, _ := strconv.Unquote(i.Path.Value)
			as := path.Base(from)
			if i.Name != nil {
				as = i.Name.Name
			}
			imports[as] = from
		}
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					p.functions[d.Name.Name] = d
				} else if strings.HasPrefix(d.Name.Name, "Unmarshal") {
					p.reads[nameOf(d.Recv.List[0].Type)] = true
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if spec, ok := spec.(*ast.TypeSpec); ok {
						p.types[spec.Name.Name] = goType{spec.Type, imports}
					}
				}
			}
		}
	}
	if len(p.types)+len(p.functions) == 0 {
		s.t.Fatalf("Mihomo has no package %s", in)
	}
	s.packages[in] = p
	return p
}

func nameOf(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return nameOf(e.X)
	case *ast.SelectorExpr:
		return e.Sel.Name
	case *ast.Ident:
		return e.Name
	}
	return ""
}

// Field is a setting of Mihomo, as the struct has it that it is read into.
type Field struct {
	// Type is the Go type of what it holds: "int", "[]string", "map[string]any".
	// It says struct for one, and has the name of a type that is read from a
	// text in a way of its own.
	Type string
	// Fields are those of the struct, which can also be in a list or a mapping.
	Fields Fields
}

// Fields are settings, by the names they have in a config.
type Fields map[string]Field

// Struct lists what a struct of a package is read from. A tag gives its fields
// their names.
func (s *Source) Struct(in, name, tag string) Fields {
	s.t.Helper()
	f := s.named(in, name, tag)
	if f.Fields == nil {
		s.t.Fatalf("Mihomo's %s has no struct %s", in, name)
	}
	return f.Fields
}

func (s *Source) named(in, name, tag string) Field {
	p := s.load(in)
	def, ok := p.types[name]
	if !ok {
		return Field{Type: name}
	}
	f := s.field(in, def, tag)
	if p.reads[name] {
		f.Type = name
	}
	return f
}

func (s *Source) field(in string, of goType, tag string) Field {
	part := func(e ast.Expr) Field { return s.field(in, goType{e, of.imports}, tag) }
	switch e := of.expr.(type) {
	case *ast.Ident:
		return s.named(in, e.Name, tag)
	case *ast.SelectorExpr:
		if from, ours := strings.CutPrefix(of.imports[nameOf(e.X)], module+"/"); ours {
			return s.named(from, e.Sel.Name, tag)
		}
		return Field{Type: nameOf(e.X) + "." + e.Sel.Name}
	case *ast.StarExpr:
		return part(e.X)
	case *ast.ArrayType:
		f := part(e.Elt)
		f.Type = "[]" + f.Type
		return f
	case *ast.MapType:
		f := part(e.Value)
		f.Type = "map[" + part(e.Key).Type + "]" + f.Type
		return f
	case *ast.IndexListExpr:
		// A mapping that keeps its order.
		if nameOf(e.X) == "OrderedMap" && len(e.Indices) == 2 {
			return part(&ast.MapType{Key: e.Indices[0], Value: e.Indices[1]})
		}
	case *ast.InterfaceType, *ast.FuncType:
		return Field{Type: "any"}
	case *ast.StructType:
		return Field{"struct", s.fields(in, e, of.imports, tag)}
	}
	s.t.Fatalf("cannot tell what a %T of Mihomo's %s is read from", of.expr, in)
	return Field{}
}

// tagOf is the name a tag gives a field, or "".
func tagOf(field *ast.Field, tag string) string {
	if field.Tag == nil {
		return ""
	}
	text, _ := strconv.Unquote(field.Tag.Value)
	name, _, _ := strings.Cut(reflect.StructTag(text).Get(tag), ",")
	return name
}

func (s *Source) fields(in string, of *ast.StructType, imports map[string]string, tag string) Fields {
	out := Fields{}
	for _, field := range of.Fields.List {
		name := tagOf(field, tag)
		switch {
		case name == "-":
		case name != "":
			out[name] = s.field(in, goType{field.Type, imports}, tag)
		case len(field.Names) == 0:
			// The fields of one struct in another belong to that.
			for name, f := range s.field(in, goType{field.Type, imports}, tag).Fields {
				out[name] = f
			}
		}
	}
	return out
}

// Values lists what is in the struct that a function returns, by the names a
// tag gives its fields. What has a name in the code is there by that, as in
// "log.INFO", and nil stands for what it takes more than reading to know.
func (s *Source) Values(in, function, tag string) map[string]any {
	s.t.Helper()
	of := s.load(in).functions[function]
	if of == nil {
		s.t.Fatalf("Mihomo's %s has no function %s", in, function)
	}
	for _, statement := range of.Body.List {
		if back, ok := statement.(*ast.ReturnStmt); ok && len(back.Results) == 1 {
			if values, ok := s.value(in, back.Results[0], tag).(map[string]any); ok {
				return values
			}
		}
	}
	s.t.Fatalf("%s of Mihomo's %s does not return a struct", function, in)
	return nil
}

func (s *Source) value(in string, e ast.Expr, tag string) any {
	switch e := e.(type) {
	case *ast.BasicLit:
		if text, err := strconv.Unquote(e.Value); err == nil {
			return text
		}
		number, _ := strconv.ParseFloat(e.Value, 64)
		return number
	case *ast.Ident:
		if e.Name == "true" || e.Name == "false" {
			return e.Name == "true"
		}
	case *ast.SelectorExpr:
		return nameOf(e.X) + "." + e.Sel.Name
	case *ast.UnaryExpr:
		return s.value(in, e.X, tag)
	case *ast.CallExpr:
		// Something read from a text.
		if len(e.Args) == 1 {
			return s.value(in, e.Args[0], tag)
		}
	case *ast.CompositeLit:
		switch e.Type.(type) {
		case *ast.ArrayType:
			out := []any{}
			for _, item := range e.Elts {
				out = append(out, s.value(in, item, tag))
			}
			return out
		case *ast.Ident:
			return s.fieldValues(in, e, tag)
		}
	}
	return nil
}

func (s *Source) fieldValues(in string, of *ast.CompositeLit, tag string) map[string]any {
	names := map[string]string{}
	if def, ok := s.load(in).types[nameOf(of.Type)].expr.(*ast.StructType); ok {
		for _, field := range def.Fields.List {
			for _, name := range field.Names {
				names[name.Name] = tagOf(field, tag)
			}
		}
	}
	out := map[string]any{}
	for _, item := range of.Elts {
		if item, ok := item.(*ast.KeyValueExpr); ok {
			out[names[nameOf(item.Key)]] = s.value(in, item.Value, tag)
		}
	}
	return out
}

// Cases lists the texts that the switches of a function tell apart, with the
// structs of its own or another package that each case is about.
func (s *Source) Cases(in, function string) map[string][]string {
	s.t.Helper()
	of := s.load(in).functions[function]
	if of == nil {
		s.t.Fatalf("Mihomo's %s has no function %s", in, function)
	}
	out := map[string][]string{}
	ast.Inspect(of.Body, func(n ast.Node) bool {
		clause, ok := n.(*ast.CaseClause)
		if !ok {
			return true
		}
		var structs []string
		for _, statement := range clause.Body {
			ast.Inspect(statement, func(n ast.Node) bool {
				if made, ok := n.(*ast.CompositeLit); ok && !slices.Contains(structs, nameOf(made.Type)) {
					structs = append(structs, nameOf(made.Type))
				}
				return true
			})
		}
		for _, e := range clause.List {
			if text, ok := e.(*ast.BasicLit); ok && text.Kind == token.STRING {
				name, _ := strconv.Unquote(text.Value)
				out[name] = structs
			}
		}
		return true
	})
	if len(out) == 0 {
		s.t.Fatalf("%s of Mihomo's %s tells nothing apart", function, in)
	}
	return out
}

// Tagged lists the structs of a package with fields that a tag gives a name.
func (s *Source) Tagged(in, tag string) []string {
	var out []string
	for name, of := range s.load(in).types {
		if of, ok := of.expr.(*ast.StructType); ok && slices.ContainsFunc(of.Fields.List, func(f *ast.Field) bool {
			return f.Tag != nil && strings.Contains(f.Tag.Value, tag+`:"`)
		}) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}
