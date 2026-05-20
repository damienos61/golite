// Package analyzer performs semantic analysis on the GoLite parse result.
// v3: adds "did you mean?" hints via the diagnostics engine, multi-file
//     struct resolution, and DeclStmt incr/decr validation.
package analyzer

import (
	"fmt"
	"go/ast"
	"go/token"

	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/parser"
)

// ─── forbidden constructs ──────────────────────────────────────────────────────

var forbiddenIdents = map[string]bool{
	"go": true, "chan": true, "select": true, "defer": true,
	"panic": true, "recover": true, "make": true, "new": true,
	"sync": true, "reflect": true, "unsafe": true,
	"net": true, "os": true, "io": true,
}

// ─── symbol table ──────────────────────────────────────────────────────────────

type Symbol struct {
	Name string
	Kind SymbolKind
	Type string
}

type SymbolKind int

const (
	SymbolStruct   SymbolKind = iota
	SymbolFunction            // top-level function
	SymbolParam               // function parameter
	SymbolLocal               // local variable
)

func (k SymbolKind) String() string {
	return [...]string{"struct", "function", "param", "local"}[k]
}

type Scope struct {
	parent  *Scope
	symbols map[string]*Symbol
}

func newScope(parent *Scope) *Scope {
	return &Scope{parent: parent, symbols: make(map[string]*Symbol)}
}

func (s *Scope) define(sym *Symbol) { s.symbols[sym.Name] = sym }

func (s *Scope) lookup(name string) (*Symbol, bool) {
	if sym, ok := s.symbols[name]; ok {
		return sym, true
	}
	if s.parent != nil {
		return s.parent.lookup(name)
	}
	return nil, false
}

// ─── analysis result ──────────────────────────────────────────────────────────

type AnalysisResult struct {
	ParseResult *parser.ParseResult
	GlobalScope *Scope
	StructMap   map[string]*parser.StructDecl
}

// ─── analyzer ─────────────────────────────────────────────────────────────────

type Analyzer struct {
	pr   *parser.ParseResult
	diag *diag.Engine
}

func New(pr *parser.ParseResult, d *diag.Engine) *Analyzer {
	return &Analyzer{pr: pr, diag: d}
}

func (a *Analyzer) Analyze() (*AnalysisResult, error) {
	global := newScope(nil)
	sm := make(map[string]*parser.StructDecl)

	// Pass 1 — register structs.
	for _, s := range a.pr.Structs {
		global.define(&Symbol{Name: s.Name, Kind: SymbolStruct, Type: s.Name})
		sm[s.Name] = s
	}

	// Pass 2 — register functions.
	for _, fn := range a.pr.Functions {
		global.define(&Symbol{Name: fn.Name, Kind: SymbolFunction})
	}

	// Pass 3 — validate function bodies.
	for _, fn := range a.pr.Functions {
		fnScope := newScope(global)
		for _, p := range fn.Params {
			fnScope.define(&Symbol{Name: p.Name, Kind: SymbolParam, Type: p.Type})
		}
		if fn.Body != nil {
			a.validateBlock(fn.Body, fnScope)
		}
	}

	if a.diag.HasErrors() {
		return nil, fmt.Errorf("semantic analysis failed with %d error(s)", a.diag.ErrorCount())
	}

	return &AnalysisResult{
		ParseResult: a.pr,
		GlobalScope: global,
		StructMap:   sm,
	}, nil
}

// ─── validation walkers ───────────────────────────────────────────────────────

func (a *Analyzer) validateBlock(block *ast.BlockStmt, scope *Scope) {
	for _, stmt := range block.List {
		a.validateStmt(stmt, scope)
	}
}

