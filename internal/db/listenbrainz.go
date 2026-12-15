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

// ListenBrainzArtistEvolutionStore provides the artist evolution series, which
// carries no count/offset pagination. The unit selects the time bucket
// ("weekday", "monthday", "month" or "year"); rows keep the raw bucket text
// and the handler converts it to the upstream display tokens.
type ListenBrainzArtistEvolutionStore interface {
	ListenBrainzArtistEvolution(context.Context, Timeframe, string) (*ListenBrainzStatistics, error)
}

// ListenBrainzDailyActivityStore provides the weekday/hour cells over dated
// listens; the handler fills the missing 7x24 grid cells with zeros.
type ListenBrainzDailyActivityStore interface {
	ListenBrainzDailyActivity(context.Context, Timeframe) (*ListenBrainzStatistics, error)
}

// ListenBrainzGenreActivityStore provides raw genre/hour rows from the
// profile's enriched catalog metadata, without zero-fill.
type ListenBrainzGenreActivityStore interface {
	ListenBrainzGenreActivity(context.Context, Timeframe) (*ListenBrainzStatistics, error)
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

// ListenDeletionStore removes listens by their derived recording identity (ISSUE-353).
// The derive function maps one candidate's wire track_metadata to its recording
// MSID; the store calls it inside the deletion transaction, so the persistence
// layer never imports the derivation itself.
type ListenDeletionStore interface {
	DeleteListensByRecordingMSID(ctx context.Context, msid string, listenedAt int64, derive func(map[string]any) (string, error)) (int, error)
}
