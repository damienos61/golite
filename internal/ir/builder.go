// Package ir — builder.go v3
// Lowers Go AST into GoLite IR with full support for:
//   - AND/OR compound conditions
//   - Numeric accumulation → SUM/COUNT
//   - Map accumulation → GROUP BY + SUM
//   - Nested loop JOIN detection
//   - String literal comparisons (u.Region == "EU")
//   - Multi-param functions
//   - IncDecStmt (count++) → AccumulateIR
//   - AssignStmt with += → AccumulateIR / MapAccumulateIR
package ir

import (
	"go/ast"
	"go/token"
	"strings"

	"github.com/damienos61/golite/internal/analyzer"
	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/parser"
)

// Builder lowers an analysed GoLite program into FunctionIR nodes.
type Builder struct {
	ar   *analyzer.AnalysisResult
	diag *diag.Engine
	fset *token.FileSet
}

func NewBuilder(ar *analyzer.AnalysisResult, d *diag.Engine) *Builder {
	return &Builder{ar: ar, diag: d, fset: ar.ParseResult.FileSet}
}

func (b *Builder) Build() ([]*FunctionIR, error) {
	var fns []*FunctionIR
	for _, fn := range b.ar.ParseResult.Functions {
		fns = append(fns, b.lowerFunction(fn))
	}
	return fns, nil
}

func (b *Builder) lowerFunction(fn *parser.FuncDecl) *FunctionIR {
	fir := &FunctionIR{Name: fn.Name, Results: fn.Results}
	for _, p := range fn.Params {
		fir.Params = append(fir.Params, ParamIR{Name: p.Name, Type: p.Type})
	}
	if fn.Body != nil {
		fir.Body = b.lowerBlock(fn.Body)
	}
	return fir
}

