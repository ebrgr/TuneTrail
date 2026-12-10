package db

// SessionListen is the light history row that the session view reads (ISSUE-095).
// It is only read; sessions are never stored.
type SessionListen struct {
	EventID    string
	TrackID    int32
	ListenedAt int64
	Origin     string
	// Duration is the played time, else the track duration, in seconds. Zero means unknown.
	Duration int64
}
