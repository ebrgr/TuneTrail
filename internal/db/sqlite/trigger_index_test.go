package sqlite

import (
	"database/sql"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// indexedByBaseline pins the INDEXED BY names that the descriptive metadata triggers
// rely on in schema 33. ISSUE-195 (consolidated migrations) and ISSUE-210 (tracks
// folded into occurrences) rebuild these tables: every pinned name must keep existing
// on the right table, and a trigger that disappears needs a substitute trigger on the
// same table that still references the name. A deliberate rename must update this
// baseline together with the triggers and the production queries in the same change.
var indexedByBaseline = map[string]struct {
	table   string
	indexes []string
}{
	"trg_descriptive_scope_insert": {
		table:   "descriptive_metadata",
		indexes: []string{"idx_occurrences_release", "idx_listens_profile_track", "idx_occurrence_credits_artist"},
	},
	"trg_descriptive_listen_delete": {
		table:   "listens",
		indexes: []string{"idx_occurrences_release", "idx_listens_profile_track", "sqlite_autoindex_occurrence_credits_1", "idx_occurrence_credits_artist"},
	},
	"trg_descriptive_occurrence_delete": {
		table:   "occurrences",
		indexes: []string{"idx_occurrences_release", "idx_listens_profile_track", "sqlite_autoindex_occurrence_credits_1", "idx_occurrence_credits_artist"},
	},
	"trg_descriptive_track_delete": {
		table:   "tracks",
		indexes: []string{"idx_listens_profile_track", "sqlite_autoindex_occurrence_credits_1", "idx_occurrence_credits_artist"},
	},
}

// TestTriggerIndexedByNamesTrackSchemaAndGoQueries fails when an index pinned by
// INDEXED BY stops existing, changes name or table, when a descriptive trigger
// disappears without a substitute, or when a production Go query cites a name the
// live schema no longer provides. It reads the running schema (sqlite_master), not
// only a fixed list, and covers automatic indexes too.
func TestTriggerIndexedByNamesTrackSchemaAndGoQueries(t *testing.T) {
	s := mergeFixture(t)
	live := liveSchemaObjects(t, s)

	// Every INDEXED BY in live triggers and views must name an existing index of the
	// table the alias resolves to.
	for kind, objects := range live.objects {
		for name, ddl := range objects {
			for _, ref := range indexedByReferences(ddl) {
				table, err := ref.resolveTable(ddl, live.tables)
				require.NoErrorf(t, err, "%s %s: %v", kind, name, err)
				actual, ok := live.indexes[ref.index]
				require.Truef(t, ok, "%s %s cites index %s, which does not exist", kind, name, ref.index)
				require.Equalf(t, table, actual, "%s %s cites index %s of table %s on table %s", kind, name, ref.index, actual, table)
			}
		}
	}

	// Baseline tripwire: an existing descriptive trigger must keep referencing each
	// pinned index; one that disappeared needs a substitute trigger on the same table
	// that still references the index.
	for trigger, pinned := range indexedByBaseline {
		ddl, ok := live.objects["trigger"][trigger]
		if !ok {
			for _, index := range pinned.indexes {
				substituted := false
				for other, otherDDL := range live.objects["trigger"] {
					if live.triggerTables[other] == pinned.table && referencedByIndex(otherDDL, index) {
						substituted = true
						break
					}
				}
				if !substituted {
					t.Errorf("trigger %s disappeared without a substitute: index %s is no longer referenced by any live trigger on table %s", trigger, index, pinned.table)
				}
			}
			continue
		}
		for _, index := range pinned.indexes {
			require.Containsf(t, indexReferences(ddl), index, "trigger %s no longer references index %s via INDEXED BY", trigger, index)
		}
	}

	// Production Go queries that cite INDEXED BY must match the live schema too.
	root := moduleRoot(t)
	files, err := productionSQLStrings(root, "INDEXED BY")
	require.NoError(t, err)
	for _, lit := range files {
		for _, ref := range indexedByReferences(lit.text) {
			table, err := ref.resolveTable(lit.text, live.tables)
			require.NoErrorf(t, err, "%s:%d: %v", lit.file, lit.line, err)
			actual, ok := live.indexes[ref.index]
			require.Truef(t, ok, "%s:%d cites index %s, which does not exist", lit.file, lit.line, ref.index)
			require.Equalf(t, table, actual, "%s:%d cites index %s of table %s on table %s", lit.file, lit.line, ref.index, actual, table)
		}
	}
}

// liveSchemaObjects snapshots the tables, indexes (automatic ones included), the SQL
// of every trigger and view, and the table each trigger belongs to.
func liveSchemaObjects(t *testing.T, s *Sqlite) struct {
	tables        map[string]bool
	indexes       map[string]string
	triggerTables map[string]string
	objects       map[string]map[string]string
} {
	t.Helper()
	result := struct {
		tables        map[string]bool
		indexes       map[string]string
		triggerTables map[string]string
		objects       map[string]map[string]string
	}{tables: map[string]bool{}, indexes: map[string]string{}, triggerTables: map[string]string{}, objects: map[string]map[string]string{"trigger": {}, "view": {}}}
	rows, err := s.db.Query(`SELECT type, name, tbl_name, sql FROM sqlite_master`)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var kind, name, table string
		var ddl sql.NullString
		require.NoError(t, rows.Scan(&kind, &name, &table, &ddl))
		switch kind {
		case "table":
			result.tables[name] = true
		case "index":
			result.indexes[name] = table
		case "trigger":
			result.triggerTables[name] = table
			result.objects[kind][name] = ddl.String
		case "view":
			result.objects[kind][name] = ddl.String
		}
	}
	require.NoError(t, rows.Err())
	return result
}

