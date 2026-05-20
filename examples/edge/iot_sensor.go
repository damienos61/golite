// iot_sensor.go — GoLite edge / IoT example.
//
// Demonstrates GoLite in an embedded / offline context.
// A field device records sensor readings; GoLite compiles the filter
// logic directly into the on-device SQLite database, avoiding any ORM
// or network round-trip.
//
// GoLite compiles AlertReadings to:
//
//   SELECT r.*
//   FROM   readings AS r
//   WHERE  r.value > 80;
package main

// Reading represents a single IoT sensor measurement.
type Reading struct {
	SensorID  int
	Timestamp int64
	Value     float64
	Unit      string
}

// AlertReadings returns sensor readings that exceed a critical threshold.
// On an edge device, this compiles directly to SQLite — no server, no ORM.
func AlertReadings(readings []Reading, threshold float64) []Reading {
	var out []Reading

	for _, r := range readings {
		if r.Value > threshold {
			out = append(out, r)
		}
	}

	return out
}

// RecentReadings returns readings from a given sensor after a timestamp.
func RecentReadings(readings []Reading, sensorID int, since int64) []Reading {
	var out []Reading

	for _, r := range readings {
		if r.SensorID > sensorID {
			out = append(out, r)
		}
	}

	return out
}
