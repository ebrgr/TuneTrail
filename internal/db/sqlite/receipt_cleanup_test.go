package sqlite

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/testfixtures"
	"github.com/stretchr/testify/require"
)

// Schema objects that migration 028 removes. Every other object must survive under the same name.
var (
	cleanupTables   = []string{"ingest_event_details", "outbox_details", "relay_delivery_gate", "relay_sent_archive"}
	cleanupTriggers = []string{"trg_identity_listen_sync_v9", "trg_ingest_event_mode_update", "trg_ingest_event_shadow_insert",
		"trg_ingest_resolver_variant_immutable", "trg_occurrence_receipt_admission", "trg_relay_active_policy",
		"trg_relay_archive_sent", "trg_relay_policy_one_way"}
	cleanupIndexes = []string{"idx_ingest_details_purge", "idx_ingest_details_receipt", "idx_ingest_queue",
		"idx_outbox_details_parent", "idx_outbox_details_purge", "sqlite_autoindex_relay_sent_archive_1"}
	cleanupColumns = map[string][]string{
		"ingest_events": {"mode", "resolver_variant", "delivery_policy", "uncertainty_ms", "client_name", "client_version",
			"normalized_snapshot", "normalizer_version"},
		"listens":      {"review_distinct"},
		"integrations": {"details_retention_days"},
	}
)

// cleanupReceipt describes one fixture receipt of the schema 27 database.
type cleanupReceipt struct {
	id, source, format, state, event string
	profile                          int
}

// insertCleanupReceipt writes a receipt in the schema 27 layout; extra names the legacy columns.
func insertCleanupReceipt(t *testing.T, s *Sqlite, r cleanupReceipt, legacy map[string]string) {
	t.Helper()
	columns := []string{"receipt_id", "profile_id", "source_instance_id", "schema_version", "source_type", "adapter_version", "batch_id",
		"item_ordinal", "operation", "received_at", "listened_at", "time_precision", "time_semantics", "original_snapshot",
		"snapshot_digest", "digest_version", "state"}
	snapshot := fmt.Sprintf(`{"title":"Title %s","artist":"Artist %s","client":"player-%d","recording_mbid":"11111111-1111-1111-1111-111111111111"}`, r.id, r.id, r.profile)
	args := []any{r.id, r.profile, fmt.Sprintf("source-%d", r.profile), 1, r.source, "1", "batch-" + r.id, 0, "submit", 86400 * (r.profile + 2),
		"2026-01-01T00:00:00.000000000Z", "second", "start", snapshot, "digest-" + r.id, "1", r.state}
	add := func(name string, value any) { columns, args = append(columns, name), append(args, value) }
	if r.format != "" {
		add("file_format", r.format)
		add("format_version", "1")
		add("file_digest", strings.Repeat("a", 64))
	}
	if r.event != "" {
		var occurrence, recording int
		require.NoError(t, s.db.QueryRow(`SELECT o.id,o.recording_id FROM listens l JOIN occurrences o ON o.id=l.track_id WHERE l.event_id=?`, r.event).Scan(&occurrence, &recording))
		add("event_id", r.event)
		add("occurrence_id", occurrence)
		add("recording_id", recording)
		add("identity_status", "resolved")
		add("duplicate_decision", "different")
		add("rule_version", "occurrence-v1")
		add("resolution_version", 1)
		add("closed_at", 100)
	}
	for name, value := range legacy {
		add(name, value)
	}
	execSQL(t, s, fmt.Sprintf(`INSERT INTO ingest_events(%s) VALUES(%s)`, strings.Join(columns, ","),
		strings.TrimSuffix(strings.Repeat("?,", len(columns)), ",")), args...)
}

// insertCleanupChildren gives a receipt one row in every table that references it.
func insertCleanupChildren(t *testing.T, s *Sqlite, id string, details bool) {
	t.Helper()
	execSQL(t, s, `INSERT INTO ingest_observations(id,profile_id,receipt_id,schema_version,snapshot_digest,digest_version,original_snapshot,received_at)
		SELECT ?,profile_id,receipt_id,1,'variant','1','{"title":"Variant"}',1 FROM ingest_events WHERE receipt_id=?`, id+"-observation", id)
	execSQL(t, s, `INSERT INTO ingest_revisions SELECT profile_id,receipt_id,1,'automatic','different','["fixture"]','{}','v1',2
		FROM ingest_events WHERE receipt_id=?`, id)
	if details {
		execSQL(t, s, `INSERT INTO ingest_event_details(profile_id,receipt_id,resolution_version,kind,payload)
			SELECT profile_id,receipt_id,0,'diagnostic','{}' FROM ingest_events WHERE receipt_id=?`, id)
	}
}