// indexedByRef is one `alias INDEXED BY index` occurrence inside a SQL text.
type indexedByRef struct {
	alias string
	index string
	pos   int
}

var (
	indexedByPattern = regexp.MustCompile(`(?i)\b([A-Za-z_][A-Za-z0-9_]*)\s+INDEXED\s+BY\s+([A-Za-z_][A-Za-z0-9_]*)`)
	tableRefPattern  = regexp.MustCompile(`(?i)\b(?:FROM|JOIN|UPDATE)\s+([A-Za-z_][A-Za-z0-9_]*)(?:\s+(?:AS\s+)?([A-Za-z_][A-Za-z0-9_]*))?`)
	indexRefCache    = map[string]*regexp.Regexp{}
)

func indexedByReferences(sqlText string) []indexedByRef {
	matches := indexedByPattern.FindAllStringSubmatchIndex(sqlText, -1)
	result := make([]indexedByRef, 0, len(matches))
	for _, m := range matches {
		result = append(result, indexedByRef{alias: sqlText[m[2]:m[3]], index: sqlText[m[4]:m[5]], pos: m[0]})
	}
	return result
}

// referencedByIndex reports whether the SQL text names the index after INDEXED BY.
func referencedByIndex(sqlText, index string) bool {
	pattern, ok := indexRefCache[index]
	if !ok {
		pattern = regexp.MustCompile(`(?i)\bINDEXED\s+BY\s+` + regexp.QuoteMeta(index) + `\b`)
		indexRefCache[index] = pattern
	}
	return pattern.MatchString(sqlText)
}

// indexReferences lists the distinct index names the SQL text pins with INDEXED BY.
func indexReferences(sqlText string) []string {
	seen := map[string]bool{}
	var result []string
	for _, ref := range indexedByReferences(sqlText) {
		if !seen[ref.index] {
			seen[ref.index] = true
			result = append(result, ref.index)
		}
	}
	return result
}

