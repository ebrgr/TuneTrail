package engine

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/ebrgr/TuneTrail/internal/enrichment"
)

// enrichmentLimit applies a separate request budget without changing the shared service budget.
type enrichmentLimit struct {
	budget   enrichment.Budget
	interval time.Duration
	mu       sync.Mutex
	next     time.Time
}

// Do reserves a request slot before entering the shared MusicBrainz queue.
func (l *enrichmentLimit) Do(ctx context.Context, job func(context.Context, *http.Client) ([]byte, error)) ([]byte, error) {
	l.mu.Lock()
	wait := time.Until(l.next)
	if wait < 0 {
		wait = 0
	}
	l.next = time.Now().Add(wait + l.interval)
	l.mu.Unlock()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
	}
	return l.budget.Do(ctx, job)
}

// enrichmentTimeout limits one lookup without affecting other consumers of a service.
type enrichmentTimeout struct {
	enrichment.Provider
	timeout time.Duration
}

// Lookup bounds the work performed by the wrapped source.
func (p enrichmentTimeout) Lookup(ctx context.Context, request enrichment.Request) enrichment.Result {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	return p.Provider.Lookup(ctx, request)
}

// enrichmentNumber reads a validated startup option with a conservative fallback for tests.
func enrichmentNumber(values map[string]string, key string, fallback int) int {
	n, err := strconv.Atoi(values["TUNETRAIL_ENRICHMENT_"+key])
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

// musicBrainzEnrichmentBudget adds a separate limit only when explicitly configured.
func musicBrainzEnrichmentBudget(values map[string]string, budget enrichment.Budget) enrichment.Budget {
	n, err := strconv.Atoi(values["TUNETRAIL_ENRICHMENT_MUSICBRAINZ_RATE"])
	if err != nil || n <= 0 {
		return budget
	}
	return &enrichmentLimit{budget: budget, interval: time.Second / time.Duration(n)}
}
