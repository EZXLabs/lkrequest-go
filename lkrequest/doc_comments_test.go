package lkrequest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestExportedIdentifiersHaveDocComments keeps the API reference complete:
// every exported function, method, type, struct field, interface method,
// constant and variable of the package needs a doc comment. It reads the
// source of both binding engines, whatever the build tags, so it does not
// depend on the loaded library.
func TestExportedIdentifiersHaveDocComments(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("list source files: %v", err)
	}

	fset := token.NewFileSet()
	var missing []undocumented
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		missing = append(missing, undocumentedIdentifiers(fset, file)...)
	}

	sort.Slice(missing, func(i, j int) bool {
		if missing[i].pos.Filename != missing[j].pos.Filename {
			return missing[i].pos.Filename < missing[j].pos.Filename
		}
		return missing[i].pos.Line < missing[j].pos.Line
	})
	for _, m := range missing {
		t.Errorf("%s:%d: %s has no doc comment", m.pos.Filename, m.pos.Line, m.what)
	}
}

// undocumented is an exported identifier without a doc comment: where it is
// declared, and its kind and name, such as "method Client.Close".
type undocumented struct {
	pos  token.Position
	what string
}

// undocumentedIdentifiers lists the exported identifiers declared in file
// that have no doc comment.
func undocumentedIdentifiers(fset *token.FileSet, file *ast.File) []undocumented {
	var missing []undocumented
	report := func(pos token.Pos, kind, name string) {
		missing = append(missing, undocumented{pos: fset.Position(pos), what: kind + " " + name})
	}

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if !d.Name.IsExported() || hasDocText(d.Doc) {
				continue
			}
			if d.Recv == nil {
				report(d.Pos(), "func", d.Name.Name)
			} else if recv := receiverTypeName(d.Recv.List[0].Type); ast.IsExported(recv) {
				report(d.Pos(), "method", recv+"."+d.Name.Name)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if !s.Name.IsExported() {
						continue
					}
					// A lone type declaration carries its comment on the GenDecl.
					if !hasDocText(s.Doc, s.Comment) && !(len(d.Specs) == 1 && hasDocText(d.Doc)) {
						report(s.Pos(), "type", s.Name.Name)
					}
					for _, field := range typeMembers(s) {
						for _, n := range field.Names {
							if n.IsExported() && !hasDocText(field.Doc, field.Comment) {
								report(n.Pos(), "field", s.Name.Name+"."+n.Name)
							}
						}
					}
				case *ast.ValueSpec:
					for _, n := range s.Names {
						// A comment on a const or var group documents its members.
						if n.IsExported() && !hasDocText(s.Doc, s.Comment, d.Doc) {
							report(n.Pos(), strings.ToLower(d.Tok.String()), n.Name)
						}
					}
				}
			}
		}
	}
	return missing
}

// typeMembers returns the fields of a struct type or the methods of an
// interface type, and nothing for any other type.
func typeMembers(spec *ast.TypeSpec) []*ast.Field {
	switch t := spec.Type.(type) {
	case *ast.StructType:
		return t.Fields.List
	case *ast.InterfaceType:
		return t.Methods.List
	}
	return nil
}

// receiverTypeName returns the name of the type a method receiver belongs to,
// without a pointer or type parameters.
func receiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return receiverTypeName(t.X)
	case *ast.IndexExpr:
		return receiverTypeName(t.X)
	case *ast.IndexListExpr:
		return receiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	}
	return ""
}

// hasDocText reports whether any of the comment groups holds text.
func hasDocText(groups ...*ast.CommentGroup) bool {
	for _, g := range groups {
		if g != nil && strings.TrimSpace(g.Text()) != "" {
			return true
		}
	}
	return false
}
