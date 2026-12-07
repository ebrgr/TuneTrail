package db

import "time"

// Comparison pairs the interval a ranking shows with the one it is compared to.
// Both are resolved, with inclusive bounds in whole seconds and no overlap.
type Comparison struct {
	Current, Previous Timeframe
	// ToDate marks a calendar period still running: both sides stop at the same stage.
	ToDate bool
}

// ComparisonRanges resolves a selection and its previous period against one clock
// (ISSUE-093). Rolling periods compare with the adjacent window of equal elapsed
// seconds, the rule the Home quick facts use. Calendar years, months and ISO
// weeks compare with the previous civil period; a running one stops at the same
// calendar day and local time. All-time, explicit and future ranges have no
// comparison. From, To and Resolved are recomputed from the selection fields.
func ComparisonRanges(tf Timeframe, now time.Time) (Comparison, bool) {
	if tf.FromUnix != 0 || tf.ToUnix != 0 {
		return Comparison{}, false
	}
	loc := tf.Timezone
	if loc == nil {
		loc = time.UTC
	}
	now = now.In(loc).Truncate(time.Second)
	selection := tf
	selection.From, selection.To, selection.Resolved = time.Time{}, time.Time{}, false
	calendar := selection.CalendarPeriod()
	if !calendar {
		switch selection.Period {
		case PeriodDay, PeriodWeek, PeriodMonth, PeriodYear:
		default:
			return Comparison{}, false
		}
	}
	from, to := TimeframeToTimeRangeAt(selection, now)
	if from.After(now) {
		return Comparison{}, false
	}
	var previousFrom, previousTo time.Time
	toDate := calendar && !now.After(to)
	if calendar {
		previousFrom, previousTo = previousCivil(selection, from.In(loc), now, toDate)
	} else {
		previousTo = from.Add(-time.Second)
		previousFrom = previousTo.Add(-to.Sub(from))
	}
	if toDate {
		to = now
	}
	bounded := func(a, b time.Time) Timeframe {
		out := tf
		out.From, out.To, out.Resolved, out.Timezone = a, b, true, loc
		return out
	}
	return Comparison{Current: bounded(from, to), Previous: bounded(previousFrom, previousTo), ToDate: toDate}, true
}

// previousCivil returns the civil period before the one starting at from. When
// toDate is set, it ends at the same calendar stage and wall time as now, or at
// the end of the previous period's last matching day when that day does not exist.
func previousCivil(tf Timeframe, from, now time.Time, toDate bool) (time.Time, time.Time) {
	loc := from.Location()
	// Noon exists on every civil date, so CivilDayStart can find its first instant.
	dayStart := func(year int, month time.Month, day int) time.Time {
		return CivilDayStart(time.Date(year, month, day, 12, 0, 0, 0, loc))
	}
	atNow := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, now.Hour(), now.Minute(), now.Second(), 0, loc)
	}
	end := from.Add(-time.Second)
	year, month, day := from.Date()
	var start, stage time.Time
	switch {
	case tf.Week != 0:
		start = dayStart(year, month, day-7)
		// ISO weekdays count from Monday.
		stage = atNow(year, month, day-7+(int(now.Weekday())+6)%7)
	case tf.Month != 0:
		start = dayStart(year, month-1, 1)
		stage = atNow(year, month-1, now.Day())
		if stage.Month() == month {
			// The previous month is shorter than today's date, e.g. 31 March.
			stage = end
		}
	default:
		start = dayStart(year-1, time.January, 1)
		stage = atNow(year-1, now.Month(), now.Day())
		if stage.Month() != now.Month() {
			// 29 February has no match in the previous year.
			stage = dayStart(year-1, now.Month()+1, 1).Add(-time.Second)
		}
	}
	if toDate && stage.Before(end) {
		end = stage
	}
	return start, end
}
