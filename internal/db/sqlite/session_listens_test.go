package sqlite

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/models"
	"github.com/ebrgr/TuneTrail/internal/testfixtures"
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

// TestSessionListensPerformance095 times the session reads of the history page over a
// large synthetic history on the real schema and driver. Opt-in: TUNETRAIL_SESSIONS_PERF=1.
func TestSessionListensPerformance095(t *testing.T) {
	if os.Getenv("TUNETRAIL_SESSIONS_PERF") != "1" {
		t.Skip("set TUNETRAIL_SESSIONS_PERF=1 to measure")
	}
	for _, size := range []int{100_000, 300_000, 1_000_000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			s, _, _ := migrationDB(t, currentSchemaVersion)
			testfixtures.Profile(t, s, 1, "perf", "Perf", 1)
			execSQL(t, s, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<400)
				INSERT INTO artists(id) SELECT i FROM n`)
			execSQL(t, s, `INSERT INTO artist_aliases SELECT id,'Artist '||id,'Canonical',1 FROM artists`)
			execSQL(t, s, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<2000)
				INSERT INTO releases(id,various_artists) SELECT i,0 FROM n`)
			execSQL(t, s, `INSERT INTO release_aliases SELECT id,'Album '||id,'Canonical',1 FROM releases`)
			execSQL(t, s, `INSERT INTO artist_releases SELECT 1+(id-1)/5,id,1 FROM releases`)
			execSQL(t, s, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<20000)
				INSERT INTO tracks(id,release_id,duration) SELECT i,1+(i-1)/10,180 FROM n`)
			execSQL(t, s, `INSERT INTO track_aliases SELECT id,'Track '||id,'Canonical',1 FROM tracks`)
			execSQL(t, s, `INSERT INTO artist_tracks SELECT 1+(id-1)/50,id,1 FROM tracks`)
			// Sessions of 12 listens, four minutes apart, followed by a long pause.
			execSQL(t, s, `WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i<?)
				INSERT INTO listens(profile_id,track_id,listened_at,origin) SELECT 1,1+(i*7919)%20000,1300000000+i*240+(i/12)*7200,'listenbrainz_api' FROM n`, size-1)
			ctx := db.WithProfile(t.Context(), 1)
			median := func(run func()) time.Duration {
				times := make([]time.Duration, 5)
				for i := range times {
					start := time.Now()
					run()
					times[i] = time.Since(start)
				}
				slices.Sort(times)
				return times[2]
			}
			for _, page := range []int{1, size / 200} {
				opts := db.GetItemsOpts{Page: page, Limit: 100, Timeframe: db.Timeframe{Period: db.PeriodAllTime, Timezone: time.UTC}}
				var result *db.PaginatedResponse[*models.Listen]
				today := median(func() {
					var err error
					result, err = s.GetListensPaginated(ctx, opts)
					require.NoError(t, err)
				})
				first := result.Items[0]
				cursor := db.SessionListen{EventID: first.EventID, TrackID: first.Track.ID, ListenedAt: first.Time.Unix()}
				added := median(func() {
					_, err := s.GetSessionListens(ctx, cursor, true, 500)
					require.NoError(t, err)
					older, err := s.GetSessionListens(ctx, cursor, false, 600)
					require.NoError(t, err)
					require.NotEmpty(t, older)
				})
				t.Logf("page %d: history read %s, session reads %s", page, today.Round(10*time.Microsecond), added.Round(10*time.Microsecond))
			}
		})
	}
}
