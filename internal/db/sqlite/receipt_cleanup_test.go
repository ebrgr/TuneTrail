package sqlite

import (
	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestReceiptCleanupPreservesCurrentChildren exercises the rebuild with foreign keys enabled.
func TestReceiptCleanupPreservesCurrentChildren(t *testing.T) {
	s, p, _ := migrationDB(t, 20)
	seedIdentityHistory(t, s)
	execSQL(t, s, `DELETE FROM ingest_events WHERE mode='shadow' AND event_id IS NULL`)
	_, err := p.UpTo(t.Context(), 27)
	require.NoError(t, err)
	require.NoError(t, s.ActivateRelayDelivery(t.Context()))
	id := admitOccurrenceFixture(t, s, ingest.Snapshot{Title: "Cleanup", Artist: "Artist"}, 1700000100, "cleanup")
	resolveOccurrenceFixture(t, s, nil)
	execSQL(t, s, `INSERT INTO enrichment_received_artist_credits SELECT receipt_id,'Cleanup artist',profile_id,occurrence_id FROM ingest_events WHERE receipt_id=?`, id)
	execSQL(t, s, `INSERT INTO ingest_observations(id,profile_id,receipt_id,schema_version,snapshot_digest,digest_version,original_snapshot,received_at) SELECT 'cleanup-observation',profile_id,receipt_id,1,'other','v1','{}',1 FROM ingest_events WHERE receipt_id=?`, id)
	execSQL(t, s, `INSERT INTO enrichment_jobs(receipt_id) VALUES(?)`, id)
	execSQL(t, s, `INSERT INTO enrichment_providers(id,enabled,available,priority,identity,metadata,eligibility) VALUES('cleanup',1,1,1,1,1,'configured')`)
	execSQL(t, s, `INSERT INTO enrichment_provider_runs VALUES(?,'cleanup','identity','absent',NULL,1)`, id)
	queries := []string{`SELECT * FROM listens ORDER BY profile_id,event_id`, `SELECT * FROM enrichment_jobs ORDER BY receipt_id`, `SELECT * FROM enrichment_provider_runs ORDER BY receipt_id,provider,chain`, `SELECT * FROM enrichment_received_artist_credits ORDER BY receipt_id,name`, `SELECT * FROM ingest_observations ORDER BY id`, `SELECT * FROM ingest_revisions ORDER BY profile_id,receipt_id,resolution_version`, `SELECT receipt_id,original_snapshot FROM ingest_events WHERE mode='active' AND resolver_variant='occurrence' AND delivery_policy='durable' ORDER BY receipt_id`}
	// Listen columns lose only review_distinct, whose value is not part of the preserved listening history.
	queries[0] = `SELECT profile_id,event_id,track_id,listened_at FROM listens ORDER BY profile_id,event_id`
	before := make([][32]byte, len(queries))
	for i, q := range queries {
		before[i] = queryDigest(t, s.db, q)
	}
	tables := scalar(t, s, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%'`)
	triggers := scalar(t, s, `SELECT count(*) FROM sqlite_schema WHERE type='trigger'`)
	_, err = p.UpTo(t.Context(), 28)
	require.NoError(t, err)
	queries[len(queries)-1] = `SELECT receipt_id,original_snapshot FROM ingest_events ORDER BY receipt_id`
	for i, q := range queries {
		require.Equal(t, before[i], queryDigest(t, s.db, q), q)
	}
	require.Equal(t, tables-4, scalar(t, s, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%'`))
	require.Equal(t, triggers-8, scalar(t, s, `SELECT count(*) FROM sqlite_schema WHERE type='trigger'`))
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM pragma_foreign_key_check`))
	require.Equal(t, 1, scalar(t, s, `PRAGMA foreign_keys`))
}
