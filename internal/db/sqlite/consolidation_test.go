package sqlite

import (
	"database/sql"
	"fmt"
	"maps"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Equivalence of the consolidated migration with the chain 001 to 033 (ISSUE-195). Every difference the
// comparison tolerates is listed here; anything else fails.

// textChange is one approved change to the text of a schema object: old appears exactly once in the text
// the chain produces and the consolidated text has new in its place.
type textChange struct{ old, new string }

// approvedChanges lists the schema objects that differ from the chain, by "type name". Both come from
// decision-015: content may be cleared once, and the inbox classification of cleared content is stored in it.
var approvedChanges = map[string][]textChange{
	"table ingest_events": {{
		old: `WHEN NOT json_valid(original_snapshot) THEN 1 `,
		new: `WHEN NOT json_valid(original_snapshot) THEN 1 WHEN json_type(original_snapshot,'$.cleared') IS 'integer' THEN json_extract(original_snapshot,'$.cleared') `,
	}},
	"trigger trg_ingest_snapshot_immutable": {{
		old: `OR NEW.source_instance_id IS NOT OLD.source_instance_id OR NEW.original_snapshot IS NOT OLD.original_snapshot `,
		new: `OR NEW.source_instance_id IS NOT OLD.source_instance_id `,
	}, {
		old: `OR NEW.digest_version IS NOT OLD.digest_version BEGIN`,
		new: `OR NEW.digest_version IS NOT OLD.digest_version OR (NEW.original_snapshot IS NOT OLD.original_snapshot AND NOT ( OLD.state IN ('accepted','duplicate') AND NEW.state IS OLD.state AND json_type(OLD.original_snapshot,'$.cleared') IS NULL AND json_type(NEW.original_snapshot,'$.cleared') IS 'integer')) BEGIN`,
	}},
}

// volatileColumns hold values that two upgrades of the same database cannot share. Each one is checked
// for its shape and then ignored.
var volatileColumns = map[string]*regexp.Regexp{
	"archive_identity.namespace":    regexp.MustCompile(`^string:[0-9a-f]{32}$`),
	"listens.event_id":              regexp.MustCompile(`^string:[0-9a-f]{32}$`),
	"listening_profiles.created_at": regexp.MustCompile(`^int64:1[0-9]{9}$`),
}

// databaseShape is everything the equivalence compares.
type databaseShape struct {
	objects   map[string]string   // "type name" to "table: normalized text"
	order     map[string][]string // per table, indexes and triggers in creation order
	tables    []string            // tables and views in creation order, which orders the cascades of a parent
	structure map[string][]string // per table, columns, indexes and foreign keys as SQLite reports them
	rows      map[string][]string // per table, every row with its rowid, in rowid order
	volatile  map[string][]string // values of the volatile columns
	sequence  map[string]int64    // sqlite_sequence
	versions  []string            // goose history
}

// textRows renders a query result with the Go type of every cell.
func textRows(t testing.TB, conn *sql.DB, query string, args ...any) (columns []string, result [][]string) {
	t.Helper()
	rows, err := conn.Query(query, args...)
	require.NoError(t, err, query)
	defer rows.Close()
	columns, err = rows.Columns()
	require.NoError(t, err)
	for rows.Next() {
		cells := make([]any, len(columns))
		targets := make([]any, len(columns))
		for i := range cells {
			targets[i] = &cells[i]
		}
		require.NoError(t, rows.Scan(targets...))
		line := make([]string, len(columns))
		for i, cell := range cells {
			line[i] = fmt.Sprintf("%T:%v", cell, cell)
		}
		result = append(result, line)
	}
	require.NoError(t, rows.Err())
	return columns, result
}

func joinedRows(t testing.TB, conn *sql.DB, query string, args ...any) []string {
	t.Helper()
	_, rows := textRows(t, conn, query, args...)
	lines := make([]string, len(rows))
	for i, row := range rows {
		lines[i] = strings.Join(row, "|")
	}
	return lines
}

// shapeOf reads a database through a new connection, so the creation order is the one SQLite reloads.
func shapeOf(t testing.TB, path string) databaseShape {
	t.Helper()
	conn := openFile(t, path)
	defer conn.Close()
	shape := databaseShape{objects: map[string]string{}, order: map[string][]string{}, structure: map[string][]string{},
		rows: map[string][]string{}, volatile: map[string][]string{}, sequence: map[string]int64{}}
	var tables []string
	_, objects := textRows(t, conn, `SELECT type,name,tbl_name,coalesce(sql,'') FROM sqlite_schema ORDER BY rowid`)
	for _, object := range objects {
		kind, name, table := strings.TrimPrefix(object[0], "string:"), strings.TrimPrefix(object[1], "string:"), strings.TrimPrefix(object[2], "string:")
		shape.objects[kind+" "+name] = table + ": " + normalizedDDL(strings.TrimPrefix(object[3], "string:"))
		switch kind {
		case "index", "trigger":
			shape.order[table] = append(shape.order[table], kind+" "+name)
		case "table":
			tables = append(tables, name)
			shape.tables = append(shape.tables, name)
		case "view":
			shape.tables = append(shape.tables, name)
		}
	}
	for _, table := range tables {
		if table == "sqlite_sequence" {
			continue
		}
		var structure []string
		for _, pragma := range []string{"table_list", "table_xinfo", "foreign_key_list"} {
			structure = append(structure, joinedRows(t, conn, `SELECT * FROM pragma_`+pragma+`(?)`+map[string]string{"table_list": ` WHERE schema='main'`}[pragma], table)...)
		}
		_, indexes := textRows(t, conn, `SELECT * FROM pragma_index_list(?)`, table)
		for _, index := range indexes {
			structure = append(structure, strings.Join(index, "|"))
			structure = append(structure, joinedRows(t, conn, `SELECT * FROM pragma_index_xinfo(?)`, strings.TrimPrefix(index[1], "string:"))...)
		}
		// The page where a table starts depends on creation history and is not part of its structure.
		shape.structure[table] = structure
		if table == "goose_db_version" {
			shape.versions = joinedRows(t, conn, `SELECT version_id,is_applied FROM goose_db_version ORDER BY id`)
			continue
		}
		var withoutRowID bool
		require.NoError(t, conn.QueryRow(`SELECT wr FROM pragma_table_list(?) WHERE schema='main'`, table).Scan(&withoutRowID))
		query := fmt.Sprintf(`SELECT rowid AS row_key,* FROM "%s" ORDER BY rowid`, table)
		if withoutRowID {
			query = fmt.Sprintf(`SELECT * FROM "%s"`, table)
		}
		columns, rows := textRows(t, conn, query)
		for _, row := range rows {
			for i, column := range columns {
				name := table + "." + column
				if pattern, ok := volatileColumns[name]; ok {
					require.Regexp(t, pattern, row[i], name)
					shape.volatile[name] = append(shape.volatile[name], row[i])
					row[i] = "volatile"
				}
			}
			shape.rows[table] = append(shape.rows[table], strings.Join(row, "|"))
		}
	}
	rows, err := conn.Query(`SELECT name,seq FROM sqlite_sequence`)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var name string
		var seq int64
		require.NoError(t, rows.Scan(&name, &seq))
		_, duplicated := shape.sequence[name]
		require.False(t, duplicated, "two sequence rows for %s", name)
		shape.sequence[name] = seq
	}
	require.NoError(t, rows.Err())
	var check string
	require.NoError(t, conn.QueryRow(`PRAGMA integrity_check`).Scan(&check))
	require.Equal(t, "ok", check)
	require.Empty(t, joinedRows(t, conn, `PRAGMA foreign_key_check`))
	return shape
}

