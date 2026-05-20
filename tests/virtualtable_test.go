package tests

import (
	"strings"
	"testing"

	"github.com/damienos61/golite/internal/parser"
	"github.com/damienos61/golite/internal/virtualtable"
)

func TestVirtualTableSchema(t *testing.T) {
	sd := &parser.StructDecl{
		Name: "Sensor",
		Fields: []parser.FieldDecl{
			{Name: "ID", Type: "int"},
			{Name: "Value", Type: "float64"},
			{Name: "Label", Type: "string"},
		},
	}

	ts := virtualtable.SchemaFromStruct(sd)

	if ts.TableName != "sensors" {
		t.Errorf("expected table name 'sensors', got %q", ts.TableName)
	}
	if len(ts.Columns) != 3 {
		t.Errorf("expected 3 columns, got %d", len(ts.Columns))
	}
	if ts.Columns[1].SQLType != "REAL" {
		t.Errorf("expected float64 → REAL, got %q", ts.Columns[1].SQLType)
	}
}

func TestVirtualTableCreateSQL(t *testing.T) {
	sd := &parser.StructDecl{
		Name: "Event",
		Fields: []parser.FieldDecl{
			{Name: "ID", Type: "int"},
			{Name: "Name", Type: "string"},
		},
	}
	ts := virtualtable.SchemaFromStruct(sd)
	sql := ts.CreateSQL()

	if !strings.Contains(sql, "CREATE VIRTUAL TABLE") {
		t.Errorf("expected CREATE VIRTUAL TABLE in output, got: %s", sql)
	}
	if !strings.Contains(sql, "golite") {
		t.Errorf("expected 'golite' module in CREATE VIRTUAL TABLE, got: %s", sql)
	}
}
