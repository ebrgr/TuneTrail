package sqlite

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// seedOccurrenceLinks adds two accepted receipts linked to listens of one occurrence.
func seedOccurrenceLinks(t *testing.T, s *Sqlite) {
	t.Helper()
	seedIdentityHistory(t, s)
	execSQL(t, s, `DELETE FROM listens WHERE profile_id=1 AND track_id=70;
		INSERT INTO listens(profile_id,track_id,listened_at,origin) VALUES(1,70,42,'listenbrainz_api'),(1,70,43,'listenbrainz_api');
		INSERT INTO ingest_events(receipt_id,profile_id,source_instance_id,schema_version,source_type,adapter_version,batch_id,
			item_ordinal,operation,received_at,time_precision,time_semantics,original_snapshot,snapshot_digest,digest_version,
			state,identity_status,event_id,occurrence_id,recording_id,duplicate_decision,resolution_version)
		SELECT 'linked-'||l.listened_at,1,'source',1,'listenbrainz','1','fixture',l.listened_at,'submit',0,'second','start','{}','digest','1',
			'accepted','resolved',l.event_id,l.track_id,o.recording_id,'different',1
		FROM listens l JOIN occurrences o ON o.id=l.track_id WHERE l.track_id=70;
		INSERT INTO ingest_revisions
		SELECT profile_id,receipt_id,1,'fixture','different','["fixture"]','{}','fixture-v1',0
		FROM ingest_events WHERE event_id IS NOT NULL`)
}

// TestOccurrenceLinkRequiresIDs rejects incomplete links on insertion and first acceptance.
func TestOccurrenceLinkRequiresIDs(t *testing.T) {
	s, _, _ := migrationDB(t, currentSchemaVersion)
	seedOccurrenceLinks(t, s)
	const insert = `INSERT INTO ingest_events(receipt_id,profile_id,source_instance_id,schema_version,source_type,adapter_version,
		batch_id,item_ordinal,operation,received_at,time_precision,time_semantics,original_snapshot,snapshot_digest,digest_version,
		state,identity_status,event_id,occurrence_id,recording_id,duplicate_decision,resolution_version)
		SELECT ?,profile_id,source_instance_id,schema_version,source_type,adapter_version,batch_id,item_ordinal,
			operation,received_at,time_precision,time_semantics,original_snapshot,snapshot_digest,digest_version,
			?,'resolved',CASE WHEN ?='received' THEN NULL ELSE event_id END,?,?,duplicate_decision,1
		FROM ingest_events WHERE receipt_id='linked-43'`
	execSQL(t, s, insert, "candidate", "received", "received", nil, nil)
	var recording int
	require.NoError(t, s.db.QueryRow(`SELECT recording_id FROM occurrences WHERE id=70`).Scan(&recording))
	for _, state := range []string{"accepted", "duplicate"} {
		for _, ids := range [][2]any{{nil, recording}, {70, nil}} {
			_, err := s.db.Exec(insert, "incomplete", state, state, ids[0], ids[1])
			require.ErrorContains(t, err, "Inconsistent resolved ingest link")
			_, err = s.db.Exec(`UPDATE ingest_events SET state=?,resolution_version=2,
				event_id=(SELECT event_id FROM ingest_events WHERE receipt_id='linked-43'),occurrence_id=?,recording_id=?
				WHERE receipt_id='candidate'`, state, ids[0], ids[1])
			require.ErrorContains(t, err, "Inconsistent resolved ingest link")
		}
	}
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE receipt_id='candidate' AND state='received'`))
}

// TestOccurrenceGuardCascades covers the real foreign-key order for every deletion root.
func TestOccurrenceGuardCascades(t *testing.T) {
	for _, deletion := range []struct{ name, sql string }{
		{"track", "DELETE FROM tracks WHERE id=70"},
		{"release", "DELETE FROM releases WHERE id=1"},
		{"profile", "DELETE FROM listening_profiles WHERE id=1; DELETE FROM users WHERE id=1"},
	} {
		t.Run(deletion.name, func(t *testing.T) {
			s, _, _ := migrationDB(t, currentSchemaVersion)
			seedOccurrenceLinks(t, s)
			execSQL(t, s, deletion.sql)
			require.Zero(t, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE receipt_id LIKE 'linked-%'`))
			require.Zero(t, scalar(t, s, `SELECT count(*) FROM ingest_revisions`))
			require.NoError(t, checkDatabase(s.db))
		})
	}
}

