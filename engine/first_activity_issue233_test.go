package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// firstActivity233 returns the status and raw body of the ListenBrainz history API for a profile.
func firstActivity233(t *testing.T, a *profileTestApp, slug string) (int, string) {
	t.Helper()
	w := a.request("GET", "/apis/listenbrainz/1/user/"+slug+"/listens", "", "", false)
	return w.Code, w.Body.String()
}

// TestFirstActivityEmptyProfile233 reproduces ISSUE-233: a profile without
// listens must answer an empty oldest timestamp instead of a server failure.
func TestFirstActivityEmptyProfile233(t *testing.T) {
	a := newProfileTestApp(t)
	code, body := firstActivity233(t, a, "empty")
	require.Equal(t, 200, code, body)
	require.Contains(t, body, `"oldest_listen_ts":0`)
}

// TestFirstActivityWithHistory233 keeps the dated oldest timestamp for
// profiles with listens and keeps per-profile isolation untouched.
func TestFirstActivityWithHistory233(t *testing.T) {
	a := newProfileTestApp(t)
	ts := time.Date(2024, time.May, 6, 7, 8, 9, 0, time.UTC).Unix()
	w := a.request("POST", "/apis/listenbrainz/1/submit-listens", listenBody("single", "First Track", ts), "first-key", false)
	require.Equal(t, 200, w.Code, w.Body.String())
	resolveFixtureHistory(t, a)
	code, body := firstActivity233(t, a, "default")
	require.Equal(t, 200, code, body)
	require.Contains(t, body, `"oldest_listen_ts":1714979289`)
	// Another profile without listens still answers zero: no leak across profiles.
	code, body = firstActivity233(t, a, "second")
	require.Equal(t, 200, code, body)
	require.Contains(t, body, `"oldest_listen_ts":0`)
}

// TestFirstActivityStoreFailure233 keeps real storage failures private without
// exposing details to the client.
func TestFirstActivityStoreFailure233(t *testing.T) {
	a := newProfileTestApp(t)
	// Dropping the listens table keeps profile lookup alive and makes the
	// storage read fail with a real error, exercising the handler error branch.
	require.NoError(t, a.store.Exec("DROP TABLE listens"))
	code, body := firstActivity233(t, a, "default")
	require.Equal(t, 503, code, body)
	require.Contains(t, body, "Cannot fetch user listens right now.")
	require.NotContains(t, body, "no such table")
}
