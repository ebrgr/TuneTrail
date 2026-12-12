package engine

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// firstActivity233 returns the status and raw body of the first-activity API for a profile.
func firstActivity233(t *testing.T, a *profileTestApp, slug string) (int, string) {
	t.Helper()
	w := a.request("GET", "/apis/tunetrail/v1/profiles/"+slug+"/first-activity", "", "", false)
	return w.Code, w.Body.String()
}

// TestFirstActivityEmptyProfile233 reproduces ISSUE-233: a profile without
// listens must answer 200 with a null time instead of 500.
func TestFirstActivityEmptyProfile233(t *testing.T) {
	a := newProfileTestApp(t)
	code, body := firstActivity233(t, a, "empty")
	require.Equal(t, 200, code, body)
	require.JSONEq(t, `{"time":null}`, body)
}

// TestFirstActivityWithHistory233 keeps the original response shape for
// profiles with listens and keeps per-profile isolation untouched.
func TestFirstActivityWithHistory233(t *testing.T) {
	a := newProfileTestApp(t)
	ts := time.Date(2024, time.May, 6, 7, 8, 9, 0, time.UTC).Unix()
	w := a.request("POST", "/apis/listenbrainz/1/submit-listens", listenBody("single", "First Track", ts), "first-key", false)
	require.Equal(t, 200, w.Code, w.Body.String())
	resolveFixtureHistory(t, a)
	code, body := firstActivity233(t, a, "default")
	require.Equal(t, 200, code, body)
	require.JSONEq(t, `{"time":"2024-05-06T07:08:09Z"}`, body)
	// Another profile without listens still answers null: no leak across profiles.
	code, body = firstActivity233(t, a, "second")
	require.Equal(t, 200, code, body)
	require.JSONEq(t, `{"time":null}`, body)
}

// TestFirstActivityStoreFailure233 keeps real storage failures at 500 without
// exposing details to the client.
func TestFirstActivityStoreFailure233(t *testing.T) {
	a := newProfileTestApp(t)
	// Dropping the listens table keeps profile lookup alive and makes the
	// storage read fail with a real error, exercising the handler error branch.
	require.NoError(t, a.store.Exec("DROP TABLE listens"))
	code, body := firstActivity233(t, a, "default")
	require.Equal(t, 500, code, body)
	require.Contains(t, body, "failed to get first listen activity")
	require.NotContains(t, body, "no such table")
}
