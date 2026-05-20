# GoLite v3

> **Go → SQLite compiler** — Write Go, get optimised SQL.

GoLite translates a relational subset of Go directly into optimised SQLite
queries, DDL, and (optionally) a native `.db` file or SQLite extension `.so`.

---

## What's New in v3

| Feature | Description |
|---|---|
| **JOIN detection** | Nested `for` loops with an equality condition compile to `INNER JOIN` |
| **GROUP BY** | `map[K]V` accumulation (`stats[s.Region] += s.Amount`) → `GROUP BY + SUM` |
| **String filters** | `u.Region == "EU"` → `WHERE region = 'EU'` (single-quoted) |
| **`!=` → `<>`** | Go's `!=` operator correctly emits SQL `<>` |
| **`count++`** | Increment pattern → `COUNT(*)` |
| **`total +=`** | Accumulation pattern → `SUM(field)` |
| **Multi-file** | `golite sql types.go queries.go` merges structs across files |
| **`.db` export** | `golite db file.go` writes a real SQLite database file |
| **`.so` builder** | `golite build file.go` generates a SQLite extension stub |
| **Did-you-mean** | Forbidden construct errors now include actionable hints |
| **REPL zero-friction** | `.load file.go` auto-executes DDL — no copy-paste |
| **Integration tests** | End-to-end tests run SQL in SQLite and verify results |

---

## Installation

```bash
git clone https://github.com/damienos61/golite
cd golite
go build -o golite ./cmd/golite
```

## Usage

```bash
# Interactive SQL terminal (in-memory)
golite repl

# Interactive SQL terminal (persistent)
golite repl mydb.sqlite

# Compile Go → SQL
golite sql examples/filtering/active_users.go

# Multi-file compilation (shared structs)
golite sql examples/multifile/types.go examples/multifile/queries.go

# Dump IR (intermediate representation)
golite ir examples/joins/join_example.go

# Compile + write a .db file
golite db examples/aggregations/aggregations.go

# Generate SQLite extension source
golite build examples/filtering/active_users.go

# Show compilation plan
golite explain examples/filtering/active_users.go

# Validate only (no output)
golite validate examples/filtering/active_users.go
```

---

## Pattern Reference

### Filtering

```go
// Simple numeric filter → WHERE score > 80
for _, u := range users {
    if u.Score > 80 {
        out = append(out, u)
    }
}
// SQL: SELECT * FROM users AS u WHERE u.score > 80;

// String equality → WHERE region = 'EU'
for _, u := range users {
    if u.Region == "EU" {
        out = append(out, u)
    }
}
// SQL: SELECT * FROM users AS u WHERE u.region = 'EU';

// Not equal → WHERE region <> 'BANNED'
for _, u := range users {
    if u.Region != "BANNED" {
        out = append(out, u)
    }
}
// SQL: SELECT * FROM users AS u WHERE u.region <> 'BANNED';
```

### JOIN

```go
// Nested loop + equality → INNER JOIN
for _, u := range users {
    for _, o := range orders {
        if u.ID == o.UserID {
            out = append(out, u)
        }
    }
}
// SQL:
// SELECT u.*, o.*
// FROM   users AS u
// INNER JOIN orders AS o
//   ON u.id = o.userid;
```

### Aggregation

```go
// SUM from accumulation
total := 0.0
for _, s := range sales {
    total += s.Amount
}
// SQL: SELECT SUM(s.amount) AS total FROM sales AS s;

// COUNT from increment
count := 0
for range users {
    count++
}
// SQL: SELECT COUNT(*) AS count FROM users;

// GROUP BY from map accumulation
stats := map[string]float64{}
for _, s := range sales {
    stats[s.Region] += s.Amount
}
// SQL:
// SELECT s.region, SUM(s.amount) AS sum_s_amount
// FROM   sales AS s
// GROUP BY s.region;
```

---

## REPL Commands

| Command | Description |
|---|---|
| `.load <file.go>` | Compile Go → auto-create tables (zero friction!) |
| `.tables` | List all tables |
| `.schema <table>` | Show CREATE SQL + column info |
| `.indexes` | List user-defined indexes |
| `.functions` | Show all available SQL functions |
| `.export "SELECT..." file.csv` | Export to CSV |
| `.history` | Command history |
| `.size` | Database file size |
| `.clear` | Clear screen |
| `.quit` | Exit |

---

## Running Tests

```bash
go test ./tests/... -v
```

---

## Architecture

See [docs/architecture.md](docs/architecture.md) for the full pipeline diagram,
node reference table, and algorithm descriptions.

---

## Roadmap

- **v3.1**: `ORDER BY` from `sort.Slice` pattern detection
- **v3.2**: `LIMIT` from slice operations (`users[:10]`)
- **v3.3**: `LEFT JOIN` detection (inner body without mandatory condition)
- **v3.4**: `HAVING` clause from post-aggregation filters
- **v3.5**: Full `.so` compilation with CGO virtual table registration
- **v4.0**: Type inference across multi-file packages

## License

MIT — see [LICENSE](LICENSE)
