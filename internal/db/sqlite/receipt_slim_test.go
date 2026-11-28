package sqlite

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/ebrgr/TuneTrail/internal/mbz"
	"github.com/ebrgr/TuneTrail/internal/testfixtures"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Text instants a schema 28 receipt can hold, including negative, fractional and range limits.
var slimInstants = map[string]time.Time{
	"current-api":       time.Date(2026, 5, 28, 21, 46, 40, 250000000, time.UTC),
	"current-duplicate": time.Unix(-100, 0),
	"current-koito":     time.Unix(-1, 500000000),
	"current-lastfm":    time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC),
	"current-spotify":   time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC),
	"current-maloja":    time.Unix(0, 1),
	"current-lbz":       time.Unix(1780000000, 999999999),
	"current-pending":   time.Date(1583, 3, 1, 12, 0, 0, 0, time.UTC),
}

// seedSlimHistory builds a schema 28 database whose receipts cover every way the result is stored.
func seedSlimHistory(t *testing.T) (*Sqlite, func(int64) error, string) {
	t.Helper()
	s, up, filename := seedCleanupHistory(t)
	require.NoError(t, up(28))
	for id, at := range slimInstants {
		execSQL(t, s, `UPDATE ingest_events SET listened_at=? WHERE receipt_id=?`, at.UTC().Format(receiptTime), id)
	}
	// An out-of-range instant is stored as unreadable text, and the resolver rejects that receipt.
	execSQL(t, s, `UPDATE ingest_events SET listened_at=? WHERE receipt_id='current-received'`,
		time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC).Format(receiptTime))
	execSQL(t, s, `UPDATE ingest_events SET listened_at=NULL WHERE receipt_id='current-parked';
		UPDATE ingest_events SET reason_codes='["distinct_occurrence_event"]',evidence='{"precision":"second"}' WHERE receipt_id='current-koito';
		UPDATE ingest_events SET reason_codes='["distinct_occurrence_event"]',
			evidence='{"precision":"second","musicbrainz":{"release_title_differs":true}}' WHERE receipt_id='current-lastfm';
		UPDATE ingest_events SET reason_codes='["distinct_occurrence_event"]',evidence='{"precision":"second"}',rule_version=NULL
			WHERE receipt_id='current-spotify';
		UPDATE ingest_events SET reason_codes='["review_deferred"]',evidence='{"precision":"second"}' WHERE receipt_id='current-maloja';
		UPDATE ingest_events SET reason_codes='["distinct_occurrence_event"]',evidence='{"precision":"second"}',rule_version='occurrence-v0'
			WHERE receipt_id='current-lbz';
		UPDATE ingest_events SET reason_codes='["distinct_occurrence_event"]',evidence='{"precision":"second"}' WHERE receipt_id='current-duplicate';
		UPDATE ingest_events SET resolved_at=100 WHERE receipt_id='current-koito'`)
	return s, up, filename
}

// creationOrder lists indexes and triggers per table as SQLite created them, which keeps firing order.
func creationOrder(t *testing.T, s *Sqlite) []string {
	t.Helper()
	rows, err := s.db.Query(`SELECT tbl_name||' '||type||' '||name FROM sqlite_schema
		WHERE type IN ('index','trigger') ORDER BY tbl_name,type,rowid`)
	require.NoError(t, err)
	defer rows.Close()
	var order []string
	for rows.Next() {
		var line string
		require.NoError(t, rows.Scan(&line))
		order = append(order, line)
	}
	require.NoError(t, rows.Err())
	return order
}

// receiptTexts reads one optional text value per receipt.
func receiptTexts(t *testing.T, s *Sqlite, column string) map[string]sql.NullString {
	t.Helper()
	rows, err := s.db.Query(`SELECT receipt_id,` + column + ` FROM ingest_events`)
	require.NoError(t, err)
	defer rows.Close()
	values := map[string]sql.NullString{}
	for rows.Next() {
		var id string
		var value sql.NullString
		require.NoError(t, rows.Scan(&id, &value))
		values[id] = value
	}
	require.NoError(t, rows.Err())
	return values
}

