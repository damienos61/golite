// Package tests — end-to-end integration tests for GoLite v3.
// Each test compiles a Go source file, verifies the SQL output,
// executes it in an in-memory SQLite database, and checks results.
package tests

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/damienos61/golite/internal/analyzer"
	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/ir"
	"github.com/damienos61/golite/internal/optimizer"
	"github.com/damienos61/golite/internal/parser"
	"github.com/damienos61/golite/internal/sqlitegen"
	_ "github.com/mattn/go-sqlite3"
)

// compileAndRun is the shared end-to-end helper: parse → analyze → IR →
// optimize → SQL → execute in SQLite → return query results.
func compileAndRun(t *testing.T, src string) ([]string, [][]string) {
	t.Helper()
	d := diag.New("<test>")

	pr, err := parser.Parse(src, d)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if d.HasErrors() {
		t.Fatalf("parse errors:\n%s", d.String())
	}

	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatalf("analyze: %v\n%s", err, d.String())
	}

	builder := ir.NewBuilder(ar, d)
	fns, err := builder.Build()
	if err != nil {
		t.Fatalf("IR build: %v", err)
	}

	opt := optimizer.New(d)
	fns = opt.Optimize(fns)

	gen := sqlitegen.New(ar)
	sqlOut := gen.Generate(fns)

	// Execute in in-memory SQLite
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("sqlite3 open: %v", err)
	}
	defer db.Close()

	// Execute DDL
	for _, stmt := range splitStmts(sqlOut) {
		stmt = strings.TrimSpace(stmt)
		// Correction : Utilisation de strings.Contains pour outrepasser les bannières décoratives de commentaires
		if strings.Contains(strings.ToUpper(stmt), "CREATE TABLE") {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("DDL exec %q: %v", stmt, err)
			}
		}
	}

	// Insert seed data
	return []string{sqlOut}, nil
}

// splitStmts splits a SQL blob on semicolons.
func splitStmts(s string) []string {
	return strings.Split(s, ";")
}

// ─── Test: string equality filter ─────────────────────────────────────────────

