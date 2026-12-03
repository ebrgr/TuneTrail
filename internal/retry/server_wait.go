package retry

import (
	"net/http"
	"strings"
	"time"
)

// ServerWait returns the longest valid wait announced by Retry-After (seconds or HTTP date) and
// X-RateLimit-Reset-In (seconds), capped at limit. Invalid or past hints carry zero wait.
// ISSUE-086: shared by the relay and the enrichment lookups so both read the hints the same way.
func ServerWait(headers http.Header, now time.Time, limit time.Duration) time.Duration {
	if limit <= 0 {
		return 0
	}
	retryAfter := strings.TrimSpace(headers.Get("Retry-After"))
	wait, numeric := waitSeconds(retryAfter, limit)
	if !numeric {
		if at, err := http.ParseTime(retryAfter); err == nil {
			wait = min(max(at.Sub(now), 0), limit)
		}
	}
	reset, _ := waitSeconds(strings.TrimSpace(headers.Get("X-RateLimit-Reset-In")), limit)
	return max(wait, reset)
}

// waitSeconds accepts decimal digits and saturates at limit before any overflow can happen.
func waitSeconds(value string, limit time.Duration) (time.Duration, bool) {
	if value == "" {
		return 0, false
	}
	ceiling := int64(limit / time.Second)
	var seconds int64
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return 0, false
		}
		seconds = min(seconds*10+int64(digit-'0'), ceiling)
	}
	return min(time.Duration(seconds)*time.Second, limit), true
}