// TestReceiptSlimMigrationPreservesData compares every table before and after migration 029.
func TestReceiptSlimMigrationPreservesData(t *testing.T) {
	s, up, _ := seedSlimHistory(t)
	tables := schemaNames(t, s, "table")
	order := creationOrder(t, s)
	queries := map[string]string{}
	digests := map[string][32]byte{}
	rows := map[string]int{}
	for _, table := range tables {
		if table == "goose_db_version" {
			continue
		}
		var columns []string
		for _, column := range tableColumns(t, s, table) {
			switch {
			case table == "ingest_events" && (column == "closed_at" || column == "listened_at"):
				continue
			case table == "ingest_events" && column == "resolved_at":
				columns = append(columns, `coalesce(resolved_at,closed_at)`)
			default:
				columns = append(columns, `"`+column+`"`)
			}
		}
		list := strings.Join(columns, ",")
		queries[table] = fmt.Sprintf(`SELECT %s FROM %s ORDER BY %s`, list, table, list)
		digests[table] = queryDigest(t, s.db, queries[table])
		rows[table] = scalar(t, s, `SELECT count(*) FROM `+table)
	}
	for _, table := range []string{"listens", "occurrences", "releases", "artists", "listening_profiles", "ingest_events",
		"ingest_revisions", "ingest_observations", "enrichment_jobs", "enrichment_provider_runs",
		"enrichment_received_artist_credits", "outbox", "ingest_source_summary", "ingest_inbox_daily"} {
		require.Positive(t, rows[table], "the fixture needs rows in %s", table)
	}
	texts := receiptTexts(t, s, "listened_at")

	require.NoError(t, up(29))
	require.Equal(t, tables, schemaNames(t, s, "table"))
	require.Equal(t, order, creationOrder(t, s))
	for table, query := range queries {
		if table == "ingest_events" {
			query = strings.ReplaceAll(query, `coalesce(resolved_at,closed_at)`, `resolved_at`)
		}
		require.Equal(t, rows[table], scalar(t, s, `SELECT count(*) FROM `+table), "rows of %s", table)
		require.Equal(t, digests[table], queryDigest(t, s.db, query), "content of %s", table)
	}

	// Readable instants become the same whole seconds Go derived from the text; others become unknown.
	converted := receiptTexts(t, s, "listened_at")
	for id, text := range texts {
		want := sql.NullString{}
		if at, err := time.Parse(receiptTime, text.String); text.Valid && err == nil {
			want = sql.NullString{String: fmt.Sprint(at.Unix()), Valid: true}
			require.Equal(t, storedReceiptTime(at).Int64, at.Unix(), id)
		}
		require.Equal(t, want, converted[id], id)
	}
	require.False(t, converted["current-received"].Valid)
	require.Equal(t, "-1", converted["current-koito"].String)
	require.Equal(t, len(converted)-scalar(t, s, `SELECT count(*) FROM ingest_events WHERE listened_at IS NULL`),
		scalar(t, s, `SELECT count(*) FROM ingest_events WHERE typeof(listened_at)='integer'`))

	// Only an accepted receipt drops a value, and only the value the schema derives for it.
	for id, want := range map[string]string{
		"current-koito": "---", "current-lastfm": "-e-", "current-spotify": "r-.", "current-maloja": "r-v",
		"current-lbz": "--v", "current-api": "r-v", "current-duplicate": "rev", "current-pending": "re.",
		"current-received": "re.", "current-parked": "re.",
	} {
		var shape string
		require.NoError(t, s.db.QueryRow(`SELECT
			CASE WHEN stored_reason_codes IS NOT NULL THEN 'r' ELSE '-' END||
			CASE WHEN stored_evidence IS NOT NULL THEN 'e' ELSE '-' END||
			CASE WHEN stored_rule_version IS NOT NULL THEN 'v' WHEN rule_version IS NULL THEN '.' ELSE '-' END
			FROM ingest_events WHERE receipt_id=?`, id).Scan(&shape))
		require.Equal(t, want, shape, id)
	}
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM pragma_foreign_key_check`))
	require.Equal(t, 1, scalar(t, s, `PRAGMA foreign_keys`))
	require.NoError(t, checkIntegrity(s.db))
	require.NoError(t, checkDatabase(s.db))
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM sqlite_temp_schema`), "staging tables must not outlive the migration")
}