func (b *Builder) lowerBlock(block *ast.BlockStmt) []Node {
	var nodes []Node
	for _, stmt := range block.List {
		if n := b.lowerStmt(stmt); n != nil {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func (b *Builder) lowerStmt(stmt ast.Stmt) Node {
	switch s := stmt.(type) {
	case *ast.RangeStmt:
		return b.lowerRange(s)
	case *ast.IfStmt:
		return b.lowerIf(s)
	case *ast.AssignStmt:
		return b.lowerAssign(s)
	case *ast.ReturnStmt:
		return b.lowerReturn(s)
	case *ast.IncDecStmt:
		return b.lowerIncDec(s)
	}
	return nil
}

// lowerRange detects a single loop vs a nested-loop JOIN pattern.
func (b *Builder) lowerRange(s *ast.RangeStmt) Node {
	outerScan := &ScanIR{}
	if ident, ok := s.X.(*ast.Ident); ok {
		outerScan.Source = ident.Name
		outerScan.SourceType = b.resolveElementType(ident.Name)
	}
	if val, ok := s.Value.(*ast.Ident); ok {
		outerScan.Alias = val.Name
	}

	// ── JOIN detection: look for an inner for-range inside this body ──────────
	innerLoop, joinCond, otherBody := b.detectJoin(s.Body, outerScan.Alias)
	if innerLoop != nil && joinCond != nil {
		return &NestedLoopIR{
			Outer:    outerScan,
			Inner:    innerLoop,
			JoinCond: joinCond,
			JoinType: "INNER",
			Body:     otherBody,
		}
	}

	return &LoopIR{Scan: outerScan, Body: b.lowerBlock(s.Body)}
}

// detectJoin looks for the pattern:
//
//	for _, inner := range innerSlice {
//	    if outer.Key == inner.ForeignKey { ... }
//	}
//
// Returns the inner ScanIR, the join condition, and remaining body nodes.
func (b *Builder) detectJoin(body *ast.BlockStmt, outerAlias string) (*ScanIR, *ConditionIR, []Node) {
	if len(body.List) != 1 {
		return nil, nil, nil
	}
	innerRange, ok := body.List[0].(*ast.RangeStmt)
	if !ok {
		return nil, nil, nil
	}

	innerScan := &ScanIR{}
	if ident, ok := innerRange.X.(*ast.Ident); ok {
		innerScan.Source = ident.Name
		innerScan.SourceType = b.resolveElementType(ident.Name)
	}
	if val, ok := innerRange.Value.(*ast.Ident); ok {
		innerScan.Alias = val.Name
	}

	// Look inside inner body for an if-equality linking outer to inner
	joinCond, innerBody := b.extractJoinCondition(innerRange.Body, outerAlias, innerScan.Alias)
	if joinCond == nil {
		return nil, nil, nil
	}

	return innerScan, joinCond, innerBody
}

// extractJoinCondition finds the top-level if-stmt that links the two aliases.
func (b *Builder) extractJoinCondition(body *ast.BlockStmt, outerAlias, innerAlias string) (*ConditionIR, []Node) {
	for _, stmt := range body.List {
		ifStmt, ok := stmt.(*ast.IfStmt)
		if !ok {
			continue
		}
		bin, ok := ifStmt.Cond.(*ast.BinaryExpr)
		if !ok || bin.Op != token.EQL {
			continue
		}
		leftStr := b.exprToSQL(bin.X)
		rightStr := b.exprToSQL(bin.Y)

		// Check that one side references outerAlias and the other innerAlias
		leftHasOuter := strings.HasPrefix(leftStr, outerAlias+".")
		leftHasInner := strings.HasPrefix(leftStr, innerAlias+".")
		rightHasOuter := strings.HasPrefix(rightStr, outerAlias+".")
		rightHasInner := strings.HasPrefix(rightStr, innerAlias+".")

		if (leftHasOuter && rightHasInner) || (leftHasInner && rightHasOuter) {
			cond := &ConditionIR{
				Left:  strings.ToLower(leftStr),
				Op:    "=",
				Right: strings.ToLower(rightStr),
			}
			// The rest of the inner body is the SELECT body
			return cond, b.lowerBlock(ifStmt.Body)
		}
	}
	return nil, nil
}

func (b *Builder) lowerIf(s *ast.IfStmt) Node {
	cond := b.lowerCondExpr(s.Cond)
	return &FilterIR{Condition: cond, Body: b.lowerBlock(s.Body)}
}

// lowerCondExpr converts a Go boolean expression to a ConditionIR or CompoundIR.
func (b *Builder) lowerCondExpr(expr ast.Expr) Node {
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok {
		return &ConditionIR{Left: b.exprToSQL(expr)}
	}

	switch bin.Op {
	case token.LAND:
		return &CompoundIR{
			Op:    "AND",
			Left:  b.lowerCondExpr(bin.X),
			Right: b.lowerCondExpr(bin.Y),
		}
	case token.LOR:
		return &CompoundIR{
			Op:    "OR",
			Left:  b.lowerCondExpr(bin.X),
			Right: b.lowerCondExpr(bin.Y),
		}
	default:
		left := b.exprToSQL(bin.X)
		right := b.exprToSQL(bin.Y)
		isStr := isStringLiteral(bin.Y)
		rightVal := right
		if isStr {
			// Strip Go double-quotes; SQL uses single-quotes
			rightVal = strings.Trim(right, `"`)
		}
		return &ConditionIR{
			Left:     left,
			Op:       tokenToSQL(bin.Op),
			Right:    rightVal,
			IsString: isStr,
		}
	}
}

// isStringLiteral returns true if the expression is a Go string literal.
func isStringLiteral(expr ast.Expr) bool {
	lit, ok := expr.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING
}

func (b *Builder) lowerAssign(s *ast.AssignStmt) Node {
	if len(s.Lhs) == 0 || len(s.Rhs) != 1 {
		return nil
	}

	// ── out = append(out, u) ─────────────────────────────────────────────────
	if call, ok := s.Rhs[0].(*ast.CallExpr); ok {
		if fn, ok := call.Fun.(*ast.Ident); ok && fn.Name == "append" && len(call.Args) >= 2 {
			return &AppendIR{
				Target: b.exprToSQL(s.Lhs[0]),
				Value:  b.exprToSQL(call.Args[1]),
			}
		}
	}

	// ── stats[u.City] += u.Score  (map accumulation → GROUP BY + SUM) ───────
	if s.Tok == token.ADD_ASSIGN || s.Tok == token.SUB_ASSIGN {
		if idx, ok := s.Lhs[0].(*ast.IndexExpr); ok {
			op := "+="
			if s.Tok == token.SUB_ASSIGN {
				op = "-="
			}
			return &MapAccumulateIR{
				MapVar:    b.exprToSQL(idx.X),
				KeyExpr:   b.exprToSQL(idx.Index),
				ValueExpr: b.exprToSQL(s.Rhs[0]),
				Operation: op,
			}
		}
		// total += o.Revenue  (simple accumulation)
		target := b.exprToSQL(s.Lhs[0])
		field := b.exprToSQL(s.Rhs[0])
		op := "+"
		if s.Tok == token.SUB_ASSIGN {
			op = "-"
		}
		return &AccumulateIR{Target: target, Field: field, Operation: op}
	}

	// ── total = total + x.Revenue  (numeric accumulation, regular assign) ────
	if bin, ok := s.Rhs[0].(*ast.BinaryExpr); ok {
		if bin.Op == token.ADD || bin.Op == token.SUB {
			target := b.exprToSQL(s.Lhs[0])
			if b.exprToSQL(bin.X) == target {
				return &AccumulateIR{
					Target:    target,
					Field:     b.exprToSQL(bin.Y),
					Operation: "+",
				}
			}
			// count = count + 1
			if lit, ok := bin.Y.(*ast.BasicLit); ok && lit.Value == "1" && b.exprToSQL(bin.X) == target {
				return &AccumulateIR{Target: target, Field: "1", Operation: "+"}
			}
		}
	}

	return nil
}

// lowerIncDec converts count++ / count-- to AccumulateIR.
func (b *Builder) lowerIncDec(s *ast.IncDecStmt) Node {
	target := b.exprToSQL(s.X)
	op := "+"
	if s.Tok == token.DEC {
		op = "-"
	}
	return &AccumulateIR{Target: target, Field: "1", Operation: op}
}

func (b *Builder) lowerReturn(s *ast.ReturnStmt) Node {
	if len(s.Results) == 0 {
		return &ReturnIR{Value: "nil"}
	}
	return &ReturnIR{Value: b.exprToSQL(s.Results[0])}
}

// ─── expr → SQL string ────────────────────────────────────────────────────────

func (b *Builder) exprToSQL(expr ast.Expr) string {
	if expr == nil {
		return ""
	}
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.BasicLit:
		return e.Value
	case *ast.SelectorExpr:
		return b.exprToSQL(e.X) + "." + e.Sel.Name
	case *ast.BinaryExpr:
		return b.exprToSQL(e.X) + " " + tokenToSQL(e.Op) + " " + b.exprToSQL(e.Y)
	case *ast.UnaryExpr:
		return tokenToSQL(e.Op) + b.exprToSQL(e.X)
	case *ast.CallExpr:
		args := make([]string, len(e.Args))
		for i, a := range e.Args {
			args[i] = b.exprToSQL(a)
		}
		return b.exprToSQL(e.Fun) + "(" + strings.Join(args, ", ") + ")"
	case *ast.ParenExpr:
		return "(" + b.exprToSQL(e.X) + ")"
	case *ast.IndexExpr:
		return b.exprToSQL(e.X) + "[" + b.exprToSQL(e.Index) + "]"
	}
	return "?"
}

func (b *Builder) resolveElementType(paramName string) string {
	for _, fn := range b.ar.ParseResult.Functions {
		for _, p := range fn.Params {
			if p.Name == paramName {
				return strings.TrimPrefix(p.Type, "[]")
			}
		}
	}
	return "unknown"
}

func tokenToSQL(tok token.Token) string {
	switch tok {
	case token.EQL:
		return "="
	case token.NEQ:
		return "<>"
	case token.LSS:
		return "<"
	case token.GTR:
		return ">"
	case token.LEQ:
		return "<="
	case token.GEQ:
		return ">="
	case token.LAND:
		return "AND"
	case token.LOR:
		return "OR"
	case token.NOT:
		return "NOT"
	case token.ADD:
		return "+"
	case token.SUB:
		return "-"
	case token.MUL:
		return "*"
	case token.QUO:
		return "/"
	case token.REM:
		return "%"
	default:
		return tok.String()
	}
}