// TestOccurrenceMergeSync revises both receipts without changing the linked occurrence.
func TestOccurrenceMergeSync(t *testing.T) {
	s, _, _ := migrationDB(t, currentSchemaVersion)
	seedOccurrenceLinks(t, s)
	require.NoError(t, s.MergeTracks(context.Background(), 70, 1))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE receipt_id='linked-42'`))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_events e JOIN occurrences o ON o.id=e.occurrence_id
		WHERE e.receipt_id='linked-43' AND o.id=70 AND e.recording_id=o.recording_id AND e.resolution_version=2`))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_revisions
		WHERE receipt_id='linked-43' AND resolution_version=2 AND reason_codes='["recording_reconciled"]'`))
	require.NoError(t, checkDatabase(s.db))
}

// TestOccurrenceMergeRequiresRevision rolls back when a receipt cannot be revised.
func TestOccurrenceMergeRequiresRevision(t *testing.T) {
	s, _, _ := migrationDB(t, currentSchemaVersion)
	seedOccurrenceLinks(t, s)
	// A NULL decision is legal on the ledger but violates the revision's NOT NULL.
	execSQL(t, s, `UPDATE ingest_events SET duplicate_decision=NULL,resolution_version=2 WHERE receipt_id='linked-43'`)
	require.ErrorContains(t, s.MergeTracks(context.Background(), 70, 1), "NOT NULL")
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM listens WHERE track_id=70 AND listened_at=43`))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_events
		WHERE receipt_id='linked-43' AND occurrence_id=70 AND resolution_version=2`))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM ingest_revisions WHERE receipt_id='linked-43'`))
}

// TestOccurrenceGuards exercises fixed origins, immutable fields and protected parents.
func TestOccurrenceGuards(t *testing.T) {
	s, _, _ := migrationDB(t, currentSchemaVersion)
	seedOccurrenceLinks(t, s)
	execSQL(t, s, `INSERT INTO listens(profile_id,track_id,listened_at,origin) VALUES(1,70,44,'listenbrainz_api');
		INSERT INTO ingest_events(receipt_id,profile_id,source_instance_id,schema_version,source_type,adapter_version,batch_id,item_ordinal,
			operation,received_at,time_precision,time_semantics,original_snapshot,snapshot_digest,digest_version,
			state,identity_status,duplicate_decision,event_id,occurrence_id,recording_id,resolution_version)
		SELECT 'occurrence',1,'source',1,'listenbrainz','1','fixture',44,'submit',0,'second','start','{}','digest','1',
			'accepted','resolved','different',l.event_id,l.track_id,o.recording_id,1
		FROM listens l JOIN occurrences o ON o.id=l.track_id WHERE l.listened_at=44`)
	for _, tc := range []struct{ query, message string }{
		{`UPDATE OR IGNORE listens SET track_id=1 WHERE listened_at=44`, "Cannot move"},
		{`UPDATE occurrences SET recording_id=(SELECT recording_id FROM occurrences WHERE id=1) WHERE id=70`, "Cannot reassign"},
		{`UPDATE listens SET origin='legacy' WHERE listened_at=44`, "origin is immutable"},
		{`UPDATE ingest_events SET occurrence_id=1,resolution_version=2 WHERE receipt_id='occurrence'`, "Inconsistent resolved"},
		{`UPDATE ingest_events SET resolution_version=0 WHERE receipt_id='occurrence'`, "newer resolution version"},
		{`INSERT INTO occurrences(recording_id,release_id) SELECT recording_id,1 FROM occurrences WHERE id=1`, "matching track"},
		{`INSERT INTO listens(profile_id,track_id,listened_at,origin) VALUES(1,1,99,'bad')`, "CHECK constraint failed"},
	} {
		_, err := s.db.Exec(tc.query)
		require.ErrorContains(t, err, tc.message, tc.query)
	}

	require.Equal(t, 3, scalar(t, s, `SELECT count(*) FROM listens WHERE track_id=70`))
	execSQL(t, s, `INSERT INTO occurrences(id,recording_id,presented_title) SELECT 90,recording_id,'Observed' FROM occurrences WHERE id=1;
		INSERT INTO occurrence_credits VALUES(90,0,'Artist',1);
		DELETE FROM artists WHERE id=1`)
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM occurrence_credits WHERE name='Artist' AND artist_id IS NULL`))
	execSQL(t, s, `DELETE FROM occurrences WHERE id=90; DELETE FROM tracks WHERE id=70`)
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM occurrence_credits`))
	require.Zero(t, scalar(t, s, `SELECT count(*) FROM ingest_events WHERE receipt_id='occurrence'`))
	require.NoError(t, checkDatabase(s.db))
}

