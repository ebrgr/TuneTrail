package webui

import (
	"context"
	"fmt"
	"github.com/ebrgr/TuneTrail/internal/db"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"net/url"
)

type MetadataBar struct {
	Label, Width, Opacity string
	Count                 int64
}
type MetadataGraph struct {
	Kind, URL      string
	Covered, Total int64
	Bars           []MetadataBar
}

// loadMetadataGraphs reads all three categories once and reuses the selected-period KPI denominator.
func (h *Pages) loadMetadataGraphs(ctx context.Context, p *LivePage, total int64) error {
	store, ok := h.store.(interface {
		MetadataCharts(context.Context, db.Timeframe) ([]db.MetadataChartRow, error)
	})
	if !ok {
		return fmt.Errorf("metadata graphs store unavailable")
	}
	rows, err := store.MetadataCharts(ctx, p.Options.Timeframe)
	if err != nil {
		return err
	}
	tag := language.English
	if p.Locale != nil {
		tag = language.Make(p.Locale.Tag)
	}
	for _, kind := range []string{"genres", "decades", "countries"} {
		graph := MetadataGraph{Kind: kind, Total: total, URL: queryURL("/"+p.Profile.Slug+"/chart/top/"+kind, url.Values{"period": {p.Period}, "tz": {p.Timezone}})}
		var peak int64
		selected := []db.MetadataChartRow{}
		for _, row := range rows {
			if row.Chart == kind {
				selected = append(selected, row)
				graph.Covered = row.Covered
				peak = max(peak, row.Count)
			}
		}
		if kind == "decades" {
			counts := map[string]int64{}
			for _, row := range selected {
				counts[row.Value] = row.Count
			}
			selected = nil
			for _, label := range []string{"Pre-1960", "1960s", "1970s", "1980s", "1990s", "2000s", "2010s", "2020s"} {
				selected = append(selected, db.MetadataChartRow{Value: label, Count: counts[label]})
				delete(counts, label)
			}
			// Preserve any future decade supplied by the catalog rather than hiding its listens.
			for _, row := range rows {
				if row.Chart == kind {
					if _, ok := counts[row.Value]; ok {
						selected = append(selected, row)
						delete(counts, row.Value)
					}
				}
			}
		} else if len(selected) > 10 {
			selected = selected[:10]
		}
		// The first three bars retain full emphasis; later bars fade within a bounded contrast range.
		for i, row := range selected {
			label := row.Value
			if kind == "countries" {
				if region, e := language.ParseRegion(label); e == nil {
					label = display.Regions(tag).Name(region)
				}
			}
			if label == "Pre-1960" {
				label = translated(p.Locale, "metadata.pre1960", "Before 1960")
			}
			width := 0.0
			if peak > 0 {
				width = 100 * float64(row.Count) / float64(peak)
			}
			opacity := 1.0
			if i >= 3 {
				opacity = max(0.72, 0.90-float64(i-3)*0.03)
			}
			graph.Bars = append(graph.Bars, MetadataBar{Label: label, Width: fmt.Sprintf("%.3f", width), Opacity: fmt.Sprintf("%.3f", opacity), Count: row.Count})
		}
		p.MetadataGraphs = append(p.MetadataGraphs, graph)
	}
	return nil
}
