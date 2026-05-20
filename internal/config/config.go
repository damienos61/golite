// Package config holds compile-time and runtime configuration for GoLite.
package config

// Config is the global GoLite configuration structure.
type Config struct {
	// Verbose enables detailed compilation traces.
	Verbose bool

	// OptimizationLevel controls how many optimizer passes are applied.
	// 0 = none, 1 = basic, 2 = full (default)
	OptimizationLevel int

	// OutputDir is where build artifacts (shared libraries) are written.
	OutputDir string

	// SQLiteDriver is the driver name used by database/sql ("sqlite3" by default).
	SQLiteDriver string

	// TargetDSN is the SQLite DSN used by the runtime engine.
	TargetDSN string
}

// Default returns a Config with sensible defaults.
func Default() *Config {
	return &Config{
		Verbose:           false,
		OptimizationLevel: 2,
		OutputDir:         "./out",
		SQLiteDriver:      "sqlite3",
		TargetDSN:         ":memory:",
	}
}
