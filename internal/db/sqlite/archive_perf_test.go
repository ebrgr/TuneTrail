package sqlite

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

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
