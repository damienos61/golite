// Package repl implements the GoLite interactive SQL terminal.
package repl

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/chzyer/readline"
	"github.com/damienos61/golite/internal/analyzer"
	diag "github.com/damienos61/golite/internal/diagnostics"
	"github.com/damienos61/golite/internal/ir"
	"github.com/damienos61/golite/internal/optimizer"
	"github.com/damienos61/golite/internal/parser"
	"github.com/damienos61/golite/internal/sqlitegen"
	"github.com/fatih/color"
	_ "github.com/mattn/go-sqlite3"
	"github.com/olekukonko/tablewriter"
)

var (
	cCyan   = color.New(color.FgCyan, color.Bold)
	cGreen  = color.New(color.FgGreen, color.Bold)
	cYellow = color.New(color.FgYellow)
	cRed    = color.New(color.FgRed, color.Bold)
	cDim    = color.New(color.FgHiBlack)
	cWhite  = color.New(color.FgWhite, color.Bold)
)

// REPL is the GoLite interactive SQL terminal.
type REPL struct {
	db      *sql.DB
	dsn     string
	rl      *readline.Instance
	history []string
}

// New creates a REPL connected to the given SQLite DSN.
func New(dsn string) (*REPL, error) {
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping db: %w", err)
	}
	db.Exec("PRAGMA foreign_keys = ON;")
	db.Exec("PRAGMA journal_mode = WAL;")

	rl, err := readline.NewEx(&readline.Config{
		Prompt:          buildPrompt(dsn),
		HistoryFile:     filepath.Join(os.TempDir(), ".golite_history"),
		InterruptPrompt: "^C",
		EOFPrompt:       "exit",
		AutoComplete:    buildCompleter(),
	})
	if err != nil {
		return nil, fmt.Errorf("readline: %w", err)
	}
	return &REPL{db: db, dsn: dsn, rl: rl}, nil
}

// Run starts the interactive REPL loop.
func (r *REPL) Run() error {
	defer r.db.Close()
	defer r.rl.Close()
	r.printWelcome()

	var buf strings.Builder
	for {
		if buf.Len() > 0 {
			r.rl.SetPrompt(cDim.Sprint("    ...> "))
		} else {
			r.rl.SetPrompt(buildPrompt(r.dsn))
		}

		line, err := r.rl.Readline()
		if err == readline.ErrInterrupt {
			if buf.Len() > 0 {
				buf.Reset()
				fmt.Println(cDim.Sprint("-- aborted"))
			}
			continue
		}
		if err == io.EOF {
			fmt.Println(cDim.Sprint("\nBye!"))
			return nil
		}

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// Dot-commands
		if strings.HasPrefix(line, ".") && buf.Len() == 0 {
			if r.handleDotCommand(line) {
				return nil
			}
			continue
		}

		buf.WriteString(line + " ")
		full := strings.TrimSpace(buf.String())
		if strings.HasSuffix(full, ";") {
			r.history = append(r.history, full)
			r.executeSQL(full)
			buf.Reset()
		}
	}
}

// ─── dot-commands ─────────────────────────────────────────────────────────────

func (r *REPL) handleDotCommand(line string) bool {
	parts := strings.Fields(line)
	switch parts[0] {
	case ".quit", ".exit", ".q":
		fmt.Println(cDim.Sprint("\nBye!"))
		return true
	case ".help", ".h":
		r.printHelp()
	case ".tables":
		r.cmdTables()
	case ".schema":
		if len(parts) < 2 {
			cRed.Println("Usage: .schema <table>")
		} else {
			r.cmdSchema(parts[1])
		}
	case ".load":
		if len(parts) < 2 {
			cRed.Println("Usage: .load <file.go>")
		} else {
			r.cmdLoad(parts[1])
		}
	case ".export":
		if len(parts) < 3 {
			cRed.Println("Usage: .export \"SELECT ...\" file.csv")
		} else {
			csvFile := parts[len(parts)-1]
			query := strings.Trim(strings.Join(parts[1:len(parts)-1], " "), "\"'")
			r.cmdExport(query, csvFile)
		}
	case ".history":
		r.cmdHistory()
	case ".clear", ".cls":
		fmt.Print("\033[H\033[2J")
		r.printWelcome()
	case ".indexes":
		r.cmdIndexes()
	case ".functions":
		r.cmdFunctions()
	case ".size":
		r.cmdSize()
	case ".databases":
		r.executeSQL("PRAGMA database_list;")
	default:
		cRed.Printf("Unknown command: %s  (type .help)\n", parts[0])
	}
	return false
}

