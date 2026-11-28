package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/testfixtures"
	"github.com/stretchr/testify/require"
)

// Tests for migration 031 (ISSUE-206): the review column, the origin CHECK and the export sequence on listens.

// Schema 30 objects that migration 031 removes.
var (
	removedTables   = []string{"event_origins", "listen_export_order", "profile_ingest_review"}
	removedTriggers = []string{"trg_identity_listen_origin_insert", "trg_listen_export_order"}
	// The indexes and triggers added by migration 032.
	addedObjects32 = []string{"idx_metadata_rules_order", "trg_ingest_normalization_immutable", "trg_enrichment_corrected_credit"}
	// The listen columns of schema 30; export_sequence is compared against listen_export_order.
	listenColumns30 = []string{"profile_id", "track_id", "listened_at", "user_id", "client", "event_id", "origin", "duration_played"}
)

// column reads one text column in query order.
func column(t *testing.T, s *Sqlite, query string, args ...any) []string {
	t.Helper()
	rows, err := s.db.Query(query, args...)
	require.NoError(t, err)
	defer rows.Close()
	var values []string
	for rows.Next() {
		var value string
		require.NoError(t, rows.Scan(&value))
		values = append(values, value)
	}
	require.NoError(t, rows.Err())
	return values
}

// insertListen adds one listen and returns the sequence number it received.
func insertListen(t *testing.T, s *Sqlite, profile, track int, event string) int {
	t.Helper()
	execSQL(t, s, `INSERT INTO listens(profile_id,track_id,listened_at,event_id) VALUES(?,?,500,?)`, profile, track, event)
	return scalar(t, s, `SELECT export_sequence FROM listens WHERE event_id=?`, event)
}

// pageEvents returns the event IDs of one export page and the boundary it reports.
func pageEvents(t *testing.T, s *Sqlite, profile int32, after string, through int64, limit int32) ([]string, int64) {
	t.Helper()
	items, err := s.GetExportPage(t.Context(), db.GetExportPageOpts{ProfileID: profile, AfterEventID: after, ThroughSequence: through, Limit: limit})
	require.NoError(t, err)
	var events []string
	for _, item := range items {
		events = append(events, item.Cursor)
		through = item.ThroughSequence
	}
	return events, through
}

// reopen closes a database file and opens it again, as a restart does.
func reopen(t *testing.T, s *Sqlite, path string) *Sqlite {
	t.Helper()
	if s != nil {
		require.NoError(t, s.db.Close())
	}
	conn, err := openExisting(path)
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	return &Sqlite{db: conn}
}

// seedSimplificationHistory builds a rich schema 30 database: receipts with their children, queued relay
// work, restore data, metadata, every review setting, and export numbers that differ from the row order.
func seedSimplificationHistory(t *testing.T) (*Sqlite, func(int64) error, string) {
	t.Helper()
	s, up, filename := seedSlimHistory(t)
	require.NoError(t, up(29))
	seedRelayQueue(t, s)
	require.NoError(t, up(30))
	// Profile 1 turned review off, 2 stored the default, 3 turned it off and 4 never chose.
	execSQL(t, s, `DELETE FROM profile_ingest_review;
		INSERT INTO profile_ingest_review VALUES(1,0),(2,1),(3,0);
		INSERT INTO archive_events VALUES(1,'fixture-namespace','source-event','current-api','listenbrainz_api','[]');
		INSERT INTO metadata_values(profile_id,artist_id,event_id,kind,value,instance,source,observed_at)
			VALUES(1,1,'current-api','genre','Rock','fixture','source-a','2026-01-02T00:00:00Z');
		DELETE FROM listens WHERE event_id='current-unreceipted';
		INSERT INTO listens(profile_id,track_id,listened_at,event_id,origin) VALUES(1,1,900,'reused-row','manual');
		DELETE FROM listens WHERE event_id='reused-row';
		INSERT INTO listens(profile_id,track_id,listened_at,event_id,origin) VALUES(1,1,901,'after-reuse','manual');
		INSERT INTO listens(profile_id,track_id,listened_at,event_id,origin) VALUES(1,1,902,'newest-deleted','manual');
		DELETE FROM listens WHERE event_id='newest-deleted';
		UPDATE listens SET user_id=profile_id,duration_played=length(event_id) WHERE event_id<>'legacy-v9'`)
	require.NotZero(t, scalar(t, s, `SELECT count(*) FROM listens l JOIN listen_export_order x USING(event_id) WHERE l.rowid<>x.sequence`),
		"the fixture needs export numbers that differ from rowids")
	return s, up, filename
}