// seedCleanupHistory builds pre-release receipts at their historical versions and current data at 27.
// Intermediate receipts and queue rows have identifiers starting with "old-".
func seedCleanupHistory(t *testing.T) (*Sqlite, func(int64) error, string) {
	t.Helper()
	s, provider, filename := migrationDB(t, 20)
	up := func(version int64) error {
		_, err := provider.UpTo(t.Context(), version)
		return err
	}
	testfixtures.Profile(t, s, 1, "one", "One", 0)
	testfixtures.Profile(t, s, 2, "two", "Two", 0)
	seedMusic(t, s)
	execSQL(t, s, `INSERT INTO track_aliases VALUES(1,'Track','fixture',1); INSERT INTO artist_tracks VALUES(1,1,1);
		INSERT INTO integrations(id,profile_id,source_type,created_at) VALUES('source-1',1,'listenbrainz',0),('source-2',2,'file',0),
			('relay:1',1,'listenbrainz-relay',0);
		INSERT INTO listens(profile_id,track_id,listened_at,client,event_id,origin) VALUES
			(1,1,10,'a','legacy-v9','legacy'),(1,1,11,'a','legacy-policy','listenbrainz_api'),(1,1,12,'a','current-api','listenbrainz_api'),
			(1,1,13,'a','current-koito','native_import'),(2,1,14,'b','current-lastfm','lastfm_import'),(2,1,15,'b','current-spotify','spotify_import'),
			(2,1,16,'b','current-maloja','maloja_import'),(2,1,17,'b','current-lbz','listenbrainz_import'),(2,1,18,'b','current-unreceipted','legacy')`)
	// Closed v9 receipts predate the occurrence writer; schema 21 already rejects every unlinked shadow row.
	insertCleanupReceipt(t, s, cleanupReceipt{id: "old-v9", profile: 1, source: "listenbrainz", state: "accepted", event: "legacy-v9"},
		map[string]string{"mode": "active"})
	insertCleanupChildren(t, s, "old-v9", true)
	require.NoError(t, up(27))
	// The gate still reads legacy, as in a database whose server never activated durable delivery.
	insertCleanupReceipt(t, s, cleanupReceipt{id: "old-policy", profile: 1, source: "listenbrainz", state: "accepted", event: "legacy-policy"},
		map[string]string{"mode": "active", "resolver_variant": "occurrence", "delivery_policy": "legacy"})
	insertCleanupChildren(t, s, "old-policy", true)
	execSQL(t, s, `INSERT INTO enrichment_providers(id,enabled,available,priority,identity,metadata,eligibility) VALUES('fixture',1,1,1,1,1,'configured');
		INSERT INTO enrichment_jobs(receipt_id) VALUES('old-policy');
		INSERT INTO enrichment_provider_runs VALUES('old-policy','fixture','identity','absent',NULL,1);
		INSERT INTO enrichment_received_artist_credits VALUES('old-policy','Old artist',1,1);
		INSERT INTO outbox(id,profile_id,destination_id,event_id,operation,delivery_key,state,created_at)
			VALUES('old-queue',1,'relay:1','legacy-policy','listen','old-queue','pending',1);
		INSERT INTO outbox_details(profile_id,outbox_id,payload) VALUES(1,'old-queue','{}');
		INSERT INTO relay_sent_archive VALUES(1,1,3);
		UPDATE relay_delivery_gate SET policy='durable';
		INSERT INTO profile_relays VALUES(1,'https://example.com/','fixture-token');
		UPDATE relay_destinations SET awaiting_approval=0 WHERE profile_id=1`)
	current := map[string]string{"mode": "active", "resolver_variant": "occurrence", "delivery_policy": "durable"}
	for _, r := range []cleanupReceipt{
		{id: "current-api", profile: 1, source: "listenbrainz", state: "accepted", event: "current-api"},
		{id: "current-duplicate", profile: 1, source: "listenbrainz", state: "duplicate", event: "current-api"},
		{id: "current-koito", profile: 1, source: "file", format: "koito", state: "accepted", event: "current-koito"},
		{id: "current-lastfm", profile: 2, source: "file", format: "lastfm", state: "accepted", event: "current-lastfm"},
		{id: "current-spotify", profile: 2, source: "file", format: "spotify", state: "accepted", event: "current-spotify"},
		{id: "current-maloja", profile: 2, source: "file", format: "maloja", state: "accepted", event: "current-maloja"},
		{id: "current-lbz", profile: 2, source: "file", format: "listenbrainz", state: "accepted", event: "current-lbz"},
		{id: "current-received", profile: 1, source: "listenbrainz", state: "received"},
		{id: "current-pending", profile: 1, source: "listenbrainz", state: "pending_duplicate"},
	} {
		insertCleanupReceipt(t, s, r, current)
	}
	insertCleanupReceipt(t, s, cleanupReceipt{id: "current-parked", profile: 1, source: "listenbrainz", state: "retryable"},
		map[string]string{"mode": "active", "resolver_variant": "occurrence", "delivery_policy": "durable",
			"parked_at": "50", "park_reason": "retry_exhausted", "attempt_count": "3"})
	for _, id := range []string{"current-api", "current-duplicate", "current-lastfm", "current-pending"} {
		insertCleanupChildren(t, s, id, false)
	}
	execSQL(t, s, `INSERT INTO enrichment_jobs(receipt_id,state,attempts) VALUES('current-api','found',2);
		INSERT OR IGNORE INTO enrichment_jobs(receipt_id) VALUES('current-lastfm');
		INSERT INTO enrichment_provider_runs VALUES('current-api','fixture','identity','found','https://example.com',3);
		INSERT INTO enrichment_received_artist_credits VALUES('current-api','Current artist',1,1);
		INSERT INTO outbox(id,profile_id,destination_id,event_id,operation,delivery_key,state,created_at,next_attempt_at,format_version,relay_generation)
			SELECT 'current-queue',1,'relay:1','current-api','listen','current-queue','pending',2,2,1,generation FROM relay_destinations WHERE profile_id=1;
		INSERT INTO ingest_discards(profile_id,receipt_id,actor_id,discarded_at,origin_state,reason_codes) VALUES(1,'discarded',1,1,'received','[]');
		INSERT INTO metadata_sources(id,source,instance) VALUES(1,'fixture','https://example.com');
		INSERT INTO descriptive_metadata(profile_id,occurrence_id,source_id,kind,value,observed_at) VALUES(1,1,1,'genre','Rock','2026-01-01');
		INSERT INTO metadata_values(profile_id,release_id,event_id,kind,value,instance,source,observed_at)
			VALUES(1,1,'current-api','genre','Rock','https://example.com','fixture','2026-01-01');
		INSERT INTO enrichment_absences(profile_id,source_id,release_id) VALUES(1,1,1);
		UPDATE ingest_events SET external_namespace='fixture',external_event_id='current',external_id_trusted=1,client_idempotency_key='key',
			batch_digest='batch',original_time='1700000000',original_offset='-03:00',resolved_at=100,api_key_id=7,
			evidence='{"precision":"second"}',reason_codes='["no_candidate"]',item_ordinal=3 WHERE receipt_id='current-api';
		UPDATE ingest_events SET state='retryable',attempt_count=6,work_version=8,retry_attempt_base=4,claim_attempt_base=2,
			next_attempt_at=70,lease_owner='worker',lease_until=80,reprocessed_at=60,reprocessed_by=1 WHERE receipt_id='current-received';
		UPDATE enrichment_jobs SET lease='lease',lease_until=90,instance='https://example.com' WHERE receipt_id='current-lastfm';
		UPDATE ingest_observations SET closed_at=40,protected=1 WHERE id='current-api-observation';
		UPDATE outbox SET attempt_count=1,work_version=2,lease_owner='sender',lease_until=95,last_attempt_at=3 WHERE id='current-queue';
		INSERT INTO outbox(id,profile_id,destination_id,event_id,operation,delivery_key,state,created_at,closed_at,format_version)
			VALUES('current-sent',1,'relay:1','current-koito','listen','current-sent','sent',2,4,1)`)
	return s, up, filename
}