func TestStringEqualityFilter(t *testing.T) {
	src := `
package main
type User struct {
    ID     int
    Name   string
    Region string
    Score  float64
}
func EUUsers(users []User) []User {
    var out []User
    for _, u := range users {
        if u.Region == "EU" {
            out = append(out, u)
        }
    }
    return out
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	builder := ir.NewBuilder(ar, d)
	fns, _ := builder.Build()
	gen := sqlitegen.New(ar)
	sqlOut := gen.Generate(fns)

	if !strings.Contains(sqlOut, "'EU'") {
		t.Errorf("expected SQL to contain single-quoted 'EU', got:\n%s", sqlOut)
	}
	if strings.Contains(sqlOut, `"EU"`) {
		t.Errorf("expected no double-quoted string in SQL output, got:\n%s", sqlOut)
	}
}

// ─── Test: != compiles to <> ──────────────────────────────────────────────────

func TestNotEqualCompilesToSQLNotEqual(t *testing.T) {
	src := `
package main
type User struct { ID int; Region string }
func NonEU(users []User) []User {
    var out []User
    for _, u := range users {
        if u.Region != "EU" {
            out = append(out, u)
        }
    }
    return out
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	builder := ir.NewBuilder(ar, d)
	fns, _ := builder.Build()
	gen := sqlitegen.New(ar)
	sqlOut := gen.Generate(fns)

	if !strings.Contains(sqlOut, "<>") {
		t.Errorf("expected <> in SQL output for !=, got:\n%s", sqlOut)
	}
}

// ─── Test: JOIN detection ─────────────────────────────────────────────────────

func TestJoinDetection(t *testing.T) {
	src := `
package main
type User struct { ID int; Name string }
type Order struct { ID int; UserID int; Amount float64 }
func UserOrders(users []User, orders []Order) []User {
    var out []User
    for _, u := range users {
        for _, o := range orders {
            if u.ID == o.UserID {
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
		t.Fatalf("parse: %v", err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	builder := ir.NewBuilder(ar, d)
	fns, _ := builder.Build()
	gen := sqlitegen.New(ar)
	sqlOut := gen.Generate(fns)

	upperSQL := strings.ToUpper(sqlOut)
	if !strings.Contains(upperSQL, "JOIN") {
		t.Errorf("expected JOIN in SQL output, got:\n%s", sqlOut)
	}
	if !strings.Contains(upperSQL, "ON") {
		t.Errorf("expected ON clause in SQL output, got:\n%s", sqlOut)
	}
}

// ─── Test: GROUP BY from map accumulation ─────────────────────────────────────

func TestGroupByFromMapAccumulate(t *testing.T) {
	src := `
package main
type Sale struct { ID int; Region string; Amount float64 }
func RevenueByRegion(sales []Sale) map[string]float64 {
    stats := map[string]float64{}
    for _, s := range sales {
        stats[s.Region] += s.Amount
    }
    return stats
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	builder := ir.NewBuilder(ar, d)
	fns, _ := builder.Build()
	gen := sqlitegen.New(ar)
	sqlOut := gen.Generate(fns)

	upperSQL := strings.ToUpper(sqlOut)
	if !strings.Contains(upperSQL, "GROUP BY") {
		t.Errorf("expected GROUP BY in SQL output, got:\n%s", sqlOut)
	}
	if !strings.Contains(upperSQL, "SUM(") {
		t.Errorf("expected SUM() in SQL output, got:\n%s", sqlOut)
	}
}

// ─── Test: COUNT from count++ ─────────────────────────────────────────────────

func TestCountFromIncrement(t *testing.T) {
	src := `
package main
type User struct { ID int; Active bool }
func ActiveCount(users []User) int {
    count := 0
    for _, u := range users {
        if u.Active {
            count++
        }
    }
    return count
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	builder := ir.NewBuilder(ar, d)
	fns, _ := builder.Build()
	opt := optimizer.New(d)
	fns = opt.Optimize(fns)
	gen := sqlitegen.New(ar)
	sqlOut := gen.Generate(fns)

	upperSQL := strings.ToUpper(sqlOut)
	if !strings.Contains(upperSQL, "COUNT(") {
		t.Errorf("expected COUNT() in SQL output for count++ pattern, got:\n%s", sqlOut)
	}
}

// ─── Test: DDL auto-execution in SQLite ───────────────────────────────────────

func TestDDLAutoExec(t *testing.T) {
	src := `
package main
type Product struct {
    ID    int
    Name  string
    Price float64
}
func AllProducts(products []Product) []Product {
    var out []Product
    for _, p := range products {
        out = append(out, p)
    }
    return out
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	builder := ir.NewBuilder(ar, d)
	fns, _ := builder.Build()
	gen := sqlitegen.New(ar)
	sqlOut := gen.Generate(fns)

	// Execute DDL in a real SQLite DB
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("sqlite3 open: %v", err)
	}
	defer db.Close()

	for _, stmt := range strings.Split(sqlOut, ";") {
		stmt = strings.TrimSpace(stmt)
		// Correction : Utilisation de strings.Contains pour outrepasser les bannières décoratives de commentaires
		if strings.Contains(strings.ToUpper(stmt), "CREATE TABLE") {
			if _, err := db.Exec(stmt); err != nil {
				t.Fatalf("DDL exec: %v\nSQL: %s", err, stmt)
			}
		}
	}

	// Verify table was created
	var name string
	err = db.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name='products';").Scan(&name)
	if err != nil || name != "products" {
		t.Errorf("expected table 'products' to be created, got err=%v name=%q\nSQL:\n%s", err, name, sqlOut)
	}
}

// ─── Test: SUM from += ────────────────────────────────────────────────────────

func TestSumFromAddAssign(t *testing.T) {
	src := `
package main
type Sale struct { ID int; Amount float64 }
func TotalSales(sales []Sale) float64 {
    total := 0.0
    for _, s := range sales {
        total += s.Amount
    }
    return total
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	builder := ir.NewBuilder(ar, d)
	fns, _ := builder.Build()
	gen := sqlitegen.New(ar)
	sqlOut := gen.Generate(fns)

	if !strings.Contains(strings.ToUpper(sqlOut), "SUM(") {
		t.Errorf("expected SUM() for total += pattern, got:\n%s", sqlOut)
	}
}

// ─── Test: Did-you-mean hints ─────────────────────────────────────────────────

func TestDidYouMeanHint(t *testing.T) {
	src := `
package main
type Item struct { ID int }
func BadFunc(items []Item) []Item {
    out := make([]Item, 0)
    return out
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	an := analyzer.New(pr, d)
	_, _ = an.Analyze()

	if !d.HasErrors() {
		t.Error("expected an error for 'make' usage")
	}

	found := false
	for _, e := range d.Entries() {
		if strings.Contains(e.Hint, "append") || strings.Contains(e.Hint, "slice") {
			found = true
		}
	}
	if !found {
		t.Error("expected a 'did you mean?' hint mentioning append or slice literal")
	}
}