package main

// Shared types file — demonstrates multi-file compilation.
// Run: golite sql examples/multifile/types.go examples/multifile/queries.go

// Customer represents a customer in the CRM.
type Customer struct {
	ID      int
	Name    string
	Country string
	Tier    string // "gold", "silver", "bronze"
	Balance float64
}

// Invoice represents a billing invoice.
type Invoice struct {
	ID         int
	CustomerID int
	Amount     float64
	Paid       bool
}