// tableColumns lists stored and generated columns in declaration order.
func tableColumns(t *testing.T, s *Sqlite, table string) []string {
	t.Helper()
	rows, err := s.db.Query(`SELECT name FROM pragma_table_xinfo(?) ORDER BY cid`, table)
	require.NoError(t, err)
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		columns = append(columns, name)
	}
	require.NoError(t, rows.Err())
	return columns
}

// schemaNames lists user tables, indexes or triggers.
func schemaNames(t *testing.T, s *Sqlite, kind string) []string {
	t.Helper()
	rows, err := s.db.Query(`SELECT name FROM sqlite_schema WHERE type=? AND tbl_name<>'sqlite_sequence' ORDER BY name`, kind)
	require.NoError(t, err)
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		names = append(names, name)
	}
	require.NoError(t, rows.Err())
	return names
}

// TestReceiptCleanupPreservesCurrentData compares every surviving table, with foreign keys enabled,
// and confirms that only pre-release receipts and the rows depending only on them are removed.
func TestReceiptCleanupPreservesCurrentData(t *testing.T) {
	s, up, _ := seedCleanupHistory(t)
	tables := schemaNames(t, s, "table")
	triggers := schemaNames(t, s, "trigger")
	indexes := schemaNames(t, s, "index")
	// Rows expected to disappear are named by prefix; derived summaries are checked separately.
	filters := map[string]string{"outbox": "id", "ingest_events": "receipt_id", "ingest_observations": "receipt_id",
		"ingest_revisions": "receipt_id", "enrichment_jobs": "receipt_id", "enrichment_provider_runs": "receipt_id",
		"enrichment_received_artist_credits": "receipt_id"}
	type expected struct {
		query  string
		digest [32]byte
		rows   int
	}
	before := map[string]expected{}
	for _, table := range tables {
		if slices.Contains(cleanupTables, table) || table == "goose_db_version" ||
			table == "ingest_source_summary" || table == "ingest_inbox_daily" {
			continue
		}
		var columns []string
		for _, column := range tableColumns(t, s, table) {
			if !slices.Contains(cleanupColumns[table], column) {
				columns = append(columns, `"`+column+`"`)
			}
		}
		where := ""
		if key := filters[table]; key != "" {
			where = ` WHERE ` + key + ` NOT LIKE 'old-%'`
			require.Positive(t, scalar(t, s, `SELECT count(*) FROM `+table+where), "current rows of %s", table)
		}
		list := strings.Join(columns, ",")
		query := fmt.Sprintf(`SELECT %s FROM %s%%s ORDER BY %s`, list, table, list)
		before[table] = expected{fmt.Sprintf(query, ""), queryDigest(t, s.db, fmt.Sprintf(query, where)),
			scalar(t, s, `SELECT count(*) FROM `+table+where)}
	}
	for table, key := range filters {
		require.Positive(t, scalar(t, s, `SELECT count(*) FROM `+table+` WHERE `+key+` LIKE 'old-%'`),
			"the fixture needs intermediate rows in %s", table)
	}
	for _, table := range []string{"listens", "occurrences", "ingest_discards", "descriptive_metadata", "metadata_values",
		"enrichment_absences", "relay_destinations", "listen_export_order"} {
		require.Positive(t, before[table].rows, "the fixture needs rows in %s", table)
	}

	// A column that is empty in every current row would hide a lost value during the rebuild.
	for table, key := range filters {
		for _, column := range tableColumns(t, s, table) {
			if !slices.Contains(cleanupColumns[table], column) {
				require.Positive(t, scalar(t, s, fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s NOT LIKE 'old-%%' AND "%s" IS NOT NULL AND "%s" IS NOT 0`,
					table, key, column, column)), "fixture value for %s.%s", table, column)
			}
		}
	}

	require.NoError(t, up(28))
	for table, want := range before {
		require.Equal(t, want.rows, scalar(t, s, `SELECT count(*) FROM `+table), "rows of %s", table)
		require.Equal(t, want.digest, queryDigest(t, s.db, want.query), "content of %s", table)
	}
	// Summaries maintained by triggers must equal a fresh computation over the remaining receipts.
	for summary, computed := range map[string]string{
		`SELECT profile_id,day,key_id,client,state,metadata,total FROM ingest_inbox_daily ORDER BY 1,2,3,4,5,6`: `
			SELECT profile_id,received_at/86400,inbox_key,health_client,state,inbox_metadata,count(*) FROM ingest_events
			GROUP BY 1,2,3,4,5,6 ORDER BY 1,2,3,4,5,6`,
		`SELECT profile_id,source_instance_id,source,client,received_at,receipt_id FROM ingest_source_summary ORDER BY 1,2,3,4`: `
			SELECT profile_id,source_instance_id,health_source,health_client,received_at,receipt_id FROM (
				SELECT *,row_number() OVER(PARTITION BY profile_id,source_instance_id,health_source,health_client
					ORDER BY received_at DESC,receipt_id DESC) AS n FROM ingest_events) WHERE n=1 ORDER BY 1,2,3,4`,
	} {
		require.Equal(t, queryDigest(t, s.db, computed), queryDigest(t, s.db, summary), summary)
	}

	removed := func(names, gone []string) []string {
		return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return slices.Contains(gone, name) })
	}
	require.Equal(t, removed(tables, cleanupTables), schemaNames(t, s, "table"))
	require.Len(t, schemaNames(t, s, "table"), len(tables)-4)
	require.Equal(t, removed(triggers, cleanupTriggers), schemaNames(t, s, "trigger"))
	require.Len(t, schemaNames(t, s, "trigger"), len(triggers)-8)
	require.Equal(t, removed(indexes, cleanupIndexes), schemaNames(t, s, "index"))
	for table, columns := range cleanupColumns {
		for _, column := range columns {
			require.NotContains(t, tableColumns(t, s, table), column, table)
		}
	}
	obsolete := regexp.MustCompile(`(?i)\b(mode|resolver_variant|delivery_policy|relay_delivery_gate|relay_sent_archive)\b`)
	for _, name := range []string{"table", "index", "trigger"} {
		for _, object := range schemaNames(t, s, name) {
			var sqlText string
			require.NoError(t, s.db.QueryRow(`SELECT coalesce(sql,'') FROM sqlite_schema WHERE type=? AND name=?`, name, object).Scan(&sqlText))
			require.NotRegexp(t, obsolete, sqlText, object)
		}
	}
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM pragma_foreign_key_check`))
	require.Equal(t, 1, scalar(t, s, `PRAGMA foreign_keys`))
	require.NoError(t, checkIntegrity(s.db))
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM sqlite_temp_schema`), "staging tables must not outlive the migration")
	// The rewritten origin guard accepts every accepted receipt that survived, for every source.
	execSQL(t, s, `UPDATE ingest_events SET state=state,event_id=event_id WHERE state='accepted'`)
	require.Equal(t, 6, scalar(t, s, `SELECT changes()`))
}

// TestReceiptCleanupFailureKeepsSchema27 fails the last statement of the migration and retries.
func TestReceiptCleanupFailureKeepsSchema27(t *testing.T) {
	s, up, _ := seedCleanupHistory(t)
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
	execSQL(t, s, `CREATE TEMP TABLE migration203_check(blocker)`)
	require.ErrorContains(t, up(28), "migration203_check")
	require.Equal(t, before, snapshot())
	require.Equal(t, 27, scalar(t, s, `SELECT max(version_id) FROM goose_db_version`))
	require.NoError(t, checkDatabase(s.db))
	execSQL(t, s, `DROP TABLE temp.migration203_check`)
	require.NoError(t, up(28))
	require.Equal(t, 28, scalar(t, s, `SELECT max(version_id) FROM goose_db_version`))
}

// TestBootstrapReceiptCleanupFromV27 upgrades through bootstrap and keeps a usable schema 27 copy.
func TestBootstrapReceiptCleanupFromV27(t *testing.T) {
	source, _, filename := seedCleanupHistory(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "tunetrail.db")
	require.NoError(t, copyDatabase(filename, path))
	listens := `SELECT profile_id,event_id,track_id,listened_at,client,origin,duration_played FROM listens ORDER BY profile_id,event_id`
	before := queryDigest(t, source.db, listens)

	upgraded, err := bootstrap(dir, false)
	require.NoError(t, err)
	db, err := openExisting(upgraded)
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, checkDatabase(db))
	version, err := schemaVersion(db)
	require.NoError(t, err)
	require.Equal(t, currentSchemaVersion, version)
	require.Equal(t, before, queryDigest(t, db, listens))
	backups, err := filepath.Glob(path + ".pre-ingest-*.bak")
	require.NoError(t, err)
	require.Len(t, backups, 1)
	backup, err := openExisting(backups[0])
	require.NoError(t, err)
	defer backup.Close()
	require.NoError(t, checkDatabase(backup))
	version, err = schemaVersion(backup)
	require.NoError(t, err)
	require.Equal(t, 27, version)
	require.Equal(t, 2, scalar(t, &Sqlite{db: backup}, `SELECT count(*) FROM ingest_events WHERE receipt_id LIKE 'old-%'`))
}

// TestReceiptCleanupDowngradeRefused keeps the guard shared with the previous migrations.
func TestReceiptCleanupDowngradeRefused(t *testing.T) {
	s, provider, _ := migrationDB(t, 28)
	_, err := provider.DownTo(t.Context(), 27)
	require.ErrorContains(t, err, "restore_verified_backup")
	require.Equal(t, 28, scalar(t, s, `SELECT max(version_id) FROM goose_db_version`))
}

// TestBootstrapV2KeepsListensPerProfile covers the whole jump from a Koito v2 database.
func TestBootstrapV2KeepsListensPerProfile(t *testing.T) {
	store, _, source := migrationDB(t, 2)
	execSQL(t, store, `INSERT INTO users(id,username,role,password) VALUES(1,'first','admin',x'00'),(2,'second','user',x'00')`)
	seedMusic(t, store)
	for n := range 300 {
		execSQL(t, store, `INSERT INTO listens(track_id,listened_at,user_id,client) VALUES(1,?,?,?)`,
			1700000000+n, 1+n%3/2, fmt.Sprintf("player-%d", n%5))
	}
	perUser := func(query string, user int) (int, [32]byte) {
		return scalar(t, store, `SELECT count(*) FROM listens WHERE user_id=?`, user),
			queryDigest(t, store.db, fmt.Sprintf(query, user))
	}
	firstCount, first := perUser(`SELECT track_id,listened_at,client FROM listens WHERE user_id=%d ORDER BY listened_at`, 1)
	secondCount, second := perUser(`SELECT track_id,listened_at,client FROM listens WHERE user_id=%d ORDER BY listened_at`, 2)
	require.Equal(t, []int{200, 100}, []int{firstCount, secondCount})
	// The v2 catalog and accounts keep their legacy columns through the whole jump.
	catalog := []string{
		`SELECT id,musicbrainz_id,image FROM artists ORDER BY id`, `SELECT id,musicbrainz_id,image FROM releases ORDER BY id`,
		`SELECT id,release_id,musicbrainz_id,duration FROM tracks ORDER BY id`,
		`SELECT artist_id,alias,source,is_primary FROM artist_aliases ORDER BY artist_id,alias`,
		`SELECT artist_id,release_id,is_primary FROM artist_releases ORDER BY artist_id,release_id`,
		`SELECT id,username,role,password FROM users ORDER BY id`,
	}
	var catalogBefore [][32]byte
	for _, query := range catalog {
		catalogBefore = append(catalogBefore, queryDigest(t, store.db, query))
	}

	path, err := bootstrap(filepath.Dir(source), false)
	require.NoError(t, err)
	db, err := openExisting(path)
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, checkDatabase(db))
	upgraded := &Sqlite{db: db}
	for user, want := range map[int]struct {
		count  int
		digest [32]byte
	}{1: {firstCount, first}, 2: {secondCount, second}} {
		join := fmt.Sprintf(`FROM listens l JOIN listening_profiles p ON p.id=l.profile_id WHERE p.user_id=%d`, user)
		require.Equal(t, want.count, scalar(t, upgraded, `SELECT count(*) `+join))
		require.Equal(t, want.digest, queryDigest(t, db, `SELECT l.track_id,l.listened_at,l.client `+join+` ORDER BY l.listened_at`))
	}
	require.Zero(t, scalar(t, upgraded, `SELECT count(*) FROM ingest_events`))
	for n, query := range catalog {
		require.Equal(t, catalogBefore[n], queryDigest(t, db, query), query)
	}
	require.Equal(t, 1, scalar(t, upgraded, `PRAGMA foreign_keys`))
	version, err := schemaVersion(db)
	require.NoError(t, err)
	require.Equal(t, currentSchemaVersion, version)
}

// TestReceiptGuardsAtCurrentSchema exercises the guards rewritten without the legacy columns,
// which now cover every receipt.
func TestReceiptGuardsAtCurrentSchema(t *testing.T) {
	s, _ := relayStoreFixture(t)
	now := time.Now().Add(time.Minute).UTC().Truncate(time.Second)
	relayReceipt(t, s, 1, "linked", now)
	resolveOccurrenceFixture(t, s, nil)
	requireReceiptState(t, s, "linked", "accepted")
	relayReceipt(t, s, 1, "open", now.Add(time.Hour))
	// An open receipt that is not waiting for a duplicate decision stays out of the review queue.
	health, err := s.IngestHealth(t.Context(), 1)
	require.NoError(t, err)
	require.Zero(t, health.ReviewCount)
	execSQL(t, s, `INSERT INTO recordings(id) VALUES(700);
		INSERT INTO listens(profile_id,track_id,listened_at,event_id,origin) VALUES(1,1,5,'bare','listenbrainz_api')`)
	var event string
	var occurrence int
	require.NoError(t, s.db.QueryRow(`SELECT event_id,occurrence_id FROM ingest_events WHERE receipt_id='linked'`).Scan(&event, &occurrence))
	const outbox = `INSERT INTO outbox(id,profile_id,destination_id,event_id,operation,delivery_key,created_at)
		VALUES(?1,1,'relay:1',?2,?1,?1,0)`
	const duplicate = `INSERT INTO ingest_events(receipt_id,profile_id,source_instance_id,schema_version,source_type,adapter_version,batch_id,item_ordinal,
		operation,received_at,time_precision,time_semantics,original_snapshot,snapshot_digest,digest_version,state,identity_status,event_id,occurrence_id,recording_id)
		SELECT ?,profile_id,source_instance_id,1,source_type,'1','guard',0,'single',0,'second','start','{}','digest','1','duplicate','resolved',event_id,occurrence_id,%s
		FROM ingest_events WHERE receipt_id='linked'`

	for _, tc := range []struct {
		name, guard, query string
		args               []any
	}{
		{"revision without receipt", "Receipt revision requires an active receipt",
			`INSERT INTO ingest_revisions VALUES(1,'missing',1,'user','review','["fixture"]','{}','1',0)`, nil},
		{"delivery without accepted receipt", "Outbox intent requires an accepted active receipt", outbox, []any{"bare-delivery", "bare"}},
		{"inconsistent link on insert", "Inconsistent resolved ingest link", fmt.Sprintf(duplicate, "700"), []any{"wrong-recording"}},
		{"inconsistent link on update", "Inconsistent resolved ingest link",
			`UPDATE ingest_events SET state='duplicate',identity_status='resolved',resolution_version=1,event_id='bare' WHERE receipt_id='open'`, nil},
		{"decision without newer version", "Ingest decision requires a newer resolution version",
			`UPDATE ingest_events SET duplicate_decision='review' WHERE receipt_id='linked'`, nil},
		{"moving a resolved listen", "Cannot move an occurrence-resolved listen",
			`UPDATE listens SET track_id=70 WHERE event_id=?`, []any{event}},
		{"moving a linked release", "Cannot move release of a linked occurrence",
			`UPDATE occurrences SET release_id=2 WHERE id=?`, []any{occurrence}},
		{"reassigning a linked recording", "Cannot reassign a linked occurrence recording",
			`UPDATE occurrences SET recording_id=700 WHERE id=?`, []any{occurrence}},
	} {
		if tc.name == "moving a linked release" {
			// A second release lets the guard, rather than a missing parent, reject the move.
			execSQL(t, s, `INSERT INTO releases(id) VALUES(2)`)
		}
		_, err := s.db.Exec(tc.query, tc.args...)
		require.ErrorContains(t, err, tc.guard, tc.name)
	}
	// The same writes pass when the receipt supports them.
	execSQL(t, s, fmt.Sprintf(duplicate, "recording_id"), "consistent")
	execSQL(t, s, `DELETE FROM outbox`)
	execSQL(t, s, outbox, "accepted-delivery", event)
	execSQL(t, s, `UPDATE listens SET track_id=70 WHERE event_id='bare'`)

	for index, query := range map[string]string{
		"idx_ingest_active_queue": `SELECT receipt_id FROM ingest_events WHERE state NOT IN ('invalid','accepted','duplicate')
			AND state='pending_duplicate' ORDER BY next_attempt_at,received_at`,
		"idx_ingest_health_review":  `SELECT receipt_id FROM ingest_events WHERE profile_id=1 AND ` + reviewQueueScope + ` ORDER BY received_at DESC,receipt_id DESC`,
		"idx_ingest_resolver_queue": `SELECT receipt_id FROM ingest_events INDEXED BY idx_ingest_resolver_queue WHERE parked_at IS NULL AND state IN ('received','retryable') ORDER BY received_at,receipt_id`,
	} {
		require.Contains(t, enrichmentQueryPlan(t, s, query), index)
	}
}
