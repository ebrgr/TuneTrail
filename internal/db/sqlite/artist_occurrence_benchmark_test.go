package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/stretchr/testify/require"
)

// These wrappers are enabled only by the benchmark's Go overlay, never by production code.
var artistReadCapture *[]artistReadStatement

type artistReadStatement struct {
	SQL  string
	Args []any
	Plan []string
}
type artistReadMeasurement struct {
	Events       int
	Name         string
	Milliseconds float64
	Statements   []artistReadStatement
	TimedOut     bool
}
type artistReadQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// captureArtistRead records the actual statement and arguments used by the measured public method.
func captureArtistRead(query string, args []any) {
	if artistReadCapture != nil {
		*artistReadCapture = append(*artistReadCapture, artistReadStatement{SQL: query, Args: append([]any(nil), args...)})
	}
}

// issue241Query captures statements only in the disposable measurement overlay.
func issue241Query(ctx context.Context, q artistReadQuerier, query string, args ...any) (*sql.Rows, error) {
	captureArtistRead(query, args)
	return q.QueryContext(ctx, query, args...)
}

// issue241QueryRow captures single-row statements in the same overlay.
func issue241QueryRow(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, query string, args ...any) *sql.Row {
	captureArtistRead(query, args)
	return q.QueryRowContext(ctx, query, args...)
}