// versionHistory is the goose history of a database migrated one version at a time.
func versionHistory(last int) []string {
	var history []string
	for version := range last + 1 {
		history = append(history, fmt.Sprintf("int64:%d|int64:1", version))
	}
	return history
}

// requireEquivalent compares a database built by the embedded migrations with the one the chain builds.
func requireEquivalent(t *testing.T, chainPath, builtPath string) {
	t.Helper()
	chain, built := shapeOf(t, chainPath), shapeOf(t, builtPath)

	want := maps.Clone(chain.objects)
	for name, changes := range approvedChanges {
		require.Contains(t, want, name)
		for _, change := range changes {
			require.Equal(t, 1, strings.Count(want[name], change.old), "%s: %q must appear once in the chain", name, change.old)
			want[name] = strings.Replace(want[name], change.old, change.new, 1)
		}
	}
	require.Equal(t, slices.Sorted(maps.Keys(want)), slices.Sorted(maps.Keys(built.objects)), "schema objects")
	for name := range want {
		require.Equal(t, want[name], built.objects[name], name)
	}
	require.Equal(t, chain.order, built.order, "order of indexes and triggers per table")
	require.Equal(t, chain.tables, built.tables, "creation order of tables and views")
	require.Equal(t, chain.structure, built.structure)
	require.Equal(t, chain.rows, built.rows)
	// Random values must be drawn again, never copied from a fixed text.
	for name, values := range built.volatile {
		require.Len(t, values, len(chain.volatile[name]), name)
		if name != "listening_profiles.created_at" {
			distinct := slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(values), chain.volatile[name]...))))
			require.Len(t, distinct, 2*len(values), name)
		}
	}
	// goose numbers its history rows, so its own sequence follows the number of migrations.
	require.EqualValues(t, chainVersion+1, chain.sequence["goose_db_version"])
	require.EqualValues(t, currentSchemaVersion+1, built.sequence["goose_db_version"])
	delete(chain.sequence, "goose_db_version")
	delete(built.sequence, "goose_db_version")
	require.Equal(t, chain.sequence, built.sequence, "sqlite_sequence")
	require.Equal(t, versionHistory(chainVersion), chain.versions)
	require.Equal(t, versionHistory(currentSchemaVersion), built.versions)
	for pragma, values := range map[string][2]int{"application_id": {0, consolidatedApplicationID}, "user_version": {0, 0}} {
		for i, path := range []string{chainPath, builtPath} {
			conn := openFile(t, path)
			var value int
			require.NoError(t, conn.QueryRow(`PRAGMA `+pragma).Scan(&value))
			require.Equal(t, values[i], value, pragma)
			require.NoError(t, conn.Close())
		}
	}
}

