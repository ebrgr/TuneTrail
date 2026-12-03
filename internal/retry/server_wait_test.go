package retry

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestServerWait checks both hint formats, precedence, saturation and the caller's cap.
func TestServerWait(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	const limit = 24 * time.Hour
	for _, tc := range []struct {
		name, retry, reset string
		wait               time.Duration
	}{
		{"seconds", "5", "4", 5 * time.Second},
		{"spaces", " 5 ", "", 5 * time.Second},
		{"date", now.Add(time.Minute).Format(http.TimeFormat), "", time.Minute},
		{"reset wins", "7", "9", 9 * time.Second},
		{"invalid", "-1", "1.5", 0},
		{"signed", "+5", "", 0},
		{"past date", now.Add(-time.Hour).Format(http.TimeFormat), "", 0},
		{"seconds cap", "90000", "", limit},
		{"overflow", "9999999999999999999999999", "", limit},
		{"reset overflow", "", "9999999999999999999999999", limit},
		{"date cap", now.Add(48 * time.Hour).Format(http.TimeFormat), "", limit},
		{"invalid after saturation", "", "999999999999999999999x", 0},
		{"absent", "", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := make(http.Header)
			h.Set("Retry-After", tc.retry)
			h.Set("X-RateLimit-Reset-In", tc.reset)
			require.Equal(t, tc.wait, ServerWait(h, now, limit))
		})
	}
	require.Zero(t, ServerWait(http.Header{"Retry-After": {"5"}}, now, 0))
}
