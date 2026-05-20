package main

// User represents a user record.
type User struct {
	ID     int
	Name   string
	Age    int
	Score  float64
	Region string
	Active bool
}

// ActiveUsers filters users that are active and have a high score.
// GoLite compiles: WHERE active = 1 AND score > 80
func ActiveUsers(users []User) []User {
	var out []User
	for _, u := range users {
		if u.Active && u.Score > 80 {
			out = append(out, u)
		}
	}
	return out
}

// EUAdultUsers filters users from the EU region who are adults.
// GoLite detects the string comparison u.Region == "EU"
// and compiles to: WHERE region = 'EU' AND age >= 18
func EUAdultUsers(users []User) []User {
	var out []User
	for _, u := range users {
		if u.Region == "EU" && u.Age >= 18 {
			out = append(out, u)
		}
	}
	return out
}

// ExcludeBannedRegions selects users NOT from a banned region.
// GoLite compiles != to <> in SQL.
func ExcludeBannedRegions(users []User) []User {
	var out []User
	for _, u := range users {
		if u.Region != "BANNED" {
			out = append(out, u)
		}
	}
	return out
}

// TopUsers returns users with score above 90, not from AP region.
func TopUsers(users []User) []User {
	var out []User
	for _, u := range users {
		if u.Score > 90 && u.Region != "AP" {
			out = append(out, u)
		}
	}
	return out
}
