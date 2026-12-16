package extras

import "time"

// Unit is the width of one time bucket of a series.
type Unit string

const (
	Week  Unit = "week"
	Month Unit = "month"
	Year  Unit = "year"
)

// Bucket is one civil interval [Start, End) in the profile timezone.
type Bucket struct {
	Start, End time.Time
}

// Buckets splits [from, to] into civil buckets of the profile timezone. The unit follows
// the span (ISSUE-367): up to 62 days use weeks, up to 36 months use months, longer
// spans use years, so a month of the Rewind still has at least four points.
func Buckets(from, to time.Time, loc *time.Location) (Unit, []Bucket) {
	unit := Year
	switch {
	case to.Sub(from) <= 62*24*time.Hour:
		unit = Week
	case monthsBetween(from.In(orUTC(loc)), to.In(orUTC(loc))) <= 36:
		unit = Month
	}
	return unit, BucketsOf(unit, from, to, loc)
}

func orUTC(loc *time.Location) *time.Location {
	if loc == nil {
		return time.UTC
	}
	return loc
}

// BucketsOf splits [from, to] into civil buckets of one fixed unit. The genre flow always
// uses months (ISSUE-367: "months in the profile timezone, at least 3 months").
func BucketsOf(unit Unit, from, to time.Time, loc *time.Location) []Bucket {
	loc = orUTC(loc)
	from, to = from.In(loc), to.In(loc)
	if !to.After(from) {
		return nil
	}
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	switch unit {
	case Month:
		start = time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, loc)
	case Year:
		start = time.Date(from.Year(), 1, 1, 0, 0, 0, 0, loc)
	}
	out := []Bucket{}
	for !start.After(to) {
		next := start.AddDate(0, 0, 7)
		switch unit {
		case Month:
			next = start.AddDate(0, 1, 0)
		case Year:
			next = start.AddDate(1, 0, 0)
		}
		out = append(out, Bucket{start, next})
		start = next
	}
	return out
}

func monthsBetween(from, to time.Time) int {
	return (to.Year()-from.Year())*12 + int(to.Month()-from.Month()) + 1
}

// Index returns the bucket that holds t, or -1 outside the series.
func Index(buckets []Bucket, t time.Time) int {
	lo, hi := 0, len(buckets)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		switch {
		case t.Before(buckets[mid].Start):
			hi = mid - 1
		case !t.Before(buckets[mid].End):
			lo = mid + 1
		default:
			return mid
		}
	}
	return -1
}
