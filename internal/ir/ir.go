// Package ir defines the GoLite Intermediate Representation (IR) v3.
// New in v3: JOIN detection, MAP accumulation (GROUP BY), string literals,
//            multi-file support, NestedLoopIR for join pattern matching.
package ir

import (
	"fmt"
	"strings"
)

// Node is the base interface for all IR nodes.
type Node interface {
	Kind() NodeKind
	String() string
}

// NodeKind discriminates IR nodes.
type NodeKind int

const (
	KindFunction    NodeKind = iota
	KindScan
	KindFilter
	KindProjection
	KindAggregation
	KindReturn
	KindCondition
	KindCompound   // AND / OR of two conditions
	KindLoop
	KindNestedLoop // JOIN pattern: two nested loops with equality condition
	KindAppend
	KindLiteral
	KindFieldAccess
	KindOrderBy
	KindLimit
	KindAccumulate    // numeric accumulation → SUM/COUNT
	KindMapAccumulate // map[key] += val → GROUP BY + SUM
)

func (k NodeKind) String() string {
	names := [...]string{
		"Function", "Scan", "Filter", "Projection",
		"Aggregation", "Return", "Condition", "Compound",
		"Loop", "NestedLoop", "Append", "Literal", "FieldAccess",
		"OrderBy", "Limit", "Accumulate", "MapAccumulate",
	}
	if int(k) < len(names) {
		return names[k]
	}
	return "Unknown"
}

// ─── FunctionIR ───────────────────────────────────────────────────────────────

type FunctionIR struct {
	Name    string
	Params  []ParamIR
	Results []string
	Body    []Node
}

type ParamIR struct{ Name, Type string }

func (n *FunctionIR) Kind() NodeKind { return KindFunction }
func (n *FunctionIR) String() string {
	var sb strings.Builder
	params := make([]string, len(n.Params))
	for i, p := range n.Params {
		params[i] = p.Name + " " + p.Type
	}
	fmt.Fprintf(&sb, "Function(%s, params=[%s])\n", n.Name, strings.Join(params, ", "))
	for _, child := range n.Body {
		for _, line := range strings.Split(child.String(), "\n") {
			if line != "" {
				fmt.Fprintf(&sb, "  %s\n", line)
			}
		}
	}
	return sb.String()
}

// ─── ScanIR ───────────────────────────────────────────────────────────────────

type ScanIR struct {
	Source     string
	SourceType string
	Alias      string
}

func (n *ScanIR) Kind() NodeKind { return KindScan }
func (n *ScanIR) String() string {
	return fmt.Sprintf("Scan(%s AS %s [type=%s])", n.Source, n.Alias, n.SourceType)
}

// ─── LoopIR ───────────────────────────────────────────────────────────────────

type LoopIR struct {
	Scan *ScanIR
	Body []Node
}

func (n *LoopIR) Kind() NodeKind { return KindLoop }
func (n *LoopIR) String() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Loop(\n  %s\n", n.Scan)
	for _, child := range n.Body {
		for _, line := range strings.Split(child.String(), "\n") {
			if line != "" {
				fmt.Fprintf(&sb, "  %s\n", line)
			}
		}
	}
	sb.WriteString(")")
	return sb.String()
}

// ─── NestedLoopIR — JOIN pattern ──────────────────────────────────────────────

// NestedLoopIR is emitted when the builder detects two nested for-range loops
// with an equality condition linking their keys.  This compiles to a SQL JOIN.
type NestedLoopIR struct {
	Outer    *ScanIR
	Inner    *ScanIR
	JoinCond *ConditionIR // the equality that links both tables
	JoinType string       // "INNER", "LEFT", "CROSS"
	Body     []Node
}

func (n *NestedLoopIR) Kind() NodeKind { return KindNestedLoop }
func (n *NestedLoopIR) String() string {
	return fmt.Sprintf("NestedLoop(%s JOIN %s ON %s %s)", n.Outer, n.Inner, n.JoinType, n.JoinCond)
}

// ─── FilterIR ─────────────────────────────────────────────────────────────────

type FilterIR struct {
	Condition Node // ConditionIR or CompoundIR
	Body      []Node
}

func (n *FilterIR) Kind() NodeKind { return KindFilter }
func (n *FilterIR) String() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Filter(%s)\n", n.Condition)
	for _, child := range n.Body {
		for _, line := range strings.Split(child.String(), "\n") {
			if line != "" {
				fmt.Fprintf(&sb, "  %s\n", line)
			}
		}
	}
	return sb.String()
}

// ─── ConditionIR ──────────────────────────────────────────────────────────────

type ConditionIR struct {
	Left     string
	Op       string
	Right    string
	IsString bool // true when Right is a string literal → wrap in single-quotes
}

func (n *ConditionIR) Kind() NodeKind { return KindCondition }
func (n *ConditionIR) String() string {
	if n.Op == "" {
		return fmt.Sprintf("Condition(%s)", n.Left)
	}
	right := n.Right
	if n.IsString {
		right = "'" + right + "'"
	}
	return fmt.Sprintf("Condition(%s %s %s)", n.Left, n.Op, right)
}