// TestArtistOccurrenceMeasurements measures real methods and their exact SQL on synthetic data only.
func TestArtistOccurrenceMeasurements(t *testing.T) {
	output := os.Getenv("ISSUE241_MEASURE")
	if output == "" {
		t.Skip("explicit synthetic performance run only")
	}
	s := mergeFixture(t)
	execSQL(t, s, `DELETE FROM listens;
 WITH RECURSIVE n(i) AS(VALUES(3) UNION ALL SELECT i+1 FROM n WHERE i<1000)
 INSERT INTO artists(id) SELECT i FROM n;
 INSERT INTO artist_aliases SELECT id,'Fixture artist '||id,'User',1 FROM artists WHERE id>2;
 WITH RECURSIVE n(i) AS(VALUES(3) UNION ALL SELECT i+1 FROM n WHERE i<10002)
 INSERT INTO tracks(id,release_id,duration) SELECT i,1+i%2,180 FROM n;
 INSERT INTO track_aliases SELECT id,'Fixture track '||id,'User',1 FROM tracks WHERE id>2;
 INSERT INTO artist_tracks SELECT 1+id%1000,id,1 FROM tracks WHERE id>2;
 INSERT INTO occurrences(id,recording_id,presented_title) SELECT 10000+id,recording_id,'Standalone '||id FROM occurrences WHERE id BETWEEN 3 AND 1002;
 INSERT INTO occurrence_credits(occurrence_id,position,artist_id,name) SELECT id,0,1+id%1000,'Fixture artist '||(1+id%1000) FROM occurrences WHERE id>10002;
 INSERT INTO occurrence_credits(occurrence_id,position,artist_id,name) SELECT track_id,0,artist_id,'Fixture artist '||artist_id FROM artist_tracks WHERE track_id%10=0;
 INSERT INTO occurrence_credits(occurrence_id,position,artist_id,name) SELECT occurrence_id,1,artist_id,name FROM occurrence_credits WHERE occurrence_id%20=0;`)
	execSQL(t, s, `UPDATE artists SET image='114611a8-4137-4cc8-bd82-64bdf6a7c427' WHERE id=1`)
	ctx := db.WithProfile(t.Context(), 1)
	all := db.Timeframe{FromUnix: 1, ToUnix: 2000000}
	opts := db.GetItemsOpts{Page: 1, Limit: 25, ArtistID: 1, Timeframe: all}
	cases := map[string]func() error{
		"image_scope": func() error {
			_, e := s.ListeningImageExists(ctx, uuid.MustParse("114611a8-4137-4cc8-bd82-64bdf6a7c427"), 1, 0)
			return e
		},
		"profile_track_delete_preview": func() error { _, e := s.PreviewProfileDelete(ctx, 1, "track", 1); return e },
		"catalog_track_preview": func() error {
			_, e := s.PreviewCatalogMutation(ctx, db.CatalogPlan{Action: "delete", Kind: "track", From: 10922})
			return e
		},
		"artist_page":    func() error { _, e := s.GetArtist(ctx, db.GetArtistOpts{ID: 1}); return e },
		"artist_ranking": func() error { _, e := s.GetTopArtistsPaginated(ctx, opts); return e },
		"artist_count":   func() error { _, e := s.CountArtists(ctx, all); return e },
		"artist_new":     func() error { _, e := s.CountNewArtists(ctx, all); return e },
		"artist_listens": func() error {
			_, e := s.CountListensToItem(ctx, db.TimeListenedOpts{ArtistID: 1, Timeframe: all})
			return e
		},
		"artist_time": func() error {
			_, e := s.CountTimeListenedToItem(ctx, db.TimeListenedOpts{ArtistID: 1, Timeframe: all})
			return e
		},
		"artist_search":   func() error { _, e := s.SearchArtists(ctx, "One"); return e },
		"artist_history":  func() error { _, e := s.GetListensPaginated(ctx, opts); return e },
		"artist_tracks":   func() error { _, e := s.GetTopTracksPaginated(ctx, opts); return e },
		"artist_interest": func() error { _, e := s.GetInterest(ctx, db.GetInterestOpts{ArtistID: 1, Buckets: 12}); return e },
		"artist_activity": func() error {
			_, e := s.GetListenActivity(ctx, db.ListenActivityOpts{ArtistID: 1, Year: 1970})
			return e
		},
		"artist_streak":          func() error { _, e := s.GetListenStreak(ctx, db.ListenActivityOpts{ArtistID: 1}); return e },
		"artist_longest":         func() error { _, e := s.GetLongestListenStreak(ctx, db.ListenActivityOpts{ArtistID: 1}); return e },
		"track_artists":          func() error { _, e := s.GetArtistsForTrack(ctx, 10922); return e },
		"track_page":             func() error { _, e := s.GetTrack(ctx, db.GetTrackOpts{ID: 10922}); return e },
		"profile_delete_preview": func() error { _, e := s.PreviewProfileDelete(ctx, 1, "artist", 1); return e },
		"catalog_delete_preview": func() error {
			_, e := s.PreviewCatalogMutation(ctx, db.CatalogPlan{Action: "delete", Kind: "artist", From: 1})
			return e
		},
		"catalog_merge_preview": func() error {
			_, e := s.PreviewCatalogMutation(ctx, db.CatalogPlan{Action: "merge", Kind: "artist", From: 1, To: 2})
			return e
		},
	}
	names := make([]string, 0, len(cases))
	for name := range cases {
		only := os.Getenv("ISSUE241_ONLY")
		if only == "" || strings.Contains(","+only+",", ","+name+",") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var results []artistReadMeasurement
	previous := 0
	for _, events := range []int{300000, 1000000} {
		execSQL(t, s, fmt.Sprintf(`WITH RECURSIVE n(i) AS(VALUES(%d) UNION ALL SELECT i+1 FROM n WHERE i<%d)
 INSERT INTO listens(profile_id,track_id,listened_at,duration_played)
 SELECT CASE WHEN i%%5=0 THEN 2 ELSE 1 END,
 CASE WHEN i%%10=1 THEN 10003+(i*7919)%%1000 ELSE 3+(i*7919)%%10000 END,i,180 FROM n; ANALYZE;`, previous+1, events))
		previous = events
		for _, name := range names {
			m := artistReadMeasurement{Events: events, Name: name}
			parent := ctx
			timed, cancel := context.WithTimeout(parent, 5*time.Second)
			ctx = timed
			artistReadCapture = &m.Statements
			started := time.Now()
			err := cases[name]()
			elapsed := time.Since(started)
			artistReadCapture = nil
			cancel()
			ctx = parent
			m.TimedOut = errors.Is(err, context.DeadlineExceeded) || errors.Is(timed.Err(), context.DeadlineExceeded)
			if !m.TimedOut {
				require.NoError(t, err, name)
			}
			m.Milliseconds = float64(elapsed) / float64(time.Millisecond)
			for i := range m.Statements {
				st := &m.Statements[i]
				rows, err := s.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+st.SQL, st.Args...)
				require.NoError(t, err)
				for rows.Next() {
					var id, parent, unused int
					var detail string
					require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
					st.Plan = append(st.Plan, detail)
				}
				require.NoError(t, rows.Err())
				require.NoError(t, rows.Close())
			}
			var samples []time.Duration
			for repeat := 0; repeat < 3 && !m.TimedOut && elapsed < time.Second; repeat++ {
				start := time.Now()
				require.NoError(t, cases[name](), name)
				samples = append(samples, time.Since(start))
			}
			sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
			if len(samples) == 3 {
				m.Milliseconds = float64(samples[1]) / float64(time.Millisecond)
			}
			results = append(results, m)
			checkpoint, err := json.MarshalIndent(results, "", "  ")
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(output, checkpoint, 0600))
			t.Logf("%d %s %.3fms", events, name, m.Milliseconds)
		}
	}
	data, err := json.MarshalIndent(results, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(output, data, 0600))
}
