package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestRediscoveryCutoff pins six calendar months with a clamped day and the civil start of day.
func TestRediscoveryCutoff(t *testing.T) {
	for _, tc := range []struct{ zone, now, want string }{
		{"UTC", "2026-12-13T15:00:00Z", "2026-06-13T00:00:00Z"},
		{"UTC", "2026-08-31T23:59:59Z", "2026-02-28T00:00:00Z"},
		{"UTC", "2024-08-31T00:00:00Z", "2024-02-29T00:00:00Z"},
		{"UTC", "2026-03-31T00:00:00Z", "2025-09-30T00:00:00Z"},
		// The day is taken in the request zone, not in UTC.
		{"Asia/Kathmandu", "2026-12-08T18:30:00Z", "2026-06-09T00:00:00+05:45"},
		// Target date across daylight saving time keeps the local midnight.
		{"America/New_York", "2026-09-08T12:00:00Z", "2026-03-08T00:00:00-05:00"},
		// Brazil skipped midnight on 4 November 2018: the civil day starts at 01:00.
		{"America/Sao_Paulo", "2019-05-04T12:00:00Z", "2018-11-04T01:00:00-02:00"},
	} {
		loc, err := time.LoadLocation(tc.zone)
		require.NoError(t, err)
		now, err := time.Parse(time.RFC3339, tc.now)
		require.NoError(t, err)
		want, err := time.Parse(time.RFC3339, tc.want)
		require.NoError(t, err)
		got := RediscoveryCutoff(now.In(loc))
		require.Equal(t, want.Unix(), got.Unix(), "%s %s: got %s", tc.zone, tc.now, got)
	}
}
