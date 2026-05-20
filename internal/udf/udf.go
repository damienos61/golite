// Package udf provides the runtime bridge that registers GoLite-compiled
// functions as SQLite User-Defined Functions (UDFs) using the go-sqlite3
// CGo extension API.
//
// Usage:
//
//	db, _ := sql.Open("sqlite3", ":memory:")
//	udf.RegisterAll(db, myFunctions)
package udf

import (
	"database/sql"
	"fmt"
)

// ScalarFunc is the signature every GoLite scalar UDF must satisfy.
// It receives a slice of raw argument values and returns a result value
// and an optional error.
type ScalarFunc func(args []interface{}) (interface{}, error)

// Registration is a named UDF ready to be registered with SQLite.
type Registration struct {
	Name  string
	NArgs int // -1 means variadic
	Fn    ScalarFunc
}

// Registry holds all UDFs to be registered with a SQLite connection.
type Registry struct {
	entries []Registration
}

// New creates an empty UDF registry.
func New() *Registry {
	return &Registry{}
}

// Add registers a scalar function.
func (r *Registry) Add(name string, nArgs int, fn ScalarFunc) {
	r.entries = append(r.entries, Registration{
		Name:  name,
		NArgs: nArgs,
		Fn:    fn,
	})
}

// RegisterAll registers every function in the registry with the given
// *sql.DB connection.  It relies on the go-sqlite3 driver's
// sqlite3_create_function_v2 wrapper exposed through the
// `github.com/mattn/go-sqlite3` driver hooks.
//
// NOTE: This function requires CGO_ENABLED=1 and the go-sqlite3 driver
// to be imported with a blank import in the main package:
//
//	import _ "github.com/mattn/go-sqlite3"
func (r *Registry) RegisterAll(db *sql.DB) error {
	// go-sqlite3 exposes UDF registration through sql.Conn.Raw().
	// We obtain one raw connection and call RegisterFunc on it.
	conn, err := db.Conn(nil)
	if err != nil {
		return fmt.Errorf("udf: acquire raw conn: %w", err)
	}
	defer conn.Close()

	return conn.Raw(func(c interface{}) error {
		// The concrete type is *sqlite3.SQLiteConn (from go-sqlite3).
		// We use a type assertion through the interface to keep this
		// package free of a direct CGO import — the driver must already
		// be imported by the caller.
		type funcRegistrar interface {
			RegisterFunc(name string, fn interface{}, pure bool) error
		}
		reg, ok := c.(funcRegistrar)
		if !ok {
			return fmt.Errorf("udf: driver does not support RegisterFunc — import go-sqlite3")
		}

		for _, entry := range r.entries {
			// Capture loop variable.
			e := entry
			wrapper := func(args ...interface{}) (interface{}, error) {
				return e.Fn(args)
			}
			if err := reg.RegisterFunc(e.Name, wrapper, true); err != nil {
				return fmt.Errorf("udf: RegisterFunc(%q): %w", e.Name, err)
			}
		}
		return nil
	})
}

// ─── Built-in GoLite UDFs ─────────────────────────────────────────────────────

// BuiltinRegistry returns a Registry pre-populated with GoLite's built-in
// utility functions that extend SQLite's native function set.
func BuiltinRegistry() *Registry {
	r := New()

	// golite_version() → returns the GoLite runtime version string.
	r.Add("golite_version", 0, func(_ []interface{}) (interface{}, error) {
		return "1.0.0", nil
	})

	// golite_typeof(x) → returns the GoLite type string of x.
	r.Add("golite_typeof", 1, func(args []interface{}) (interface{}, error) {
		if len(args) == 0 {
			return "null", nil
		}
		switch args[0].(type) {
		case int64:
			return "int", nil
		case float64:
			return "float", nil
		case string:
			return "string", nil
		case []byte:
			return "blob", nil
		case nil:
			return "null", nil
		default:
			return "unknown", nil
		}
	})

	// golite_clamp(value, min, max) → clamps a numeric value to [min, max].
	r.Add("golite_clamp", 3, func(args []interface{}) (interface{}, error) {
		if len(args) != 3 {
			return nil, fmt.Errorf("golite_clamp: expected 3 args")
		}
		v, ok1 := toFloat(args[0])
		lo, ok2 := toFloat(args[1])
		hi, ok3 := toFloat(args[2])
		if !ok1 || !ok2 || !ok3 {
			return nil, fmt.Errorf("golite_clamp: non-numeric argument")
		}
		if v < lo {
			return lo, nil
		}
		if v > hi {
			return hi, nil
		}
		return v, nil
	})

	return r
}

func toFloat(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}
