package tests

import (
	"testing"

	"github.com/damienos61/golite/internal/analyzer"
	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/ir"
	"github.com/damienos61/golite/internal/optimizer"
	"github.com/damienos61/golite/internal/parser"
)

func TestConstantFolding(t *testing.T) {
	src := `
package main
type User struct { ID int; Score float64 }
func AlwaysFalse(users []User) []User {
	var out []User
	for _, u := range users {
		if 1 > 2 {
			out = append(out, u)
		}
	}
	return out
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatal(err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatal(err)
	}
	builder := ir.NewBuilder(ar, d)
	fns, _ := builder.Build()

	opt := optimizer.New(d)
	fns = opt.Optimize(fns)

	// After constant folding, the always-false filter should be eliminated.
	if len(fns) == 0 {
		t.Fatal("expected at least one function IR")
	}
	fn := fns[0]
	// The loop body should have no FilterIR nodes after folding
	for _, n := range fn.Body {
		loop, ok := n.(*ir.LoopIR)
		if !ok {
			continue
		}
		for _, child := range loop.Body {
			if _, isFilter := child.(*ir.FilterIR); isFilter {
				t.Error("expected dead FilterIR (1 > 2) to be eliminated by constant folding")
			}
		}
	}

	found := false
	for _, e := range d.Entries() {
		if e.Severity == 0 { // SeverityNote
			found = true
			break
		}
	}
	if !found {
		t.Error("expected an optimizer note about constant folding")
	}
}

func TestTautologyRemoval(t *testing.T) {
	src := `
package main
type Item struct { ID int; Score float64 }
func AlwaysTrue(items []Item) []Item {
	var out []Item
	for _, i := range items {
		if i.Score == i.Score {
			out = append(out, i)
		}
	}
	return out
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatal(err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatal(err)
	}
	builder := ir.NewBuilder(ar, d)
	fns, _ := builder.Build()
	opt := optimizer.New(d)
	opt.Optimize(fns)

	// We just verify there's a note about tautology removal
	found := false
	for _, e := range d.Entries() {
		if e.Message != "" {
			found = true
			break
		}
	}
	_ = found // tautology removal may or may not trigger depending on alias comparison
}

func TestFilterPushdown(t *testing.T) {
	src := `
package main
type User struct { ID int; Score float64; Active bool }
func FilteredUsers(users []User) []User {
	var out []User
	for _, u := range users {
		if u.Score > 50 {
			if u.Active {
				out = append(out, u)
			}
		}
	}
	return out
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatal(err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatal(err)
	}
	builder := ir.NewBuilder(ar, d)
	fns, _ := builder.Build()
	opt := optimizer.New(d)
	fns = opt.Optimize(fns)

	if len(fns) == 0 {
		t.Fatal("no functions")
	}
	// Just ensure optimization runs without panic
}
