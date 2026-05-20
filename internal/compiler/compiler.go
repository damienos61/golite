// Package compiler orchestrates the complete GoLite compilation pipeline:
//
//	Parse → Analyze → Lower (IR) → Optimize → Generate (SQL)
//
// v3 additions: ModeDB (export to .db file), ModeSO stub, multi-file support,
//               automatic DDL execution in runtime for REPL.
package compiler

import (
	"fmt"
	"os"
	"strings"

	"github.com/damienos61/golite/internal/analyzer"
	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/ir"
	"github.com/damienos61/golite/internal/optimizer"
	"github.com/damienos61/golite/internal/parser"
	"github.com/damienos61/golite/internal/runtime"
	"github.com/damienos61/golite/internal/sqlitegen"
	"github.com/fatih/color"
)

// Mode controls which stage of the pipeline produces output.
type Mode int

const (
	ModeBuild    Mode = iota // emit SQL (+ future .so)
	ModeSQL                  // emit optimised SQL
	ModeIR                   // dump GoLite IR
	ModeExplain              // human-readable pipeline trace
	ModeValidate             // validate only — no output
	ModeDB                   // compile + write a .db file
)

// Compiler drives the full GoLite pipeline for one source file.
type Compiler struct {
	src    string
	mode   Mode
	outDir string
	diag   *diag.Engine
}

// New creates a Compiler for the given source file, mode, and diagnostic engine.
func New(src string, mode Mode, d *diag.Engine) *Compiler {
	return &Compiler{src: src, mode: mode, outDir: "./out", diag: d}
}

// WithOutputDir sets the output directory for build artefacts.
func (c *Compiler) WithOutputDir(dir string) *Compiler {
	c.outDir = dir
	return c
}

// RunMulti compiles multiple source files and merges their outputs.
func RunMulti(sources []string, mode Mode) (string, error) {
	d := diag.New("<multi>")
	var allSQL strings.Builder
	for _, src := range sources {
		c := New(src, mode, d)
		out, err := c.Run()
		if err != nil {
			d.Print()
			return "", fmt.Errorf("%s: %w", src, err)
		}
		allSQL.WriteString(out)
		allSQL.WriteString("\n")
	}
	return allSQL.String(), nil
}

// Run executes the pipeline and returns the textual output (SQL, IR dump, etc.)
// and any fatal error.
func (c *Compiler) Run() (string, error) {
	// ── Stage 1: Parse ────────────────────────────────────────────────────────
	pr, err := parser.Parse(c.src, c.diag)
	if err != nil {
		return "", fmt.Errorf("parse: %w", err)
	}
	if c.diag.HasErrors() {
		c.diag.Print()
		return "", fmt.Errorf("parse errors")
	}

	if c.mode == ModeExplain {
		return c.explainResult(pr, nil, nil), nil
	}

	// ── Stage 2: Semantic Analysis ────────────────────────────────────────────
	an := analyzer.New(pr, c.diag)
	ar, err := an.Analyze()
	if err != nil {
		c.diag.Print()
		return "", err
	}

	if c.mode == ModeValidate {
		return "✓ validation passed", nil
	}

	// ── Stage 3: IR Lowering ──────────────────────────────────────────────────
	builder := ir.NewBuilder(ar, c.diag)
	fns, err := builder.Build()
	if err != nil {
		return "", err
	}

	if c.mode == ModeIR {
		return renderIR(fns), nil
	}

	// ── Stage 4: Optimization ─────────────────────────────────────────────────
	opt := optimizer.New(c.diag)
	fns = opt.Optimize(fns)

	// ── Stage 5: SQL Code Generation ─────────────────────────────────────────
	gen := sqlitegen.New(ar)
	sql := gen.Generate(fns)

	if c.mode == ModeDB {
		return c.writeDB(sql, gen)
	}

	return sql, nil
}

// writeDB creates a SQLite .db file from the generated SQL.
func (c *Compiler) writeDB(sql string, gen *sqlitegen.Generator) (string, error) {
	if err := os.MkdirAll(c.outDir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", c.outDir, err)
	}

	// Derive DB name from source file
	base := strings.TrimSuffix(c.src, ".go")
	if idx := strings.LastIndex(base, "/"); idx >= 0 {
		base = base[idx+1:]
	}
	dbPath := c.outDir + "/" + base + ".db"

	eng, err := runtime.New(dbPath)
	if err != nil {
		return "", fmt.Errorf("runtime: %w", err)
	}
	defer eng.Close()

	if err := eng.ExecDDL(sql); err != nil {
		return "", fmt.Errorf("exec DDL in .db: %w", err)
	}

	return fmt.Sprintf("✓ Database written to %s\n%s", dbPath, sql), nil
}