// ─── SQL execution ────────────────────────────────────────────────────────────

func (r *REPL) executeSQL(query string) {
	for _, stmt := range splitSemicolon(query) {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		r.execOne(stmt)
	}
}

func (r *REPL) execOne(stmt string) {
	start := time.Now()
	upper := strings.ToUpper(strings.TrimSpace(stmt))
	isQuery := strings.HasPrefix(upper, "SELECT") ||
		strings.HasPrefix(upper, "WITH") ||
		strings.HasPrefix(upper, "PRAGMA") ||
		strings.HasPrefix(upper, "EXPLAIN") ||
		strings.HasPrefix(upper, "VALUES")

	if isQuery {
		r.execQuery(stmt, start)
	} else {
		r.execStatement(stmt, start)
	}
}

func (r *REPL) execQuery(query string, start time.Time) {
	rows, err := r.db.Query(query)
	if err != nil {
		cRed.Printf("error: %s\n", err)
		return
	}
	defer rows.Close()

	cols, _ := rows.Columns()
	tbl := tablewriter.NewWriter(os.Stdout)
	tbl.SetHeader(cols)
	tbl.SetBorder(true)
	tbl.SetCenterSeparator("┼")
	tbl.SetColumnSeparator("│")
	tbl.SetRowSeparator("─")
	tbl.SetHeaderColor(buildHeaderColors(len(cols))...)
	tbl.SetColumnColor(buildColumnColors(len(cols))...)
	tbl.SetAutoWrapText(false)
	tbl.SetAutoFormatHeaders(false)

	count := 0
	for rows.Next() {
		vals := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			cRed.Printf("scan: %s\n", err)
			return
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			row[i] = formatValue(v)
		}
		tbl.Append(row)
		count++
	}
	if err := rows.Err(); err != nil {
		cRed.Printf("error: %s\n", err)
		return
	}
	tbl.Render()
	elapsed := time.Since(start)
	fmt.Printf("%s  %s\n",
		cGreen.Sprintf("→ %d row(s)", count),
		cDim.Sprintf("(%.2fms)", float64(elapsed.Microseconds())/1000.0),
	)
}

func (r *REPL) execStatement(stmt string, start time.Time) {
	res, err := r.db.Exec(stmt)
	if err != nil {
		cRed.Printf("error: %s\n", err)
		return
	}
	elapsed := time.Since(start)
	affected, _ := res.RowsAffected()
	lastID, _ := res.LastInsertId()
	upper := strings.ToUpper(strings.TrimSpace(stmt))
	ms := float64(elapsed.Microseconds()) / 1000.0
	switch {
	case strings.HasPrefix(upper, "INSERT"):
		cGreen.Printf("✓ Inserted  id=%d  (%.2fms)\n", lastID, ms)
	case strings.HasPrefix(upper, "UPDATE"):
		cGreen.Printf("✓ Updated  %d row(s)  (%.2fms)\n", affected, ms)
	case strings.HasPrefix(upper, "DELETE"):
		cGreen.Printf("✓ Deleted  %d row(s)  (%.2fms)\n", affected, ms)
	case strings.HasPrefix(upper, "CREATE"):
		cGreen.Printf("✓ Created  (%.2fms)\n", ms)
	case strings.HasPrefix(upper, "DROP"):
		cYellow.Printf("✓ Dropped  (%.2fms)\n", ms)
	default:
		cGreen.Printf("✓ OK  (%.2fms)\n", ms)
	}
}

// ─── dot-command implementations ──────────────────────────────────────────────

