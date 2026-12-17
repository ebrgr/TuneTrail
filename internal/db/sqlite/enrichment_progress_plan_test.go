package sqlite

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func queryPlan(t *testing.T, s *Sqlite, query string, args ...any) string {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+query, args...)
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
	return strings.Join(plan, "\n")
}

// ISSUE-377: the progress totals must reach ingest_events through idx_ingest_occurrence; idx_ingest_profile_time
// would rescan every event of the profile once per distinct track.
func TestEnrichmentProgressTotalsUseOccurrenceIndex(t *testing.T) {
	s := convertedOccurrenceFixture(t)
	plan := queryPlan(t, s, enrichmentProgressTotalsSQL, 1)
	require.Contains(t, plan, "idx_ingest_occurrence", plan)
	require.NotContains(t, plan, "idx_ingest_profile_time", plan)
}

// ISSUE-377: counters over a small scenario covering every bucket.
func TestEnrichmentProgressCounters(t *testing.T) {
	s := convertedOccurrenceFixture(t)
	at := time.Unix(1000, 0)
	// Tracks 1 and 70 belong to profile 1; track 70 has two events so the per-track aggregation is exercised.
	for _, r := range []struct {
		id    string
		track int
	}{{"r1", 1}, {"r2", 70}, {"r3", 70}} {
		relayReceipt(t, s, 1, r.id, at)
		execSQL(t, s, `UPDATE ingest_events SET occurrence_id=? WHERE receipt_id=?`, r.track, r.id)
		execSQL(t, s, `INSERT INTO enrichment_jobs(receipt_id,state) VALUES(?,'pending')`, r.id)
	}
	check := func(total, completed, working, failed, pending int64) {
		t.Helper()
		p, err := s.EnrichmentProgress(t.Context(), 1)
		require.NoError(t, err)
		require.Equal(t, []int64{total, completed, working, failed, pending},
			[]int64{p.Total, p.Completed, p.Working + p.Waiting, p.Failed, p.Pending})
	}
	check(2, 0, 0, 0, 2)
	execSQL(t, s, `UPDATE enrichment_jobs SET state='found' WHERE receipt_id IN ('r1','r2')`)
	check(2, 2, 0, 0, 0)
	execSQL(t, s, `UPDATE enrichment_jobs SET state='working' WHERE receipt_id='r3'`)
	check(2, 1, 1, 0, 0) // working wins over completed on the same track
	execSQL(t, s, `UPDATE enrichment_jobs SET state='failed' WHERE receipt_id='r3'`)
	check(2, 1, 0, 1, 0)
	// A failed provider run marks the track failed even when its job completed.
	execSQL(t, s, `UPDATE enrichment_jobs SET state='found' WHERE receipt_id='r3'`)
	execSQL(t, s, `INSERT OR IGNORE INTO enrichment_providers(id,enabled,available,priority,identity,metadata,eligibility) VALUES('musicbrainz',1,1,150,1,1,'configured')`)
	execSQL(t, s, `INSERT INTO enrichment_provider_runs(receipt_id,provider,chain,state,finished_at) VALUES('r1','musicbrainz','identity','failed',1)`)
	check(2, 1, 0, 1, 0)
	p, err := s.EnrichmentProgress(t.Context(), 1)
	require.NoError(t, err)
	for _, v := range p.Providers {
		if v.ID == "musicbrainz" {
			require.EqualValues(t, 1, v.Failed)
		}
	}
	other, err := s.EnrichmentProgress(t.Context(), 2)
	require.NoError(t, err)
	require.EqualValues(t, 1, other.Total)
	require.Zero(t, other.Failed)
}
