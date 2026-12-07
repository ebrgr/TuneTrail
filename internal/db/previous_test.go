package db

import (
	"testing"
	"time"
)

// TestComparisonRanges093 pins the previous period for rolling and civil
// selections, including uneven months, leap days, ISO years, zones and DST.
func TestComparisonRanges093(t *testing.T) {
	zone := func(name string) *time.Location {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	const layout = "2006-01-02 15:04:05 -07:00"
	utc, saoPaulo, newYork, havana := time.UTC, zone("America/Sao_Paulo"), zone("America/New_York"), zone("America/Havana")
	for _, tc := range []struct {
		name                               string
		tf                                 Timeframe
		now                                time.Time
		from, to, previousFrom, previousTo string
		toDate                             bool
	}{
		{"running month", Timeframe{Year: 2026, Month: 12}, time.Date(2026, 12, 7, 14, 0, 0, 0, utc),
			"2026-12-01 00:00:00 +00:00", "2026-12-07 14:00:00 +00:00", "2026-11-01 00:00:00 +00:00", "2026-11-07 14:00:00 +00:00", true},
		{"closed month keeps full lengths", Timeframe{Year: 2026, Month: 12}, time.Date(2027, 2, 1, 0, 0, 0, 0, utc),
			"2026-12-01 00:00:00 +00:00", "2026-12-31 23:59:59 +00:00", "2026-11-01 00:00:00 +00:00", "2026-11-30 23:59:59 +00:00", false},
		{"31 March against February", Timeframe{Year: 2026, Month: 3}, time.Date(2026, 3, 31, 10, 0, 0, 0, utc),
			"2026-03-01 00:00:00 +00:00", "2026-03-31 10:00:00 +00:00", "2026-02-01 00:00:00 +00:00", "2026-02-28 23:59:59 +00:00", true},
		{"January against December", Timeframe{Year: 2027, Month: 1}, time.Date(2027, 1, 5, 8, 30, 0, 0, utc),
			"2027-01-01 00:00:00 +00:00", "2027-01-05 08:30:00 +00:00", "2026-12-01 00:00:00 +00:00", "2026-12-05 08:30:00 +00:00", true},
		{"month without year", Timeframe{Month: 12}, time.Date(2026, 12, 7, 14, 0, 0, 0, utc),
			"2026-12-01 00:00:00 +00:00", "2026-12-07 14:00:00 +00:00", "2026-11-01 00:00:00 +00:00", "2026-11-07 14:00:00 +00:00", true},
		{"leap day against a common year", Timeframe{Year: 2028}, time.Date(2028, 2, 29, 9, 0, 0, 0, utc),
			"2028-01-01 00:00:00 +00:00", "2028-02-29 09:00:00 +00:00", "2027-01-01 00:00:00 +00:00", "2027-02-28 23:59:59 +00:00", true},
		{"closed year", Timeframe{Year: 2024}, time.Date(2026, 5, 1, 0, 0, 0, 0, utc),
			"2024-01-01 00:00:00 +00:00", "2024-12-31 23:59:59 +00:00", "2023-01-01 00:00:00 +00:00", "2023-12-31 23:59:59 +00:00", false},
		{"ISO week 1 against week 53", Timeframe{Year: 2027, Week: 1}, time.Date(2027, 1, 6, 12, 0, 0, 0, utc),
			"2027-01-04 00:00:00 +00:00", "2027-01-06 12:00:00 +00:00", "2026-12-28 00:00:00 +00:00", "2026-12-30 12:00:00 +00:00", true},
		{"running week on Sunday", Timeframe{Year: 2026, Week: 49}, time.Date(2026, 12, 6, 23, 0, 0, 0, utc),
			"2026-11-30 00:00:00 +00:00", "2026-12-06 23:00:00 +00:00", "2026-11-23 00:00:00 +00:00", "2026-11-29 23:00:00 +00:00", true},
		{"profile zone decides the date", Timeframe{Month: 12, Timezone: saoPaulo}, time.Date(2027, 1, 1, 1, 0, 0, 0, utc),
			"2026-12-01 00:00:00 -03:00", "2026-12-31 22:00:00 -03:00", "2026-11-01 00:00:00 -03:00", "2026-11-30 23:59:59 -03:00", true},
		// 02:30 does not exist on 8 March in New York; Go's normalization is pinned here.
		{"skipped wall time", Timeframe{Year: 2026, Month: 4, Timezone: newYork}, time.Date(2026, 4, 8, 2, 30, 0, 0, newYork),
			"2026-04-01 00:00:00 -04:00", "2026-04-08 02:30:00 -04:00", "2026-03-01 00:00:00 -05:00", "2026-03-08 01:30:00 -05:00", true},
		// Havana skips local midnight when summer time starts on 8 March 2026.
		{"week starting after skipped midnight", Timeframe{Year: 2026, Week: 11, Timezone: havana}, time.Date(2026, 6, 1, 0, 0, 0, 0, utc),
			"2026-03-09 00:00:00 -04:00", "2026-03-15 23:59:59 -04:00", "2026-03-02 00:00:00 -05:00", "2026-03-08 23:59:59 -04:00", false},
		{"rolling week", Timeframe{Period: PeriodWeek}, time.Date(2026, 12, 7, 14, 0, 0, 500, utc),
			"2026-11-30 14:00:00 +00:00", "2026-12-07 14:00:00 +00:00", "2026-11-23 13:59:59 +00:00", "2026-11-30 13:59:59 +00:00", false},
		// The spring-forward week lasts 167 hours and so does the window before it.
		{"rolling week across DST", Timeframe{Period: PeriodWeek, Timezone: newYork}, time.Date(2026, 3, 10, 12, 0, 0, 0, newYork),
			"2026-03-03 12:00:00 -05:00", "2026-03-10 12:00:00 -04:00", "2026-02-24 12:59:59 -05:00", "2026-03-03 11:59:59 -05:00", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ComparisonRanges(tc.tf, tc.now)
			if !ok {
				t.Fatal("expected a comparison")
			}
			values := []string{got.Current.From.Format(layout), got.Current.To.Format(layout), got.Previous.From.Format(layout), got.Previous.To.Format(layout)}
			want := []string{tc.from, tc.to, tc.previousFrom, tc.previousTo}
			for i := range want {
				if values[i] != want[i] {
					t.Errorf("bound %d = %s, want %s", i, values[i], want[i])
				}
			}
			if got.ToDate != tc.toDate || !got.Current.Resolved || !got.Previous.Resolved {
				t.Errorf("toDate=%v resolved=%v/%v", got.ToDate, got.Current.Resolved, got.Previous.Resolved)
			}
			if !got.Previous.To.Before(got.Current.From) {
				t.Error("periods overlap")
			}
		})
	}
}

