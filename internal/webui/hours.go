package webui

import (
	"fmt"
	"math"
)

type HourRow struct {
	Label, Hour, X1, Y1, X2, Y2, Opacity string
	Count                                int64
	Peak                                 bool // ISSUE-367: the busiest hour is drawn in the highlight color
}

type HourGraph struct {
	Rows      []HourRow
	Peak      string
	PeakCount int64
	Empty     bool
}

// buildHourGraph produces numeric coordinates and a complete accessible table.
func buildHourGraph(counts [24]int64) *HourGraph {
	g := &HourGraph{Empty: true}
	for i, count := range counts {
		if count > g.PeakCount {
			g.PeakCount, g.Peak = count, fmt.Sprintf("%02d:00", i)
		}
	}
	g.Empty = g.PeakCount == 0
	for i, count := range counts {
		a := float64(i)*math.Pi/12 - math.Pi/2
		opacity := 0.15
		if g.PeakCount > 0 {
			opacity += 0.85 * float64(count) / float64(g.PeakCount)
		}
		g.Rows = append(g.Rows, HourRow{
			Label: fmt.Sprintf("%02d:00", i), Hour: fmt.Sprintf("%dh", i), Count: count,
			X1: fmt.Sprintf("%.3f", 100+51*math.Cos(a)), Y1: fmt.Sprintf("%.3f", 100+51*math.Sin(a)),
			X2: fmt.Sprintf("%.3f", 100+86*math.Cos(a)), Y2: fmt.Sprintf("%.3f", 100+86*math.Sin(a)),
			Opacity: fmt.Sprintf("%.3f", opacity),
			Peak:    !g.Empty && g.Peak == fmt.Sprintf("%02d:00", i),
		})
	}
	return g
}
