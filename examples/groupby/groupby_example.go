package main

// Employee represents a company employee.
type Employee struct {
	ID         int
	Name       string
	Department string
	Salary     float64
	Level      int
}

// SalaryByDepartment groups employees by department and sums salaries.
// GoLite compiles the map-accumulation pattern to:
// SELECT department, SUM(salary) AS sum_e_salary FROM employees GROUP BY department
func SalaryByDepartment(employees []Employee) map[string]float64 {
	deptTotal := map[string]float64{}
	for _, e := range employees {
		deptTotal[e.Department] += e.Salary
	}
	return deptTotal
}

// HeadcountByDepartment counts employees per department.
// TODO: GoLite v3 road-map — map[string]int COUNT pattern.
func HeadcountByDepartment(employees []Employee) map[string]float64 {
	counts := map[string]float64{}
	for _, e := range employees {
		counts[e.Department] += 1
	}
	return counts
}

// SeniorEngineers filters senior employees with level >= 5.
func SeniorEngineers(employees []Employee) []Employee {
	var out []Employee
	for _, e := range employees {
		if e.Department == "Engineering" && e.Level >= 5 {
			out = append(out, e)
		}
	}
	return out
}