// TestSimplificationMigrationFromV30 upgrades through bootstrap and compares every table, the export order,
// an export that had started before the upgrade, and the order of the remaining indexes and triggers.
func TestSimplificationMigrationFromV30(t *testing.T) {
	source, _, filename := seedSimplificationHistory(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "tunetrail.db")
	require.NoError(t, copyDatabase(filename, path))

	queries := map[string]string{}
	digests := map[string][32]byte{}
	for _, table := range schemaNames(t, source, "table") {
		if table == "goose_db_version" || slices.Contains(removedTables, table) {
			continue
		}
		columns := tableColumns(t, source, table)
		list := `"` + strings.Join(columns, `","`) + `"`
		queries[table] = fmt.Sprintf(`SELECT %s FROM %s ORDER BY %s`, list, table, list)
		digests[table] = queryDigest(t, source.db, queries[table])
	}
	require.Equal(t, listenColumns30, tableColumns(t, source, "listens"))
	for _, table := range []string{"listens", "ingest_events", "ingest_revisions", "ingest_observations", "enrichment_jobs",
		"enrichment_provider_runs", "enrichment_received_artist_credits", "outbox", "archive_events", "metadata_values"} {
		require.Positive(t, scalar(t, source, `SELECT count(*) FROM `+table), "the fixture needs rows in %s", table)
	}
	listens := listenAndCatalogDigests(t, source)
	relays := relayUpgradeDigests(t, source, relayState30)
	order := column(t, source, `SELECT event_id||':'||sequence FROM listen_export_order ORDER BY sequence`)
	rowOrder := column(t, source, `SELECT event_id FROM listens ORDER BY rowid`)
	review := column(t, source, `SELECT p.id||':'||coalesce(r.review,1) FROM listening_profiles p
		LEFT JOIN profile_ingest_review r ON r.profile_id=p.id ORDER BY p.id`)
	require.Equal(t, []string{"1:0", "2:1", "3:0", "4:1"}, review)
	highWater := scalar(t, source, `SELECT seq FROM sqlite_sequence WHERE name='listen_export_order'`)
	require.Greater(t, highWater, scalar(t, source, `SELECT max(sequence) FROM listen_export_order`))
	var objects []string
	for _, line := range creationOrder(t, source) {
		table := strings.Fields(line)[0]
		if !slices.Contains(removedTables, table) && !slices.ContainsFunc(removedTriggers, func(name string) bool { return strings.HasSuffix(line, " "+name) }) {
			objects = append(objects, line)
		}
	}
	// An export read its first page before the upgrade: this is the boundary and the page cursor it holds.
	boundary := int64(scalar(t, source, `SELECT max(sequence) FROM listen_export_order`))
	exported := column(t, source, `SELECT event_id FROM listens WHERE profile_id=1 ORDER BY event_id`)
	require.Greater(t, len(exported), 3)
	cursor, remaining := exported[1], exported[2:]

	upgraded := upgradeThroughBootstrap(t, dir)
	for table, query := range queries {
		require.Equal(t, digests[table], queryDigest(t, upgraded.db, query), table)
	}
	require.Equal(t, listens, listenAndCatalogDigests(t, upgraded))
	require.Equal(t, relays, relayUpgradeDigests(t, upgraded, relayState30))
	require.Equal(t, order, column(t, upgraded, `SELECT event_id||':'||export_sequence FROM listens ORDER BY export_sequence`))
	require.Equal(t, rowOrder, column(t, upgraded, `SELECT event_id FROM listens ORDER BY rowid`))
	require.Equal(t, review, column(t, upgraded, `SELECT id||':'||ingest_review FROM listening_profiles ORDER BY id`))
	require.Equal(t, []string{fmt.Sprintf("listens:%d", highWater)}, column(t, upgraded,
		`SELECT name||':'||seq FROM sqlite_sequence WHERE name IN ('listens','listens_new','listen_export_order')`))
	// Migration 032 only adds objects (ISSUE-193); the ones that existed keep their relative order.
	require.Equal(t, objects, slices.DeleteFunc(creationOrder(t, upgraded), func(line string) bool {
		return strings.HasPrefix(line, "identity_absences ") || slices.ContainsFunc(addedObjects32, func(name string) bool { return strings.HasSuffix(line, " "+name) })
	}))
	for _, name := range append(slices.Clone(removedTables), removedTriggers...) {
		require.Zero(t, scalar(t, upgraded, `SELECT count(*) FROM sqlite_schema WHERE name=?`, name), name)
	}
	// The column constraints of listens survive the rebuild.
	for _, change := range []string{`duration_played=-1`, `duration_played=1.5`} {
		require.ErrorContains(t, upgraded.Exec(`UPDATE listens SET `+change+` WHERE event_id='current-api'`), "CHECK constraint failed", change)
	}
	require.ErrorContains(t, upgraded.Exec(`INSERT INTO listens(profile_id,track_id,listened_at,event_id) VALUES(1,1,1,'')`), "CHECK constraint failed")

	// A listen added after the upgrade stays outside the boundary, and the started export ends as it would have.
	next := insertListen(t, upgraded, 1, 1, "zz-after-upgrade")
	require.Equal(t, highWater+1, next)
	resumed, _ := pageEvents(t, upgraded, 1, cursor, boundary, 1000)
	require.Equal(t, remaining, resumed)

	backups, err := filepath.Glob(path + ".pre-ingest-*.bak")
	require.NoError(t, err)
	require.Len(t, backups, 1)
	backup := reopen(t, nil, backups[0])
	require.NoError(t, checkDatabase(backup.db))
	require.Equal(t, 30, scalar(t, backup, `SELECT max(version_id) FROM goose_db_version`))
	require.Equal(t, order, column(t, backup, `SELECT event_id||':'||sequence FROM listen_export_order ORDER BY sequence`))
	for table, query := range queries {
		require.Equal(t, digests[table], queryDigest(t, backup.db, query), table)
	}

	// The migrated queue still delivers, and a second start accepts the database as it is.
	requireUsableRelay(t, upgraded)
	require.NoError(t, upgraded.db.Close())
	again := upgradeThroughBootstrap(t, dir)
	require.Greater(t, insertListen(t, again, 1, 1, "zz-second-start"), next)
}

