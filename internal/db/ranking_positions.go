package db

// Catalog ranking kinds that support position comparison (ISSUE-093).
const (
	RankArtists = "artists"
	RankAlbums  = "albums"
	RankTracks  = "tracks"
)

// RankPositions holds where the requested items stood in another interval.
type RankPositions struct {
	// Listened reports whether that interval has anything to rank under the same filters.
	Listened bool
	// Ranks maps a requested item ID to its shared rank; a missing ID was not played.
	Ranks map[int32]int64
}
