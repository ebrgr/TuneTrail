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
	Label, Width, Opacity, Flag string
	Count                       int64
	Album                       *Item
}
type MetadataGraph struct {
	Kind, URL      string
	Covered, Total int64
	AllDecades     bool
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
	for _, kind := range []string{"genres", "decades", "countries"} {
		p.MetadataGraphs = append(p.MetadataGraphs, buildMetadataGraph(p, kind, rows, total, false))
	}
	return nil
}

// allDecadeRows preserves the standard empty bins in rankings, followed by any future decades.
func allDecadeRows(rows []db.MetadataChartRow) []db.MetadataChartRow {
	byValue := map[string]db.MetadataChartRow{}
	var covered int64
	for _, row := range rows {
		byValue[row.Value] = row
		covered = row.Covered
	}
	var result []db.MetadataChartRow
	for _, label := range []string{"Pre-1960", "1960s", "1970s", "1980s", "1990s", "2000s", "2010s", "2020s"} {
		row, ok := byValue[label]
		if !ok {
			row = db.MetadataChartRow{Chart: "decades", Value: label, Covered: covered}
		}
		result = append(result, row)
		delete(byValue, label)
	}
	for _, row := range rows {
		if _, ok := byValue[row.Value]; ok {
			result = append(result, row)
			delete(byValue, row.Value)
		}
	}
	return result
}

// buildMetadataGraph shares ordering, labels, contrast and album links between home and decade rankings.
func buildMetadataGraph(p *LivePage, kind string, rows []db.MetadataChartRow, total int64, allDecades bool) MetadataGraph {
	graph := MetadataGraph{Kind: kind, Total: total, AllDecades: allDecades, URL: queryURL("/"+p.Profile.Slug+"/chart/top/"+kind, url.Values{"period": {p.Period}, "tz": {p.Timezone}})}
	var selected []db.MetadataChartRow
	var peak int64
	for _, row := range rows {
		if row.Chart == kind {
			selected = append(selected, row)
			graph.Covered = row.Covered
			peak = max(peak, row.Count)
		}
	}
	if kind == "decades" {
		ordered := allDecadeRows(selected)
		selected = nil
		for _, row := range ordered {
			if allDecades || row.Count > 0 {
				selected = append(selected, row)
			}
		}
	} else if len(selected) > 10 {
		selected = selected[:10]
	}
	tag := language.English
	if p.Locale != nil {
		tag = language.Make(p.Locale.Tag)
	}
	for i, row := range selected {
		label := row.Value
		if kind == "countries" {
			if region, err := language.ParseRegion(label); err == nil {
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
		// Keep the three leading bars strong and bound the fade for both light and dark themes.
		opacity := 1.0
		if i >= 3 {
			opacity = max(0.72, 0.90-float64(i-3)*0.03)
		}
		bar := MetadataBar{Label: label, Count: row.Count, Width: fmt.Sprintf("%.3f", width), Opacity: fmt.Sprintf("%.3f", opacity)}
		if kind == "countries" {
			bar.Flag = countryFlagURL(row.Value)
		}
		if row.Album != nil {
			album := albumItem(p.Profile.Slug, row.Album, 0)
			bar.Album = &album
		}
		graph.Bars = append(graph.Bars, bar)
	}
	return graph
}