// ─── IR rendering ─────────────────────────────────────────────────────────────

func renderIR(fns []*ir.FunctionIR) string {
	var sb strings.Builder
	cyan := color.New(color.FgCyan, color.Bold)
	dim := color.New(color.FgHiBlack)

	sb.WriteString(cyan.Sprint("GoLite IR Dump") + "\n")
	sb.WriteString(dim.Sprint("─────────────────────────────────────") + "\n\n")

	for _, fn := range fns {
		sb.WriteString(fn.String())
		sb.WriteString("\n")
	}
	return sb.String()
}

// ─── explain rendering ────────────────────────────────────────────────────────

func (c *Compiler) explainResult(pr *parser.ParseResult, _ interface{}, _ interface{}) string {
	cyan := color.New(color.FgCyan, color.Bold)
	yellow := color.New(color.FgYellow)
	green := color.New(color.FgGreen)
	dim := color.New(color.FgHiBlack)

	var sb strings.Builder

	sb.WriteString(cyan.Sprint("Compilation Plan") + "\n")
	sb.WriteString(dim.Sprint("─────────────────────────────────────") + "\n\n")

	sb.WriteString(yellow.Sprint("Stage 1 · Parse") + "\n")
	for _, s := range pr.Structs {
		sb.WriteString(fmt.Sprintf("  struct  %-20s  (%d fields)\n", s.Name, len(s.Fields)))
	}
	for _, fn := range pr.Functions {
		params := make([]string, len(fn.Params))
		for i, p := range fn.Params {
			params[i] = p.Name + " " + p.Type
		}
		sb.WriteString(fmt.Sprintf("  func    %-20s  (%s) → %s\n",
			fn.Name, strings.Join(params, ", "), strings.Join(fn.Results, ", ")))
	}
	sb.WriteString("\n")

	sb.WriteString(yellow.Sprint("Stage 2 · Analyze") + "\n")
	sb.WriteString(fmt.Sprintf("  structs   : %d\n", len(pr.Structs)))
	sb.WriteString(fmt.Sprintf("  functions : %d\n", len(pr.Functions)))
	sb.WriteString("  validation: forbidden-construct check, did-you-mean hints\n\n")

	sb.WriteString(yellow.Sprint("Stage 3 · IR Lowering") + "\n")
	sb.WriteString("  Go AST → GoLite IR\n")
	sb.WriteString("  nodes: FunctionIR, LoopIR, NestedLoopIR (JOIN), FilterIR,\n")
	sb.WriteString("         AppendIR, AccumulateIR, MapAccumulateIR (GROUP BY),\n")
	sb.WriteString("         OrderByIR, LimitIR, ReturnIR\n\n")

	sb.WriteString(yellow.Sprint("Stage 4 · Optimization") + "\n")
	sb.WriteString("  passes: constant folding, dead branch elimination,\n")
	sb.WriteString("          filter push-down, predicate simplification,\n")
	sb.WriteString("          compound condition flattening\n\n")

	sb.WriteString(yellow.Sprint("Stage 5 · SQL Code Generation") + "\n")
	sb.WriteString("  IR → SELECT / CREATE TABLE / JOIN / GROUP BY / ORDER BY\n\n")

	sb.WriteString(green.Sprint("→ Run `golite sql <file>` to see the emitted SQL.\n"))
	sb.WriteString(green.Sprint("→ Run `golite db  <file>` to create a .db file.\n"))

	return sb.String()
}

// RunMultiMerged compiles multiple Go files as one logical unit (shared structs).
func RunMultiMerged(sources []string, mode Mode) (string, error) {
	d := diag.New("<multi>")
	pr, err := parser.ParseMulti(sources, d)
	if err != nil {
		return "", err
	}
	if d.HasErrors() {
		d.Print()
		return "", fmt.Errorf("parse errors")
	}

	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		d.Print()
		return "", err
	}

	builder := ir.NewBuilder(ar, d)
	fns, err := builder.Build()
	if err != nil {
		return "", err
	}

	opt := optimizer.New(d)
	fns = opt.Optimize(fns)

	gen := sqlitegen.New(ar)
	return gen.Generate(fns), nil
}
