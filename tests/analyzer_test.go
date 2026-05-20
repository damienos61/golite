package tests

import (
	"testing"

	"github.com/damienos61/golite/internal/analyzer"
	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/parser"
)

func TestAnalyzerRejectsGoroutines(t *testing.T) {
	src := `
package main

func BadFunc() {
	go func() {}()
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSource(src, d)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}

	an := analyzer.New(pr, d)
	_, _ = an.Analyze()

	if !d.HasErrors() {
		t.Error("expected analyzer to report error for goroutine usage")
	}
}

func TestAnalyzerAcceptsValidSubset(t *testing.T) {
	src := `
package main

type Item struct {
	ID    int
	Value float64
}

func FilterItems(items []Item) []Item {
	var out []Item
	for _, it := range items {
		if it.Value > 10 {
			out = append(out, it)
		}
	}
	return out
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSource(src, d)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}

	an := analyzer.New(pr, d)
	_, err = an.Analyze()
	if err != nil {
		t.Fatalf("unexpected analysis error: %v", err)
	}
	if d.HasErrors() {
		t.Errorf("expected no errors for valid GoLite source, got %d", d.ErrorCount())
	}
}

func TestAnalyzerBuildsStructMap(t *testing.T) {
	src := `
package main

type Widget struct {
	ID    int
	Color string
}

func GetWidgets(widgets []Widget) []Widget {
	var out []Widget
	for _, w := range widgets {
		if w.ID > 0 {
			out = append(out, w)
		}
	}
	return out
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSource(src, d)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}

	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatalf("analysis error: %v", err)
	}

	if _, ok := ar.StructMap["Widget"]; !ok {
		t.Error("expected Widget in struct map")
	}
}
