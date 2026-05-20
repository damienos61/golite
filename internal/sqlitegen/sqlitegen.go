// Package sqlitegen v3 — SQL code generator.
// New in v3: JOIN (NestedLoopIR), GROUP BY from MapAccumulateIR,
//            string literal conditions, != → <>, ORDER BY, LIMIT,
//            SUM/COUNT accumulation, UDF stubs, .db export helpers.
package sqlitegen

import (
	"fmt"
	"strings"

	"github.com/damienos61/golite/internal/analyzer"
	"github.com/damienos61/golite/internal/ir"
	"github.com/damienos61/golite/internal/parser"
)

// Generator converts IR nodes to SQL.
type Generator struct {
	ar *analyzer.AnalysisResult
}

func New(ar *analyzer.AnalysisResult) *Generator {
	return &Generator{ar: ar}
}

func (g *Generator) Generate(fns []*ir.FunctionIR) string {
	var sb strings.Builder

	if len(g.ar.StructMap) > 0 {
		sb.WriteString("-- ╔══════════════════════════════════╗\n")
		sb.WriteString("-- ║  GoLite  —  DDL (Struct → Table) ║\n")
		sb.WriteString("-- ╚══════════════════════════════════╝\n\n")
		for _, sd := range g.ar.StructMap {
			sb.WriteString(g.structToTable(sd))
			sb.WriteString("\n")
		}
	}

	sb.WriteString("-- ╔══════════════════════════════════╗\n")
	sb.WriteString("-- ║  GoLite  —  Compiled Queries     ║\n")
	sb.WriteString("-- ╚══════════════════════════════════╝\n\n")

	for _, fn := range fns {
		sb.WriteString(g.genFunction(fn))
		sb.WriteString("\n")
	}
	return sb.String()
}

// GenerateDDLOnly returns only the CREATE TABLE statements (used by REPL auto-exec).
func (g *Generator) GenerateDDLOnly() string {
	var sb strings.Builder
	for _, sd := range g.ar.StructMap {
		sb.WriteString(g.structToTable(sd))
		sb.WriteString("\n")
	}
	return sb.String()
}

// ─── DDL ──────────────────────────────────────────────────────────────────────

func (g *Generator) structToTable(sd *parser.StructDecl) string {
	tableName := strings.ToLower(sd.Name) + "s"
	cols := make([]string, len(sd.Fields))
	for i, f := range sd.Fields {
		cols[i] = fmt.Sprintf("  %-24s %s", strings.ToLower(f.Name), goTypeToSQL(f.Type))
	}
	return fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (\n%s\n);\n",
		tableName, strings.Join(cols, ",\n"))
}

func goTypeToSQL(t string) string {
	switch strings.TrimPrefix(t, "[]") {
	case "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "bool":
		return "INTEGER"
	case "float32", "float64":
		return "REAL"
	case "string":
		return "TEXT"
	case "[]byte":
		return "BLOB"
	default:
		return "TEXT"
	}
}

// ─── Query generation ─────────────────────────────────────────────────────────

type genCtx struct {
	fromTable   string
	alias       string
	// JOIN fields
	joinTable   string
	joinAlias   string
	joinType    string
	joinOn      string
	isJoin      bool
	// filter / projection
	conditions  []string
	projections []string
	// aggregation
	aggregates  []string
	groupBy     []string
	orderBy     []string
	limit       int
	isAggregate bool
	accumTarget string
}

