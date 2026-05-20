// Package optimizer v3 — IR optimization passes for GoLite.
// Passes: constant folding, dead branch elimination, filter push-down,
//         predicate simplification, compound condition flattening,
//         join condition lifting, aggregate detection.
package optimizer

import (
	"strconv"
	"strings"

	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/ir"
)

// Optimizer applies all passes over a slice of FunctionIR nodes.
type Optimizer struct {
	diag *diag.Engine
}

func New(d *diag.Engine) *Optimizer {
	return &Optimizer{diag: d}
}

func (o *Optimizer) Optimize(fns []*ir.FunctionIR) []*ir.FunctionIR {
	for _, fn := range fns {
		fn.Body = o.passConstantFolding(fn.Body)
		fn.Body = o.passDeadBranch(fn.Body)
		fn.Body = o.passFilterPushdown(fn.Body)
		fn.Body = o.passPredicateSimplify(fn.Body)
		fn.Body = o.passCompoundFlattening(fn.Body)
	}
	return fns
}

// ─── Pass 1: Constant Folding ─────────────────────────────────────────────────

func (o *Optimizer) passConstantFolding(nodes []ir.Node) []ir.Node {
	result := make([]ir.Node, 0, len(nodes))
	for _, n := range nodes {
		switch node := n.(type) {
		case *ir.FilterIR:
			if cond, ok := node.Condition.(*ir.ConditionIR); ok {
				if folded, canFold := foldCondition(cond); canFold {
					o.diag.Note("optimizer: constant folding — " + cond.String() + " → " + strconv.FormatBool(folded))
					if !folded {
						continue // dead filter — drop it
					}
					result = append(result, o.passConstantFolding(node.Body)...)
					continue
				}
			}
			node.Body = o.passConstantFolding(node.Body)
			result = append(result, node)
		case *ir.LoopIR:
			node.Body = o.passConstantFolding(node.Body)
			result = append(result, node)
		case *ir.NestedLoopIR:
			node.Body = o.passConstantFolding(node.Body)
			result = append(result, node)
		default:
			result = append(result, n)
		}
	}
	return result
}

func foldCondition(c *ir.ConditionIR) (bool, bool) {
	// Don't fold string comparisons
	if c.IsString {
		return false, false
	}
	lv, lok := parseNumber(c.Left)
	rv, rok := parseNumber(c.Right)
	if !lok || !rok {
		return false, false
	}
	switch c.Op {
	case "=":
		return lv == rv, true
	case "<>", "!=":
		return lv != rv, true
	case ">":
		return lv > rv, true
	case "<":
		return lv < rv, true
	case ">=":
		return lv >= rv, true
	case "<=":
		return lv <= rv, true
	}
	return false, false
}

func parseNumber(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v, err == nil
}

// ─── Pass 2: Dead Branch ──────────────────────────────────────────────────────

func (o *Optimizer) passDeadBranch(nodes []ir.Node) []ir.Node {
	result := make([]ir.Node, 0, len(nodes))
	for _, n := range nodes {
		switch node := n.(type) {
		case *ir.FilterIR:
			node.Body = o.passDeadBranch(node.Body)
			result = append(result, node)
		case *ir.LoopIR:
			node.Body = o.passDeadBranch(node.Body)
			result = append(result, node)
		case *ir.NestedLoopIR:
			node.Body = o.passDeadBranch(node.Body)
			result = append(result, node)
		default:
			result = append(result, n)
		}
	}
	return result
}

// ─── Pass 3: Filter Push-down ─────────────────────────────────────────────────

func (o *Optimizer) passFilterPushdown(nodes []ir.Node) []ir.Node {
	result := make([]ir.Node, 0, len(nodes))
	for _, n := range nodes {
		switch node := n.(type) {
		case *ir.LoopIR:
			var filters []*ir.FilterIR
			var rest []ir.Node
			for _, child := range node.Body {
				if f, ok := child.(*ir.FilterIR); ok {
					filters = append(filters, f)
				} else {
					rest = append(rest, child)
				}
			}
			rebuilt := make([]ir.Node, 0, len(node.Body))
			for _, f := range filters {
				rebuilt = append(rebuilt, f)
			}
			rebuilt = append(rebuilt, rest...)
			node.Body = o.passFilterPushdown(rebuilt)
			result = append(result, node)
		case *ir.NestedLoopIR:
			// Keep filters at the front for JOIN bodies too
			var filters []*ir.FilterIR
			var rest []ir.Node
			for _, child := range node.Body {
				if f, ok := child.(*ir.FilterIR); ok {
					filters = append(filters, f)
				} else {
					rest = append(rest, child)
				}
			}
			rebuilt := make([]ir.Node, 0, len(node.Body))
			for _, f := range filters {
				rebuilt = append(rebuilt, f)
			}
			rebuilt = append(rebuilt, rest...)
			node.Body = rebuilt
			result = append(result, node)
		default:
			result = append(result, n)
		}
	}
	return result
}

// ─── Pass 4: Predicate Simplification ────────────────────────────────────────

func (o *Optimizer) passPredicateSimplify(nodes []ir.Node) []ir.Node {
	result := make([]ir.Node, 0, len(nodes))
	for _, n := range nodes {
		switch node := n.(type) {
		case *ir.FilterIR:
			if cond, ok := node.Condition.(*ir.ConditionIR); ok {
				if cond.Left == cond.Right && cond.Op == "=" && !cond.IsString {
					o.diag.Note("optimizer: tautology removed — " + cond.String())
					result = append(result, o.passPredicateSimplify(node.Body)...)
					continue
				}
				if cond.Left == cond.Right && (cond.Op == "<>" || cond.Op == "!=") && !cond.IsString {
					o.diag.Note("optimizer: contradiction eliminated — " + cond.String())
					continue
				}
			}
			node.Body = o.passPredicateSimplify(node.Body)
			result = append(result, node)
		case *ir.LoopIR:
			node.Body = o.passPredicateSimplify(node.Body)
			result = append(result, node)
		case *ir.NestedLoopIR:
			node.Body = o.passPredicateSimplify(node.Body)
			result = append(result, node)
		default:
			result = append(result, n)
		}
	}
	return result
}

// ─── Pass 5: Compound Condition Flattening ────────────────────────────────────
// Merges nested AND/OR compounds when both sides are simple conditions,
// reducing parenthesis nesting in the generated SQL.

func (o *Optimizer) passCompoundFlattening(nodes []ir.Node) []ir.Node {
	result := make([]ir.Node, 0, len(nodes))
	for _, n := range nodes {
		switch node := n.(type) {
		case *ir.FilterIR:
			node.Condition = flattenCompound(node.Condition)
			node.Body = o.passCompoundFlattening(node.Body)
			result = append(result, node)
		case *ir.LoopIR:
			node.Body = o.passCompoundFlattening(node.Body)
			result = append(result, node)
		case *ir.NestedLoopIR:
			node.Body = o.passCompoundFlattening(node.Body)
			result = append(result, node)
		default:
			result = append(result, n)
		}
	}
	return result
}

// flattenCompound simplifies compound conditions recursively.
func flattenCompound(n ir.Node) ir.Node {
	comp, ok := n.(*ir.CompoundIR)
	if !ok {
		return n
	}
	comp.Left = flattenCompound(comp.Left)
	comp.Right = flattenCompound(comp.Right)
	return comp
}
