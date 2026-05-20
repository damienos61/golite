// Package parser wraps the Go standard go/parser and go/ast packages to
// produce a GoLite-specific parse result: a typed file set, the raw AST, and a
// flat list of top-level declarations ready for semantic analysis.
package parser

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"

	diag "github.com/damienos61/golite/internal/diagnostics"
)

// ParseResult holds every artefact produced by the parsing phase.
type ParseResult struct {
	FileSet   *token.FileSet
	File      *ast.File
	Structs   []*StructDecl
	Functions []*FuncDecl
}

// StructDecl is a flattened, named struct declaration from the source.
type StructDecl struct {
	Name   string
	Fields []FieldDecl
	Pos    token.Position
}

// FieldDecl represents a single field inside a struct.
type FieldDecl struct {
	Name string
	Type string
}

// FuncDecl is a flattened representation of a top-level Go function.
type FuncDecl struct {
	Name    string
	Params  []ParamDecl
	Results []string // result type names
	Body    *ast.BlockStmt
	Pos     token.Position
}

// ParamDecl is one parameter in a function signature.
type ParamDecl struct {
	Name string
	Type string
}

// Parse parses a single Go source file and extracts GoLite declarations.
// Errors are reported through the diagnostic engine; a non-nil ParseResult
// is returned even on warnings so callers can continue analysis.
func Parse(filename string, d *diag.Engine) (*ParseResult, error) {
	fset := d.FileSet()

	file, err := parser.ParseFile(fset, filename, nil, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}

	pr := &ParseResult{
		FileSet: fset,
		File:    file,
	}

	pr.extract(file, fset, d)
	return pr, nil
}

// ParseSource parses Go source from a string (used in tests).
func ParseSource(src string, d *diag.Engine) (*ParseResult, error) {
	fset := d.FileSet()

	file, err := parser.ParseFile(fset, "<input>", src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}

	pr := &ParseResult{
		FileSet: fset,
		File:    file,
	}
	pr.extract(file, fset, d)
	return pr, nil
}

// ─── extraction helpers ────────────────────────────────────────────────────────

func (pr *ParseResult) extract(file *ast.File, fset *token.FileSet, d *diag.Engine) {
	for _, decl := range file.Decls {
		switch n := decl.(type) {
		case *ast.GenDecl:
			pr.extractGenDecl(n, fset)
		case *ast.FuncDecl:
			pr.extractFuncDecl(n, fset)
		}
	}
}

func (pr *ParseResult) extractGenDecl(gd *ast.GenDecl, fset *token.FileSet) {
	for _, spec := range gd.Specs {
		ts, ok := spec.(*ast.TypeSpec)
		if !ok {
			continue
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok {
			continue
		}

		sd := &StructDecl{
			Name: ts.Name.Name,
			Pos:  fset.Position(ts.Pos()),
		}

		for _, field := range st.Fields.List {
			typeName := exprToType(field.Type)
			for _, name := range field.Names {
				sd.Fields = append(sd.Fields, FieldDecl{
					Name: name.Name,
					Type: typeName,
				})
			}
		}

		pr.Structs = append(pr.Structs, sd)
	}
}

func (pr *ParseResult) extractFuncDecl(fd *ast.FuncDecl, fset *token.FileSet) {
	fn := &FuncDecl{
		Name: fd.Name.Name,
		Body: fd.Body,
		Pos:  fset.Position(fd.Pos()),
	}

	if fd.Type.Params != nil {
		for _, field := range fd.Type.Params.List {
			typeName := exprToType(field.Type)
			for _, name := range field.Names {
				fn.Params = append(fn.Params, ParamDecl{
					Name: name.Name,
					Type: typeName,
				})
			}
		}
	}

	if fd.Type.Results != nil {
		for _, field := range fd.Type.Results.List {
			fn.Results = append(fn.Results, exprToType(field.Type))
		}
	}

	pr.Functions = append(pr.Functions, fn)
}

// exprToType converts an ast.Expr to a human-readable type string.
func exprToType(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.ArrayType:
		return "[]" + exprToType(t.Elt)
	case *ast.StarExpr:
		return "*" + exprToType(t.X)
	case *ast.SelectorExpr:
		return exprToType(t.X) + "." + t.Sel.Name
	case *ast.MapType:
		return "map[" + exprToType(t.Key) + "]" + exprToType(t.Value)
	case *ast.InterfaceType:
		return "interface{}"
	default:
		return "unknown"
	}
}

// ParseSrc is an alias for ParseSource — convenience for tests.
func ParseSrc(src string, d *diag.Engine) (*ParseResult, error) {
	return ParseSource(src, d)
}

// ParseMulti parses multiple source files and merges their declarations.
// Structs and functions from all files are combined into a single ParseResult.
func ParseMulti(filenames []string, d *diag.Engine) (*ParseResult, error) {
	fset := d.FileSet()
	merged := &ParseResult{FileSet: fset}

	for _, filename := range filenames {
		file, err := parser.ParseFile(fset, filename, nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", filename, err)
		}
		if merged.File == nil {
			merged.File = file
		}
		merged.extract(file, fset, d)
	}
	return merged, nil
}
