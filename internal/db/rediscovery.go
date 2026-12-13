package db

import (
	"time"

	"github.com/ebrgr/TuneTrail/internal/models"
)

// RediscoveryMonths is the fixed pause after which a much played recording is suggested again.
const RediscoveryMonths = 6

// Rediscovery is the "worth rediscovering" list of one profile (ISSUE-301). Pending means the
// first background scan has not finished yet.
type Rediscovery struct {
	Pending bool
	Items   []RediscoveryItem
}

// RediscoveryItem is one recording, linked through an occurrence the profile has heard.
type RediscoveryItem struct {
	Track      models.Track
	Plays      int64
	LastListen time.Time
}

// RediscoveryCutoff is the start of the civil day six calendar months before now, in now's
// location. The day is clamped to the target month (31 August gives 28 or 29 February), and a
// recording is eligible only when its last play is strictly before the returned instant.
func RediscoveryCutoff(now time.Time) time.Time {
	year, month, day := now.Date()
	first := time.Date(year, month-RediscoveryMonths, 1, 12, 0, 0, 0, now.Location())
	last := time.Date(first.Year(), first.Month()+1, 0, 12, 0, 0, 0, now.Location()).Day()
	return CivilDayStart(time.Date(first.Year(), first.Month(), min(day, last), 12, 0, 0, 0, now.Location()))
}
