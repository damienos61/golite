package tests

import (
	"strings"
	"testing"

	"github.com/damienos61/golite/internal/analyzer"
	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/ir"
	"github.com/damienos61/golite/internal/optimizer"
	"github.com/damienos61/golite/internal/parser"
	"github.com/damienos61/golite/internal/sqlitegen"
)

func compile(t *testing.T, src string) string {
	t.Helper()
	d := diag.New("<test>")
	pr, err := parser.ParseSrc(src, d)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		t.Fatalf("analyze: %v / %s", err, d.String())
	}
	b := ir.NewBuilder(ar, d)
	fns, _ := b.Build()
	opt := optimizer.New(d)
	fns = opt.Optimize(fns)
	gen := sqlitegen.New(ar)
	return gen.Generate(fns)
}

func TestSelectStar(t *testing.T) {
	sql := compile(t, `
package main
type User struct { ID int; Name string }
func All(users []User) []User {
	var out []User
	for _, u := range users { out = append(out, u) }
	return out
}`)
	if !strings.Contains(sql, "SELECT") {
		t.Errorf("expected SELECT, got: %s", sql)
	}
	if !strings.Contains(strings.ToUpper(sql), "FROM") {
		t.Errorf("expected FROM, got: %s", sql)
	}
}

func TestWhereNumeric(t *testing.T) {
	sql := compile(t, `
package main
type User struct { ID int; Score float64 }
func HighScore(users []User) []User {
	var out []User
	for _, u := range users {
		if u.Score > 80 { out = append(out, u) }
	}
	return out
}`)
	upper := strings.ToUpper(sql)
	if !strings.Contains(upper, "WHERE") {
		t.Errorf("expected WHERE, got:\n%s", sql)
	}
	if !strings.Contains(sql, "80") {
		t.Errorf("expected threshold 80 in WHERE clause, got:\n%s", sql)
	}
}

func TestWhereStringLiteral(t *testing.T) {
	sql := compile(t, `
package main
type User struct { ID int; Region string }
func EU(users []User) []User {
	var out []User
	for _, u := range users {
		if u.Region == "EU" { out = append(out, u) }
	}
	return out
}`)
	if !strings.Contains(sql, "'EU'") {
		t.Errorf("expected single-quoted 'EU' in SQL, got:\n%s", sql)
	}
}

func TestWhereNotEqual(t *testing.T) {
	sql := compile(t, `
package main
type User struct { ID int; Region string }
func NotEU(users []User) []User {
	var out []User
	for _, u := range users {
		if u.Region != "EU" { out = append(out, u) }
	}
	return out
}`)
	if !strings.Contains(sql, "<>") {
		t.Errorf("expected <> for != operator, got:\n%s", sql)
	}
}

func TestJoinSQL(t *testing.T) {
	sql := compile(t, `
package main
type User struct { ID int; Name string }
type Order struct { ID int; UserID int; Amount float64 }
func UserOrders(users []User, orders []Order) []User {
	var out []User
	for _, u := range users {
		for _, o := range orders {
			if u.ID == o.UserID { out = append(out, u) }
		}
	}
	return out
}`)
	upper := strings.ToUpper(sql)
	if !strings.Contains(upper, "JOIN") {
		t.Errorf("expected JOIN, got:\n%s", sql)
	}
	if !strings.Contains(upper, " ON ") {
		t.Errorf("expected ON clause, got:\n%s", sql)
	}
}

func TestGroupBySQL(t *testing.T) {
	sql := compile(t, `
package main
type Sale struct { ID int; Region string; Amount float64 }
func ByRegion(sales []Sale) map[string]float64 {
	m := map[string]float64{}
	for _, s := range sales {
		m[s.Region] += s.Amount
	}
	return m
}`)
	upper := strings.ToUpper(sql)
	if !strings.Contains(upper, "GROUP BY") {
		t.Errorf("expected GROUP BY, got:\n%s", sql)
	}
	if !strings.Contains(upper, "SUM(") {
		t.Errorf("expected SUM(), got:\n%s", sql)
	}
}

func TestSumAccumulation(t *testing.T) {
	sql := compile(t, `
package main
type Sale struct { ID int; Amount float64 }
func Total(sales []Sale) float64 {
	total := 0.0
	for _, s := range sales { total += s.Amount }
	return total
}`)
	if !strings.Contains(strings.ToUpper(sql), "SUM(") {
		t.Errorf("expected SUM(), got:\n%s", sql)
	}
}

func TestCountIncrement(t *testing.T) {
	sql := compile(t, `
package main
type User struct { ID int }
func Count(users []User) int {
	n := 0
	for range users { n++ }
	return n
}`)
	if !strings.Contains(strings.ToUpper(sql), "COUNT(") {
		t.Errorf("expected COUNT(), got:\n%s", sql)
	}
}

func TestAndCondition(t *testing.T) {
	sql := compile(t, `
package main
type User struct { ID int; Score float64; Age int }
func Active(users []User) []User {
	var out []User
	for _, u := range users {
		if u.Score > 80 && u.Age >= 18 { out = append(out, u) }
	}
	return out
}`)
	upper := strings.ToUpper(sql)
	if !strings.Contains(upper, "AND") {
		t.Errorf("expected AND, got:\n%s", sql)
	}
}

func TestCreateTable(t *testing.T) {
	sql := compile(t, `
package main
type Product struct { ID int; Name string; Price float64 }
func All(products []Product) []Product {
	var out []Product
	for _, p := range products { out = append(out, p) }
	return out
}`)
	upper := strings.ToUpper(sql)
	if !strings.Contains(upper, "CREATE TABLE") {
		t.Errorf("expected CREATE TABLE, got:\n%s", sql)
	}
	if !strings.Contains(upper, "INTEGER") {
		t.Errorf("expected INTEGER column type, got:\n%s", sql)
	}
	if !strings.Contains(upper, "REAL") {
		t.Errorf("expected REAL column type for float64, got:\n%s", sql)
	}
}