// resolveTable finds the table the INDEXED BY alias addresses, scanning the
// FROM/JOIN/UPDATE clauses that precede it in the same SQL text. A token that is
// itself a table of the schema resolves directly.
func (ref indexedByRef) resolveTable(sqlText string, tables map[string]bool) (string, error) {
	for _, m := range tableRefPattern.FindAllStringSubmatchIndex(sqlText, -1) {
		if m[0] >= ref.pos {
			break
		}
		table := sqlText[m[2]:m[3]]
		alias := table
		if m[4] >= 0 && !reservedSQLWord(sqlText[m[4]:m[5]]) {
			alias = sqlText[m[4]:m[5]]
		}
		if alias == ref.alias {
			return table, nil
		}
	}
	if tables[ref.alias] {
		return ref.alias, nil
	}
	return "", fmt.Errorf("INDEXED BY %s: cannot resolve table for %q", ref.index, ref.alias)
}

var reservedSQLWords = map[string]bool{
	"where": true, "on": true, "using": true, "cross": true, "inner": true, "left": true,
	"right": true, "full": true, "outer": true, "natural": true, "limit": true, "order": true,
	"group": true, "set": true, "values": true, "returning": true, "when": true, "and": true,
	"or": true, "not": true, "indexed": true, "as": true, "by": true, "union": true,
	"having": true, "join": true, "from": true, "update": true, "select": true,
	"insert": true, "delete": true, "case": true, "then": true, "else": true, "end": true,
}

func reservedSQLWord(word string) bool {
	return reservedSQLWords[strings.ToLower(word)]
}

// productionSQLStrings collects the string literals of every non-test Go file of the
// module that contain marker, with the file and line of each literal.
type goSQLString struct {
	text string
	file string
	line int
}

func productionSQLStrings(root, marker string) ([]goSQLString, error) {
	var result []goSQLString
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		ignored := strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
		if entry.IsDir() {
			if path == root {
				return nil
			}
			if ignored || name == "testdata" || name == "vendor" || name == "node_modules" {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if ignored || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		fileSet := token.NewFileSet()
		parsed, err := parser.ParseFile(fileSet, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			lit, ok := node.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(lit.Value)
			if err != nil || !strings.Contains(text, marker) {
				return true
			}
			result = append(result, goSQLString{
				text: text,
				file: filepath.ToSlash(strings.TrimPrefix(path, root+string(os.PathSeparator))),
				line: fileSet.Position(lit.Pos()).Line,
			})
			return true
		})
		return nil
	})
	return result, err
}

// moduleRoot returns the module directory that contains this test, found through the
// source file location so the test works from any working directory.
func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	_, err := os.Stat(filepath.Join(root, "go.mod"))
	require.NoError(t, err)
	return root
}

// descriptiveTriggerFixture seeds a profile whose listens support release 1 and
// artist 1, with descriptive metadata rows that the triggers would keep or remove.
func descriptiveTriggerFixture(t *testing.T) *Sqlite {
	t.Helper()
	s := mergeFixture(t)
	execSQL(t, s, `INSERT INTO metadata_sources VALUES(1,'test','instance');
 INSERT INTO occurrence_credits(occurrence_id,position,name,artist_id) VALUES(1,0,'One',1);
 INSERT INTO descriptive_metadata(profile_id,release_id,source_id,kind,value,observed_at) VALUES(1,1,1,'release_date','2005','2026');
 INSERT INTO descriptive_metadata(profile_id,artist_id,source_id,kind,value,observed_at) VALUES(1,1,1,'genre','Rock','2026')`)
	return s
}

