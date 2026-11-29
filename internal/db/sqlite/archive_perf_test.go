package sqlite

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/testfixtures"
	"github.com/stretchr/testify/require"
)

// TestArchiveOverlapPerformance times an overlapping restore over 300,000 synthetic listens on the
// real schema (ISSUE-252). It is opt-in: TUNETRAIL_ARCHIVE_PERF=1.
func TestArchiveOverlapPerformance(t *testing.T) {
	if os.Getenv("TUNETRAIL_ARCHIVE_PERF") != "1" {
		t.Skip("set TUNETRAIL_ARCHIVE_PERF=1 to measure")
	}
	ctx := t.Context()
	// One track per recording, ten tracks per album and fifty per artist.
	for _, size := range []struct{ overlapping, added int }{{6000, 1000}, {40000, 10000}} {
		t.Run(fmt.Sprintf("%d+%d", size.overlapping, size.added), func(t *testing.T) {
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
			execSQL(t, s, `WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i<299999)
				INSERT INTO listens(profile_id,track_id,listened_at,origin) SELECT 1,1+(i*7919)%20000,1600000000+i*60,'listenbrainz_api' FROM n`)
			// The file is another instance's export of part of that history plus unknown instants.
			var items []*db.ExportItem
			cursor := ""
			for len(items) < size.overlapping+size.added {
				page, err := s.GetExportPage(ctx, db.GetExportPageOpts{ProfileID: 1, AfterEventID: cursor, Limit: 1000})
				require.NoError(t, err)
				require.NotEmpty(t, page)
				cursor = page[len(page)-1].Cursor
				items = append(items, page...)
			}
			items = items[:size.overlapping+size.added]
			for i, item := range items {
				item.EventNamespace, item.CatalogNamespace = "foreign", "foreign"
				item.EventID = fmt.Sprintf("foreign-%d", i)
				if i >= size.overlapping {
					item.ListenedAt = item.ListenedAt.Add(30 * time.Second)
				}
			}
			for _, pass := range []string{"first", "second"} {
				start := time.Now()
				count, err := s.RestoreArchive(ctx, 1, items)
				require.NoError(t, err)
				t.Logf("%s restore of %d items: %s, saved %d; listens %d, occurrences %d, releases %d, artists %d", pass, len(items),
					time.Since(start).Round(time.Millisecond), count, scalar(t, s, `SELECT count(*) FROM listens`),
					scalar(t, s, `SELECT count(*) FROM occurrences`), scalar(t, s, `SELECT count(*) FROM releases`),
					scalar(t, s, `SELECT count(*) FROM artists`))
			}
		})
	}
}

// TestArchiveMatchPlans keeps every lookup of a restore on an index: none walks the history once
// per file listen, and the history of the profile is read once from a covering index (ISSUE-252).
func TestArchiveMatchPlans(t *testing.T) {
	s := mergeFixture(t)
	for _, check := range []struct {
		query string
		args  []any
		want  []string
	}{
		{archiveCandidatesQuery, []any{"local", 1, "[100]"}, []string{
			"SEARCH l USING INDEX idx_listens_profile_listened_at (profile_id=? AND listened_at=?)",
			"SEARCH a USING INDEX sqlite_autoindex_archive_events_2 (profile_id=? AND event_id=?)"}},
		{archiveIdentityQuery, []any{1, "n", "e", 1, "e", "n", "local"}, []string{
			"SEARCH archive_events USING INDEX sqlite_autoindex_archive_events_1 (profile_id=? AND namespace=? AND source_event_id=?)",
			"SEARCH listens USING"}},
		{archiveHistoryQuery, []any{1, true}, []string{
			"SEARCH listens USING COVERING INDEX idx_listens_profile_track (profile_id=?)",
			"SEARCH o USING INTEGER PRIMARY KEY", "SEARCH r USING INTEGER PRIMARY KEY"}},
	} {
		rows, err := s.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+check.query, check.args...)
		require.NoError(t, err)
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
			plan = append(plan, detail)
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		joined := strings.Join(plan, "\n")
		t.Log("\n" + joined)
		for _, want := range check.want {
			require.Contains(t, joined, want)
		}
		require.NotContains(t, joined, "SCAN l\n")
		require.NotContains(t, joined, "SCAN listens")
	}
}
