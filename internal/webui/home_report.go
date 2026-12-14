package webui

import (
	"github.com/ebrgr/TuneTrail/internal/db"
	"time"
)

// HomeReport contains only the opened profile's period aggregates.
type HomeReport struct {
	Count           int64
	Daily, Weekdays *HomeSeries
	Facts           *HomePeriodFacts
}
type HomeSeries struct {
	Key, Label                         string
	Rows                               []HomeSeriesRow
	Compare                            bool
	From, To, PreviousFrom, PreviousTo time.Time
}
type HomeSeriesRow struct {
	Date, PreviousDate               time.Time
	Weekday                          time.Weekday
	Current, Previous                float32
	CurrentTotal, PreviousTotal      int64
	Occurrences, PreviousOccurrences int
	Height, PreviousHeight           float32
	Partial, PreviousPartial         bool
}
type HomePeriodFacts struct {
	Title                              string
	Night                              float32
	Weeks, Streak, NewArtists, Artists int
	ShowWeeks, ShowStreak, ShowArtists bool
}

// civilSeries includes silent dates and both partial endpoints, independent of DST hours.
func civilSeries(tf db.Timeframe, items []db.ListenActivityItem) []HomeSeriesRow {
	// An empty all-time history has no first civil date or weekday denominator.
	if tf.AllTime() && len(items) == 0 {
		return nil
	}
	from := db.DatedListenFrom(tf.From)
	if tf.AllTime() && len(items) > 0 {
		from = items[0].Start
	}
	start, end := db.CivilDayKey(from.In(tf.Timezone)), db.CivilDayKey(tf.To.In(tf.Timezone))
	if from.IsZero() || start.After(end) {
		return nil
	}
	counts := make(map[time.Time]int64, len(items))
	for _, item := range items {
		counts[db.CivilDayKey(item.Start.In(tf.Timezone))] += item.Listens
	}
	var rows []HomeSeriesRow
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		local := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, tf.Timezone)
		rows = append(rows, HomeSeriesRow{Date: local, Current: float32(counts[d]), CurrentTotal: counts[d], Weekday: d.Weekday(), Occurrences: 1, Partial: local.Before(from) || local.AddDate(0, 0, 1).Add(-time.Second).After(tf.To)})
	}
	return rows
}

// buildHomeSeries aligns daily dates by position and weekday means by civil-date occurrences.
func buildHomeSeries(tf db.Timeframe, current, previous []db.ListenActivityItem, cmp *db.Comparison, weekday bool, weekStart int) *HomeSeries {
	s := &HomeSeries{Key: "daily_activity", Label: "Day by day", From: tf.From, To: tf.To}
	rows := civilSeries(tf, current)
	// All-time details begin at the first dated row, never the zero-time sentinel.
	if tf.AllTime() && len(rows) > 0 {
		s.From = rows[0].Date
	}
	var prior []HomeSeriesRow
	if cmp != nil {
		s.Compare = true
		s.PreviousFrom, s.PreviousTo = cmp.Previous.From, cmp.Previous.To
		prior = civilSeries(cmp.Previous, previous)
	}
	if weekday {
		s.Key, s.Label = "weekday_activity", "Day of the week"
		s.Rows = make([]HomeSeriesRow, 7)
		for i := range s.Rows {
			s.Rows[i].Weekday = time.Weekday((weekStart + i) % 7)
		}
		for _, r := range rows {
			i := (int(r.Weekday) - weekStart + 7) % 7
			s.Rows[i].CurrentTotal += r.CurrentTotal
			s.Rows[i].Occurrences++
		}
		for _, r := range prior {
			i := (int(r.Weekday) - weekStart + 7) % 7
			s.Rows[i].PreviousTotal += r.CurrentTotal
			s.Rows[i].PreviousOccurrences++
		}
		for i := range s.Rows {
			r := &s.Rows[i]
			if r.Occurrences > 0 {
				r.Current = float32(r.CurrentTotal) / float32(r.Occurrences)
			}
			if r.PreviousOccurrences > 0 {
				r.Previous = float32(r.PreviousTotal) / float32(r.PreviousOccurrences)
			}
		}
	} else {
		s.Rows = rows
		// Different civil-date counts around DST retain the unmatched endpoint as unavailable.
		for i := range s.Rows {
			if i < len(prior) {
				s.Rows[i].Previous = prior[i].Current
				s.Rows[i].PreviousDate = prior[i].Date
				s.Rows[i].PreviousPartial = prior[i].Partial
				s.Rows[i].PreviousOccurrences = 1
			}
		}
		for i := len(rows); i < len(prior); i++ {
			s.Rows = append(s.Rows, HomeSeriesRow{Previous: prior[i].Current, PreviousDate: prior[i].Date, PreviousPartial: prior[i].Partial, PreviousOccurrences: 1})
		}
	}
	maxValue := float32(1)
	for _, r := range s.Rows {
		if r.Current > maxValue {
			maxValue = r.Current
		}
		if r.Previous > maxValue {
			maxValue = r.Previous
		}
	}
	for i := range s.Rows {
		s.Rows[i].Height = 100 * s.Rows[i].Current / maxValue
		s.Rows[i].PreviousHeight = 100 * s.Rows[i].Previous / maxValue
	}
	return s
}

// buildHomePeriodFacts derives night hours, ISO weeks and clipped civil streaks without SQL.
func buildHomePeriodFacts(a db.ListeningFingerprint, period db.Period) *HomePeriodFacts {
	if a.Plays == 0 {
		return nil
	}
	f := &HomePeriodFacts{Title: "home.facts." + string(period), NewArtists: a.NewArtists, Artists: a.Artists, ShowWeeks: period == db.PeriodMonth || period == db.PeriodYear || period == db.PeriodAllTime, ShowStreak: period != db.PeriodDay && period != db.PeriodAllTime, ShowArtists: period != db.PeriodAllTime}
	var night int64
	for hour, n := range a.Hours {
		if hour >= 18 || hour < 6 {
			night += n
		}
	}
	f.Night = 100 * float32(night) / float32(a.Plays)
	weeks := map[[2]int]bool{}
	streak := 0
	var previous time.Time
	for _, day := range a.ActiveDates {
		year, week := day.ISOWeek()
		weeks[[2]int{year, week}] = true
		if !previous.IsZero() && day.Equal(previous.AddDate(0, 0, 1)) {
			streak++
		} else {
			streak = 1
		}
		if streak > f.Streak {
			f.Streak = streak
		}
		previous = day
	}
	f.Weeks = len(weeks)
	return f
}
