package sqlite

import (
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/stretchr/testify/require"
	"testing"
)

// artistOccurrenceFixture has one album listen and one standalone listen by the same artist.
func artistOccurrenceFixture(t *testing.T) *Sqlite {
	t.Helper()
	s := mergeFixture(t)
	execSQL(t, s, `DELETE FROM listens;
 INSERT INTO occurrences(id,recording_id,presented_title) SELECT 3,recording_id,'Standalone' FROM occurrences WHERE id=1;
 INSERT INTO occurrence_credits(occurrence_id,position,artist_id,name) VALUES(3,0,1,'One');
 INSERT INTO listens(profile_id,track_id,listened_at,duration_played) VALUES(1,1,100,180),(1,3,200,60),(2,2,100,120);`)
	return s
}

// TestArtistOccurrenceRegression reproduces the missing standalone contribution before the fix.
func TestArtistOccurrenceRegression(t *testing.T) {
	s := artistOccurrenceFixture(t)
	ctx := db.WithProfile(t.Context(), 1)
	opts := db.GetItemsOpts{Page: 1, Limit: 10, Timeframe: db.Timeframe{Period: db.PeriodAllTime}}
	t.Run("ranking", func(t *testing.T) {
		r, err := s.GetTopArtistsPaginated(ctx, opts)
		require.NoError(t, err)
		require.Len(t, r.Items, 1)
		require.EqualValues(t, 2, r.Items[0].Item.ListenCount)
	})
	t.Run("history", func(t *testing.T) {
		opts.ArtistID = 1
		r, err := s.GetListensPaginated(ctx, opts)
		require.NoError(t, err)
		require.EqualValues(t, 2, r.TotalCount)
		require.Len(t, r.Items, 2)
	})
}