// SQLRight returns the right-hand side ready for SQL embedding.
func (n *ConditionIR) SQLRight() string {
	if n.IsString {
		escaped := strings.ReplaceAll(n.Right, "'", "''")
		return "'" + escaped + "'"
	}
	return n.Right
}

// ─── CompoundIR ───────────────────────────────────────────────────────────────

type CompoundIR struct {
	Op    string // "AND" or "OR"
	Left  Node
	Right Node
}

func (n *CompoundIR) Kind() NodeKind { return KindCompound }
func (n *CompoundIR) String() string {
	return fmt.Sprintf("Compound(%s %s %s)", n.Left, n.Op, n.Right)
}

// ─── AppendIR ─────────────────────────────────────────────────────────────────

type AppendIR struct {
	Target string
	Value  string
}

func (n *AppendIR) Kind() NodeKind { return KindAppend }
func (n *AppendIR) String() string {
	return fmt.Sprintf("Append(%s <- %s)", n.Target, n.Value)
}

// ─── ReturnIR ─────────────────────────────────────────────────────────────────

type ReturnIR struct{ Value string }

func (n *ReturnIR) Kind() NodeKind { return KindReturn }
func (n *ReturnIR) String() string  { return fmt.Sprintf("Return(%s)", n.Value) }

// ─── ProjectionIR ─────────────────────────────────────────────────────────────

type ProjectionIR struct{ Fields []string }

func (n *ProjectionIR) Kind() NodeKind { return KindProjection }
func (n *ProjectionIR) String() string {
	return fmt.Sprintf("Projection([%s])", strings.Join(n.Fields, ", "))
}

// ─── AggregationIR ────────────────────────────────────────────────────────────

type AggregationIR struct {
	Function string
	Field    string
	GroupBy  []string
}

func (n *AggregationIR) Kind() NodeKind { return KindAggregation }
func (n *AggregationIR) String() string {
	gb := ""
	if len(n.GroupBy) > 0 {
		gb = fmt.Sprintf(", groupBy=[%s]", strings.Join(n.GroupBy, ", "))
	}
	return fmt.Sprintf("Aggregation(%s(%s)%s)", n.Function, n.Field, gb)
}

// ─── AccumulateIR ─────────────────────────────────────────────────────────────

type AccumulateIR struct {
	Target    string
	Field     string
	Operation string
}

func (n *AccumulateIR) Kind() NodeKind { return KindAccumulate }
func (n *AccumulateIR) String() string {
	return fmt.Sprintf("Accumulate(%s %s= %s)", n.Target, n.Operation, n.Field)
}

// ─── MapAccumulateIR — GROUP BY + SUM pattern ─────────────────────────────────

// MapAccumulateIR is emitted when the builder detects: stats[u.City] += u.Score
// GoLite compiles this to: SELECT city, SUM(score) FROM ... GROUP BY city
type MapAccumulateIR struct {
	MapVar    string
	KeyExpr   string
	ValueExpr string
	Operation string // "+=" or "-="
}

func (n *MapAccumulateIR) Kind() NodeKind { return KindMapAccumulate }
func (n *MapAccumulateIR) String() string {
	return fmt.Sprintf("MapAccumulate(%s[%s] %s= %s)", n.MapVar, n.KeyExpr, n.Operation, n.ValueExpr)
}

// ─── OrderByIR ────────────────────────────────────────────────────────────────

type OrderByIR struct {
	Columns []OrderByCol
}

type OrderByCol struct {
	Column string
	Desc   bool
}

func (n *OrderByIR) Kind() NodeKind { return KindOrderBy }
func (n *OrderByIR) String() string {
	cols := make([]string, len(n.Columns))
	for i, c := range n.Columns {
		dir := "ASC"
		if c.Desc {
			dir = "DESC"
		}
		cols[i] = c.Column + " " + dir
	}
	return fmt.Sprintf("OrderBy([%s])", strings.Join(cols, ", "))
}

// ─── LimitIR ──────────────────────────────────────────────────────────────────

type LimitIR struct{ Value int }

func (n *LimitIR) Kind() NodeKind { return KindLimit }
func (n *LimitIR) String() string  { return fmt.Sprintf("Limit(%d)", n.Value) }

// ─── LiteralIR ────────────────────────────────────────────────────────────────

type LiteralIR struct{ Value, LType string }

func (n *LiteralIR) Kind() NodeKind { return KindLiteral }
func (n *LiteralIR) String() string  { return fmt.Sprintf("Literal(%s:%s)", n.Value, n.LType) }

// ─── FieldAccessIR ────────────────────────────────────────────────────────────

type FieldAccessIR struct{ Receiver, Field string }

func (n *FieldAccessIR) Kind() NodeKind { return KindFieldAccess }
func (n *FieldAccessIR) String() string {
	return fmt.Sprintf("FieldAccess(%s.%s)", n.Receiver, n.Field)
}
