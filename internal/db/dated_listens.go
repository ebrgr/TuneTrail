package db

import "time"

// DatedListenStart is 1971-01-01 00:00 UTC. Earlier listens have no reliable date.
const DatedListenStart int64 = 31536000

// DatedListenFrom clips calendar reads before converting seconds into local dates.
func DatedListenFrom(from time.Time) time.Time {
	if from.Unix() < DatedListenStart {
		return time.Unix(DatedListenStart, 0)
	}
	return from
}

// StatisticsTimeRange preserves all-time totals while excluding undated period events.
func StatisticsTimeRange(tf Timeframe) (time.Time, time.Time) {
	from, to := TimeframeToTimeRange(tf)
	if !tf.AllTime() {
		from = DatedListenFrom(from)
	}
	return from, to
}
