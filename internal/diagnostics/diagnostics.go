// Package diagnostics provides a Rust/Clang-style diagnostic reporting system
// for the GoLite compiler: structured errors, warnings, and notes with
// source-location context, coloured terminal output, and "did you mean?" hints.
package diagnostics

import (
	"fmt"
	"go/token"
	"os"
	"strings"

	"github.com/fatih/color"
)

// Severity indicates the class of diagnostic.
type Severity int

const (
	SeverityNote    Severity = iota // informational
	SeverityWarning                 // non-fatal
	SeverityError                   // fatal
)

// Diagnostic represents a single compiler message.
type Diagnostic struct {
	Severity Severity
	Pos      token.Position
	Message  string
	Hint     string // optional inline suggestion ("did you mean?")
}

// Engine collects diagnostics throughout a compilation run.
type Engine struct {
	filename string
	entries  []Diagnostic
	fset     *token.FileSet
}

// New creates a fresh diagnostic engine bound to a source filename.
func New(filename string) *Engine {
	return &Engine{
		filename: filename,
		fset:     token.NewFileSet(),
	}
}

// FileSet returns the token.FileSet so parser packages can reuse it.
func (e *Engine) FileSet() *token.FileSet { return e.fset }

// Error records a fatal diagnostic at a given source position.
func (e *Engine) Error(pos token.Position, msg string, hint ...string) {
	h := ""
	if len(hint) > 0 {
		h = hint[0]
	}
	e.entries = append(e.entries, Diagnostic{SeverityError, pos, msg, h})
}

// Errorf records a formatted fatal diagnostic.
func (e *Engine) Errorf(pos token.Position, format string, args ...interface{}) {
	e.Error(pos, fmt.Sprintf(format, args...))
}

// Warning records a non-fatal diagnostic.
func (e *Engine) Warning(pos token.Position, msg string, hint ...string) {
	h := ""
	if len(hint) > 0 {
		h = hint[0]
	}
	e.entries = append(e.entries, Diagnostic{SeverityWarning, pos, msg, h})
}

// Note records an informational diagnostic (no position).
func (e *Engine) Note(msg string) {
	e.entries = append(e.entries, Diagnostic{
		Severity: SeverityNote,
		Message:  msg,
	})
}

// HasErrors returns true if any fatal diagnostics were recorded.
func (e *Engine) HasErrors() bool {
	for _, d := range e.entries {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}

// ErrorCount returns the number of fatal diagnostics.
func (e *Engine) ErrorCount() int {
	n := 0
	for _, d := range e.entries {
		if d.Severity == SeverityError {
			n++
		}
	}
	return n
}

// Print writes all diagnostics to stderr with colour.
func (e *Engine) Print() {
	for _, d := range e.entries {
		e.printOne(d)
	}
}

func (e *Engine) printOne(d Diagnostic) {
	var prefix string
	var pfxColor *color.Color

	switch d.Severity {
	case SeverityError:
		pfxColor = color.New(color.FgRed, color.Bold)
		prefix = "error"
	case SeverityWarning:
		pfxColor = color.New(color.FgYellow, color.Bold)
		prefix = "warning"
	case SeverityNote:
		pfxColor = color.New(color.FgCyan)
		prefix = "note"
	}

	loc := ""
	if d.Pos.IsValid() {
		loc = fmt.Sprintf("%s:%d:%d: ", d.Pos.Filename, d.Pos.Line, d.Pos.Column)
	}

	fmt.Fprintf(os.Stderr, "%s%s: %s\n",
		color.New(color.Bold).Sprint(loc),
		pfxColor.Sprint(prefix),
		d.Message,
	)

	if d.Hint != "" {
		hintColor := color.New(color.FgGreen)
		fmt.Fprintf(os.Stderr, "  %s %s\n",
			color.New(color.FgGreen, color.Bold).Sprint("hint:"),
			hintColor.Sprint(d.Hint),
		)
	}
}

// ─── "Did you mean?" suggestion engine ───────────────────────────────────────

// forbiddenSuggestions maps forbidden identifiers to their GoLite-safe alternative.
var forbiddenSuggestions = map[string]string{
	"make":    "use a slice literal: var out []T or append(out, item)",
	"new":     "use a struct literal: &MyStruct{} or var s MyStruct",
	"go":      "GoLite compiles to SQL — goroutines have no SQL equivalent",
	"chan":     "channels are not part of the relational subset",
	"defer":   "defer is not supported; wrap logic in a helper function",
	"panic":   "panic is not supported; return an error value instead",
	"recover": "recover is not supported",
	"sync":    "sync package is not supported; GoLite is single-threaded SQL",
	"reflect": "reflection is not supported",
	"unsafe":  "unsafe is not supported",
	"net":     "network packages are not supported",
	"os":      "filesystem packages are not supported",
	"io":      "io packages are not supported",
}

// SuggestFor returns a hint string for a forbidden identifier, or "".
func SuggestFor(ident string) string {
	if s, ok := forbiddenSuggestions[ident]; ok {
		return s
	}
	// Levenshtein-based fuzzy match against known GoLite constructs
	known := []string{"append", "len", "cap", "string", "int", "float64", "bool"}
	best, dist := closestMatch(ident, known)
	if dist <= 2 {
		return fmt.Sprintf("did you mean %q?", best)
	}
	return ""
}

// closestMatch returns the closest string from candidates (Levenshtein distance).
func closestMatch(s string, candidates []string) (string, int) {
	best := ""
	bestDist := 1<<31 - 1
	for _, c := range candidates {
		d := levenshtein(s, c)
		if d < bestDist {
			bestDist = d
			best = c
		}
	}
	return best, bestDist
}

func levenshtein(a, b string) int {
	la, lb := len(a), len(b)
	dp := make([][]int, la+1)
	for i := range dp {
		dp[i] = make([]int, lb+1)
		dp[i][0] = i
	}
	for j := 0; j <= lb; j++ {
		dp[0][j] = j
	}
	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			if a[i-1] == b[j-1] {
				dp[i][j] = dp[i-1][j-1]
			} else {
				dp[i][j] = 1 + min3(dp[i-1][j], dp[i][j-1], dp[i-1][j-1])
			}
		}
	}
	return dp[la][lb]
}

func min3(a, b, c int) int {
	if a < b {
		if a < c {
			return a
		}
		return c
	}
	if b < c {
		return b
	}
	return c
}

// Entries returns all diagnostics (used in tests).
func (e *Engine) Entries() []Diagnostic { return e.entries }

// String renders all diagnostics as a plain string (useful for testing).
func (e *Engine) String() string {
	var sb strings.Builder
	for _, d := range e.entries {
		sb.WriteString(d.Message)
		if d.Hint != "" {
			sb.WriteString(" [hint: " + d.Hint + "]")
		}
		sb.WriteString("\n")
	}
	return sb.String()
}
