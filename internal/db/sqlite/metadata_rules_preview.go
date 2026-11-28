package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"slices"
	"strings"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/ingest"
)

const (
	// previewReceipts bounds the recent receipts a preview reads, previewItems those it explains.
	previewReceipts = 200
	previewItems    = 20
)

type previewReceipt struct {
	id, event, snapshot string
	listened            sql.NullInt64
}

// PreviewMetadataRules simulates the active rules, plus the one given, on the recent player receipts of
// the profile. It compares each receipt with the current catalog and history, asks no external service
// and writes nothing: its transaction is always rolled back (ISSUE-193).
func (s *Sqlite) PreviewMetadataRules(ctx context.Context, profile int32, include int64) (db.RulePreview, error) {
	var preview db.RulePreview
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return preview, err
	}
	defer conn.Close()
	// A deferred transaction reads one consistent state without taking the writer lock.
	if _, err := conn.ExecContext(ctx, "BEGIN"); err != nil {
		return preview, err
	}
	defer func() {
		if _, err := conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK"); err != nil && !isAlreadyRolledBack(err) {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	rules, err := metadataRules(ctx, conn, profile, " AND (active=1 OR id=?)", include)
	if err != nil {
		return preview, err
	}
	if include != 0 && !slices.ContainsFunc(rules, func(r ingest.Rule) bool { return r.ID == include }) {
		return preview, db.ErrNotFound
	}
	if len(rules) == 0 {
		return preview, nil
	}
	review, err := ingestReviewEnabled(ctx, conn, profile)
	if err != nil {
		return preview, err
	}
	receipts, err := recentPlayerReceipts(ctx, conn, profile)
	if err != nil {
		return preview, err
	}
	for _, receipt := range receipts {
		var snapshot ingest.Snapshot
		// A damaged snapshot is left to the resolver, which rejects it.
		if json.Unmarshal([]byte(receipt.snapshot), &snapshot) != nil {
			continue
		}
		preview.Examined++
		if strings.TrimSpace(snapshot.Release) == "" {
			snapshot.Release = ""
		}
		outcome := ingest.Normalize(snapshot, rules)
		if len(outcome.Steps) == 0 {
			continue
		}
		preview.Changed++
		if len(preview.Items) == previewItems {
			continue
		}
		corrected := snapshot
		claimed := claimedReceipt{id: receipt.id, profile: profile, source: ingest.ShadowSourceListenBrainz, unix: receipt.listened.Int64}
		if outcome.Result != nil {
			corrected = outcome.Result.Apply(snapshot)
			received := snapshot
			claimed.received = &received
		}
		claimed.snapshot = corrected
		item := db.RulePreviewItem{
			Receipt: receipt.id, Client: snapshot.Client,
			Before: previewText(snapshot), After: previewText(corrected),
			Steps: outcome.Steps, ArtistConflict: outcome.ArtistConflict, TooLarge: outcome.TooLarge,
		}
		proof := occurrenceProof{profile: profile, aliasSource: "Canonical"}
		without, err := identifyOccurrence(ctx, conn, snapshot, proof)
		if err != nil {
			return preview, err
		}
		with, receivedUsed, err := identifyReceipt(ctx, conn, claimed, proof)
		if err != nil {
			return preview, err
		}
		item.ReceivedUsed = receivedUsed
		if item.Without, err = previewEffect(ctx, conn, claimed, receipt.event, without, review); err != nil {
			return preview, err
		}
		if item.WithRule, err = previewEffect(ctx, conn, claimed, receipt.event, with, review); err != nil {
			return preview, err
		}
		preview.Items = append(preview.Items, item)
	}
	return preview, nil
}

// recentPlayerReceipts reads the newest receipts that rules would have applied to.
func recentPlayerReceipts(ctx context.Context, conn *sql.Conn, profile int32) ([]previewReceipt, error) {
	rows, err := conn.QueryContext(ctx, `SELECT receipt_id,coalesce(event_id,''),original_snapshot,
		CASE WHEN typeof(listened_at)='integer' THEN listened_at END
		FROM ingest_events WHERE profile_id=? AND source_type=? AND file_format IS NULL AND state<>'invalid'
		ORDER BY received_at DESC,receipt_id DESC LIMIT ?`, profile, ingest.ShadowSourceListenBrainz, previewReceipts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []previewReceipt
	for rows.Next() {
		var r previewReceipt
		if err := rows.Scan(&r.id, &r.event, &r.snapshot, &r.listened); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// previewText copies the fields a rule can change.
func previewText(s ingest.Snapshot) db.RulePreviewText {
	return db.RulePreviewText{Title: s.Title, Artist: s.Artist, Release: s.Release, ArtistNames: s.ArtistNames}
}

// previewEffect describes the association and repeats the duplicate check of the resolver, leaving out
// the listen that the previewed receipt itself created.
func previewEffect(ctx context.Context, conn *sql.Conn, r claimedReceipt, own string, identity occurrenceIdentity, review bool) (db.RulePreviewEffect, error) {
	if identity.reason != "" {
		return db.RulePreviewEffect{Catalog: db.PreviewPending, Reason: identity.reason}, nil
	}
	effect := db.RulePreviewEffect{Catalog: db.PreviewNew, Duplicate: db.PreviewDistinct}
	if identity.match.id == 0 {
		return effect, nil
	}
	effect.Catalog, effect.Track = db.PreviewExisting, identity.match.id
	err := conn.QueryRowContext(ctx, `SELECT coalesce(o.presented_title,t.title,''),
		coalesce((SELECT title FROM releases_with_title WHERE id=o.release_id),'')
		FROM occurrences o LEFT JOIN tracks_with_title t ON t.id=o.legacy_track_id WHERE o.id=?`, identity.match.id).
		Scan(&effect.Title, &effect.Release)
	if err != nil {
		return effect, err
	}
	rows, err := conn.QueryContext(ctx, `SELECT name FROM `+occurrenceArtistNamesFor("?"), identity.match.id, identity.match.id)
	if err != nil {
		return effect, err
	}
	defer rows.Close()
	var artists []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return effect, err
		}
		artists = append(artists, name)
	}
	if err := rows.Err(); err != nil {
		return effect, err
	}
	effect.Artist = strings.Join(artists, ", ")
	candidates, exact, err := occurrenceListenCandidates(ctx, conn, r, identity.match.id, own)
	if err != nil {
		return effect, err
	}
	effect.Candidates = len(candidates)
	switch {
	case len(candidates) == 0:
	case review:
		effect.Duplicate = db.PreviewReview
	case exact != "":
		effect.Duplicate = db.PreviewDuplicate
	}
	return effect, nil
}
