# GoLite Architecture — v3

## Overview

GoLite is a **Go-to-SQL compiler** that translates a relational subset of Go
into optimised SQLite queries. It is structured as a classic multi-stage
compiler pipeline.

```
┌─────────────┐    ┌──────────┐    ┌──────────┐    ┌───────────┐    ┌──────────┐
│  Go Source  │───▶│  Parser  │───▶│ Analyzer │───▶│ IR Lower  │───▶│Optimizer │
│  (.go file) │    │(go/parser│    │ (semantic│    │ (AST→IR)  │    │ (5 pass) │
└─────────────┘    │   AST)   │    │  check)  │    │           │    │          │
                   └──────────┘    └──────────┘    └───────────┘    └──────────┘
                                                                          │
         ┌────────────────────────────────────────────────────────────────┘
         │
         ▼
    ┌──────────┐    ┌──────────────┐    ┌────────────┐
    │SQL Codegen│──▶│  .db Export  │    │  .so Build │
    │(sqlitegen)│   │  (runtime)   │    │ (sobuilder)│
    └──────────┘    └──────────────┘    └────────────┘
         │
         ▼
    ┌──────────┐
    │   REPL   │
    │(readline)│
    └──────────┘
```

## Packages

### `internal/parser`
Wraps `go/parser` and `go/ast` to extract **StructDecl** and **FuncDecl**
from Go source. Supports single-file and multi-file parsing (`ParseMulti`).

### `internal/analyzer`
Semantic analysis pass:
- Registers structs and functions in scoped symbol tables
- Validates forbidden constructs (`goroutines`, `chan`, `make`, etc.)
- Emits **"did you mean?"** hints using Levenshtein-based fuzzy matching

### `internal/ir`
The GoLite **Intermediate Representation**. Every Go construct has an IR node:

| Go Pattern                        | IR Node           | SQL Output              |
|-----------------------------------|-------------------|-------------------------|
| `for _, u := range users`        | `LoopIR`          | `FROM users`            |
| Nested `for` + equality cond      | `NestedLoopIR`    | `INNER JOIN ... ON`     |
| `if u.Score > 80`                 | `FilterIR`        | `WHERE score > 80`      |
| `u.Region == "EU"`                | `ConditionIR` (IsString=true) | `WHERE region = 'EU'` |
| `u.Region != "X"`                 | `ConditionIR`     | `WHERE region <> 'X'`  |
| `total += s.Amount`               | `AccumulateIR`    | `SUM(amount)`           |
| `count++`                         | `AccumulateIR`    | `COUNT(*)`              |
| `stats[s.Region] += s.Amount`    | `MapAccumulateIR` | `GROUP BY region, SUM`  |
| `out = append(out, u)`            | `AppendIR`        | projection              |
| `return out`                      | `ReturnIR`        | —                       |

### `internal/optimizer`
Five-pass optimiser over the IR tree:

1. **Constant Folding** — eliminates dead filters like `if 1 > 2`
2. **Dead Branch Elimination** — removes unreachable IR nodes
3. **Filter Push-down** — moves `FilterIR` before `AppendIR` for early pruning
4. **Predicate Simplification** — removes tautologies (`x = x`) and contradictions
5. **Compound Flattening** — simplifies nested `AND/OR` structures

### `internal/sqlitegen`
SQL code generator. Walks the IR and emits:
- `CREATE TABLE IF NOT EXISTS` from struct declarations
- `SELECT ... FROM` from loop scans
- `INNER JOIN ... ON` from `NestedLoopIR`
- `WHERE` clauses (including `'string'` literals and `<>` for `!=`)
- `GROUP BY + SUM(...)` from `MapAccumulateIR`
- `COUNT(*) / SUM(...)` from `AccumulateIR`
- `ORDER BY` and `LIMIT`

### `internal/diagnostics`
Rust/Clang-style diagnostic engine:
- Structured **Error / Warning / Note** levels
- Source-position metadata (`file:line:col`)
- Coloured terminal output
- **"Did you mean?"** suggestions via Levenshtein distance

### `internal/runtime`
Lightweight SQLite execution engine. Powers:
- `.db` file export (auto-executes DDL from compiled SQL)
- REPL `.load` command (auto-creates tables on Go file load)
- Statement splitting (semicolon-aware, respects SQL string literals)

### `internal/compiler`
Orchestrates the full pipeline. Modes:
- `ModeBuild` — emit SQL
- `ModeSQL` — emit optimised SQL
- `ModeIR` — dump IR tree
- `ModeExplain` — print compilation plan
- `ModeValidate` — check only, no output
- `ModeDB` — compile + write `.db` file

### `internal/repl`
Interactive SQL terminal with:
- `readline` with history and tab-completion
- Coloured table output via `tablewriter`
- `.load <file.go>` — compile Go and auto-execute DDL (no friction)
- `.export "SELECT..." file.csv` — CSV export
- `.schema`, `.tables`, `.indexes`, `.functions`, `.size`

### `internal/sobuilder`
SQLite shared-extension builder:
- Generates Go + CGO wrapper source for `.so`/`.dll`
- Compiles via `go build -buildmode=c-shared`
- Falls back to source-only output when CGO is unavailable

## REPL `.load` — Zero-Friction Workflow

**v2 problem**: `.load file.go` compiled the file and printed `CREATE TABLE`,
but the developer had to copy-paste the DDL manually.

**v3 fix**: `.load` now calls `runtime.Engine.ExecDDL()` automatically.
The developer types `.load file.go` → tables are created immediately →
`INSERT` statements work without any manual step.

## JOIN Detection Algorithm

1. IR Builder encounters a `*ast.RangeStmt`
2. `detectJoin()` checks if the body contains **exactly one** inner `*ast.RangeStmt`
3. Inside the inner loop, it looks for an `*ast.IfStmt` whose condition is
   a binary equality `==` linking the outer alias (`u.ID`) to the inner alias (`o.UserID`)
4. If found → emits `NestedLoopIR{Outer, Inner, JoinCond, JoinType="INNER"}`
5. SQL generator emits: `FROM outer_table AS u INNER JOIN inner_table AS o ON u.id = o.userid`

## GROUP BY Detection Algorithm

1. IR Builder encounters `*ast.AssignStmt` with `tok = ADD_ASSIGN (+=)`
2. LHS is `*ast.IndexExpr` (map subscript): `stats[s.Region]`
3. → Emits `MapAccumulateIR{MapVar="stats", KeyExpr="s.Region", ValueExpr="s.Amount"}`
4. SQL generator extracts the column from `KeyExpr` → `GROUP BY region`
5. Wraps `ValueExpr` in `SUM(...)` → `SUM(s.amount)`

## Multi-File Compilation

```bash
golite sql examples/multifile/types.go examples/multifile/queries.go
```

`ParseMulti` merges structs and functions from all files into a single
`ParseResult`. The analyzer and IR builder then process them as one unit,
allowing functions in `queries.go` to reference structs defined in `types.go`.