func (a *Analyzer) validateStmt(stmt ast.Stmt, scope *Scope) {
	switch s := stmt.(type) {
	case *ast.RangeStmt:
		a.validateExpr(s.X, scope)
		inner := newScope(scope)
		if key, ok := s.Key.(*ast.Ident); ok && key.Name != "_" {
			inner.define(&Symbol{Name: key.Name, Kind: SymbolLocal})
		}
		if val, ok := s.Value.(*ast.Ident); ok && val.Name != "_" {
			inner.define(&Symbol{Name: val.Name, Kind: SymbolLocal})
		}
		a.validateBlock(s.Body, inner)

	case *ast.IfStmt:
		a.validateExpr(s.Cond, scope)
		a.validateBlock(s.Body, scope)
		if s.Else != nil {
			a.validateStmt(s.Else, scope)
		}

	case *ast.AssignStmt:
		for _, rhs := range s.Rhs {
			a.validateExpr(rhs, scope)
		}
		if s.Tok == token.DEFINE {
			for _, lhs := range s.Lhs {
				if id, ok := lhs.(*ast.Ident); ok {
					scope.define(&Symbol{Name: id.Name, Kind: SymbolLocal})
				}
			}
		}

	case *ast.IncDecStmt:
		a.validateExpr(s.X, scope)

	case *ast.ReturnStmt:
		for _, r := range s.Results {
			a.validateExpr(r, scope)
		}

	case *ast.DeclStmt:
		if gd, ok := s.Decl.(*ast.GenDecl); ok {
			for _, spec := range gd.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok {
					for _, name := range vs.Names {
						scope.define(&Symbol{Name: name.Name, Kind: SymbolLocal})
					}
					for _, val := range vs.Values {
						a.validateExpr(val, scope)
					}
				}
			}
		}

	case *ast.ExprStmt:
		a.validateExpr(s.X, scope)

	case *ast.BlockStmt:
		a.validateBlock(s, newScope(scope))

	case *ast.GoStmt:
		a.diag.Error(
			a.pr.FileSet.Position(s.Pos()),
			"goroutines are not supported in the GoLite subset",
			diag.SuggestFor("go"),
		)

	case *ast.SendStmt:
		a.diag.Error(
			a.pr.FileSet.Position(s.Pos()),
			"channel send is not supported in the GoLite subset",
		)

	case *ast.SelectStmt:
		a.diag.Error(
			a.pr.FileSet.Position(s.Pos()),
			"select statements are not supported in the GoLite subset",
		)
	}
}

func (a *Analyzer) validateExpr(expr ast.Expr, scope *Scope) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.Ident:
		if forbiddenIdents[e.Name] {
			hint := diag.SuggestFor(e.Name)
			a.diag.Error(a.pr.FileSet.Position(e.Pos()),
				fmt.Sprintf("%q is not part of the GoLite relational subset", e.Name),
				hint,
			)
		}

	case *ast.CallExpr:
		if fn, ok := e.Fun.(*ast.Ident); ok {
			if forbiddenIdents[fn.Name] {
				hint := diag.SuggestFor(fn.Name)
				a.diag.Error(a.pr.FileSet.Position(fn.Pos()),
					fmt.Sprintf("%q is not part of the GoLite relational subset", fn.Name),
					hint,
				)
			}
		}
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok {
				if forbiddenIdents[pkg.Name] {
					hint := diag.SuggestFor(pkg.Name)
					a.diag.Error(a.pr.FileSet.Position(pkg.Pos()),
						fmt.Sprintf("package %q is not part of the GoLite relational subset", pkg.Name),
						hint,
					)
				}
			}
		}
		for _, arg := range e.Args {
			a.validateExpr(arg, scope)
		}

	case *ast.BinaryExpr:
		a.validateExpr(e.X, scope)
		a.validateExpr(e.Y, scope)

	case *ast.UnaryExpr:
		a.validateExpr(e.X, scope)

	case *ast.SelectorExpr:
		a.validateExpr(e.X, scope)

	case *ast.IndexExpr:
		a.validateExpr(e.X, scope)
		a.validateExpr(e.Index, scope)

	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			a.validateExpr(elt, scope)
		}

	case *ast.KeyValueExpr:
		a.validateExpr(e.Value, scope)

	case *ast.SliceExpr:
		a.validateExpr(e.X, scope)

	case *ast.StarExpr:
		a.diag.Warning(
			a.pr.FileSet.Position(e.Pos()),
			"pointer dereference: ensure this is a GoLite-compatible struct pointer",
		)
		a.validateExpr(e.X, scope)
	}
}
