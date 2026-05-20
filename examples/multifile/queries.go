package main

// GoldCustomers returns all gold-tier customers.
func GoldCustomers(customers []Customer) []Customer {
	var out []Customer
	for _, c := range customers {
		if c.Tier == "gold" {
			out = append(out, c)
		}
	}
	return out
}

// UnpaidInvoices returns invoices that have not been paid.
func UnpaidInvoices(invoices []Invoice) []Invoice {
	var out []Invoice
	for _, inv := range invoices {
		if !inv.Paid {
			out = append(out, inv)
		}
	}
	return out
}

// CustomerInvoices joins customers to their invoices.
func CustomerInvoices(customers []Customer, invoices []Invoice) []Customer {
	var out []Customer
	for _, c := range customers {
		for _, inv := range invoices {
			if c.ID == inv.CustomerID {
				out = append(out, c)
			}
		}
	}
	return out
}
