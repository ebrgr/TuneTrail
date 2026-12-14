package sqlite

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestListenDurationPlan360 keeps the duration lookup from visiting every event
// of the profile once per listen.
func TestListenDurationPlan360(t *testing.T) {
	s, err := NewInMemory()
	require.NoError(t, err)
	t.Cleanup(func() { s.Close(t.Context()) })
	rows, err := s.db.QueryContext(t.Context(), `EXPLAIN QUERY PLAN SELECT `+listenDurationMS+` FROM listens l JOIN occurrences o ON o.id=l.track_id`)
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
	require.Contains(t, strings.Join(plan, "\n"), "idx_ingest_event (profile_id=? AND event_id=?)")
}
