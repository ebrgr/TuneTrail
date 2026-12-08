package db

import "time"

// ListeningFingerprint shares one dated period scan between the radar and listening hours.
type ListeningFingerprint struct {
	Plays, Recordings, ArtistCredits, TopArtistCredits int64
	RecordingSquares                                   float64
	Artists, NewArtists                                int
	// ActiveDates contains unique UTC civil-date keys in the requested timezone.
	ActiveDates []time.Time
	FirstDated  int64
	Hours       [24]int64
}
