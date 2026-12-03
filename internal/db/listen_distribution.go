package db

import "time"

// ListenInterval uses an inclusive start and exclusive end, in whole seconds.
type ListenInterval struct {
	From, To time.Time
}

// ListenDistribution contains both additive metrics for one interval.
type ListenDistribution struct {
	Listens, Seconds int64
}
