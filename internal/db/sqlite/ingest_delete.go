package sqlite

import (
	"context"
	"database/sql"

	"github.com/ebrgr/TuneTrail/internal/ingest"
)

// deleteSelectedActiveReceipts matches unresolved work against the same track
// selection as the history delete, while the selected listens are still present.
// A receipt without an event is neither accepted nor duplicate, so excluding invalid
// leaves exactly the receipts without a final decision (ISSUE-204).
func deleteSelectedActiveReceipts(ctx context.Context, tx *sql.Tx, profile int32, selection string, args []any) error {
	// Open receipts need an explicit resolved occurrence, never a title resemblance.
	parameters := append(append([]any(nil), args...), profile)
	_, err := tx.ExecContext(ctx, `WITH selected AS (`+selection+`)
		DELETE FROM ingest_events WHERE profile_id=?
		AND event_id IS NULL AND state<>'invalid' AND occurrence_id IN (SELECT track_id FROM selected)`, parameters...)
	return err
}

// receiptSourcePrefix keeps receipt creation and integration cleanup on the same identity format.
func receiptSourcePrefix(source string) string {
	return source + ":"
}

// deleteShadowIntegrations removes only adapter-owned identities, globally when profile is zero.
func deleteShadowIntegrations(ctx context.Context, tx *sql.Tx, profile int32) error {
	query := `DELETE FROM integrations WHERE id IN (? || profile_id, ? || profile_id) AND NOT EXISTS (SELECT 1 FROM ingest_events e WHERE e.profile_id=integrations.profile_id AND e.source_instance_id=integrations.id)`
	args := []any{receiptSourcePrefix(ingest.ShadowSourceListenBrainz), receiptSourcePrefix(ingest.ShadowSourceFile)}
	if profile != 0 {
		query += ` AND profile_id=?`
		args = append(args, profile)
	}
	_, err := tx.ExecContext(ctx, query, args...)
	return err
}