// migrateWithEmbedded takes a database to the current schema the way production does.
func migrateWithEmbedded(t testing.TB, conn *sql.DB) {
	t.Helper()
	memoryMu.Lock()
	defer memoryMu.Unlock()
	require.NoError(t, migrateDatabase(conn))
}

// TestConsolidatedSchemaMatchesChain compares both paths from an empty database and from Koito v2.
func TestConsolidatedSchemaMatchesChain(t *testing.T) {
	both := func(t *testing.T, source string) {
		chainPath, builtPath := cloneDatabase(t, source), cloneDatabase(t, source)
		chain := openFile(t, chainPath)
		runChain(t, chain, chainVersion)
		require.NoError(t, chain.Close())
		built := openFile(t, builtPath)
		migrateWithEmbedded(t, built)
		require.NoError(t, built.Close())
		requireEquivalent(t, chainPath, builtPath)
	}
	t.Run("new database", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "tunetrail.db")
		conn := openFile(t, path)
		require.NoError(t, conn.Ping())
		require.NoError(t, conn.Close())
		both(t, path)
	})
	for _, fixture := range koitoFixtures {
		t.Run(fixture.name, func(t *testing.T) { both(t, fixture.build(t)) })
	}
}

// jumpState reads what the jump from Koito v2 must preserve, per profile and for the catalog.
func jumpState(t *testing.T, conn *sql.DB) map[string][]string {
	t.Helper()
	state := map[string][]string{}
	for name, query := range map[string]string{
		"listens": `SELECT profile_id,track_id,listened_at,user_id,client,origin,duration_played,export_sequence,rowid
			FROM listens ORDER BY profile_id,export_sequence`,
		"counts":          `SELECT profile_id,count(*),count(DISTINCT event_id) FROM listens GROUP BY profile_id ORDER BY profile_id`,
		"profiles":        `SELECT id,slug,display_name,avatar_image_id,avatar_icon,avatar_color,user_id,require_login,ingest_review FROM listening_profiles ORDER BY id`,
		"users":           `SELECT id,username,role,password,status FROM users ORDER BY id`,
		"api_keys":        `SELECT id,key,user_id,profile_id,created_at,label FROM api_keys ORDER BY id`,
		"sessions":        `SELECT * FROM sessions ORDER BY id`,
		"artists":         `SELECT * FROM artists ORDER BY id`,
		"artist_aliases":  `SELECT * FROM artist_aliases ORDER BY artist_id,alias`,
		"releases":        `SELECT * FROM releases ORDER BY id`,
		"release_aliases": `SELECT * FROM release_aliases ORDER BY release_id,alias`,
		"artist_releases": `SELECT * FROM artist_releases ORDER BY artist_id,release_id`,
		"tracks":          `SELECT * FROM tracks ORDER BY id`,
		"track_aliases":   `SELECT * FROM track_aliases ORDER BY track_id,alias`,
		"artist_tracks":   `SELECT * FROM artist_tracks ORDER BY artist_id,track_id`,
		"recordings":      `SELECT * FROM recordings ORDER BY id`,
		"occurrences":     `SELECT * FROM occurrences ORDER BY id`,
		"relays": `SELECT profile_id,url,token,generation,config_version,open_count,paused_until IS NULL,pause_class,
			awaiting_approval FROM relay_destinations ORDER BY profile_id`,
		"relay_allowlist": `SELECT * FROM relay_allowlist ORDER BY profile_id,host_port,cidr,origin`,
		"relay_binding":   `SELECT * FROM legacy_relay_binding`,
	} {
		state[name] = joinedRows(t, conn, query)
	}
	return state
}

