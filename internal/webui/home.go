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
	// Share current and previous activity across KPIs, graphs and metadata.
	tf := p.Options.Timeframe
	daily := p.Shows(models.HomeDailyActivity) && (tf.Period == db.PeriodWeek || tf.Period == db.PeriodMonth)
	weekday := p.Shows(models.HomeWeekdayActivity) && tf.Period != db.PeriodDay
	quick := p.Shows(models.HomeQuickFacts)
	comparison := p.Shows(models.HomePeriodComparison)
	var items, priorItems []db.ListenActivityItem
	var periodListens int64
	countOK := false
	if quick || metadata || daily || weekday {
		items, err = h.store.GetListenActivity(ctx, db.ListenActivityOpts{Timeframe: &tf, Timezone: loc, Step: db.StepDay})
		countOK = !fail("kpis", err)
		if !countOK {
			if metadata {
				p.Errors["metadata"] = true
			}
			if daily || weekday {
				p.Errors["period_activity"] = true
			}
		}
		if countOK {
			for _, item := range items {
				periodListens += item.Listens
			}
		}
	}
	p.Report.Count = periodListens
	cmp, comparable := db.ComparisonRanges(tf, now)
	var reportComparison *db.Comparison
	previousOK := true
	if comparison && comparable && (quick || daily || weekday) {
		priorItems, err = h.store.GetListenActivity(ctx, db.ListenActivityOpts{Timeframe: &cmp.Previous, Timezone: loc, Step: db.StepDay})
		previousOK = !fail("comparison", err)
		if previousOK {
			reportComparison = &cmp
		}
	}
	if quick && countOK {
		// A non-nil empty slice means the shared read succeeded without activity.
		if items == nil {
			items = []db.ListenActivityItem{}
		}
		if priorItems == nil {
			priorItems = []db.ListenActivityItem{}
		}
		p.KPIs, _, err = readHomeKPIsWithActivity(ctx, h.store, tf, items, priorItems, comparison && previousOK)
		fail("kpis", err)
		if tf.Period == db.PeriodWeek || tf.Period == db.PeriodMonth {
			for i := range p.KPIs {
				if p.KPIs[i].Key == "average" {
					p.KPIs[i].Bars = nil
				}
			}
		}
	}
	if countOK {
		if daily {
			p.Report.Daily = buildHomeSeries(tf, items, priorItems, reportComparison, false, p.WeekStart)
		}
		if weekday {
			p.Report.Weekdays = buildHomeSeries(tf, items, priorItems, reportComparison, true, p.WeekStart)
		}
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
	// Share the personal aggregate among hours, radar and facts.
	// Discovery evidence is needed only by the radar or the new-artist fact.
	hours, fingerprint := p.Shows(models.HomeHours), p.Shows(models.HomeFingerprint)
	facts := p.Shows(models.HomePeriodFacts)
	if hours || fingerprint || facts {
		aggregates, fingerprintErr := h.store.GetListeningFingerprint(ctx, p.Options.Timeframe, fingerprint || (facts && tf.Period != db.PeriodAllTime))
		if fail("hours", fingerprintErr) {
			if facts {
				p.Errors["period_facts"] = true
			}
		} else {
			if hours {
				p.Hours = buildHourGraph(aggregates.Hours)
			}
			if facts {
				p.Report.Facts = buildHomePeriodFacts(aggregates, tf.Period)
			}
			if fingerprint {
				p.HomeRadar, err = h.readHomeRadar(ctx, int32(p.Profile.ID), aggregates, tf, now)
				fail("reference", err)
			}
		}
	}
	// Secondary facts retain their historical universe below the period cards.
	p.Stats, err = listening.ReadStatsAt(ctx, h.store, all, now)
	fail("stats", err)
	// ISSUE-301: fewer than ten listens cannot produce a suggestion.
	if p.Shows(models.HomeRediscovery) && (p.Errors["stats"] || p.Stats.ListenCount >= 10) {
		fail("rediscovery", h.loadRediscovery(ctx, p, now))
	}
	p.Activity, err = readActivity(ctx, h.store, db.ListenActivityOpts{Timezone: loc}, p.WeekStart, 100, now)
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
		// Compare each visible category in one batch, never one read per row.
		if cmp, ok := db.ComparisonRanges(p.Options.Timeframe, now); ok && comparison && !bad {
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
