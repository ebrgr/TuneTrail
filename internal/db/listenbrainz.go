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

// ListenBrainzHistory contains profile-wide bounds and a bounded page from one snapshot.
type ListenBrainzHistory struct {
	Latest  int64
	Oldest  int64
	Listens []map[string]any
}

// ListenBrainzHistoryStore provides timestamp pagination without changing legacy web history.
type ListenBrainzHistoryStore interface {
	ListenBrainzHistory(context.Context, *int64, *int64, int) (*ListenBrainzHistory, error)
}