// TestDescriptiveTriggersFailWithoutPinnedIndexes proves, on in-memory copies, that
// the command which fires the trigger fails with SQLite's "no such index" once one of
// the pinned indexes is gone: inserting descriptive metadata fires
// trg_descriptive_scope_insert and deleting a listen fires trg_descriptive_listen_delete.
func TestDescriptiveTriggersFailWithoutPinnedIndexes(t *testing.T) {
	// Insert with a release binding exercises idx_occurrences_release.
	t.Run("insert_release_without_idx_occurrences_release", func(t *testing.T) {
		s := descriptiveTriggerFixture(t)
		execSQL(t, s, `DELETE FROM descriptive_metadata`)
		execSQL(t, s, `DROP INDEX idx_occurrences_release`)
		err := s.Exec(`INSERT INTO descriptive_metadata(profile_id,release_id,source_id,kind,value,observed_at) VALUES(1,1,1,'release_date','2005','2026')`)
		require.ErrorContains(t, err, "no such index: idx_occurrences_release")
	})
	// Insert with an artist binding exercises idx_occurrence_credits_artist.
	t.Run("insert_artist_without_idx_occurrence_credits_artist", func(t *testing.T) {
		s := descriptiveTriggerFixture(t)
		execSQL(t, s, `DELETE FROM descriptive_metadata`)
		execSQL(t, s, `DROP INDEX idx_occurrence_credits_artist`)
		err := s.Exec(`INSERT INTO descriptive_metadata(profile_id,artist_id,source_id,kind,value,observed_at) VALUES(1,1,1,'genre','Rock','2026')`)
		require.ErrorContains(t, err, "no such index: idx_occurrence_credits_artist")
	})
	// Both binding kinds join listens through idx_listens_profile_track.
	t.Run("insert_without_idx_listens_profile_track", func(t *testing.T) {
		s := descriptiveTriggerFixture(t)
		execSQL(t, s, `DELETE FROM descriptive_metadata`)
		execSQL(t, s, `DROP INDEX idx_listens_profile_track`)
		err := s.Exec(`INSERT INTO descriptive_metadata(profile_id,release_id,source_id,kind,value,observed_at) VALUES(1,1,1,'release_date','2005','2026')`)
		require.ErrorContains(t, err, "no such index: idx_listens_profile_track")
	})
	// Deleting the last supporting listen fires every pinned lookup of the delete trigger.
	for _, index := range []string{"idx_occurrences_release", "idx_listens_profile_track", "idx_occurrence_credits_artist"} {
		t.Run("delete_listen_without_"+index, func(t *testing.T) {
			s := descriptiveTriggerFixture(t)
			// Control: removing the other listen succeeds while the index still exists.
			execSQL(t, s, `DELETE FROM listens WHERE profile_id=1 AND track_id=2`)
			require.Equal(t, 2, scalar(t, s, `SELECT count(*) FROM descriptive_metadata`))
			execSQL(t, s, `DROP INDEX `+index)
			err := s.Exec(`DELETE FROM listens WHERE profile_id=1 AND track_id=1`)
			require.ErrorContains(t, err, "no such index: "+index)
		})
	}
	// The automatic index cannot be dropped directly; losing the composite primary key
	// of occurrence_credits takes it away, and the trigger must fail just the same.
	t.Run("delete_listen_without_sqlite_autoindex_occurrence_credits_1", func(t *testing.T) {
		s := descriptiveTriggerFixture(t)
		execSQL(t, s, `DELETE FROM listens WHERE profile_id=1 AND track_id=2`)
		require.Equal(t, 2, scalar(t, s, `SELECT count(*) FROM descriptive_metadata`))
		execSQL(t, s, `CREATE TEMP TABLE stage_credits AS SELECT * FROM occurrence_credits;
 DROP TABLE occurrence_credits;
 CREATE TABLE occurrence_credits (
     occurrence_id INTEGER NOT NULL,
     position INTEGER NOT NULL CHECK(position>=0),
     name TEXT NOT NULL CHECK(length(name)>0),
     artist_id INTEGER
 );
 INSERT INTO occurrence_credits SELECT * FROM stage_credits;
 DROP TABLE stage_credits`)
		err := s.Exec(`DELETE FROM listens WHERE profile_id=1 AND track_id=1`)
		require.ErrorContains(t, err, "no such index: sqlite_autoindex_occurrence_credits_1")
	})
}
