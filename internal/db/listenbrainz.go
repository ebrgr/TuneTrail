package db

import "context"

// ListenBrainzStatistics is a calculated snapshot, with bounds independent of pagination.
type ListenBrainzStatistics struct {
	Items       []map[string]any
	Total       int64
	LastUpdated int64
}

// ListenBrainzStore keeps API-specific aggregation separate from the legacy web rankings.
type ListenBrainzStore interface {
	ListenBrainzListenCount(context.Context) (int64, error)
	ListenBrainzStatistics(context.Context, string, Timeframe, int, int64) (*ListenBrainzStatistics, error)
}
