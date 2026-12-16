package webui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ebrgr/TuneTrail/internal/card"
	"github.com/ebrgr/TuneTrail/internal/i18n"
	"github.com/ebrgr/TuneTrail/internal/imageurl"
	"github.com/ebrgr/TuneTrail/internal/logger"
	"github.com/ebrgr/TuneTrail/internal/models"
	"github.com/ebrgr/TuneTrail/internal/summary"
	"github.com/ebrgr/TuneTrail/internal/webquery"
)

// Social cards of the rewind (ISSUE-099). Both routes run after the profile read
// authorization of ServeHTTP, so a visitor who cannot read the profile gets 404.

// minCardPlays is the history a period needs before it has a card (ISSUE-098).
const minCardPlays = 5

var errTooFewPlays = errors.New("not enough plays for a card")

type SharePage struct {
	Title, Action string
	Fields        url.Values // the selection kept when the name checkbox is submitted
	ShowName      bool
	Formats       []RewindChoice
	Sets          []RewindChoice // ISSUE-366: the original cards or the recut set
	Cards         []ShareCard
}

// ShareCard is one preview; both URLs are empty when the period has too little history.
type ShareCard struct {
	Title, ImageURL, DownloadURL string
	Height                       int
	// Alt repeats the data of the image (ISSUE-366).
	Alt string
}

type cardRequest struct {
	selection webquery.RewindSelection
	at        time.Time
	format    card.Format
	theme     string // empty: the server default
	showName  bool
	kind      card.Kind
	download  bool
	recut     bool // share page only: show the recut set (ISSUE-366)
}

// parseCardRequest validates the share and image parameters and delegates the period
// to the rewind rules. "at" freezes the clock, so that the preview of a period still
// in progress and its download are computed over the same listens.
func parseCardRequest(r *http.Request, now time.Time, image bool) (cardRequest, error) {
	c := cardRequest{at: now.Truncate(time.Second), format: card.Feed}
	period := url.Values{}
	invalid := func(key string) (cardRequest, error) { return cardRequest{}, fmt.Errorf("invalid %s", key) }
	for key, values := range r.URL.Query() {
		if len(values) != 1 || values[0] == "" {
			return invalid(key)
		}
		value := values[0]
		switch key {
		case "year", "month", "show_time", "tz":
			period.Set(key, value)
		case "format":
			c.format = card.Format(value)
			if c.format != card.Feed && c.format != card.Stories {
				return invalid(key)
			}
		case "theme":
			// A custom or retired browser theme falls back to the server theme.
			if slices.Contains(themeNames, value) {
				c.theme = value
			}
		case "name":
			if value != "1" {
				return invalid(key)
			}
			c.showName = true
		case "at":
			seconds, err := strconv.ParseInt(value, 10, 64)
			if err != nil || !image || seconds <= 0 || seconds > now.Unix() {
				return invalid(key)
			}
			c.at = time.Unix(seconds, 0)
		case "card":
			c.kind = card.Kind(value)
			if !image || !knownKind(c.kind) {
				return invalid(key)
			}
		case "set":
			if image || value != "recut" {
				return invalid(key)
			}
			c.recut = true
		case "download":
			if !image || value != "1" {
				return invalid(key)
			}
			c.download = true
		default:
			return invalid(key)
		}
	}
	if image && c.kind == "" {
		return invalid("card")
	}
	clone := r.Clone(r.Context())
	clone.URL.RawQuery = period.Encode()
	selection, err := webquery.Rewind(clone, c.at)
	if err != nil {
		return cardRequest{}, err
	}
	// The monthly models belong to a month; the annual one ignores it.
	if image && monthlyKind(c.kind) && selection.Month == 0 {
		return invalid("month")
	}
	c.at = c.at.In(selection.Timeframe.Timezone)
	c.selection = selection
	// ISSUE-366: yearly kinds (the annual model and the recut cards) drop the month.
	return forKind(c, c.kind), nil
}

// periodStats reads the summary of the selected month, or of the whole year.
func (h *Pages) periodStats(ctx context.Context, profile int, c cardRequest, month int) (*summary.Summary, error) {
	tf := c.selection.Timeframe
	tf.Month = month
	stats, err := summary.GenerateSummary(ctx, h.store, int32(profile), tf, "", c.at)
	if err != nil {
		return nil, err
	}
	if stats.Plays < minCardPlays {
		return nil, errTooFewPlays
	}
	return stats, nil
}

