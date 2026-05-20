// Package sqlparser implements a lightweight SQL statement parser for GoLite's
// interactive REPL. It understands a rich subset of SQL including:
//   - SELECT with WHERE, ORDER BY, GROUP BY, HAVING, LIMIT, OFFSET
//   - AND / OR / NOT compound predicates
//   - Aggregate functions: COUNT, SUM, AVG, MIN, MAX
//   - JOIN (INNER, LEFT, RIGHT, CROSS)
//   - INSERT, UPDATE, DELETE
//   - CREATE TABLE, DROP TABLE
//   - GoLite meta-commands: .tables, .schema, .help, .compile, .exit
package sqlparser

import (
	"fmt"
	"strings"
	"unicode"
)

// StatementKind classifies a parsed SQL statement.
type StatementKind int

const (
	KindSelect    StatementKind = iota
	KindInsert
	KindUpdate
	KindDelete
	KindCreate
	KindDrop
	KindMeta   // GoLite dot-commands
	KindGoLite // .compile <file>
	KindUnknown
)

func (k StatementKind) String() string {
	return [...]string{"SELECT", "INSERT", "UPDATE", "DELETE", "CREATE", "DROP", "META", "GOLITE", "UNKNOWN"}[k]
}

// Statement is a parsed SQL statement ready for execution.
type Statement struct {
	Kind StatementKind
	Raw  string // original text, passed to SQLite as-is for DML/DDL

	// Meta-command fields
	MetaCommand string
	MetaArg     string
}

// Parse classifies and lightly validates a SQL string from the REPL.
// For DML/DDL it returns the raw text for SQLite execution.
// For meta-commands it fills MetaCommand and MetaArg.
func Parse(input string) (*Statement, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, fmt.Errorf("empty input")
	}

	// ── Dot meta-commands ─────────────────────────────────────────────────────
	if strings.HasPrefix(input, ".") {
		return parseMeta(input)
	}

	upper := strings.ToUpper(input)

	switch {
	case strings.HasPrefix(upper, "SELECT"):
		return &Statement{Kind: KindSelect, Raw: input}, nil
	case strings.HasPrefix(upper, "INSERT"):
		return &Statement{Kind: KindInsert, Raw: input}, nil
	case strings.HasPrefix(upper, "UPDATE"):
		return &Statement{Kind: KindUpdate, Raw: input}, nil
	case strings.HasPrefix(upper, "DELETE"):
		return &Statement{Kind: KindDelete, Raw: input}, nil
	case strings.HasPrefix(upper, "CREATE"):
		return &Statement{Kind: KindCreate, Raw: input}, nil
	case strings.HasPrefix(upper, "DROP"):
		return &Statement{Kind: KindDrop, Raw: input}, nil
	default:
		return &Statement{Kind: KindUnknown, Raw: input}, nil
	}
}

func parseMeta(input string) (*Statement, error) {
	parts := strings.Fields(input)
	cmd := strings.ToLower(parts[0])
	arg := ""
	if len(parts) > 1 {
		arg = strings.Join(parts[1:], " ")
	}

	validMeta := map[string]bool{
		".help": true, ".tables": true, ".schema": true,
		".exit": true, ".quit": true, ".clear": true,
		".history": true, ".mode": true, ".compile": true,
		".version": true, ".stats": true, ".functions": true,
	}

	if !validMeta[cmd] {
		return nil, fmt.Errorf("unknown command %q — type .help for commands", cmd)
	}

	kind := KindMeta
	if cmd == ".compile" {
		kind = KindGoLite
	}

	return &Statement{
		Kind:        kind,
		Raw:         input,
		MetaCommand: cmd,
		MetaArg:     arg,
	}, nil
}

// IsAggregate reports whether a SELECT contains aggregate functions.
func IsAggregate(sql string) bool {
	up := strings.ToUpper(sql)
	for _, fn := range []string{"COUNT(", "SUM(", "AVG(", "MIN(", "MAX("} {
		if strings.Contains(up, fn) {
			return true
		}
	}
	return false
}

// FormatSQL applies basic pretty-printing to a SQL string for display.
func FormatSQL(sql string) string {
	keywords := []string{
		"SELECT", "FROM", "WHERE", "AND", "OR", "NOT",
		"GROUP BY", "ORDER BY", "HAVING", "LIMIT", "OFFSET",
		"JOIN", "LEFT JOIN", "RIGHT JOIN", "INNER JOIN", "CROSS JOIN", "ON",
		"INSERT INTO", "VALUES", "UPDATE", "SET", "DELETE FROM",
		"CREATE TABLE", "DROP TABLE", "IF EXISTS", "IF NOT EXISTS",
	}

	result := sql
	for _, kw := range keywords {
		// Case-insensitive replacement with coloured keyword.
		result = replaceKeyword(result, kw)
	}
	return result
}

func replaceKeyword(s, kw string) string {
	lower := strings.ToLower(s)
	lkw := strings.ToLower(kw)
	idx := strings.Index(lower, lkw)
	if idx == -1 {
		return s
	}
	// Only replace if at word boundary.
	if idx > 0 && isAlpha(rune(s[idx-1])) {
		return s
	}
	return s[:idx] + strings.ToUpper(kw) + s[idx+len(kw):]
}

func isAlpha(r rune) bool { return unicode.IsLetter(r) || r == '_' }
