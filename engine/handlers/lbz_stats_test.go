package handlers

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestLBZCalendarRanges guards the upstream previous-period semantics against rolling-window regressions.
func TestLBZCalendarRanges(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ value, from, to string }{
		{"week", "2026-11-30", "2026-12-07"}, {"month", "2026-11-01", "2026-12-01"}, {"quarter", "2026-07-01", "2026-10-01"}, {"half_yearly", "2026-01-01", "2026-07-01"}, {"year", "2025-01-01", "2026-01-01"}, {"this_week", "2026-12-07", "2026-12-14"}, {"this_month", "2026-12-01", "2027-01-01"}, {"this_year", "2026-01-01", "2027-01-01"},
	} {
		tf, err := lbzTimeframe(tc.value, now)
		require.NoError(t, err)
		require.Equal(t, tc.from, tf.From.Format("2006-01-02"))
		require.Equal(t, tc.to, tf.To.Add(time.Second).Format("2006-01-02"))
	}
}

// TestLBZ347ActivityBounds fixes upstream's two-period windows and UTC boundary behavior.
func TestLBZ347ActivityBounds(t *testing.T) {
	now := time.Date(2026, 12, 7, 0, 30, 0, 0, time.UTC)
	for _, tc := range []struct{ value, from, to, entity string }{
		{"all_time", "2002-01-01", "2026-12-07", "activity_year"},
		{"week", "2026-11-23", "2026-12-07", "activity_day"},
		{"this_week", "2026-11-23", "2026-12-07", "activity_day"},
		{"month", "2026-10-01", "2026-12-01", "activity_day"},
		{"this_month", "2026-11-01", "2026-12-07", "activity_day"},
		{"quarter", "2026-04-01", "2026-10-01", "activity_day"},
		{"half_yearly", "2025-07-01", "2026-07-01", "activity_month"},
		{"year", "2024-01-01", "2026-01-01", "activity_month"},
		{"this_year", "2025-01-01", "2026-12-07", "activity_month"},
	} {
		for _, zone := range []*time.Location{time.UTC, time.FixedZone("west", -3*3600), time.FixedZone("east", 14*3600)} {
			tf, entity, _, err := lbzActivityBounds(tc.value, now.In(zone))
			require.NoError(t, err)
			require.Equal(t, tc.from, tf.From.Format("2006-01-02"), tc.value)
			require.Equal(t, tc.to, tf.To.Add(time.Second).Format("2006-01-02"), tc.value)
			require.Equal(t, tc.entity, entity)
		}
	}
	for _, tc := range []struct{ now, rangeValue, from string }{
		{"2027-01-01", "this_month", "2026-11-01"},
		{"2027-01-01", "this_year", "2025-01-01"},
		{"2026-12-08", "this_week", "2026-11-30"},
	} {
		clock, err := time.Parse("2006-01-02", tc.now)
		require.NoError(t, err)
		tf, _, _, err := lbzActivityBounds(tc.rangeValue, clock)
		require.NoError(t, err)
		require.Equal(t, tc.from, tf.From.Format("2006-01-02"))
	}
}
