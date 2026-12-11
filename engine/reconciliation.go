package engine

import (
	"context"
	"github.com/ebrgr/TuneTrail/internal/cfg"
	"github.com/ebrgr/TuneTrail/internal/reconciliation"
)

// startReconciliation attaches durable local import admission to the server's worker lifecycle.
func startReconciliation(ctx context.Context, store any) <-chan struct{} {
	s, ok := store.(reconciliation.Store)
	if !ok {
		done := make(chan struct{})
		close(done)
		return done
	}
	return (reconciliation.Manager{Root: cfg.ConfigDir(), Store: s}).Run(ctx)
}