func (g *Generator) genFunction(fn *ir.FunctionIR) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("-- Function: %s\n", fn.Name))

	ctx := &genCtx{}
	g.walkNodes(fn.Body, ctx, fn)

	// ── SELECT clause ─────────────────────────────────────────────────────────
	selectClause := ""
	if ctx.isAggregate && len(ctx.aggregates) > 0 {
		if len(ctx.groupBy) > 0 {
			selectClause = strings.Join(ctx.groupBy, ", ") + ", " + strings.Join(ctx.aggregates, ", ")
		} else {
			selectClause = strings.Join(ctx.aggregates, ", ")
		}
	} else if len(ctx.projections) > 0 {
		selectClause = strings.Join(ctx.projections, ", ")
	} else if ctx.isJoin {
		// For JOINs, project both aliases
		selectClause = ctx.alias + ".*, " + ctx.joinAlias + ".*"
	} else {
		selectClause = "*"
	}

	// ── FROM clause ───────────────────────────────────────────────────────────
	fromClause := ctx.fromTable
	if fromClause == "" && len(fn.Params) > 0 {
		elemType := strings.TrimPrefix(fn.Params[0].Type, "[]")
		fromClause = strings.ToLower(elemType) + "s"
	}
	if ctx.alias != "" {
		fromClause += " AS " + ctx.alias
	}

	sql := fmt.Sprintf("SELECT %s\nFROM   %s", selectClause, fromClause)

	// ── JOIN clause ───────────────────────────────────────────────────────────
	if ctx.isJoin && ctx.joinTable != "" {
		joinTableExpr := ctx.joinTable
		if ctx.joinAlias != "" {
			joinTableExpr += " AS " + ctx.joinAlias
		}
		sql += fmt.Sprintf("\n%s JOIN %s\n  ON %s", ctx.joinType, joinTableExpr, ctx.joinOn)
	}

	// ── WHERE clause ──────────────────────────────────────────────────────────
	if len(ctx.conditions) > 0 {
		sql += "\nWHERE  " + strings.Join(ctx.conditions, "\n   AND ")
	}

	// ── GROUP BY ──────────────────────────────────────────────────────────────
	if len(ctx.groupBy) > 0 && ctx.isAggregate {
		sql += "\nGROUP BY " + strings.Join(ctx.groupBy, ", ")
	}

	// ── ORDER BY ──────────────────────────────────────────────────────────────
	if len(ctx.orderBy) > 0 {
		sql += "\nORDER BY " + strings.Join(ctx.orderBy, ", ")
	}

	// ── LIMIT ─────────────────────────────────────────────────────────────────
	if ctx.limit > 0 {
		sql += fmt.Sprintf("\nLIMIT  %d", ctx.limit)
	}

	sql += ";"
	sb.WriteString(sql + "\n")
	return sb.String()
}

func (g *Generator) walkNodes(nodes []ir.Node, ctx *genCtx, fn *ir.FunctionIR) {
	for _, n := range nodes {
		g.walkNode(n, ctx, fn)
	}
}

func (g *Generator) walkNode(n ir.Node, ctx *genCtx, fn *ir.FunctionIR) {
	switch node := n.(type) {

	case *ir.LoopIR:
		ctx.fromTable = strings.ToLower(node.Scan.SourceType) + "s"
		ctx.alias = node.Scan.Alias
		g.walkNodes(node.Body, ctx, fn)

	case *ir.NestedLoopIR:
		// Outer table
		ctx.fromTable = strings.ToLower(node.Outer.SourceType) + "s"
		ctx.alias = node.Outer.Alias
		// Inner table (join)
		ctx.isJoin = true
		ctx.joinTable = strings.ToLower(node.Inner.SourceType) + "s"
		ctx.joinAlias = node.Inner.Alias
		ctx.joinType = node.JoinType
		// Build ON expression
		ctx.joinOn = fmt.Sprintf("%s %s %s",
			rewriteAlias(node.JoinCond.Left, ctx.alias, ctx.joinAlias),
			node.JoinCond.Op,
			rewriteAlias(node.JoinCond.Right, ctx.alias, ctx.joinAlias),
		)
		g.walkNodes(node.Body, ctx, fn)

	case *ir.FilterIR:
		cond := g.condNodeToSQL(node.Condition, ctx.alias)
		if cond != "" {
			ctx.conditions = append(ctx.conditions, cond)
		}
		g.walkNodes(node.Body, ctx, fn)

	case *ir.AppendIR:
		if ctx.alias != "" && node.Value == ctx.alias {
			ctx.projections = []string{ctx.alias + ".*"}
		}

	case *ir.AccumulateIR:
		ctx.isAggregate = true
		ctx.accumTarget = node.Target
		if node.Field == "1" {
			ctx.aggregates = append(ctx.aggregates, "COUNT(*) AS count")
		} else {
			field := rewriteAlias(node.Field, ctx.alias, ctx.joinAlias)
			field = strings.ToLower(field)
			ctx.aggregates = append(ctx.aggregates, fmt.Sprintf("SUM(%s) AS total", field))
		}

	case *ir.MapAccumulateIR:
		// stats[u.City] += u.Score  → GROUP BY city, SUM(score)
		ctx.isAggregate = true
		groupCol := rewriteAlias(node.KeyExpr, ctx.alias, ctx.joinAlias)
		groupCol = normaliseField(groupCol, ctx.alias)
		valCol := rewriteAlias(node.ValueExpr, ctx.alias, ctx.joinAlias)
		valCol = normaliseField(valCol, ctx.alias)
		ctx.groupBy = appendUnique(ctx.groupBy, groupCol)
		aggLabel := strings.ReplaceAll(strings.ToLower(node.ValueExpr), ".", "_")
		ctx.aggregates = append(ctx.aggregates, fmt.Sprintf("SUM(%s) AS sum_%s", valCol, aggLabel))

	case *ir.AggregationIR:
		ctx.isAggregate = true
		ctx.aggregates = append(ctx.aggregates,
			fmt.Sprintf("%s(%s)", node.Function, node.Field))
		ctx.groupBy = append(ctx.groupBy, node.GroupBy...)

	case *ir.ProjectionIR:
		ctx.projections = append(ctx.projections, node.Fields...)

	case *ir.OrderByIR:
		for _, col := range node.Columns {
			dir := "ASC"
			if col.Desc {
				dir = "DESC"
			}
			ctx.orderBy = append(ctx.orderBy, col.Column+" "+dir)
		}

	case *ir.LimitIR:
		ctx.limit = node.Value
	}
}

