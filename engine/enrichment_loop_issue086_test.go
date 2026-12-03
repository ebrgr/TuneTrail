package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestRunEnrichmentLoopTicks drives the enrichment loop with an injected tick channel: progress
// continues at once, an empty queue or a failure waits for a tick, and cancellation stops a
// waiting loop (ISSUE-086).
func TestRunEnrichmentLoopTicks(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ticks := make(chan time.Time)
	type outcome struct {
		found bool
		err   error
	}
	plan := []outcome{{true, nil}, {true, nil}, {false, nil}, {false, errors.New("busy")}, {true, nil}, {false, nil}}
	calls := make(chan int, len(plan))
	next := 0 // Only the loop goroutine runs step, so the counter needs no lock.
	step := func(context.Context) (bool, error) {
		n := next
		next++
		calls <- n
		if n >= len(plan) {
			return false, nil
		}
		return plan[n].found, plan[n].err
	}
	done := make(chan struct{})
	go func() { defer close(done); runEnrichmentLoop(ctx, step, "test warning", ticks) }()

	// Two productive steps and the empty third one run without any tick.
	for want := range 3 {
		require.Equal(t, want, <-calls)
	}
	requireNoCall(t, calls)
	ticks <- time.Time{} // After the empty queue.
	require.Equal(t, 3, <-calls)
	requireNoCall(t, calls)
	ticks <- time.Time{} // After the failure.
	require.Equal(t, 4, <-calls)
	require.Equal(t, 5, <-calls) // Progress again skips the wait.
	requireNoCall(t, calls)

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("loop did not stop after cancellation")
	}
}

// requireNoCall checks that the loop is parked on the tick channel.
func requireNoCall(t *testing.T, calls <-chan int) {
	t.Helper()
	select {
	case n := <-calls:
		t.Fatalf("unexpected step %d without a tick", n)
	case <-time.After(20 * time.Millisecond):
	}
}
