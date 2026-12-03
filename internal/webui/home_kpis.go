package webui

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/listening"
)

type HomeKPI struct {
	Key, Label               string
	Value, Previous          int64
	Average, PreviousAverage float32
	Date                     time.Time
	Compare                  bool
	Change, Direction        string
}

func homeValues(ctx context.Context, s listening.StatsStore, tf db.Timeframe) ([3]float64, time.Time, int64, error) {
	// Reuse daily activity to count listens and find the earliest busiest local date.
	var values [3]float64
	var peak time.Time
	seconds, err := s.CountTimeListened(ctx, tf)
	if err != nil {
		return values, peak, 0, fmt.Errorf("home listening time: %w", err)
	}
	items, err := s.GetListenActivity(ctx, db.ListenActivityOpts{Timeframe: &tf, Timezone: tf.Timezone, Step: db.StepDay})
	if err != nil {
		return values, peak, 0, fmt.Errorf("home daily activity: %w", err)
	}
	var count int64
	for _, item := range items {
		count += item.Listens
		if float64(item.Listens) > values[2] {
			values[2], peak = float64(item.Listens), item.Start
		}
	}
	// Preserve the shared average semantics: rolling elapsed days, all-time civil dates.
	unresolved := tf
	unresolved.Resolved = false
	unresolved.Period = db.PeriodAllTime
	var first int64
	if len(items) > 0 {
		first = items[0].Start.Unix()
	}
	_, days, err := db.ResolveDayCount(unresolved, tf.To, first, len(items) > 0)
	if err != nil {
		return values, peak, 0, fmt.Errorf("home average: %w", err)
	}
	values[0], values[1] = float64(seconds)/60, float64(count)/float64(days)
	return values, peak, count, nil
}

func readHomeKPIs(ctx context.Context, s listening.StatsStore, tf db.Timeframe) ([]HomeKPI, int64, error) {
	// Compare adjacent inclusive ranges with equal elapsed seconds, including across DST.
	current, date, count, err := homeValues(ctx, s, tf)
	if err != nil {
		return nil, 0, err
	}
	var previous [3]float64
	compare := !tf.From.IsZero()
	if compare {
		prior := tf
		prior.To = tf.From.Add(-time.Second)
		prior.From = prior.To.Add(-tf.To.Sub(tf.From))
		previous, _, _, err = homeValues(ctx, s, prior)
		if err != nil {
			return nil, 0, err
		}
	}
	result := make([]HomeKPI, 3)
	for i, metric := range []struct{ key, label string }{
		{"minutes", "Listening time (minutes)"},
		{"average", "Average plays / day"},
		{"peak", "Plays on most active day"},
	} {
		key := metric.key
		k := HomeKPI{Key: key, Label: metric.label, Value: int64(current[i]), Previous: int64(previous[i]), Compare: compare}
		if key == "average" {
			k.Average, k.PreviousAverage = float32(current[i]), float32(previous[i])
		}
		if key == "peak" {
			k.Date = date
		}
		if compare {
			k.Direction = "same"
			if previous[i] == 0 && current[i] > 0 {
				// An empty baseline has an absolute value but no defined percentage.
				k.Direction = ""
			} else if previous[i] != 0 {
				delta := 100 * (current[i] - previous[i]) / previous[i]
				if math.Round(math.Abs(delta)) != 0 {
					k.Change = fmt.Sprintf("%.0f", math.Abs(delta))
					k.Direction = "more"
					if delta < 0 {
						k.Direction = "less"
					}
				}
			}
		}
		result[i] = k
	}
	return result, count, nil
}