// TestJumpFromKoitoV2MatchesChain upgrades through the real bootstrap, with foreign keys enforced, and
// compares what the user owns with the chain and with the untouched source. The relay of the environment
// is associated on the first start, by the same call the engine makes.
func TestJumpFromKoitoV2MatchesChain(t *testing.T) {
	resolver := fixedResolver{
		"relay.example": {netip.MustParseAddr("192.168.7.9")},
	}
	relays := map[string]string{
		"no relay":                 "",
		"private relay by address": "http://192.168.1.5:8100/Prefix",
		"private relay by name":    "https://Relay.Example:443/apis/listenbrainz/1",
		"relay that fails to look": "https://unknown.example/1",
	}
	for _, fixture := range koitoFixtures {
		for relayName, relayURL := range relays {
			t.Run(fixture.name+"/"+relayName, func(t *testing.T) {
				source := fixture.build(t)
				before := openFile(t, source)
				perUser := joinedRows(t, before, `SELECT user_id,track_id,listened_at,client FROM listens ORDER BY user_id,rowid`)
				v2Catalog := joinedRows(t, before, `SELECT id,musicbrainz_id,release_id,duration FROM tracks ORDER BY id`)
				require.NoError(t, before.Close())

				start := func(path string) map[string][]string {
					conn := openFile(t, path)
					store := &Sqlite{db: conn}
					if relayURL != "" {
						// With more than one profile the relay is not associated and the engine only warns.
						err := store.initializeLegacyRelay(t.Context(), relayURL, "fictional-token", resolver)
						if err != nil {
							require.ErrorContains(t, err, "legacy relay not associated")
						}
					}
					state := jumpState(t, conn)
					require.NoError(t, conn.Close())
					return state
				}
				chainPath := cloneDatabase(t, source)
				chain := openFile(t, chainPath)
				runChain(t, chain, chainVersion)
				require.NoError(t, chain.Close())
				want := start(chainPath)

				dir := filepath.Dir(cloneDatabase(t, source))
				began := time.Now().Add(-time.Second).Unix()
				path, err := bootstrap(dir, false)
				require.NoError(t, err)
				published := openFile(t, path)
				require.NoError(t, checkDatabase(published))
				require.Empty(t, joinedRows(t, published, `SELECT id FROM listening_profiles WHERE created_at<?`, began))
				require.NoError(t, published.Close())
				got := start(path)
				require.Equal(t, want, got)

				upgraded := openFile(t, path)
				require.Equal(t, perUser, joinedRows(t, upgraded, `SELECT p.user_id,l.track_id,l.listened_at,l.client
					FROM listens l JOIN listening_profiles p ON p.id=l.profile_id ORDER BY p.user_id,l.export_sequence`))
				require.Equal(t, v2Catalog, joinedRows(t, upgraded, `SELECT id,musicbrainz_id,release_id,duration FROM tracks ORDER BY id`))
				if relayURL != "" && fixture.users == 1 {
					require.Len(t, got["relays"], 1)
				}
			})
		}
	}
}