// TestSimplificationMigrationFromKoitoV2 follows the supported production path through bootstrap.
func TestSimplificationMigrationFromKoitoV2(t *testing.T) {
	v2 := seedKoitoV2(t, 2)
	source := reopenKoito(t, v2.dir)
	rowOrder := column(t, source, `SELECT user_id||':'||track_id||':'||listened_at||':'||client FROM listens ORDER BY rowid`)
	require.Len(t, rowOrder, 300)
	require.NoError(t, source.db.Close())

	upgraded := upgradeThroughBootstrap(t, v2.dir)
	v2.requireListens(t, upgraded)
	v2.requireCatalog(t, upgraded)
	require.Equal(t, rowOrder, column(t, upgraded, `SELECT p.user_id||':'||l.track_id||':'||l.listened_at||':'||l.client
		FROM listens l JOIN listening_profiles p ON p.id=l.profile_id ORDER BY l.export_sequence`))
	require.Equal(t, 300, scalar(t, upgraded, `SELECT count(DISTINCT export_sequence) FROM listens`))
	require.Equal(t, 300, scalar(t, upgraded, `SELECT seq FROM sqlite_sequence WHERE name='listens'`))
	require.Equal(t, 2, scalar(t, upgraded, `SELECT count(*) FROM listening_profiles WHERE ingest_review=1`))
	require.Equal(t, 300, scalar(t, upgraded, `SELECT count(*) FROM listens WHERE origin='legacy'`))
	for _, name := range append(slices.Clone(removedTables), removedTriggers...) {
		require.Zero(t, scalar(t, upgraded, `SELECT count(*) FROM sqlite_schema WHERE name=?`, name), name)
	}
}

