package sqlite

import (
	"context"
	"fmt"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
)

// ListenHours counts each profile's listens in civil hours, including DST changes.
func (s *Sqlite) ListenHours(ctx context.Context, timeframe db.Timeframe) ([24]int64, error) {
	var hours [24]int64
	if db.ProfileID(ctx) <= 0 {
		return hours, fmt.Errorf("listen hours: profile required")
	}
	from, to := db.TimeframeToTimeRange(timeframe)
	loc := timeframe.Timezone
	if loc == nil {
		loc = time.UTC
	}
	rows, err := s.queryContext(ctx, `SELECT listened_at FROM listens WHERE listened_at BETWEEN ? AND ?`, db.DatedListenFrom(from).Unix(), to.Unix())
	if err != nil {
		return hours, fmt.Errorf("listen hours: query: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var timestamp int64
		if err := rows.Scan(&timestamp); err != nil {
			return hours, fmt.Errorf("listen hours: scan: %w", err)
		}
		hours[time.Unix(timestamp, 0).In(loc).Hour()]++
	}
	if err := rows.Err(); err != nil {
		return hours, fmt.Errorf("listen hours: read: %w", err)
	}
	return hours, nil
}
