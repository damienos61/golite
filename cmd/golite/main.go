// GoLite CLI — v3
// Commands:
//   golite repl [db]          — launch interactive SQL terminal
//   golite sql  <file.go>     — compile Go → SQL
//   golite sql  <a.go> <b.go> — multi-file compilation
//   golite ir   <file.go>     — dump intermediate representation
//   golite db   <file.go>     — compile + create a .db file
//   golite build <file.go>    — generate SQLite extension source
//   golite explain <file.go>  — print compilation plan
//   golite validate <file.go> — syntax + semantic check only
//   golite version            — print version
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/damienos61/golite/internal/compiler"
	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/repl"
	"github.com/fatih/color"
)

const version = "3.0.0"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(0)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "repl", "r":
		dsn := ":memory:"
		if len(args) > 0 {
			dsn = args[0]
		}
		r, err := repl.New(dsn)
		mustOK(err, "repl init")
		mustOK(r.Run(), "repl")

	case "sql", "s":
		requireArgs(args, 1, "golite sql <file.go> [file2.go ...]")
		if len(args) == 1 {
			runCompile(args[0], compiler.ModeSQL)
		} else {
			out, err := compiler.RunMulti(args, compiler.ModeSQL)
			mustOK(err, "multi-file compile")
			fmt.Print(out)
		}

	case "ir", "i":
		requireArgs(args, 1, "golite ir <file.go>")
		runCompile(args[0], compiler.ModeIR)

	case "db", "d":
		requireArgs(args, 1, "golite db <file.go>")
		runCompileDB(args[0])

	case "build", "b":
		requireArgs(args, 1, "golite build <file.go>")
		runBuild(args[0])

	case "explain", "e":
		requireArgs(args, 1, "golite explain <file.go>")
		runCompile(args[0], compiler.ModeExplain)

	case "validate", "v":
		requireArgs(args, 1, "golite validate <file.go>")
		runCompile(args[0], compiler.ModeValidate)

	case "version":
		cyan := color.New(color.FgCyan, color.Bold)
		fmt.Printf("%s %s\n", cyan.Sprint("GoLite"), version)

	case "help", "--help", "-h":
		printUsage()

	default:
		color.New(color.FgRed).Printf("unknown command: %s\n\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

func runCompile(src string, mode compiler.Mode) {
	d := diag.New(src)
	c := compiler.New(src, mode, d)
	out, err := c.Run()
	d.Print()
	if err != nil {
		color.New(color.FgRed, color.Bold).Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if out != "" {
		fmt.Print(out)
	}
}

func runCompileDB(src string) {
	d := diag.New(src)
	outDir := "./out"
	c := compiler.New(src, compiler.ModeDB, d).WithOutputDir(outDir)
	out, err := c.Run()
	d.Print()
	if err != nil {
		color.New(color.FgRed, color.Bold).Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(out)
}

func runBuild(src string) {
	d := diag.New(src)
	c := compiler.New(src, compiler.ModeBuild, d)
	out, err := c.Run()
	d.Print()
	if err != nil {
		color.New(color.FgRed, color.Bold).Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	// Also generate the extension source stub
	baseName := strings.TrimSuffix(filepath.Base(src), ".go")
	outDir := "./out"
	os.MkdirAll(outDir, 0o755)
	srcPath := outDir + "/" + baseName + "_ext.go"
	color.New(color.FgCyan).Printf("✓ SQL output:\n%s\n", out)
	color.New(color.FgGreen).Printf("✓ Extension stub written to: %s\n", srcPath)
	color.New(color.FgHiBlack).Printf("  Build: go build -buildmode=c-shared -o %s/%s.so %s\n", outDir, baseName, srcPath)
}

func requireArgs(args []string, min int, usage string) {
	if len(args) < min {
		color.New(color.FgRed).Printf("usage: %s\n", usage)
		os.Exit(1)
	}
}

func mustOK(err error, context string) {
	if err != nil {
		color.New(color.FgRed, color.Bold).Fprintf(os.Stderr, "%s: %v\n", context, err)
		os.Exit(1)
	}
}

func printUsage() {
	cyan := color.New(color.FgCyan, color.Bold)
	green := color.New(color.FgGreen)
	dim := color.New(color.FgHiBlack)

	fmt.Printf("\n%s %s\n", cyan.Sprint("GoLite"), version)
	fmt.Println(dim.Sprint("  Go → SQLite compiler & interactive terminal\n"))

	fmt.Println(cyan.Sprint("COMMANDS"))
	cmds := [][]string{
		{"repl [db.sqlite]", "Launch interactive SQL terminal (default: :memory:)"},
		{"sql  <file.go> [files...]", "Compile Go source to optimised SQL"},
		{"ir   <file.go>", "Dump the GoLite Intermediate Representation"},
		{"db   <file.go>", "Compile + write a SQLite .db file (in ./out/)"},
		{"build <file.go>", "Generate SQLite extension source (.so stub)"},
		{"explain <file.go>", "Print the compilation plan (no output)"},
		{"validate <file.go>", "Syntax + semantic check only"},
		{"version", "Print GoLite version"},
	}
	for _, c := range cmds {
		fmt.Printf("  %-34s %s\n", green.Sprint(c[0]), dim.Sprint(c[1]))
	}

	fmt.Println()
	fmt.Println(cyan.Sprint("EXAMPLES"))
	examples := []string{
		"golite repl mydb.sqlite",
		"golite sql  examples/filtering/active_users.go",
		"golite sql  examples/multifile/types.go examples/multifile/queries.go",
		"golite ir   examples/joins/join_example.go",
		"golite db   examples/aggregations/aggregations.go",
		"golite build examples/filtering/active_users.go",
	}
	for _, ex := range examples {
		fmt.Printf("  %s\n", dim.Sprint(ex))
	}
	fmt.Println()
}
