package ingest

import "context"

type priorityKey struct{}

// WithHistoricalEnrichment gives historical requests the lowest shared-budget priority.
func WithHistoricalEnrichment(ctx context.Context) context.Context {
	return context.WithValue(ctx, priorityKey{}, true)
}

// IsHistoricalEnrichment reports whether a request belongs to the historical batch.
func IsHistoricalEnrichment(ctx context.Context) bool {
	v, _ := ctx.Value(priorityKey{}).(bool)
	return v
}

// WithWaitObserver reports request-budget waits to the profile's health projection.
func WithWaitObserver(ctx context.Context, observe func(bool)) context.Context {
	return context.WithValue(ctx, waitKey{}, observe)
}

type waitKey struct{}

// ObserveWait keeps diagnostics out of the queue's scheduling decisions.
func ObserveWait(ctx context.Context, waiting bool) {
	if observe, ok := ctx.Value(waitKey{}).(func(bool)); ok {
		observe(waiting)
	}
}
