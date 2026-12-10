package sqlite

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/ingest"
	"github.com/stretchr/testify/require"
)

// TestReconciliationPreview087 keeps the preview read-only and preserves cross-source multiplicity.
func TestReconciliationPreview087(t *testing.T) {
	s := convertedOccurrenceFixture(t)
	ctx := t.Context()
	item := ingest.Item{ListenedAt: time.Unix(5000, 0), Snapshot: ingest.Snapshot{Artist: "Synthetic artist", Title: "Synthetic title", Release: "Synthetic release"}}
	first, err := s.AdmitOccurrence(ctx, ingest.Batch{ProfileID: 1, Source: "listenbrainz", Operation: "single", ReceivedAt: time.Now(), Items: []ingest.Item{item}})
	require.NoError(t, err)
	resolveOccurrenceFixture(t, s, nil)
	requireReceiptState(t, s, first[0].ReceiptID, "accepted")
	before := scalar(t, s, "SELECT count(*) FROM ingest_events")
	beforeListens := scalar(t, s, "SELECT count(*) FROM listens WHERE profile_id=1")
	nearby := item
	nearby.ListenedAt = nearby.ListenedAt.Add(time.Second)
	other := item
	other.Snapshot.Title = "A different fictional song"
	decisions, err := s.PreviewReconciliation(ctx, 1, []ingest.Item{item, nearby, other})
	require.NoError(t, err)
	require.Equal(t, []string{"existing", "ambiguous", "new"}, decisions)
	decisions, err = s.PreviewReconciliation(ctx, 1, []ingest.Item{item, item})
	require.NoError(t, err)
	require.Equal(t, []string{"existing", "new"}, decisions)
	require.Equal(t, before, scalar(t, s, "SELECT count(*) FROM ingest_events"))
	require.Equal(t, beforeListens, scalar(t, s, "SELECT count(*) FROM listens WHERE profile_id=1"))
}

// TestReconciliationAdmissionRace087 closes the gap between preview and confirmation and never queues relay.
func TestReconciliationAdmissionRace087(t *testing.T) {
	s := convertedOccurrenceFixture(t)
	ctx := t.Context()
	item := ingest.Item{ListenedAt: time.Unix(6000, 0), Snapshot: ingest.Snapshot{Artist: "Synthetic artist", Title: "Race song", Release: "Synthetic release"}}
	plan, err := s.PreviewReconciliation(ctx, 1, []ingest.Item{item})
	require.NoError(t, err)
	require.Equal(t, "new", plan[0])
	_, err = s.AdmitOccurrence(ctx, ingest.Batch{ProfileID: 1, Source: "listenbrainz", Operation: "single", ReceivedAt: time.Now(), Items: []ingest.Item{item}})
	require.NoError(t, err)
	// A player receipt arriving after preview is still pending, so it cannot safely be imported again.
	b := ingest.Batch{ProfileID: 1, Source: "file", Operation: "import", FileFormat: "listenbrainz", FileDigest: ingest.Digest([]byte("race")), ReceivedAt: time.Now(), Reconcile: true, Items: []ingest.Item{item}}
	result, err := s.AdmitOccurrence(ctx, b)
	require.NoError(t, err)
	require.Equal(t, "ambiguous", result[0].Decision)
	require.Empty(t, result[0].ReceiptID)
	resolveOccurrenceFixture(t, s, nil)
	result, err = s.AdmitOccurrence(ctx, b)
	require.NoError(t, err)
	require.True(t, result[0].Replay)
	require.Equal(t, 1, scalar(t, s, "SELECT count(*) FROM ingest_events"))
	// Distinct rows in one new historical snapshot survive, even at the same second.
	item.ListenedAt = time.Unix(7000, 0)
	b.Items = []ingest.Item{item, item}
	b.Items[1].Ordinal = 1
	b.FileDigest = ingest.Digest([]byte("two fictional rows"))
	result, err = s.AdmitOccurrence(ctx, b)
	require.NoError(t, err)
	require.Len(t, result, 2)
	for range 2 {
		resolveOccurrenceFixture(t, s, nil)
	}
	require.Equal(t, 2, scalar(t, s, "SELECT count(*) FROM listens WHERE listened_at=7000"))
	require.Zero(t, scalar(t, s, "SELECT count(*) FROM outbox WHERE event_id IN (SELECT event_id FROM ingest_events WHERE source_type='file')"))
	// Concurrent retries of the same confirmed bytes have a single receipt per ordinal.
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := s.AdmitOccurrence(ctx, b); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.Equal(t, 2, scalar(t, s, fmt.Sprintf("SELECT count(*) FROM ingest_events WHERE file_digest='%s'", b.FileDigest)))
}

// TestReconciliationWorkerRace087 keeps a post-admission ambiguity out of history even with profile review off.
func TestReconciliationWorkerRace087(t *testing.T) {
	s := convertedOccurrenceFixture(t)
	ctx := t.Context()
	require.NoError(t, s.SetIngestReview(ctx, 1, false))
	item := ingest.Item{ListenedAt: time.Unix(8100, 0), Snapshot: ingest.Snapshot{Artist: "Synthetic race artist", Title: "Late-arriving player", Release: "Synthetic release"}}
	history, err := s.AdmitOccurrence(ctx, ingest.Batch{ProfileID: 1, Source: "file", Operation: "import", FileFormat: "listenbrainz", FileDigest: ingest.Digest([]byte("late player")), ReceivedAt: time.Now().Add(time.Minute), Reconcile: true, Items: []ingest.Item{item}})
	require.NoError(t, err)
	player := item
	player.ListenedAt = player.ListenedAt.Add(time.Second)
	live, err := s.AdmitOccurrence(ctx, ingest.Batch{ProfileID: 1, Source: "listenbrainz", Operation: "single", ReceivedAt: time.Now(), Items: []ingest.Item{player}})
	require.NoError(t, err)
	resolveOccurrenceFixture(t, s, nil)
	requireReceiptState(t, s, live[0].ReceiptID, "accepted")
	resolveOccurrenceFixture(t, s, nil)
	requireReceiptState(t, s, history[0].ReceiptID, "pending_duplicate")
	require.Equal(t, 1, scalar(t, s, "SELECT count(*) FROM listens WHERE listened_at BETWEEN 8100 AND 8101"))
}
