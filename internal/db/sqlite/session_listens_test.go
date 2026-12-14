package sqlite

import (
	"testing"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/stretchr/testify/require"
)

// TestSessionListens095 checks the history order around a cursor, profile scope and durations.
func TestSessionListens095(t *testing.T) {
	s := mergeFixture(t)
	execSQL(t, s, `DELETE FROM listens`)
	execSQL(t, s, `UPDATE tracks SET duration=180 WHERE id=1`)
	execSQL(t, s, `INSERT INTO listens(profile_id,track_id,listened_at,event_id,duration_played,origin) VALUES
		(1,1,100,'a',NULL,'legacy'),(1,1,200,'b',90,'spotify_import'),(1,1,200,'c',NULL,'legacy'),(1,1,300,'d',NULL,'legacy'),(2,2,250,'x',NULL,'legacy')`)
	ctx := db.WithProfile(t.Context(), 1)
	// Two listens share a second: the event ID breaks the tie, as on the history page.
	cursor := db.SessionListen{EventID: "c", TrackID: 1, ListenedAt: 200}
	older, err := s.GetSessionListens(ctx, cursor, false, 10)
	require.NoError(t, err)
	require.Equal(t, []db.SessionListen{
		{EventID: "c", TrackID: 1, ListenedAt: 200, Origin: "legacy", Duration: 180},
		{EventID: "b", TrackID: 1, ListenedAt: 200, Origin: "spotify_import", Duration: 90},
		{EventID: "a", TrackID: 1, ListenedAt: 100, Origin: "legacy", Duration: 180},
	}, older)
	newer, err := s.GetSessionListens(ctx, cursor, true, 10)
	require.NoError(t, err)
	require.Equal(t, []db.SessionListen{{EventID: "d", TrackID: 1, ListenedAt: 300, Origin: "legacy", Duration: 180}}, newer)
	limited, err := s.GetSessionListens(ctx, cursor, false, 1)
	require.NoError(t, err)
	require.Len(t, limited, 1)
}
