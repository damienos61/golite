package main

// User represents a customer record.
type User struct {
	ID     int
	Name   string
	Region string
	Score  float64
}

// Order represents a sales order.
type Order struct {
	ID       int
	UserID   int
	Revenue  float64
	Category string
}

// UserOrders joins users and orders to get revenue per customer.
// GoLite detects the nested loop + equality condition and compiles
// this to an INNER JOIN.
func UserOrders(users []User, orders []Order) []User {
	var out []User
	for _, u := range users {
		for _, o := range orders {
			if u.ID == o.UserID {
				out = append(out, u)
			}
		}
	}
	return out
}

// HighValueEUOrders filters the join result to EU customers with revenue > 500.
func HighValueEUOrders(users []User, orders []Order) []User {
	var out []User
	for _, u := range users {
		for _, o := range orders {
			if u.ID == o.UserID {
				if u.Region == "EU" && o.Revenue > 500 {
					out = append(out, u)
				}
			}
		}
	}
	return out
}
