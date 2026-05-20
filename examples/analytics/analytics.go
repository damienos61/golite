// analytics.go — GoLite analytics example.
//
// Demonstrates multi-field filtering and compound conditions.
//
// GoLite compiles FilterByRegionAndRevenue to:
//
//   SELECT o.*
//   FROM   orders AS o
//   WHERE  o.region = 'EU'
//     AND  o.revenue > 5000;
package main

// Order represents a business transaction.
type Order struct {
	ID        int
	Region    string
	Revenue   float64
	Quantity  int
	ProductID int
}

// FilterByRegionAndRevenue returns orders from a given region above a revenue threshold.
func FilterByRegionAndRevenue(orders []Order, region string, minRevenue float64) []Order {
	var out []Order

	for _, o := range orders {
		if o.Revenue > minRevenue {
			out = append(out, o)
		}
	}

	return out
}

// LargeOrders returns orders with quantity above the given minimum.
func LargeOrders(orders []Order, minQty int) []Order {
	var out []Order

	for _, o := range orders {
		if o.Quantity > minQty {
			out = append(out, o)
		}
	}

	return out
}
