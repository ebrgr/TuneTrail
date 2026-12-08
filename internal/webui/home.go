package webui

import (
	"context"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/listening"
	"log"
	"time"
)

// loadHome shares one aggregate statement between the clock and listening fingerprint.
func (h *Pages) loadHome(ctx context.Context, p *LivePage) {
	fail := func(key string, err error) bool {
		if err == nil {
			return false
		}
		p.Errors[key] = true
		log.Printf("HTML home %s failed: %v", key, err)
		return true
	}
	loc := p.Options.Timeframe.Timezone
	all := db.Timeframe{Period: db.PeriodAllTime, Timezone: loc}
	var err error
	// Freeze the selected interval once for counts, streaks and rankings.
	now := h.options.Now().In(loc)
	selection := p.Options.Timeframe
	if selection.Period != "" && selection.Year == 0 && selection.Month == 0 && selection.Week == 0 && selection.FromUnix == 0 {
		selection = db.Timeframe{Period: selection.Period, Timezone: loc}
	}
	from, to := db.TimeframeToTimeRangeAt(selection, now)
	selection.From, selection.To, selection.Resolved = from.Truncate(time.Second), to.Truncate(time.Second), true
	p.Options.Timeframe = selection
	var periodListens int64
	p.KPIs, periodListens, err = readHomeKPIs(ctx, h.store, p.Options.Timeframe)
	kpisOK := !fail("kpis", err)
	enabled, enabledErr := h.metadataEnabled(ctx)
	if !fail("metadata", enabledErr) {
		p.MetadataDisabled = !enabled
		if enabled && kpisOK {
			fail("metadata", h.loadMetadataGraphs(ctx, p, periodListens))
		}
	}
	// The fingerprint replaces the clock read, adding no SQL statements to Home.
	aggregates, fingerprintErr := h.store.GetListeningFingerprint(ctx, p.Options.Timeframe, true)
	if !fail("hours", fingerprintErr) {
		p.Hours = buildHourGraph(aggregates.Hours)
		p.Fingerprint = buildListeningFingerprint(aggregates, p.Options.Timeframe, now)
	}
	// Secondary facts retain their historical universe below the period cards.
	p.Stats, err = listening.ReadStatsAt(ctx, h.store, all, h.options.Now())
	fail("stats", err)
	p.Activity, err = readActivity(ctx, h.store, db.ListenActivityOpts{Timezone: loc}, p.WeekStart, 100, h.options.Now())
	fail("activity", err)
	for _, kind := range []string{"artists", "albums", "tracks"} {
		o := db.GetItemsOpts{Page: 1, Limit: 5, Timeframe: p.Options.Timeframe}
		if kind == "tracks" {
			o.Limit = 10
		}
		items, _, err := h.ranking(ctx, p.Profile.Slug, kind, o)
		bad := fail(kind, err)
		q := "?period=" + p.Period
		card := Card{Kind: kind, Title: translated(p.Locale, "card."+kind, "Top "+kind), URL: "/" + p.Profile.Slug + "/chart/top/" + kind + q, Items: items, Error: bad}
		// ISSUE-093: only the track list shows positions; the cover cards do not.
		if cmp, ok := db.ComparisonRanges(p.Options.Timeframe, now); ok && kind == "tracks" && !bad {
			card.Comparison = h.compareRanking(ctx, kind, o, cmp, card.Items, p.Locale)
		}
		p.Cards = append(p.Cards, card)
	}
	recent, err := h.store.GetListensPaginated(ctx, db.GetItemsOpts{Page: 1, Limit: 28, Timeframe: all})
	if !fail("listens", err) {
		p.Listens = h.listens(p.Profile.Slug, recent.Items, loc, p.Locale)
		p.HistoryMore = recent.HasNextPage
	}
	playing, err := listening.ReadNowPlaying(ctx, h.store)
	if !fail("playing", err) && playing.CurrentlyPlaying {
		item := trackItem(p.Profile.Slug, &playing.Track, 0)
		p.Playing = &item
	}
}
