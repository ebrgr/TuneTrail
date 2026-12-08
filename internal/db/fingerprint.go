package db

// ListeningFingerprint shares one dated period scan between the radar and listening hours.
type ListeningFingerprint struct {
	Plays, Recordings, ArtistCredits, TopArtistCredits int64
	RecordingSquares                                   float64
	Artists, NewArtists, ActiveDays                    int
	FirstDated                                         int64
	Hours                                              [24]int64
}