// reopenKoito opens the synthetic Koito v2 file without migrating it.
func reopenKoito(t *testing.T, dir string) *Sqlite {
	t.Helper()
	conn, err := sql.Open("sqlite", sqliteURI(filepath.Join(dir, "koito.db"))+"?mode=rw")
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	return &Sqlite{db: conn}
}

// TestSimplificationMigrationSequenceEdges covers histories whose highest number is not held by any listen.
func TestSimplificationMigrationSequenceEdges(t *testing.T) {
	for _, tc := range []struct {
		name, history string
		next          int
	}{
		{"never listened", ``, 1},
		{"every listen deleted", `INSERT INTO listens(profile_id,track_id,listened_at) VALUES(1,1,1),(1,1,2),(1,1,3); DELETE FROM listens`, 4},
		{"newest deleted", `INSERT INTO listens(profile_id,track_id,listened_at) VALUES(1,1,1),(1,1,2),(1,1,3); DELETE FROM listens WHERE listened_at>1`, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := migrationDB(t, 30)
			testfixtures.Profile(t, s, 1, "one", "One", 0)
			seedMusic(t, s)
			if tc.history != "" {
				execSQL(t, s, tc.history)
			}
			upgradeToCurrent(t, s)
			require.Equal(t, 1, scalar(t, s, `PRAGMA foreign_keys`))
			require.Zero(t, scalar(t, s, `PRAGMA legacy_alter_table`))
			require.Equal(t, tc.next, insertListen(t, s, 1, 1, "next"))
			require.Equal(t, []string{fmt.Sprintf("listens:%d", tc.next)}, column(t, s,
				`SELECT name||':'||seq FROM sqlite_sequence WHERE name IN ('listens','listens_new','listen_export_order')`))
		})
	}
}

// TestSimplificationMigrationRefusals keeps schema 30 untouched, and foreign keys enforced, when the
// rebuild cannot be done without losing something.
func TestSimplificationMigrationRefusals(t *testing.T) {
	for _, tc := range []struct{ name, damage, want string }{
		{"listen without export number", `DELETE FROM listen_export_order WHERE event_id='current-api'`, "listen_export_sequence_missing"},
		{"origin outside the fixed set", `INSERT INTO event_origins VALUES('extra','Added by hand')`, "listen_origin_unknown"},
		// This one fails at the last statement, after the tables were already rebuilt.
		{"dangling reference", `PRAGMA foreign_keys=OFF;
			INSERT INTO archive_events VALUES(1,'fixture-namespace','other','no-such-listen','legacy','[]');
			PRAGMA foreign_keys=ON`, "CHECK constraint failed: value=0"},
		{"foreign keys enforced", ``, "listens_rebuild_requires_foreign_keys_off"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, up, _ := seedSimplificationHistory(t)
			if tc.damage != "" {
				execSQL(t, s, tc.damage)
			}
			tables := schemaNames(t, s, "table")
			order := creationOrder(t, s)
			counts := func() []string {
				var all []string
				for _, table := range tables {
					all = append(all, fmt.Sprintf("%s:%d", table, scalar(t, s, `SELECT count(*) FROM `+table)))
				}
				return all
			}
			before := counts()
			listens := listenAndCatalogDigests(t, s)

			var err error
			if tc.damage == "" {
				// A plain goose run keeps enforcement on, where dropping listens would cascade.
				err = up(31)
			} else {
				err = migrateDatabaseToVersion(s.db, 31)
			}
			require.ErrorContains(t, err, tc.want)
			require.Equal(t, 1, scalar(t, s, `PRAGMA foreign_keys`))
			require.Equal(t, 30, scalar(t, s, `SELECT max(version_id) FROM goose_db_version WHERE is_applied=1`))
			require.Equal(t, tables, schemaNames(t, s, "table"))
			require.Equal(t, order, creationOrder(t, s))
			require.Equal(t, before, counts())
			require.Equal(t, listens, listenAndCatalogDigests(t, s))
		})
	}
}

