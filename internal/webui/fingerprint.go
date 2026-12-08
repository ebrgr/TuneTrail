package webui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
)

// FingerprintMeasure retains an explicit unavailable state instead of inventing zero percentages.
type FingerprintMeasure struct {
	Key       string
	Value     float32
	Available bool
	X, Y      float64
}
type ListeningFingerprint struct {
	Measures []FingerprintMeasure
	Points   string
	Complete bool
	Plays    int64
}

// buildListeningFingerprint uses civil dates and unnormalized recording diversity, including tiny histories.
func buildListeningFingerprint(a db.ListeningFingerprint, tf db.Timeframe) *ListeningFingerprint {
	if a.Plays == 0 {
		return nil
	}
	loc := tf.Timezone
	if loc == nil {
		loc = time.UTC
	}
	from, to := db.StatisticsTimeRange(tf)
	// All-time starts at the first dated event; calendar and rolling ranges keep their full denominator.
	if tf.AllTime() && a.FirstDated > 0 {
		from = time.Unix(a.FirstDated, 0)
	}
	start, end := db.CivilDayKey(from.In(loc)), db.CivilDayKey(to.In(loc))
	days := (end.Unix()-start.Unix())/86400 + 1
	percent := func(n, d float64) float32 { return float32(math.Max(0, math.Min(100, 100*n/d))) }
	f := &ListeningFingerprint{Complete: true, Plays: a.Plays, Measures: []FingerprintMeasure{
		{Key: "consistency", Value: percent(float64(a.ActiveDays), float64(days)), Available: true},
		{Key: "discovery", Available: a.Artists > 0},
		{Key: "repetition", Value: percent(float64(a.Plays-a.Recordings), float64(a.Plays)), Available: true},
		{Key: "variation", Value: percent(1-a.RecordingSquares/float64(a.Plays)/float64(a.Plays), 1), Available: true},
		{Key: "concentration", Available: a.ArtistCredits > 0},
	}}
	if a.Artists > 0 {
		f.Measures[1].Value = percent(float64(a.NewArtists), float64(a.Artists))
	}
	if a.ArtistCredits > 0 {
		f.Measures[4].Value = percent(float64(a.TopArtistCredits), float64(a.ArtistCredits))
	}
	var points []string
	for i := range f.Measures {
		m := &f.Measures[i]
		angle := -math.Pi/2 + float64(i)*2*math.Pi/5
		m.X, m.Y = 160+115*math.Cos(angle), 145+115*math.Sin(angle)
		radius := 90 * float64(m.Value) / 100
		points = append(points, fmt.Sprintf("%.2f,%.2f", 160+radius*math.Cos(angle), 145+radius*math.Sin(angle)))
		f.Complete = f.Complete && m.Available
	}
	f.Points = strings.Join(points, " ")
	return f
}
