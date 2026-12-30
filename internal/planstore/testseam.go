package planstore

import "time"

// SetClock replaces the clock of new events, claims and compactions, for one test.
func SetClock(t interface{ Cleanup(func()) }, now func() time.Time) {
	old := eventClock
	eventClock = now
	t.Cleanup(func() { eventClock = old })
}