// TestReceiptSlimMigrationRefusesInconsistentReceipts keeps schema 28 untouched when data would be lost.
func TestReceiptSlimMigrationRefusesInconsistentReceipts(t *testing.T) {
	for _, tc := range []struct{ name, change, guard string }{
		{"final state left open", `UPDATE ingest_events SET closed_at=NULL WHERE receipt_id='current-api'`, "receipt_closed_state_mismatch"},
		{"two decision times", `UPDATE ingest_events SET resolved_at=5 WHERE receipt_id='current-api'`, "receipt_decision_time_conflict"},
		{"unreadable decided time", `UPDATE ingest_events SET listened_at='2026-01-01T00:00:00Z' WHERE receipt_id='current-api'`, "receipt_listened_at_unreadable"},
		{"impossible decided time", `UPDATE ingest_events SET listened_at='2026-13-01T00:00:00.000000000Z' WHERE receipt_id='current-pending'`, "receipt_listened_at_unreadable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, up, _ := seedSlimHistory(t)
			execSQL(t, s, tc.change)
			schema := `SELECT type,name,sql FROM sqlite_schema ORDER BY type,name`
			receipts := `SELECT receipt_id,listened_at,closed_at,resolved_at,reason_codes,evidence,rule_version FROM ingest_events ORDER BY receipt_id`
			before := [][32]byte{queryDigest(t, s.db, schema), queryDigest(t, s.db, receipts)}
			require.ErrorContains(t, up(29), tc.guard)
			require.Equal(t, 28, scalar(t, s, `SELECT max(version_id) FROM goose_db_version`))
			require.Equal(t, before, [][32]byte{queryDigest(t, s.db, schema), queryDigest(t, s.db, receipts)})
		})
	}
}

