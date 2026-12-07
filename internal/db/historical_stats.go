package db

// HistoricalStats contains profile-scoped facts, before presentation ratios and daily averages.
type HistoricalStats struct {
	ListenCount, TrackCount, AlbumCount, ArtistCount int64
	DatedSecondsListened                             int64
	UndatedListenCount                               int64
	SecondsListened                                  int64
	DaysActive, LongestStreak                        int
	FirstUnix                                        int64
	HasFirst                                         bool
}