// ─── condition → SQL ──────────────────────────────────────────────────────────

func (g *Generator) condNodeToSQL(n ir.Node, alias string) string {
	switch node := n.(type) {
	case *ir.ConditionIR:
		left := rewriteAlias(node.Left, alias, "")
		left = strings.ToLower(left)
		if node.Op == "" {
			return left
		}
		right := node.SQLRight()
		// If right is a field reference (not a literal), lowercase it too
		if !node.IsString && !isNumericLiteral(right) {
			right = strings.ToLower(right)
		}
		return fmt.Sprintf("%s %s %s", left, node.Op, right)

	case *ir.CompoundIR:
		left := g.condNodeToSQL(node.Left, alias)
		right := g.condNodeToSQL(node.Right, alias)
		return fmt.Sprintf("(%s %s %s)", left, node.Op, right)
	}
	return ""
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func rewriteAlias(expr, alias, joinAlias string) string {
	if alias != "" && strings.HasPrefix(expr, alias+".") {
		field := strings.TrimPrefix(expr, alias+".")
		return alias + "." + strings.ToLower(field)
	}
	if joinAlias != "" && strings.HasPrefix(expr, joinAlias+".") {
		field := strings.TrimPrefix(expr, joinAlias+".")
		return joinAlias + "." + strings.ToLower(field)
	}
	return expr
}

func normaliseField(expr, alias string) string {
	if alias != "" && strings.HasPrefix(expr, alias+".") {
		return expr // already aliased
	}
	return strings.ToLower(expr)
}

func appendUnique(slice []string, s string) []string {
	for _, v := range slice {
		if v == s {
			return slice
		}
	}
	return append(slice, s)
}

func isNumericLiteral(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

// ─── Virtual Table / UDF stubs ────────────────────────────────────────────────

func VirtualTableDDL(sd *parser.StructDecl) string {
	return fmt.Sprintf(
		"CREATE VIRTUAL TABLE IF NOT EXISTS %ss USING golite(%s);\n",
		strings.ToLower(sd.Name), strings.ToLower(sd.Name),
	)
}

func UDFDDL(fn *ir.FunctionIR) string {
	return fmt.Sprintf(
		"-- UDF: sqlite3_create_function_v2(db, %q, %d, SQLITE_UTF8, ...)\n",
		strings.ToLower(fn.Name), len(fn.Params),
	)
}