// TestReceiptSlimMigrationFailureKeepsSchema28 fails the last statement of the migration and retries.
func TestReceiptSlimMigrationFailureKeepsSchema28(t *testing.T) {
	s, up, _ := seedSlimHistory(t)
	snapshot := func() map[string][32]byte {
		state := map[string][32]byte{"schema": queryDigest(t, s.db, `SELECT type,name,sql FROM sqlite_schema ORDER BY type,name`)}
		for _, table := range schemaNames(t, s, "table") {
			columns := strings.Join(tableColumns(t, s, table), ",")
			state[table] = queryDigest(t, s.db, fmt.Sprintf(`SELECT %s FROM %s ORDER BY %s`, columns, table, columns))
		}
		return state
	}
	before := snapshot()
	// The final foreign key check cannot create its table while this one exists on the connection.
	execSQL(t, s, `CREATE TEMP TABLE migration204_check(blocker)`)
	require.ErrorContains(t, up(29), "migration204_check")
	require.Equal(t, before, snapshot())
	require.Equal(t, 28, scalar(t, s, `SELECT max(version_id) FROM goose_db_version`))
	require.NoError(t, checkDatabase(s.db))
	execSQL(t, s, `DROP TABLE temp.migration204_check`)
	// A broken relationship found after the rebuild also leaves schema 28 in place.
	execSQL(t, s, `PRAGMA foreign_keys=OFF;
		INSERT INTO occurrence_credits(occurrence_id,position,name) VALUES(987654,0,'Orphan');
		PRAGMA foreign_keys=ON`)
	require.ErrorContains(t, up(29), "CHECK constraint failed")
	require.Equal(t, 28, scalar(t, s, `SELECT max(version_id) FROM goose_db_version`))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM pragma_table_info('ingest_events') WHERE name='closed_at'`))
	execSQL(t, s, `DELETE FROM occurrence_credits WHERE occurrence_id=987654`)
	require.NoError(t, up(29))
	require.Equal(t, 29, scalar(t, s, `SELECT max(version_id) FROM goose_db_version`))
}

// listenAndCatalogDigests reads, per profile, the listens and the catalog they reach.
func listenAndCatalogDigests(t *testing.T, s *Sqlite) map[string][32]byte {
	t.Helper()
	state := map[string][32]byte{}
	for profile := 1; profile <= 2; profile++ {
		state[fmt.Sprintf("listens %d", profile)] = queryDigest(t, s.db, fmt.Sprintf(`SELECT event_id,track_id,listened_at,client,origin,duration_played
			FROM listens WHERE profile_id=%d ORDER BY event_id`, profile))
		state[fmt.Sprintf("count %d", profile)] = queryDigest(t, s.db, fmt.Sprintf(`SELECT count(*) FROM listens WHERE profile_id=%d`, profile))
	}
	for name, query := range map[string]string{
		"profiles":    `SELECT id,slug,display_name,user_id FROM listening_profiles ORDER BY id`,
		"artists":     `SELECT id,musicbrainz_id FROM artists ORDER BY id`,
		"releases":    `SELECT id,musicbrainz_id FROM releases ORDER BY id`,
		"tracks":      `SELECT id,release_id,duration FROM tracks ORDER BY id`,
		"occurrences": `SELECT id,recording_id,release_id,legacy_track_id,presented_title FROM occurrences ORDER BY id`,
		"aliases":     `SELECT track_id,alias,source,is_primary FROM track_aliases ORDER BY track_id,alias`,
	} {
		state[name] = queryDigest(t, s.db, query)
	}
	return state
}

// TestBootstrapReceiptSlimFromV28 upgrades through bootstrap and keeps a usable schema 28 copy.
func TestBootstrapReceiptSlimFromV28(t *testing.T) {
	source, _, filename := seedSlimHistory(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "tunetrail.db")
	require.NoError(t, copyDatabase(filename, path))
	before := listenAndCatalogDigests(t, source)

	upgraded, err := bootstrap(dir, false)
	require.NoError(t, err)
	conn, err := openExisting(upgraded)
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, checkDatabase(conn))
	version, err := schemaVersion(conn)
	require.NoError(t, err)
	require.Equal(t, currentSchemaVersion, version)
	require.Equal(t, before, listenAndCatalogDigests(t, &Sqlite{db: conn}))
	require.Equal(t, scalar(t, source, `SELECT count(*) FROM ingest_events`), scalar(t, &Sqlite{db: conn}, `SELECT count(*) FROM ingest_events`))
	backups, err := filepath.Glob(path + ".pre-ingest-*.bak")
	require.NoError(t, err)
	require.Len(t, backups, 1)
	backup, err := openExisting(backups[0])
	require.NoError(t, err)
	defer backup.Close()
	require.NoError(t, checkDatabase(backup))
	version, err = schemaVersion(backup)
	require.NoError(t, err)
	require.Equal(t, 28, version)
	require.Equal(t, 1, scalar(t, &Sqlite{db: backup}, `SELECT count(*) FROM pragma_table_info('ingest_events') WHERE name='closed_at'`))
}

// TestReceiptSlimDowngradeRefused keeps the guard shared with the previous migrations.
func TestReceiptSlimDowngradeRefused(t *testing.T) {
	s, provider, _ := migrationDB(t, 29)
	_, err := provider.DownTo(t.Context(), 28)
	require.ErrorContains(t, err, "restore_verified_backup")
	require.Equal(t, 29, scalar(t, s, `SELECT max(version_id) FROM goose_db_version`))
}

// slimCurrentStore returns a current database with one profile, ready to admit and resolve.
func slimCurrentStore(t *testing.T) *Sqlite {
	t.Helper()
	s, _, _ := migrationDB(t, currentSchemaVersion)
	testfixtures.Profile(t, s, 1, "one", "One", 0)
	require.NoError(t, s.SetIngestReview(t.Context(), 1, false))
	return s
}

// receiptShape reads what a receipt stores, what readers see and how many revisions it has.
func receiptShape(t *testing.T, s *Sqlite, id string) (stored, seen string, revisions []string) {
	t.Helper()
	require.NoError(t, s.db.QueryRow(`SELECT
		coalesce(stored_reason_codes,'-')||' '||coalesce(stored_evidence,'-')||' '||coalesce(stored_rule_version,'-'),
		reason_codes||' '||evidence||' '||coalesce(rule_version,'-') FROM ingest_events WHERE receipt_id=?`, id).Scan(&stored, &seen))
	rows, err := s.db.Query(`SELECT author||':'||decision FROM ingest_revisions WHERE receipt_id=? ORDER BY resolution_version`, id)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var revision string
		require.NoError(t, rows.Scan(&revision))
		revisions = append(revisions, revision)
	}
	require.NoError(t, rows.Err())
	return stored, seen, revisions
}

// TestAcceptedReceiptStoresNoDerivedResult follows the normal path and its departures through the writers.
func TestAcceptedReceiptStoresNoDerivedResult(t *testing.T) {
	s := slimCurrentStore(t)
	item := ingest.Snapshot{Title: "Song", Artist: "Artist", Release: "Album"}
	first := admitOccurrenceFixture(t, s, item, 1000, "first")
	require.Equal(t, 1000, scalar(t, s, `SELECT listened_at FROM ingest_events WHERE receipt_id=? AND typeof(listened_at)='integer'`, first))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE receipt_id=? AND resolved_at IS NULL`, first))
	resolveOccurrenceFixture(t, s, nil)
	stored, seen, revisions := receiptShape(t, s, first)
	require.Equal(t, "- - -", stored)
	require.Equal(t, `["distinct_occurrence_event"] {"precision":"second"} occurrence-v1`, seen)
	require.Empty(t, revisions)
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE receipt_id=? AND resolved_at IS NOT NULL`, first))

	// An exact repeat is a duplicate, which keeps its explicit result and its automatic revision.
	repeat := admitOccurrenceFixture(t, s, item, 1000, "repeat")
	resolveOccurrenceFixture(t, s, nil)
	stored, seen, revisions = receiptShape(t, s, repeat)
	require.Equal(t, stored, seen)
	require.Contains(t, seen, `["review_deferred"] {"candidates":`)
	require.Equal(t, []string{"automatic:same"}, revisions)

	// A nearby listen is accepted with candidates: the default reason stays derived only when it applies.
	near := admitOccurrenceFixture(t, s, item, 1001, "near")
	resolveOccurrenceFixture(t, s, nil)
	stored, seen, revisions = receiptShape(t, s, near)
	require.Equal(t, stored[:len(`["review_deferred"]`)], `["review_deferred"]`)
	require.Contains(t, stored, `"candidates"`)
	require.True(t, strings.HasSuffix(stored, " occurrence-v1"))
	require.Equal(t, stored, seen)
	require.Empty(t, revisions)

	// A pending receipt keeps everything; the user decision appends the user revision only.
	require.NoError(t, s.SetIngestReview(t.Context(), 1, true))
	pending := admitOccurrenceFixture(t, s, item, 1002, "pending")
	resolveOccurrenceFixture(t, s, nil)
	stored, seen, revisions = receiptShape(t, s, pending)
	require.Equal(t, stored, seen)
	require.Equal(t, []string{"automatic:review"}, revisions)
	// The review queue shows the stored seconds as the same UTC instant as before.
	health, err := s.IngestHealth(t.Context(), 1)
	require.NoError(t, err)
	require.Len(t, health.Reviews, 1)
	require.NotNil(t, health.Reviews[0].ListenedAt)
	require.Equal(t, time.Unix(1002, 0).UTC(), *health.Reviews[0].ListenedAt)
	require.NoError(t, s.ResolveIngestReview(t.Context(), 1, 7, db.IngestReviewDecision{Receipt: pending, Version: 1, Value: "different"}))
	_, seen, revisions = receiptShape(t, s, pending)
	require.Contains(t, seen, `["distinct_occurrence_event"] {"candidates":`)
	require.Equal(t, []string{"automatic:review", "user:different"}, revisions)

	// A catalog merge appends its own revision to accepted receipts that had none.
	require.NoError(t, s.SetIngestReview(t.Context(), 1, false))
	merged := admitOccurrenceFixture(t, s, ingest.Snapshot{Title: "Song", Artist: "Artist", Release: "Other edition"}, 3000, "edition")
	resolveOccurrenceFixture(t, s, nil)
	var from, to int32
	require.NoError(t, s.db.QueryRow(`SELECT occurrence_id FROM ingest_events WHERE receipt_id=?`, merged).Scan(&from))
	require.NoError(t, s.db.QueryRow(`SELECT occurrence_id FROM ingest_events WHERE receipt_id=?`, first).Scan(&to))
	_, _, revisions = receiptShape(t, s, merged)
	require.Empty(t, revisions)
	require.NoError(t, s.MergeTracks(t.Context(), from, to))
	stored, seen, revisions = receiptShape(t, s, merged)
	require.Equal(t, "- - -", stored)
	require.Equal(t, `["distinct_occurrence_event"] {"precision":"second"} occurrence-v1`, seen)
	require.Equal(t, []string{"catalog:different"}, revisions)

	// A held receipt stores its whole result, even when the evidence holds only the precision.
	held := admitOccurrenceFixture(t, s, item, 4000, "held")
	execSQL(t, s, `UPDATE ingest_events SET stored_reason_codes='["client_batch_conflict"]' WHERE receipt_id=?`, held)
	resolveOccurrenceFixture(t, s, nil)
	stored, seen, revisions = receiptShape(t, s, held)
	require.Equal(t, `["client_batch_conflict"] {"precision":"second"} occurrence-v1`, stored)
	require.Equal(t, stored, seen)
	require.Equal(t, []string{"automatic:review"}, revisions)
}

// TestAcceptedReceiptKeepsMusicBrainzEvidence stores only the part that departs from the normal result.
func TestAcceptedReceiptKeepsMusicBrainzEvidence(t *testing.T) {
	s := slimCurrentStore(t)
	release := uuid.New()
	track := mbz.MusicBrainzReleaseTrack{Title: "Song", Position: 1, ID: uuid.NewString()}
	track.Recording.ID = fixtureRecording
	client := &occurrenceReleaseFixture{releases: map[uuid.UUID]*mbz.MusicBrainzRelease{release: {ID: release.String(), Title: "Another album",
		Media: []mbz.MusicBrainzMedium{{Position: 1, Tracks: []mbz.MusicBrainzReleaseTrack{track}}}}}}
	id := admitOccurrenceFixture(t, s, ingest.Snapshot{Title: "Song", Artist: "Artist", Release: "Album", ReleaseMBID: release.String(),
		Recording: fixtureRecording, TrackMBID: track.ID, DiscNumber: 1, TrackNumber: 1}, 2000, "verified")
	resolveOccurrenceFixture(t, s, client)
	requireReceiptState(t, s, id, "accepted")
	stored, seen, revisions := receiptShape(t, s, id)
	require.True(t, strings.HasPrefix(stored, `- {"precision":"second","musicbrainz":`), stored)
	require.True(t, strings.HasSuffix(stored, " -"), stored)
	require.Contains(t, seen, `["distinct_occurrence_event"] {"precision":"second","musicbrainz":`)
	require.Empty(t, revisions)
}

// TestReceiptTimeOutsideRangeIsRejected keeps the previous verdict for an instant the text could not hold.
func TestReceiptTimeOutsideRangeIsRejected(t *testing.T) {
	for _, at := range []time.Time{time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(-1, 12, 31, 0, 0, 0, 0, time.UTC)} {
		s := slimCurrentStore(t)
		results, err := s.AdmitOccurrence(t.Context(), ingest.Batch{ProfileID: 1, Source: ingest.ShadowSourceListenBrainz,
			Operation: "single", ReceivedAt: time.Unix(1, 0),
			Items: []ingest.Item{{ListenedAt: at, Snapshot: ingest.Snapshot{Artist: "A", Title: "T"}}}})
		require.NoError(t, err)
		require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE listened_at IS NULL`))
		resolveOccurrenceFixture(t, s, nil)
		require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE receipt_id=? AND state='invalid'
			AND reason_codes='["invalid_listened_at"]' AND resolved_at IS NOT NULL`, results[0].ReceiptID))
		require.Zero(t, scalar(t, s, `SELECT count(*) FROM listens`))
	}
	for _, at := range []time.Time{time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)} {
		require.True(t, storedReceiptTime(at).Valid, at)
	}
}