// serveShare lists the previews of a period: both monthly models and the year of the
// month, or only the annual model when a year is selected.
func (h *Pages) serveShare(w http.ResponseWriter, r *http.Request, p LivePage) {
	c, err := parseCardRequest(r, h.options.Now(), false)
	if err != nil {
		h.fail(w, r, p, http.StatusBadRequest)
		return
	}
	base := "/" + p.Profile.Slug + "/rewind"
	selection := c.selection
	// Presentation choices travel in plain links, so nothing needs JavaScript.
	query := cloneQuery(selection.Query)
	if c.format != card.Feed {
		query.Set("format", string(c.format))
	}
	if c.theme != "" {
		query.Set("theme", c.theme)
	}
	if c.showName {
		query.Set("name", "1")
	}
	if c.recut {
		query.Set("set", "recut")
	}
	page := &SharePage{Title: translated(p.Locale, "card.share", "Share"), Action: base + "/share", Fields: cloneQuery(query), ShowName: c.showName}
	for _, format := range []struct {
		value      card.Format
		key, label string
	}{{card.Feed, "card.feed", "Feed 1080×1350"}, {card.Stories, "card.stories", "Stories 1080×1920"}} {
		q := cloneQuery(query)
		q.Del("format")
		if format.value != card.Feed {
			q.Set("format", string(format.value))
		}
		page.Formats = append(page.Formats, RewindChoice{Label: translated(p.Locale, format.key, format.label), URL: queryURL(base+"/share", q), Current: c.format == format.value})
	}
	page.Fields.Del("name")
	page.Sets = shareSets(p, base, query, c.recut)

	models := []struct {
		kind       card.Kind
		month      int
		key, title string
	}{{card.KindAnnual, 0, "card.annual", "Annual rewind"}}
	if selection.Month > 0 {
		models = append(models[:0],
			struct {
				kind       card.Kind
				month      int
				key, title string
			}{card.KindTop5, selection.Month, "card.top5", "Top 5 of the month"},
			struct {
				kind       card.Kind
				month      int
				key, title string
			}{card.KindMonth, selection.Month, "card.month", "Most played in the month"},
			models[0])
	}
	if c.recut {
		models = recutModels(selection.Month)
	}
	// One count per distinct period decides which cards exist.
	enough := map[int]bool{}
	for _, model := range models {
		ok, known := enough[model.month]
		if !known {
			_, err := h.periodStats(r.Context(), p.Profile.ID, c, model.month)
			if err != nil && !errors.Is(err, errTooFewPlays) {
				logger.FromContext(r.Context()).Err(err).Msg("HTML share summary failed")
				h.fail(w, r, p, http.StatusInternalServerError)
				return
			}
			ok = err == nil
			enough[model.month] = ok
		}
		item := ShareCard{Title: translated(p.Locale, model.key, model.title), Height: c.format.Height()}
		// ISSUE-366: the card is built once here for its availability and its text alternative.
		if ok {
			spec, err := h.buildCard(r.Context(), p, forKind(c, model.kind))
			switch {
			case errors.Is(err, errTooFewPlays):
				ok = false
			case err != nil:
				logger.FromContext(r.Context()).Err(err).Msg("HTML share card failed")
				ok = false
			default:
				item.Alt = cardAlt(spec)
			}
		}
		if ok {
			q := cloneQuery(query)
			q.Del("show_time")
			q.Del("set")
			q.Set("card", string(model.kind))
			q.Set("at", strconv.FormatInt(c.at.Unix(), 10))
			if yearlyKind(model.kind) {
				q.Del("month")
			}
			item.ImageURL = queryURL(base+"/card.png", q)
			q.Set("download", "1")
			item.DownloadURL = queryURL(base+"/card.png", q)
		}
		page.Cards = append(page.Cards, item)
	}
	p.Share, p.Title, p.Section = page, page.Title, "rewind"
	p.Timezone, p.Params = selection.Timeframe.Timezone.String(), selection.Query
	h.render(w, r, p)
}

// serveCard renders one PNG under the admission, time and size limits of the gate.
func (h *Pages) serveCard(w http.ResponseWriter, r *http.Request, p LivePage) {
	c, err := parseCardRequest(r, h.options.Now(), true)
	if err != nil {
		http.Error(w, translated(p.Locale, "error.bad_request", "Bad Request"), http.StatusBadRequest)
		return
	}
	data, err := h.cards.Do(r.Context(), func(ctx context.Context, out io.Writer) error {
		spec, err := h.buildCard(ctx, p, c)
		if err != nil {
			return err
		}
		return card.Render(ctx, out, spec, h.fonts, card.CachedCover)
	})
	switch {
	case err == nil:
	case errors.Is(err, errTooFewPlays):
		http.Error(w, translated(p.Locale, "card.not_enough", "Not enough plays in this period to create a card."), http.StatusNotFound)
		return
	default:
		logger.FromContext(r.Context()).Err(err).Msg("social card failed")
		// Busy, timeout and any other failure are retryable by reloading.
		w.Header().Set("Retry-After", "5")
		http.Error(w, translated(p.Locale, "card.busy", "The image could not be generated now. Try again."), http.StatusServiceUnavailable)
		return
	}
	disposition := "inline"
	if c.download {
		disposition = "attachment"
	}
	name := fmt.Sprintf("tunetrail-%s-%d", c.kind, c.selection.Year)
	if c.selection.Month > 0 {
		name += fmt.Sprintf("-%02d", c.selection.Month)
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s-%s.png"`, disposition, name, c.format))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Cookie")
	_, _ = w.Write(data)
}

