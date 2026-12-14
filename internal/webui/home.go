package webui

import (
	"context"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/listening"
	"github.com/ebrgr/TuneTrail/internal/logger"
	"github.com/ebrgr/TuneTrail/internal/models"
	"time"
)

// loadHome shares one aggregate statement between the clock and listening fingerprint.
func (h *Pages) loadHome(ctx context.Context, p *LivePage) {
	fail := func(key string, err error) bool {
		if err == nil {
			return false
		}
		p.Errors[key] = true
		logger.FromContext(ctx).Err(err).Msgf("HTML home %s failed", key)
		return true
	}
	loc := p.Options.Timeframe.Timezone
	all := db.Timeframe{Period: db.PeriodAllTime, Timezone: loc}
	var err error
	// Freeze the selected interval once for counts, streaks and rankings.
	now := h.options.Now().In(loc)
	from, to := db.TimeframeToTimeRangeAt(db.Timeframe{Period: db.Period(p.Period), Timezone: loc}, now)
	p.Options.Timeframe = db.Timeframe{Period: db.Period(p.Period), From: from.Truncate(time.Second), To: to.Truncate(time.Second), Timezone: loc, Resolved: true}
	// ISSUE-359: a section hidden by the owner is neither queried nor rendered.
	metadata := p.Shows(models.HomeMetadata)
	var periodListens int64
	countOK := false
	if p.Shows(models.HomeQuickFacts) {
		p.KPIs, periodListens, err = readHomeKPIs(ctx, h.store, p.Options.Timeframe)
		countOK = !fail("kpis", err)
	} else if metadata {
		// The graphs still need the same denominator the quick facts would have produced.
		periodListens, err = countPeriodListens(ctx, h.store, p.Options.Timeframe)
		countOK = !fail("metadata", err)
	}
	if metadata {
		enabled, enabledErr := h.metadataEnabled(ctx)
		if !fail("metadata", enabledErr) {
			p.MetadataDisabled = !enabled
			if enabled && countOK {
				fail("metadata", h.loadMetadataGraphs(ctx, p, periodListens))
			}
		}
	}
	// ISSUE-302: the client distribution reads listens.client directly and is independent
	// of enrichment and of the KPI result; a private profile keeps its own slice only.
	if p.Shows(models.HomeSoftware) {
		fail("software", h.loadClientDistribution(ctx, p))
	}
	// The fingerprint replaces the clock read, adding no SQL statements to Home.
	// Discovery evidence reads the whole history, so only the fingerprint asks for it.
	hours, fingerprint := p.Shows(models.HomeHours), p.Shows(models.HomeFingerprint)
	if hours || fingerprint {
		aggregates, fingerprintErr := h.store.GetListeningFingerprint(ctx, p.Options.Timeframe, fingerprint)
		if !fail("hours", fingerprintErr) {
			if hours {
				p.Hours = buildHourGraph(aggregates.Hours)
			}
			if fingerprint {
				p.Fingerprint = buildListeningFingerprint(aggregates, p.Options.Timeframe, now)
			}
		}
	}
	// Secondary facts retain their historical universe below the period cards.
	p.Stats, err = listening.ReadStatsAt(ctx, h.store, all, h.options.Now())
	fail("stats", err)
	// ISSUE-301: fewer than ten listens cannot produce a suggestion.
	if p.Shows(models.HomeRediscovery) && (p.Errors["stats"] || p.Stats.ListenCount >= 10) {
		fail("rediscovery", h.loadRediscovery(ctx, p, now))
	}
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
	// The state token lets the live script skip an update the page already shows.
	p.PlayingToken, _ = listening.State(int32(p.Profile.ID))
	playing, err := listening.ReadNowPlaying(ctx, h.store)
	if !fail("playing", err) && playing.CurrentlyPlaying {
		item := trackItem(p.Profile.Slug, &playing.Track, 0)
		p.Playing = &item
	}
}
