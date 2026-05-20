package tests

import (
	"testing"

	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/parser"
)

const simpleSource = `
package main

type User struct {
	ID   int
	Name string
}

func ActiveUsers(users []User) []User {
	var out []User
	for _, u := range users {
		if u.ID > 100 {
			out = append(out, u)
		}
	}
	return out
}
`

func TestParseStruct(t *testing.T) {
	d := diag.New("<test>")
	pr, err := parser.ParseSource(simpleSource, d)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if len(pr.Structs) != 1 {
		t.Fatalf("expected 1 struct, got %d", len(pr.Structs))
	}
	s := pr.Structs[0]
	if s.Name != "User" {
		t.Errorf("expected struct name User, got %q", s.Name)
	}
	if len(s.Fields) != 2 {
		t.Errorf("expected 2 fields, got %d", len(s.Fields))
	}
}

func TestParseFunction(t *testing.T) {
	d := diag.New("<test>")
	pr, err := parser.ParseSource(simpleSource, d)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if len(pr.Functions) != 1 {
		t.Fatalf("expected 1 function, got %d", len(pr.Functions))
	}
	fn := pr.Functions[0]
	if fn.Name != "ActiveUsers" {
		t.Errorf("expected function name ActiveUsers, got %q", fn.Name)
	}
	if len(fn.Params) != 1 {
		t.Errorf("expected 1 param, got %d", len(fn.Params))
	}
	if fn.Params[0].Type != "[]User" {
		t.Errorf("expected param type []User, got %q", fn.Params[0].Type)
	}
}

func TestParseFieldTypes(t *testing.T) {
	src := `
package main
type Product struct {
	ID    int
	Price float64
	Name  string
	Stock int32
}
`
	d := diag.New("<test>")
	pr, err := parser.ParseSource(src, d)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(pr.Structs) != 1 {
		t.Fatalf("expected 1 struct, got %d", len(pr.Structs))
	}

	fields := map[string]string{}
	for _, f := range pr.Structs[0].Fields {
		fields[f.Name] = f.Type
	}

	cases := map[string]string{
		"ID":    "int",
		"Price": "float64",
		"Name":  "string",
		"Stock": "int32",
	}
	for name, wantType := range cases {
		if got := fields[name]; got != wantType {
			t.Errorf("field %s: expected type %q, got %q", name, wantType, got)
		}
	}
}