// cardSpec resolves every localized string of one card.
func (h *Pages) cardSpec(p LivePage, c cardRequest, stats *summary.Summary) card.Spec {
	locale := p.Locale
	theme := c.theme
	if theme == "" {
		theme = h.options.DefaultTheme
	}
	spec := card.Spec{Kind: c.kind, Format: c.format, Palette: card.PaletteFrom(palettes[theme])}
	if c.showName {
		spec.Profile = p.Profile.Name
	}
	year := strconv.Itoa(c.selection.Year)
	period := year
	if c.selection.Month > 0 {
		period = locale.Month(time.Month(c.selection.Month), false) + " " + year
	}
	spec.Period = period
	if c.selection.InProgress {
		spec.Period = formatted(locale, "card.until", "Through {{.Month}} {{.Day}}, {{.Year}}",
			map[string]any{"Day": c.at.Day(), "Month": locale.Month(c.at.Month(), false), "Year": c.at.Year()})
	}
	switch c.kind {
	case card.KindTop5:
		spec.Kicker = formatted(locale, "rewind.title", "Your {{.Period}} Rewind", map[string]any{"Period": period})
		spec.Title = fmt.Sprintf("Top %d", len(stats.TopTracks))
		for _, entry := range stats.TopTracks {
			track := entry.Item
			spec.Items = append(spec.Items, card.Item{Name: track.Title, Sub: artistNames(track.Artists),
				Count: playCount(locale, track.ListenCount), Cover: imageurl.ID(track.Image)})
		}
	case card.KindMonth:
		spec.Kicker = capitalizeFirst(period)
		spec.Title = translated(locale, "card.most_played", "Most played")
		spec.Items = leaders(locale, stats)
	case card.KindAnnual:
		spec.Kicker = translated(locale, "card.your_rewind", "Your Rewind")
		spec.Title, spec.InProgress = year, c.selection.InProgress
		spec.Items = leaders(locale, stats)
		average := locale.Decimal(float64(stats.AvgPlaysPerDay))
		for _, stat := range []struct {
			key   string
			value int
		}{{"unit.minutes", stats.MinutesListened}, {"unit.plays", stats.Plays}, {"unit.artists", stats.UniqueArtists},
			{"unit.albums", stats.UniqueAlbums}, {"unit.tracks", stats.UniqueTracks}} {
			spec.Stats = append(spec.Stats, card.Stat{Value: locale.Number(stat.value), Label: unitName(locale, stat.key, stat.value)})
		}
		spec.Stats = append(spec.Stats, card.Stat{Value: average, Label: translated(locale, "ui.plays_day", "Plays / day")})
	}
	return spec
}

// leaders returns the artist, album and track at the top of the period, when present.
func leaders(locale *i18n.View, stats *summary.Summary) []card.Item {
	items := []card.Item{}
	add := func(label, name string, plays, seconds int64, image models.ImageList) {
		sub := playCount(locale, plays) + " · " + formatted(locale, "card.minutes", "{{.Count}} min", map[string]any{"Count": locale.Number(seconds / 60)})
		items = append(items, card.Item{Label: label, Name: name, Sub: sub, Cover: imageurl.ID(image)})
	}
	if len(stats.TopArtists) > 0 {
		a := stats.TopArtists[0].Item
		add(translated(locale, "card.artist", "Artist"), a.Name, a.ListenCount, a.TimeListened, a.Image)
	}
	if len(stats.TopAlbums) > 0 {
		a := stats.TopAlbums[0].Item
		add(translated(locale, "card.album", "Album"), a.Title, a.ListenCount, a.TimeListened, a.Image)
	}
	if len(stats.TopTracks) > 0 {
		t := stats.TopTracks[0].Item
		add(translated(locale, "card.track", "Track"), t.Title, t.ListenCount, t.TimeListened, t.Image)
	}
	return items
}

func artistNames(artists []models.SimpleArtist) string {
	names := make([]string, 0, len(artists))
	for _, artist := range artists {
		names = append(names, artist.Name)
	}
	return strings.Join(names, ", ")
}

// formatted fills a catalog message, or the English fallback when there is no catalog.
func formatted(locale *i18n.View, key, fallback string, data map[string]any) string {
	if locale != nil {
		if text := locale.Format(key, data, nil); text != key {
			return text
		}
	}
	for name, value := range data {
		fallback = strings.ReplaceAll(fallback, "{{."+name+"}}", fmt.Sprint(value))
	}
	return fallback
}

func playCount(locale *i18n.View, count int64) string {
	if locale != nil {
		if text := locale.Quantity("quantity.plays", count); text != "quantity.plays" {
			return text
		}
	}
	return fmt.Sprintf("%d plays", count)
}

// unitName follows the plural rule of the rewind statistics, without the number.
func unitName(locale *i18n.View, key string, count int) string {
	plural := count
	if count == 0 {
		plural = 2
	}
	if locale != nil {
		if text := locale.Format(key, nil, plural); text != key {
			return text
		}
	}
	return strings.TrimPrefix(key, "unit.")
}
