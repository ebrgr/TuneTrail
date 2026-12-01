package webui

import (
	"context"
	"fmt"
	"github.com/ebrgr/TuneTrail/internal/db"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

type MetadataRankingRow struct {
	db.MetadataChartRow
	Flag string
}

type MetadataRanking struct {
	Rows           []MetadataRankingRow
	Covered, Total int64
	Kind           string
	Graph          *MetadataGraph
}

// metadataKind keeps descriptive rankings distinct from catalog entity rankings.
func metadataKind(kind string) bool {
	return kind == "genres" || kind == "decades" || kind == "countries"
}

// loadMetadataRanking retains profile scope and translates country labels without a new dependency.
func (h *Pages) loadMetadataRanking(ctx context.Context, p *LivePage, kind string) error {
	enabled, enabledErr := h.metadataEnabled(ctx)
	if enabledErr != nil {
		return enabledErr
	}
	if !enabled {
		p.MetadataDisabled = true
		return nil
	}
	store, ok := h.store.(interface {
		MetadataCharts(context.Context, db.Timeframe) ([]db.MetadataChartRow, error)
	})
	if !ok {
		return fmt.Errorf("metadata ranking store unavailable")
	}
	// Resolve one interval for both category counts and the coverage denominator.
	from, to := db.TimeframeToTimeRangeAt(p.Options.Timeframe, h.options.Now())
	p.Options.Timeframe.From, p.Options.Timeframe.To, p.Options.Timeframe.Resolved = from, to, true
	rows, err := store.MetadataCharts(ctx, p.Options.Timeframe)
	if err != nil {
		return err
	}
	total, err := h.store.CountListens(ctx, p.Options.Timeframe)
	if err != nil {
		return err
	}
	ranking := &MetadataRanking{Kind: kind, Total: total}
	if kind == "decades" {
		graph := buildMetadataGraph(p, kind, rows, total, true)
		ranking.Graph = &graph
		var decades []db.MetadataChartRow
		for _, row := range rows {
			if row.Chart == kind {
				decades = append(decades, row)
			}
		}
		rows = allDecadeRows(decades)
	}
	tag := language.English
	if p.Locale != nil {
		tag = language.Make(p.Locale.Tag)
	}
	for _, row := range rows {
		if row.Chart != kind {
			continue
		}
		ranking.Covered = row.Covered
		flag := ""
		if kind == "countries" {
			flag = countryFlagURL(row.Value)
		}
		if kind == "decades" && row.Value == "Pre-1960" {
			row.Value = translated(p.Locale, "metadata.pre1960", "Before 1960")
		}
		if kind == "countries" {
			if region, e := language.ParseRegion(row.Value); e == nil {
				row.Value = display.Regions(tag).Name(region)
			}
		}
		ranking.Rows = append(ranking.Rows, MetadataRankingRow{MetadataChartRow: row, Flag: flag})
	}
	// Pagination uses the same page and limit contract as catalog rankings.
	count := len(ranking.Rows)
	start := int(p.Options.Page-1) * int(p.Options.Limit)
	if start < 0 {
		start = 0
	}
	end := min(start+int(p.Options.Limit), count)
	p.Pager = pageInfo(int32(p.Options.Page), int64(count), end < count)
	if start >= count {
		ranking.Rows = nil
		if ranking.Graph != nil {
			ranking.Graph.Bars = nil
		}
	} else {
		ranking.Rows = ranking.Rows[start:end]
		if ranking.Graph != nil {
			ranking.Graph.Bars = ranking.Graph.Bars[start:end]
		}
	}
	p.MetadataRanking = ranking
	return nil
}

// metadataEnabled defaults to enabled for isolated previews; production supplies the active settings reader.
func (h *Pages) metadataEnabled(ctx context.Context) (bool, error) {
	if h.options.EnrichmentEnabled == nil {
		return true, nil
	}
	return h.options.EnrichmentEnabled(ctx)
}
