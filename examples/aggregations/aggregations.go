package main

// Product represents a product record.
type Product struct {
	ID       int
	Name     string
	Category string
	Price    float64
	Stock    int
}

// Sale represents a sales transaction.
type Sale struct {
	ID        int
	ProductID int
	Amount    float64
	Region    string
}

// TotalRevenue accumulates all sale amounts.
// GoLite compiles total += s.Amount to SELECT SUM(amount) FROM sales.
func TotalRevenue(sales []Sale) float64 {
	total := 0.0
	for _, s := range sales {
		total += s.Amount
	}
	return total
}

// CountSales counts the number of sales records.
// GoLite compiles count++ to SELECT COUNT(*) FROM sales.
func CountSales(sales []Sale) int {
	count := 0
	for range sales {
		count++
	}
	return count
}

// RevenueByRegion groups sales by region and sums amount.
// GoLite detects the map accumulation pattern and compiles it to
// SELECT region, SUM(amount) AS sum_s_amount FROM sales GROUP BY region.
func RevenueByRegion(sales []Sale) map[string]float64 {
	stats := map[string]float64{}
	for _, s := range sales {
		stats[s.Region] += s.Amount
	}
	return stats
}

// PriceByCategory groups products by category and sums price.
// GoLite compiles this to SELECT category, SUM(price) GROUP BY category.
func PriceByCategory(products []Product) map[string]float64 {
	totals := map[string]float64{}
	for _, p := range products {
		totals[p.Category] += p.Price
	}
	return totals
}

// HighValueSales returns only sales where amount exceeds threshold.
func HighValueSales(sales []Sale) []Sale {
	var out []Sale
	for _, s := range sales {
		if s.Amount > 1000 {
			out = append(out, s)
		}
	}
	return out
}
