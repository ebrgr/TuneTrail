//go:build !race

package sqlite

// raceEnabled reports a -race build; timing tests skip under the race detector.
const raceEnabled = false
