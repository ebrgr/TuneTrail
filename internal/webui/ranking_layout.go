package webui

import "strings"

// RankingTabs keeps calendar, timezone and grouping choices while resetting pagination.
// Only entity filters supported by the destination survive a category change.
func (p LivePage) RankingTabs() []TrackGroupLink {
	var links []TrackGroupLink
	for _, kind := range []string{"artists", "albums", "tracks", "genres", "decades", "countries"} {
		q := cloneQuery(p.Params)
		q.Del("page")
		q.Del("track_id")
		if kind != "tracks" {
			q.Del("album_id")
		}
		if kind != "tracks" && kind != "albums" {
			q.Del("artist_id")
		}
		if kind != "tracks" {
			q.Del("group_by")
		}
		links = append(links, TrackGroupLink{Link: Link{
			Label: translated(p.Locale, "ui."+kind, strings.ToUpper(kind[:1])+kind[1:]),
			URL:   queryURL("/"+p.Profile.Slug+"/chart/top/"+kind, q),
		}, Current: p.Section == "chart/top/"+kind})
	}
	return links
}

// RankingFiltersOpen exposes active detailed filters without adding browser state.
func (p LivePage) RankingFiltersOpen() bool {
	tf := p.Options.Timeframe
	return tf.Year != 0 || tf.Month != 0 || tf.Week != 0 ||
		p.Params.Get("limit") != "" || p.Params.Get("artist_id") != "" ||
		p.Params.Get("album_id") != "" || p.Params.Get("track_id") != ""
}