// TestOccurrenceStandaloneGuard requires a title and prevents changing the bridge.
func TestOccurrenceStandaloneGuard(t *testing.T) {
	s, _, _ := migrationDB(t, currentSchemaVersion)
	seedIdentityHistory(t, s)
	for _, query := range []string{
		`INSERT INTO occurrences(recording_id) SELECT recording_id FROM occurrences WHERE id=1`,
		`INSERT INTO occurrences(recording_id,presented_title) SELECT recording_id,'   ' FROM occurrences WHERE id=1`,
	} {
		_, err := s.db.Exec(query)
		require.ErrorContains(t, err, "title without a release")
	}
	execSQL(t, s, `INSERT INTO occurrences(id,recording_id,presented_title) SELECT 90,recording_id,'Observed' FROM occurrences WHERE id=1;
		INSERT INTO releases(id) VALUES(2);
		UPDATE tracks SET release_id=2 WHERE id=1`)
	require.Equal(t, 2, scalar(t, s, `SELECT release_id FROM occurrences WHERE id=1`))
	for _, query := range []string{
		`UPDATE occurrences SET legacy_track_id=NULL WHERE id=1`,
		`UPDATE occurrences SET release_id=1 WHERE id=90`,
	} {
		_, err := s.db.Exec(query)
		require.ErrorContains(t, err, "Cannot change occurrence bridge")
	}
}

// TestOccurrenceBridgeMBID covers legacy fills and no-op updates at the SQL boundary.
func TestOccurrenceBridgeMBID(t *testing.T) {
	s, _, _ := migrationDB(t, currentSchemaVersion)
	seedIdentityHistory(t, s)
	execSQL(t, s, `INSERT INTO tracks(id,release_id) VALUES(71,1),(72,1);
		UPDATE occurrences SET recording_id=(SELECT recording_id FROM occurrences WHERE id=1) WHERE id=70;
		UPDATE recordings SET mbid_source='validated' WHERE id=(SELECT recording_id FROM occurrences WHERE id=71)`)
	for _, query := range []string{
		`UPDATE tracks SET musicbrainz_id='fill-secondary' WHERE id=(SELECT id FROM tracks_with_title WHERE title='Intro' AND id=70)`,
		`UPDATE tracks SET musicbrainz_id='fill-validated' WHERE id=71`,
	} {
		_, err := s.db.Exec(query)
		require.ErrorContains(t, err, "shared or validated recording")
	}
	execSQL(t, s, `UPDATE tracks SET musicbrainz_id='fill-legacy' WHERE id=72;
		UPDATE tracks SET musicbrainz_id=musicbrainz_id WHERE id IN (70,71,72)`)
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM recordings WHERE musicbrainz_id='fill-legacy' AND mbid_source='legacy_declared'`))
	require.Equal(t, 1, scalar(t, s, `SELECT count(*) FROM recordings WHERE mbid_source='validated' AND musicbrainz_id IS NULL`))
}