// TestComparisonRangesRecomputesResolvedBounds093 covers selections already
// filled by webquery.ResolveTimeframe, whose bounds must not hide the calendar.
func TestComparisonRangesRecomputesResolvedBounds093(t *testing.T) {
	now := time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC)
	got, ok := ComparisonRanges(Timeframe{Year: 2026, Month: 11, From: now.AddDate(0, -1, -6), To: now}, now)
	if !ok || got.Current.To.Day() != 30 || got.Previous.From.Month() != time.October {
		t.Fatalf("ok=%v comparison=%+v", ok, got)
	}
}

// TestComparisonRangesUnavailable093 lists the selections that never compare.
func TestComparisonRangesUnavailable093(t *testing.T) {
	now := time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC)
	for name, tf := range map[string]Timeframe{
		"all time":       {Period: PeriodAllTime},
		"empty":          {},
		"unknown period": {Period: "decade"},
		"explicit from":  {FromUnix: 1},
		"explicit range": {FromUnix: 1, ToUnix: 2},
		"future year":    {Year: 2027},
		"future month":   {Year: 2027, Month: 1},
		"future week":    {Year: 2026, Week: 52},
	} {
		if got, ok := ComparisonRanges(tf, now); ok {
			t.Errorf("%s compared: %+v", name, got)
		}
	}
}
