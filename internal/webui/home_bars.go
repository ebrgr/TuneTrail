package webui

import (
	"fmt"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
)

type HomeBar struct {
	From, To       time.Time
	Count, Seconds int64
	Minutes        float32
	Y, Height      string
	Partial        bool
}

type HomeBars struct {
	Rows    []HomeBar
	Minutes bool
	Empty   bool
}

// homeIntervals clips civil boundaries to the selected rolling interval.
func homeIntervals(tf db.Timeframe, first time.Time) ([]db.ListenInterval, []bool) {
	loc := tf.Timezone
	if loc == nil {
		loc = time.UTC
	}
	from, end := tf.From.In(loc), tf.To.In(loc).Add(time.Second)
	period := tf.Period
	if tf.From.IsZero() {
		from, period = first.In(loc), db.PeriodAllTime
		if first.IsZero() {
			return nil, nil
		}
	}
	// Explicit ranges used by callers keep the same presentation granularity.
	if period.IsZero() {
		switch elapsed := end.Sub(from); {
		case elapsed <= 25*time.Hour+time.Second:
			period = db.PeriodDay
		case elapsed <= 32*24*time.Hour:
			period = db.PeriodMonth
		default:
			period = db.PeriodYear
		}
	}
	stepYears := 0
	monthly := period == db.PeriodYear
	if period == db.PeriodAllTime {
		months := (end.Add(-time.Second).Year()-from.Year())*12 + int(end.Add(-time.Second).Month()-from.Month()) + 1
		monthly = months <= 24
		if !monthly {
			years := end.Add(-time.Second).Year() - from.Year() + 1
			stepYears = (years + 23) / 24
		}
	}
	var intervals []db.ListenInterval
	var partial []bool
	for start := from; start.Before(end); {
		var base, next time.Time
		switch {
		case period == db.PeriodDay:
			base, next = start, start.Add(time.Hour)
		case monthly:
			base = db.CivilDayStart(time.Date(start.Year(), start.Month(), 1, 12, 0, 0, 0, loc))
			next = db.CivilDayStart(time.Date(start.Year(), start.Month()+1, 1, 12, 0, 0, 0, loc))
		case stepYears > 0:
			base = db.CivilDayStart(time.Date(start.Year(), 1, 1, 12, 0, 0, 0, loc))
			next = db.CivilDayStart(time.Date(start.Year()+stepYears, 1, 1, 12, 0, 0, 0, loc))
		default:
			base = db.CivilDayStart(start)
			next = db.CivilDayStart(time.Date(start.Year(), start.Month(), start.Day()+1, 12, 0, 0, 0, loc))
		}
		clipped := next.After(end)
		if clipped {
			next = end
		}
		intervals = append(intervals, db.ListenInterval{From: start, To: next})
		partial = append(partial, start.After(base) || clipped)
		start = next
	}
	return intervals, partial
}

// buildHomeBars keeps exact seconds outside SVG and gives zero buckets no height.
func buildHomeBars(intervals []db.ListenInterval, partial []bool, items []db.ListenDistribution, minutes bool) *HomeBars {
	g := &HomeBars{Minutes: minutes, Empty: true}
	var peak int64
	for _, item := range items {
		value := item.Listens
		if minutes {
			value = item.Seconds
		}
		peak = max(peak, value)
	}
	for _, item := range items {
		if item.Listens > 0 {
			g.Empty = false
		}
	}
	for i, item := range items {
		value := item.Listens
		if minutes {
			value = item.Seconds
		}
		height := 0.0
		if peak > 0 {
			height = 32 * float64(value) / float64(peak)
		}
		g.Rows = append(g.Rows, HomeBar{
			From: intervals[i].From, To: intervals[i].To.Add(-time.Second),
			Count: item.Listens, Seconds: item.Seconds, Minutes: float32(item.Seconds) / 60,
			Y: fmt.Sprintf("%.3f", 32-height), Height: fmt.Sprintf("%.3f", height), Partial: partial[i],
		})
	}
	return g
}