func (r *REPL) cmdTables() {
	rows, _ := r.db.Query(`SELECT name, type FROM sqlite_master WHERE type IN ('table','view') ORDER BY type,name;`)
	if rows == nil {
		return
	}
	defer rows.Close()
	tbl := tablewriter.NewWriter(os.Stdout)
	tbl.SetHeader([]string{"NAME", "TYPE"})
	tbl.SetBorder(true)
	tbl.SetHeaderColor(
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
	)
	count := 0
	for rows.Next() {
		var name, typ string
		rows.Scan(&name, &typ)
		tbl.Append([]string{name, typ})
		count++
	}
	if count == 0 {
		cDim.Println("No tables. Use CREATE TABLE or .load <file.go>")
		return
	}
	tbl.Render()
}

func (r *REPL) cmdSchema(name string) {
	var createSQL string
	err := r.db.QueryRow(`SELECT sql FROM sqlite_master WHERE name=?`, name).Scan(&createSQL)
	if err != nil {
		cRed.Printf("Table %q not found.\n", name)
		return
	}
	cCyan.Printf("\n-- Schema: %s\n", name)
	fmt.Println(createSQL + ";")

	rows, _ := r.db.Query(fmt.Sprintf("PRAGMA table_info(%s);", name))
	if rows == nil {
		return
	}
	defer rows.Close()
	fmt.Println()
	tbl := tablewriter.NewWriter(os.Stdout)
	tbl.SetHeader([]string{"#", "COLUMN", "TYPE", "NOT NULL", "DEFAULT", "PK"})
	tbl.SetBorder(true)
	tbl.SetHeaderColor(
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
	)
	for rows.Next() {
		var cid, notNull, pk int
		var colName, typ string
		var dflt interface{}
		rows.Scan(&cid, &colName, &typ, &notNull, &dflt, &pk)
		nn := "NO"
		if notNull == 1 {
			nn = "YES"
		}
		pkStr := ""
		if pk > 0 {
			pkStr = fmt.Sprintf("PK%d", pk)
		}
		dfltStr := ""
		if dflt != nil {
			dfltStr = fmt.Sprintf("%v", dflt)
		}
		tbl.Append([]string{fmt.Sprintf("%d", cid), colName, typ, nn, dfltStr, pkStr})
	}
	tbl.Render()
}

func (r *REPL) cmdLoad(filename string) {
	cCyan.Printf("\n◆ GoLite [LOAD]  %s\n", filename)
	cDim.Println("─────────────────────────────────────────")

	d := diag.New(filename)
	pr, err := parser.Parse(filename, d)
	if err != nil {
		cRed.Printf("parse error: %v\n", err)
		return
	}
	an := analyzer.New(pr, d)
	ar, err := an.Analyze()
	if err != nil {
		d.Print()
		return
	}
	builder := ir.NewBuilder(ar, d)
	fns, err := builder.Build()
	if err != nil {
		cRed.Printf("ir error: %v\n", err)
		return
	}
	opt := optimizer.New(d)
	fns = opt.Optimize(fns)
	gen := sqlitegen.New(ar)
	sqlOut := gen.Generate(fns)
	d.Print()

	// Execute only DDL (CREATE TABLE).
	created := 0
	for _, stmt := range splitSemicolon(sqlOut) {
		stmt = strings.TrimSpace(stmt)
		if strings.HasPrefix(strings.ToUpper(stmt), "CREATE TABLE") {
			if _, err := r.db.Exec(stmt); err != nil {
				cRed.Printf("DDL error: %v\n", err)
			} else {
				created++
			}
		}
	}
	cGreen.Printf("✓ Loaded — %d struct(s), %d function(s), %d table(s) created\n",
		len(pr.Structs), len(pr.Functions), created)

	// Show the compiled queries (SELECT only) as reference — not DDL spam.
	for _, stmt := range splitSemicolon(sqlOut) {
		stmt = strings.TrimSpace(stmt)
		upper := strings.ToUpper(stmt)
		if strings.HasPrefix(upper, "SELECT") {
			cDim.Println("\n-- Compiled query:")
			cYellow.Println(stmt + ";")
		}
	}
	fmt.Println()
}

