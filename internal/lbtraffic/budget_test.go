package lbtraffic

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestOfficialBudget087 checks rate-limit cancellation without making any HTTP request.
func TestOfficialBudget087(t *testing.T) {
	require.True(t, Official("https://api.listenbrainz.org/1/export/"))
	require.True(t, Official("https://api.listenbrainz.org:443/1/export/"))
	for _, raw := range []string{"http://api.listenbrainz.org/1", "https://api.listenbrainz.org.evil/1", "https://user@api.listenbrainz.org/1", "https://api.listenbrainz.org/1?token=synthetic"} {
		require.False(t, Official(raw))
	}
	Observe("https://api.listenbrainz.org/1", http.Header{"X-Ratelimit-Reset-In": []string{"30"}}, 429)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, Wait(ctx, "https://api.listenbrainz.org/1/export/list"), context.DeadlineExceeded)
	require.NoError(t, Wait(t.Context(), "http://127.0.0.1/fixture"))
}
