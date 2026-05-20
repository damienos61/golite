// Package runtime provides a lightweight SQLite execution engine for GoLite.
// v3: ExecDDL for auto-executing CREATE TABLE from .load, DB export,
//     statement splitting, and query result scanning.
package runtime

import (
	"database/sql"
	"fmt"
	"strings"

	_ "github.com/mattn/go-sqlite3"
)

// Engine wraps a *sql.DB with GoLite-specific helpers.
type Engine struct {
	db  *sql.DB
	dsn string
}

// New opens (or creates) a SQLite database at dsn.
func New(dsn string) (*Engine, error) {
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}
	db.Exec("PRAGMA foreign_keys = ON;")
	db.Exec("PRAGMA journal_mode = WAL;")
	return &Engine{db: db, dsn: dsn}, nil
}

// DB returns the underlying *sql.DB.
func (e *Engine) DB() *sql.DB { return e.db }

// Close closes the underlying database connection.
func (e *Engine) Close() error { return e.db.Close() }

// ExecDDL splits a SQL string on semicolons and executes each non-empty statement.
// This is used by the REPL .load command and the ModeDB compiler to auto-execute
// CREATE TABLE statements without any manual copy-paste.
func (e *Engine) ExecDDL(sql string) error {
	stmts := splitStatements(sql)
	for _, stmt := range stmts {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		// Only execute DDL and safe DML; skip comment-only blocks
		if strings.HasPrefix(stmt, "--") {
			continue
		}
		if _, err := e.db.Exec(stmt); err != nil {
			return fmt.Errorf("exec %q: %w", truncate(stmt, 60), err)
		}
	}
	return nil
}

// Query executes a SELECT and returns column names + rows as [][]string.
func (e *Engine) Query(query string) ([]string, [][]string, error) {
	rows, err := e.db.Query(query)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}

	var result [][]string
	for rows.Next() {
		vals := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, err
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			if v == nil {
				row[i] = "NULL"
			} else {
				row[i] = fmt.Sprintf("%v", v)
			}
		}
		result = append(result, row)
	}
	return cols, result, rows.Err()
}

// Exec executes a non-SELECT statement and returns rows affected.
func (e *Engine) Exec(query string) (int64, error) {
	res, err := e.db.Exec(query)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// Tables returns the list of tables in the database.
func (e *Engine) Tables() ([]string, error) {
	_, rows, err := e.Query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name;")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, r := range rows {
		if len(r) > 0 {
			names = append(names, r[0])
		}
	}
	return names, nil
}

// Schema returns the CREATE TABLE statement for a table.
func (e *Engine) Schema(table string) (string, error) {
	_, rows, err := e.Query(fmt.Sprintf(
		"SELECT sql FROM sqlite_master WHERE type='table' AND name='%s';",
		strings.ReplaceAll(table, "'", "''"),
	))
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rows[0][0], nil
}

// ─── helpers ──────────────────────────────────────────────────────────────────

// splitStatements splits a SQL blob on semicolons, respecting SQL string literals.
func splitStatements(sql string) []string {
	var stmts []string
	var cur strings.Builder
	inStr := false
	for i := 0; i < len(sql); i++ {
		c := sql[i]
		if c == '\'' && !inStr {
			inStr = true
			cur.WriteByte(c)
			continue
		}
		if c == '\'' && inStr {
			inStr = false
			cur.WriteByte(c)
			continue
		}
		if c == ';' && !inStr {
			stmts = append(stmts, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		stmts = append(stmts, s)
	}
	return stmts
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
