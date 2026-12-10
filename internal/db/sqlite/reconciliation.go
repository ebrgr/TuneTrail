package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/dedup"
	"github.com/ebrgr/TuneTrail/internal/ingest"
)

// PreviewReconciliation reads candidates in one snapshot without admitting receipts or enriching metadata.
func (s *Sqlite) PreviewReconciliation(ctx context.Context, profile int32, items []ingest.Item) ([]string, error) {
	if profile <= 0 || len(items) > 100000 {
		return nil, db.ErrInvalidInput
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN"); err != nil {
		return nil, err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK") // A read preview never commits writes.
	used := map[string]bool{}
	decisions := make([]string, len(items))
	for n, item := range items {
		decisions[n], err = reconciliationDecision(ctx, conn, profile, item, "", used)
		if err != nil {
			return nil, err
		}
	}
	return decisions, nil
}

// reconciliationDecision compares immutable source text as well as current catalog identity.
// Consumed candidates preserve multiplicity; the admission guard ignores siblings of its own file.
func reconciliationDecision(ctx context.Context, conn *sql.Conn, profile int32, item ingest.Item, file string, used map[string]bool) (string, error) {
	s := item.Snapshot
	if strings.TrimSpace(s.Artist) == "" || strings.TrimSpace(s.Title) == "" || item.ListenedAt.Unix() <= 0 || item.ListenedAt.After(time.Now().Add(24*time.Hour)) {
		return "invalid", nil
	}
	at := item.ListenedAt.Unix()
	rows, err := conn.QueryContext(ctx, `SELECT coalesce(event_id,receipt_id),listened_at,original_snapshot,state
 FROM ingest_events WHERE profile_id=? AND listened_at BETWEEN ? AND ? AND state<>'invalid'
 AND (?='' OR file_digest IS NULL OR file_digest<>?) ORDER BY listened_at,receipt_id LIMIT 256`, profile, at-2, at+2, file, file)
	if err != nil {
		return "", err
	}
	decision := "new"
	for rows.Next() {
		var id, raw, state string
		var instant int64
		if err := rows.Scan(&id, &instant, &raw, &state); err != nil {
			rows.Close()
			return "", err
		}
		if used[id] && instant == at {
			continue
		}
		var other ingest.Snapshot
		if err := json.Unmarshal([]byte(raw), &other); err != nil {
			rows.Close()
			return "", err
		}
		sameTitle := dedup.NormalizeName(s.Title) == dedup.NormalizeName(other.Title)
		sameArtist := dedup.NormalizeName(s.Artist) == dedup.NormalizeName(other.Artist)
		recording := s.Recording
		if recording == "" {
			recording = s.MappedRecording
		}
		otherRecording := other.Recording
		if otherRecording == "" {
			otherRecording = other.MappedRecording
		}
		if !(sameTitle && sameArtist) && (recording == "" || recording != otherRecording) {
			continue
		}
		conflict := (s.TrackMBID != "" && other.TrackMBID != "" && !strings.EqualFold(s.TrackMBID, other.TrackMBID)) ||
			(s.ReleaseMBID != "" && other.ReleaseMBID != "" && !strings.EqualFold(s.ReleaseMBID, other.ReleaseMBID)) || (s.Release != "" && other.Release != "" && dedup.NormalizeName(s.Release) != dedup.NormalizeName(other.Release)) || (recording != "" && otherRecording != "" && !strings.EqualFold(recording, otherRecording))
		if instant == at && sameTitle && sameArtist && !conflict {
			used[id] = true
			rows.Close()
			if state == "accepted" || state == "duplicate" {
				return "existing", nil
			}
			return "ambiguous", nil
		}
		decision = "ambiguous"
	}
	err = rows.Err()
	closeErr := rows.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if decision == "ambiguous" {
		return decision, nil
	}
	proof := occurrenceProof{strictReconciliation: true, profile: profile, fileDeclared: true, release: s.ReleaseMBID}
	if proof.release == "" {
		proof.release = s.MappedReleaseMBID
	}
	identity, err := identifyOccurrence(ctx, conn, s, proof)
	if err != nil {
		return "", err
	}
	if identity.reason != "" {
		return "ambiguous", nil
	}
	if identity.match.id == 0 {
		return decision, nil
	}
	rows, err = conn.QueryContext(ctx, `SELECT event_id,listened_at FROM listens WHERE profile_id=? AND track_id=? AND listened_at BETWEEN ? AND ? ORDER BY listened_at,event_id LIMIT 256`, profile, identity.match.id, at-2, at+2)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var event string
		var instant int64
		if err := rows.Scan(&event, &instant); err != nil {
			return "", err
		}
		if used[event] && instant == at {
			continue
		}
		// Own-file siblings represent distinct source rows, even in the same second.
		if file != "" {
			var own int
			if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM ingest_events WHERE profile_id=? AND event_id=? AND file_digest=?`, profile, event, file).Scan(&own); err != nil {
				return "", err
			}
			if own > 0 {
				continue
			}
		}
		if instant == at {
			used[event] = true
			return "existing", nil
		}
		decision = "ambiguous"
	}
	return decision, rows.Err()
}

// ReconciliationReceipts reports durable outcomes, including receipts awaiting the ingestion worker.
func (s *Sqlite) ReconciliationReceipts(ctx context.Context, profile int32, ids []string) (map[string]string, error) {
	result := map[string]string{}
	if profile <= 0 || len(ids) > 100000 {
		return nil, db.ErrInvalidInput
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT receipt_id,state FROM ingest_events WHERE profile_id=? AND receipt_id IN (SELECT value FROM json_each(?))`, profile, string(data))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, state string
		if err := rows.Scan(&id, &state); err != nil {
			return nil, err
		}
		result[id] = state
	}
	return result, rows.Err()
}

// ReconciliationProfileExists fences private state against a profile deleted while waiting for its lock.
func (s *Sqlite) ReconciliationProfileExists(ctx context.Context, p int32) error {
	var id int32
	err := s.db.QueryRowContext(ctx, "SELECT id FROM listening_profiles WHERE id=?", p).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNotFound
	}
	return err
}