// TestProfileIngestReviewColumn keeps review on by default and stores each profile's own choice.
func TestProfileIngestReviewColumn(t *testing.T) {
	s, _, path := migrationDB(t, currentSchemaVersion)
	for id := 1; id <= 3; id++ {
		testfixtures.Profile(t, s, id, fmt.Sprintf("review%d", id), "Review", 0)
	}
	ctx := t.Context()
	settings := func() []bool {
		var all []bool
		for id := int32(1); id <= 3; id++ {
			enabled, err := ingestReviewEnabled(ctx, s.db, id)
			require.NoError(t, err)
			health, err := s.IngestHealth(ctx, id)
			require.NoError(t, err)
			require.Equal(t, enabled, health.ReviewEnabled)
			all = append(all, enabled)
		}
		return all
	}
	require.Equal(t, []bool{true, true, true}, settings())
	require.NoError(t, s.SetIngestReview(ctx, 2, false))
	require.Equal(t, []bool{true, false, true}, settings())
	s = reopen(t, nil, path)
	require.Equal(t, []bool{true, false, true}, settings())
	require.NoError(t, s.SetIngestReview(ctx, 2, false))
	require.NoError(t, s.SetIngestReview(ctx, 3, false))
	require.NoError(t, s.SetIngestReview(ctx, 2, true))
	require.Equal(t, []bool{true, true, false}, settings())

	// An unknown profile reads as the default, and saving for it reports that nothing was saved.
	enabled, err := ingestReviewEnabled(ctx, s.db, 99)
	require.NoError(t, err)
	require.True(t, enabled)
	require.ErrorIs(t, s.SetIngestReview(ctx, 99, false), db.ErrNotFound)
	require.Equal(t, 3, scalar(t, s, `SELECT count(*) FROM listening_profiles`))
	for value, want := range map[any]string{2: "CHECK constraint failed", nil: "NOT NULL constraint failed"} {
		_, err := s.db.Exec(`UPDATE listening_profiles SET ingest_review=? WHERE id=1`, value)
		require.ErrorContains(t, err, want)
	}
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM sqlite_schema WHERE name='profile_ingest_review'`))
}

// TestListenOriginCheck accepts exactly the origins that event_origins held and refuses any other writer.
func TestListenOriginCheck(t *testing.T) {
	previous, _, _ := migrationDB(t, 30)
	registered := column(t, previous, `SELECT origin FROM event_origins ORDER BY origin`)
	require.Len(t, registered, 9)

	s := mergeFixture(t)
	// The CHECK lists exactly the registered origins, none missing and none added.
	var ddl string
	require.NoError(t, s.db.QueryRow(`SELECT sql FROM sqlite_schema WHERE type='table' AND name='listens'`).Scan(&ddl))
	list := regexp.MustCompile(`origin IN \(([^)]*)\)`).FindStringSubmatch(ddl)
	require.Len(t, list, 2)
	var accepted []string
	for _, quoted := range strings.Split(list[1], ",") {
		accepted = append(accepted, strings.Trim(strings.TrimSpace(quoted), "'"))
	}
	require.ElementsMatch(t, registered, accepted)
	for i, origin := range registered {
		execSQL(t, s, `INSERT INTO listens(profile_id,track_id,listened_at,origin) VALUES(1,1,?,?)`, 1000+i, origin)
	}
	execSQL(t, s, `INSERT INTO listens(profile_id,track_id,listened_at,event_id) VALUES(1,1,2000,'defaulted')`)
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM listens WHERE event_id='defaulted' AND origin='legacy'`))
	before := scalar(t, s, `SELECT count(*) FROM listens`)
	for _, origin := range []any{"bad", "", "Manual", "legacy ", []byte("legacy")} {
		for _, clause := range []string{``, ` ON CONFLICT DO NOTHING`} {
			err := s.Exec(`INSERT INTO listens(profile_id,track_id,listened_at,origin) VALUES(1,1,3000,?)`+clause, origin)
			require.ErrorContains(t, err, "CHECK constraint failed", "origin %q", origin)
		}
	}
	require.ErrorContains(t, s.Exec(`INSERT INTO listens(profile_id,track_id,listened_at,origin) VALUES(1,1,3000,NULL)`), "NOT NULL constraint failed")
	require.ErrorContains(t, s.Exec(`UPDATE listens SET origin='manual' WHERE event_id='defaulted'`), "Listen origin is immutable")
	require.Equal(t, before, scalar(t, s, `SELECT count(*) FROM listens`))
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM sqlite_schema WHERE name IN ('event_origins','trg_identity_listen_origin_insert')`))
}

// TestExportSequenceNeverReused follows the cases that remove the newest number: deleting listens and
// tracks, merging the catalog, deleting a profile, restarting and compacting the file.
func TestExportSequenceNeverReused(t *testing.T) {
	s, _, path := migrationDB(t, currentSchemaVersion)
	testfixtures.Profile(t, s, 1, "alpha", "Alpha", 1)
	testfixtures.Profile(t, s, 2, "beta", "Beta", 1)
	seedMusic(t, s)
	execSQL(t, s, `INSERT INTO releases(id,various_artists) VALUES(2,0); INSERT INTO release_aliases VALUES(2,'Other','fixture',1);
		INSERT INTO artists(id) VALUES(2); INSERT INTO artist_aliases VALUES(2,'Second','fixture',1);
		INSERT INTO artist_releases VALUES(2,2,1);
		INSERT INTO tracks(id,release_id,duration) VALUES(2,2,100),(3,2,100);
		INSERT INTO track_aliases VALUES(1,'One','fixture',1),(2,'Two','fixture',1),(3,'Three','fixture',1);
		INSERT INTO artist_tracks VALUES(1,1,1),(2,2,1),(2,3,1)`)
	ctx := db.WithProfile(context.Background(), 1)
	highest := 0
	// next inserts a listen and requires a number above every one handed out before.
	next := func(profile, track int, event string) {
		t.Helper()
		sequence := insertListen(t, s, profile, track, event)
		require.Greater(t, sequence, highest, event)
		highest = sequence
	}
	next(1, 1, "first")
	next(1, 2, "second")
	require.NoError(t, s.DeleteListenEvent(ctx, "second"))
	next(1, 2, "after-delete")

	kept := column(t, s, `SELECT event_id||':'||export_sequence FROM listens ORDER BY export_sequence`)
	require.NoError(t, s.MergeTracks(t.Context(), 2, 1))
	require.NoError(t, s.MergeArtists(t.Context(), 2, 1, false))
	require.NoError(t, s.MergeAlbums(t.Context(), 2, 1, false))
	require.Equal(t, kept, column(t, s, `SELECT event_id||':'||export_sequence FROM listens ORDER BY export_sequence`))
	next(1, 1, "after-merge")

	next(1, 3, "doomed-track")
	require.NoError(t, s.DeleteTrack(t.Context(), 3))
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM listens WHERE event_id='doomed-track'`))
	next(1, 1, "after-track")

	next(2, 1, "doomed-profile")
	require.NoError(t, s.DeleteListeningProfile(t.Context(), 2, "Beta", 1))
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM listens WHERE profile_id=2`))
	next(1, 1, "after-profile")

	execSQL(t, s, `DELETE FROM listens`)
	s = reopen(t, s, path)
	next(1, 1, "after-restart")

	next(1, 1, "newest")
	require.NoError(t, s.DeleteListenEvent(ctx, "newest"))
	compacted := filepath.Join(t.TempDir(), "compacted.db")
	execSQL(t, s, `VACUUM INTO ?`, compacted)
	numbers := column(t, s, `SELECT event_id||':'||export_sequence FROM listens ORDER BY export_sequence`)
	s = reopen(t, s, compacted)
	require.Equal(t, numbers, column(t, s, `SELECT event_id||':'||export_sequence FROM listens ORDER BY export_sequence`))
	next(1, 1, "after-compaction")
}

// TestExportResumesAfterInterruption stops an export after one page, changes the history, restarts the
// database and resumes it from the saved cursor and boundary.
func TestExportResumesAfterInterruption(t *testing.T) {
	s, _, path := migrationDB(t, currentSchemaVersion)
	testfixtures.Profile(t, s, 1, "alpha", "Alpha", 1)
	testfixtures.Profile(t, s, 2, "beta", "Beta", 1)
	seedMusic(t, s)
	execSQL(t, s, `INSERT INTO track_aliases VALUES(1,'One','fixture',1)`)
	for _, event := range []string{"b", "h", "d", "f", "k"} {
		insertListen(t, s, 1, 1, event)
	}
	insertListen(t, s, 2, 1, "g-other-profile")
	// The newest listen of the profile holds the highest number, so the boundary is exactly it.
	execSQL(t, s, `DELETE FROM listens WHERE profile_id=2`)

	first, boundary := pageEvents(t, s, 1, "", 0, 2)
	require.Equal(t, []string{"b", "d"}, first)
	require.EqualValues(t, scalar(t, s, `SELECT max(export_sequence) FROM listens`)+1, boundary+1)

	// The listen at the boundary disappears and new ones arrive on both sides of the cursor.
	require.NoError(t, s.DeleteListenEvent(db.WithProfile(t.Context(), 1), "k"))
	for _, event := range []string{"e-late", "z-late", "a-late"} {
		insertListen(t, s, 1, 1, event)
	}
	s = reopen(t, s, path)

	second, resumedBoundary := pageEvents(t, s, 1, "d", boundary, 1)
	require.Equal(t, []string{"f"}, second)
	require.Equal(t, boundary, resumedBoundary)
	rest, _ := pageEvents(t, s, 1, "f", boundary, 10)
	require.Equal(t, []string{"h"}, rest)

	fresh, _ := pageEvents(t, s, 1, "", 0, 10)
	require.Equal(t, []string{"a-late", "b", "d", "e-late", "f", "h", "z-late"}, fresh)
}

// TestExportPagePlan keeps each page a seek on the profile's event index, with the boundary as a filter.
func TestExportPagePlan(t *testing.T) {
	s, _, _ := migrationDB(t, currentSchemaVersion)
	testfixtures.Profile(t, s, 1, "alpha", "Alpha", 1)
	testfixtures.Profile(t, s, 2, "beta", "Beta", 1)
	seedMusic(t, s)
	check := func() {
		t.Helper()
		rows, err := s.db.Query(`EXPLAIN QUERY PLAN `+exportPageQuery, 1, "", 100, 1000)
		require.NoError(t, err)
		defer rows.Close()
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			require.NoError(t, rows.Scan(&id, &parent, &unused, &detail))
			plan = append(plan, detail)
		}
		require.NoError(t, rows.Err())
		joined := strings.Join(plan, "\n")
		require.Contains(t, joined, "SEARCH l USING INDEX sqlite_autoindex_listens_2 (profile_id=? AND event_id>?)")
		require.NotContains(t, joined, "TEMP B-TREE FOR ORDER BY")
	}
	check()
	// Statistics of a catalog much smaller than the history favor other join orders, so both are sized.
	execSQL(t, s, `WITH RECURSIVE n(i) AS (VALUES(2) UNION ALL SELECT i+1 FROM n WHERE i<3000) INSERT INTO releases(id) SELECT i FROM n;
		WITH RECURSIVE n(i) AS (VALUES(2) UNION ALL SELECT i+1 FROM n WHERE i<20000) INSERT INTO tracks(id,release_id) SELECT i,1+i%3000 FROM n;
		WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<60000)
		INSERT INTO listens(profile_id,track_id,listened_at) SELECT 1+i%2,1+i%20000,i FROM n;
		ANALYZE`)
	check()
}