func (r *REPL) cmdExport(query, csvFile string) {
	rows, err := r.db.Query(query)
	if err != nil {
		cRed.Printf("error: %v\n", err)
		return
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	f, err := os.Create(csvFile)
	if err != nil {
		cRed.Printf("cannot create file: %v\n", err)
		return
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write(cols)
	count := 0
	for rows.Next() {
		vals := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		rows.Scan(ptrs...)
		row := make([]string, len(cols))
		for i, v := range vals {
			row[i] = formatValue(v)
		}
		w.Write(row)
		count++
	}
	w.Flush()
	cGreen.Printf("✓ Exported %d row(s) to %s\n", count, csvFile)
}

func (r *REPL) cmdHistory() {
	if len(r.history) == 0 {
		cDim.Println("No history yet.")
		return
	}
	for i, h := range r.history {
		fmt.Printf("  %s  %s\n", cDim.Sprintf("%3d", i+1), h)
	}
}

func (r *REPL) cmdSize() {
	var pageSize, pageCount int
	r.db.QueryRow("PRAGMA page_size;").Scan(&pageSize)
	r.db.QueryRow("PRAGMA page_count;").Scan(&pageCount)
	cCyan.Printf("Database size: %s\n", formatBytes(pageSize*pageCount))
}

func (r *REPL) cmdIndexes() {
	rows, _ := r.db.Query(`SELECT name, tbl_name, sql FROM sqlite_master WHERE type='index' AND sql IS NOT NULL ORDER BY tbl_name;`)
	if rows == nil {
		return
	}
	defer rows.Close()
	tbl := tablewriter.NewWriter(os.Stdout)
	tbl.SetHeader([]string{"INDEX", "TABLE", "DEFINITION"})
	tbl.SetBorder(true)
	tbl.SetHeaderColor(
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
	)
	count := 0
	for rows.Next() {
		var name, tblName, sql string
		rows.Scan(&name, &tblName, &sql)
		tbl.Append([]string{name, tblName, truncate(sql, 55)})
		count++
	}
	if count == 0 {
		cDim.Println("No user-defined indexes.")
		return
	}
	tbl.Render()
}

func (r *REPL) cmdFunctions() {
	cCyan.Println("\n◆ Available SQL Functions")
	cDim.Println("─────────────────────────────────────────")
	funcs := [][]string{
		{"COUNT(*) / COUNT(col)", "aggregate", "Count rows / non-NULL values"},
		{"SUM(col)", "aggregate", "Sum of numeric values"},
		{"AVG(col)", "aggregate", "Average value"},
		{"MIN(col) / MAX(col)", "aggregate", "Min / Max value"},
		{"GROUP_CONCAT(col,sep)", "aggregate", "Concatenate values"},
		{"UPPER(s) / LOWER(s)", "string", "Case conversion"},
		{"LENGTH(s)", "string", "String length"},
		{"SUBSTR(s,start,len)", "string", "Extract substring"},
		{"TRIM(s) / LTRIM / RTRIM", "string", "Strip whitespace"},
		{"REPLACE(s,old,new)", "string", "Replace occurrences"},
		{"INSTR(s,sub)", "string", "Find substring (1-based)"},
		{"PRINTF(fmt,...)", "string", "Format string (like sprintf)"},
		{"LIKE / GLOB", "string", "Pattern matching"},
		{"ABS(n)", "numeric", "Absolute value"},
		{"ROUND(n,d)", "numeric", "Round to d decimals"},
		{"CAST(n AS type)", "numeric", "Type conversion"},
		{"RANDOM()", "numeric", "Random 64-bit integer"},
		{"MAX(a,b) / MIN(a,b)", "numeric", "Two-arg max/min"},
		{"DATE('now') / TIME('now')", "datetime", "Current date / time"},
		{"DATETIME('now')", "datetime", "Current date+time"},
		{"STRFTIME(fmt,time)", "datetime", "Format datetime"},
		{"JULIANDAY(time)", "datetime", "Julian day number"},
		{"UNIXEPOCH(time)", "datetime", "Unix timestamp"},
		{"COALESCE(a,b,...)", "null", "First non-NULL value"},
		{"IFNULL(a,b)", "null", "b if a is NULL"},
		{"NULLIF(a,b)", "null", "NULL if a equals b"},
		{"IIF(cond,a,b)", "null", "Inline if-else"},
		{"TYPEOF(v)", "type", "SQLite type name of value"},
		{"golite_version()", "golite", "GoLite runtime version string"},
		{"golite_typeof(v)", "golite", "GoLite type of value"},
		{"golite_clamp(v,lo,hi)", "golite", "Clamp value to [lo, hi]"},
	}
	tbl := tablewriter.NewWriter(os.Stdout)
	tbl.SetHeader([]string{"FUNCTION", "CATEGORY", "DESCRIPTION"})
	tbl.SetBorder(true)
	tbl.SetHeaderColor(
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
		tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor},
	)
	tbl.SetColumnColor(
		tablewriter.Colors{tablewriter.FgGreenColor},
		tablewriter.Colors{tablewriter.FgYellowColor},
		tablewriter.Colors{tablewriter.FgWhiteColor},
	)
	for _, fn := range funcs {
		tbl.Append(fn)
	}
	tbl.Render()
}

// ─── welcome + help ───────────────────────────────────────────────────────────

func (r *REPL) printWelcome() {
	fmt.Println()
	cCyan.Println("  ██████╗  ██████╗ ██╗     ██╗████████╗███████╗")
	cCyan.Println(" ██╔════╝ ██╔═══██╗██║     ██║╚══██╔══╝██╔════╝")
	cCyan.Println(" ██║  ███╗██║   ██║██║     ██║   ██║   █████╗  ")
	cCyan.Println(" ██║   ██║██║   ██║██║     ██║   ██║   ██╔══╝  ")
	cCyan.Println(" ╚██████╔╝╚██████╔╝███████╗██║   ██║   ███████╗")
	cCyan.Println("  ╚═════╝  ╚═════╝ ╚══════╝╚═╝   ╚═╝   ╚══════╝")
	fmt.Println()
	cWhite.Println("  GoLite v2.0 — Interactive SQL Terminal")
	cDim.Printf("  Database : %s\n", r.dsn)
	cDim.Println("  .help for commands   |   SQL ends with ;   |   .quit to exit")
	fmt.Println()
}

func (r *REPL) printHelp() {
	fmt.Println()
	cCyan.Println("◆ GoLite REPL — Commands")
	cDim.Println("──────────────────────────────────────────────────────")

	cmds := [][]string{
		{".load <file.go>", "Compile Go source and create its tables in the DB"},
		{".tables", "List all tables and views"},
		{".schema <table>", "Show CREATE SQL + column info for a table"},
		{".indexes", "List all user-defined indexes"},
		{".functions", "Show all available SQL functions"},
		{".export \"SELECT...\" file.csv", "Export query results to CSV"},
		{".history", "Show command history"},
		{".size", "Show database file size"},
		{".databases", "List attached databases"},
		{".clear / .cls", "Clear the screen"},
		{".help / .h", "Show this help"},
		{".quit / .exit / .q", "Exit the terminal"},
	}
	for _, c := range cmds {
		fmt.Printf("  %-38s %s\n", cGreen.Sprint(c[0]), cDim.Sprint(c[1]))
	}

	fmt.Println()
	cCyan.Println("◆ SQL Examples")
	cDim.Println("──────────────────────────────────────────────────────")
	examples := []string{
		"SELECT * FROM users WHERE score > 80;",
		"SELECT COUNT(*), AVG(score) FROM users;",
		"SELECT * FROM users WHERE age > 18 AND score > 70;",
		"SELECT * FROM users ORDER BY score DESC LIMIT 10;",
		"SELECT u.name, o.revenue FROM users u JOIN orders o ON u.id = o.user_id;",
		"INSERT INTO users (id, name, score) VALUES (1, 'Alice', 95.5);",
		"UPDATE users SET score = score + 5 WHERE id = 1;",
		"DELETE FROM users WHERE score < 10;",
		"CREATE INDEX idx_score ON users(score);",
		"EXPLAIN QUERY PLAN SELECT * FROM users WHERE score > 80;",
		"WITH top AS (SELECT * FROM users ORDER BY score DESC LIMIT 5) SELECT * FROM top;",
	}
	for _, ex := range examples {
		fmt.Printf("  %s\n", cYellow.Sprint(ex))
	}
	fmt.Println()
}

// ─── autocomplete ─────────────────────────────────────────────────────────────

func buildCompleter() *readline.PrefixCompleter {
	return readline.NewPrefixCompleter(
		readline.PcItem(".help"),
		readline.PcItem(".quit"),
		readline.PcItem(".exit"),
		readline.PcItem(".tables"),
		readline.PcItem(".schema"),
		readline.PcItem(".load"),
		readline.PcItem(".export"),
		readline.PcItem(".history"),
		readline.PcItem(".clear"),
		readline.PcItem(".indexes"),
		readline.PcItem(".functions"),
		readline.PcItem(".size"),
		readline.PcItem(".databases"),
		readline.PcItem("SELECT"),
		readline.PcItem("INSERT INTO"),
		readline.PcItem("UPDATE"),
		readline.PcItem("DELETE FROM"),
		readline.PcItem("CREATE TABLE"),
		readline.PcItem("CREATE INDEX"),
		readline.PcItem("CREATE VIEW"),
		readline.PcItem("DROP TABLE"),
		readline.PcItem("ALTER TABLE"),
		readline.PcItem("EXPLAIN QUERY PLAN"),
		readline.PcItem("WITH"),
		readline.PcItem("PRAGMA"),
		readline.PcItem("WHERE"),
		readline.PcItem("GROUP BY"),
		readline.PcItem("ORDER BY"),
		readline.PcItem("HAVING"),
		readline.PcItem("LIMIT"),
		readline.PcItem("JOIN"),
		readline.PcItem("LEFT JOIN"),
		readline.PcItem("INNER JOIN"),
		readline.PcItem("COUNT("),
		readline.PcItem("SUM("),
		readline.PcItem("AVG("),
		readline.PcItem("MIN("),
		readline.PcItem("MAX("),
		readline.PcItem("UPPER("),
		readline.PcItem("LOWER("),
		readline.PcItem("LENGTH("),
		readline.PcItem("SUBSTR("),
		readline.PcItem("COALESCE("),
		readline.PcItem("ROUND("),
		readline.PcItem("ABS("),
		readline.PcItem("DATE("),
		readline.PcItem("DATETIME("),
		readline.PcItem("STRFTIME("),
		readline.PcItem("REPLACE("),
		readline.PcItem("TRIM("),
		readline.PcItem("TYPEOF("),
		readline.PcItem("CAST("),
		readline.PcItem("IIF("),
		readline.PcItem("IFNULL("),
		readline.PcItem("NULLIF("),
		readline.PcItem("golite_version()"),
		readline.PcItem("golite_typeof("),
		readline.PcItem("golite_clamp("),
	)
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func buildPrompt(dsn string) string {
	db := "memory"
	if dsn != ":memory:" && dsn != "" {
		db = filepath.Base(dsn)
		db = strings.TrimSuffix(db, filepath.Ext(db))
	}
	return color.CyanString("golite") +
		color.HiBlackString("[") +
		color.GreenString(db) +
		color.HiBlackString("]") +
		color.CyanString("> ")
}

func buildHeaderColors(n int) []tablewriter.Colors {
	c := make([]tablewriter.Colors, n)
	for i := range c {
		c[i] = tablewriter.Colors{tablewriter.Bold, tablewriter.FgCyanColor}
	}
	return c
}

func buildColumnColors(n int) []tablewriter.Colors {
	c := make([]tablewriter.Colors, n)
	for i := range c {
		c[i] = tablewriter.Colors{tablewriter.FgWhiteColor}
	}
	return c
}

func formatValue(v interface{}) string {
	if v == nil {
		return color.HiBlackString("NULL")
	}
	switch val := v.(type) {
	case []byte:
		return string(val)
	case int64:
		return fmt.Sprintf("%d", val)
	case float64:
		return fmt.Sprintf("%g", val)
	default:
		return fmt.Sprintf("%v", val)
	}
}

func formatBytes(b int) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(1024), 0
	for n := b / 1024; n >= 1024; n /= 1024 {
		div *= 1024
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func splitSemicolon(sql string) []string {
	var stmts []string
	var cur strings.Builder
	inStr := false
	for _, ch := range sql {
		if ch == '\'' {
			inStr = !inStr
		}
		if ch == ';' && !inStr {
			if s := strings.TrimSpace(cur.String()); s != "" {
				stmts = append(stmts, s)
			}
			cur.Reset()
			continue
		}
		cur.WriteRune(ch)
	}
	if s := strings.TrimFunc(cur.String(), unicode.IsSpace); s != "" {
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
