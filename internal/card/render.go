// Package card renders the social cards of the rewind (ISSUE-099): PNG images drawn on
// the server with the theme tokens, following the layout approved in ISSUE-098.
package card

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"strings"

	"github.com/disintegration/imaging"
	"github.com/google/uuid"
)

// Kind selects one of the three approved models.
type Kind string

const (
	KindTop5   Kind = "top5"   // top tracks of the month
	KindMonth  Kind = "month"  // most played artist, album and track of the month
	KindAnnual Kind = "annual" // annual rewind
	// ISSUE-367: the "Extras" cards of the Rewind share page.
	KindGenres    Kind = "genres"    // genre flow (streamgraph of genre families by month)
	KindPhases    Kind = "phases"    // phases of obsession (artist focus runs)
	KindCountries Kind = "countries" // origins (tile map of artist countries)
)

// Format is the canvas size of a card.
type Format string

const (
	Feed    Format = "feed"
	Stories Format = "stories"
)

// Width is shared by both formats.
const Width = 1080

// Height returns the canvas height of the format.
func (f Format) Height() int {
	if f == Stories {
		return 1920
	}
	return 1350
}

// Palette carries the theme tokens (assets/themes/palettes.json) used by the cards, as "#rrggbb".
type Palette struct {
	Bg, BgTertiary, Fg, FgSecondary, FgTertiary, Primary, PrimaryDim, AccentDim string
}

// PaletteFrom reads the tokens from a theme of the catalog.
func PaletteFrom(theme map[string]string) Palette {
	return Palette{theme["bg"], theme["bgTertiary"], theme["fg"], theme["fgSecondary"], theme["fgTertiary"], theme["primary"], theme["primaryDim"], theme["accentDim"]}
}

// Item is one ranked entry. Name, Sub and Label are already localized.
type Item struct {
	Label, Name, Sub, Count string
	Cover                   uuid.UUID
}

// Stat is one figure of the annual card.
type Stat struct{ Value, Label string }

// Spec holds everything a card shows. What is not here cannot appear in the image:
// the profile name stays empty unless the visitor asked for it.
type Spec struct {
	Kind       Kind
	Format     Format
	Palette    Palette
	Kicker     string
	Title      string
	InProgress bool // draws the partial clock after the title
	Period     string
	Profile    string
	Items      []Item // top5: up to five tracks; month and annual: artist, album, track
	Stats      []Stat // annual only
	// Accent, when set, replaces the theme glows, rule and logo with the cover colours (ISSUE-366).
	Accent *Accent
	// Recut holds the extra content of the recut and collage kinds (recut.go).
	Recut *Recut
	Extra *Extra // genres, phases and countries only (ISSUE-367)
}

// CoverFunc returns the decoded cover of an item, or nil when there is none locally.
type CoverFunc func(ctx context.Context, id uuid.UUID, size int) (image.Image, error)

type canvas struct {
	img   *image.RGBA
	faces *faces
	p     Palette
	// accent is the cover accent of the card, nil for the theme colours (ISSUE-366).
	accent *Accent
}

func (c *canvas) style(font string, size, tracking float64, hex string) style {
	return style{font, size, tracking, parseHex(hex)}
}

// Render writes the PNG of one card. It checks the context between the costly steps.
func Render(ctx context.Context, w io.Writer, spec Spec, fonts *Fonts, covers CoverFunc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	height := spec.Format.Height()
	// ISSUE-366: a cover accent only swaps palette entries; layouts stay the same.
	palette := spec.Palette.withAccent(spec.Accent)
	c := &canvas{img: Background(palette, Width, height), faces: &faces{fonts: fonts, open: map[faceKey]face{}}, p: palette, accent: spec.Accent}
	defer c.faces.close()
	var err error
	switch spec.Kind {
	case KindTop5:
		err = c.top5(ctx, spec, covers)
	case KindMonth:
		err = c.month(ctx, spec, covers)
	case KindAnnual:
		err = c.annual(ctx, spec, covers)
	case KindGenres:
		err = c.genres(spec)
	case KindPhases:
		err = c.phases(spec)
	case KindCountries:
		err = c.countries(spec)
	default:
		// ISSUE-366: the recut and collage kinds live in recut.go.
		err = c.recut(ctx, spec, covers)
	}
	if err != nil {
		return err
	}
	c.footer(spec)
	if c.faces.err != nil {
		return c.faces.err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return png.Encode(w, c.img)
}

// Layout constants of the 1080 px mockup: side margin and top padding.
const (
	margin = 80
	top    = 96
	column = Width - 2*margin
)

// header draws kicker, title and accent rule, and returns the y below the rule.
func (c *canvas) header(spec Spec, titleSize float64, titleGap int) int {
	y := top
	// A long kicker shrinks instead of being cut.
	kicker := strings.ToUpper(spec.Kicker)
	s := c.style(fontHead400, 36, 8, c.p.FgSecondary)
	for s.size > 24 && c.measure(kicker, s) > column {
		s.size -= 2
		s.tracking -= 0.5
	}
	c.line(c.ellipsis(kicker, s, column), s, margin, y, 44)
	y += 44 + titleGap
	title := c.style(fontHead600, titleSize, 0, c.p.Fg)
	height := int(titleSize * 1.04)
	// ISSUE-367: the extra cards wrap a long title on two lines instead of cutting it.
	if spec.Extra != nil && c.measure(spec.Title, title) > column {
		lines := c.wrap(spec.Title, title, column, 2)
		for _, line := range lines[:len(lines)-1] {
			c.line(line, title, margin, y, height)
			y += height
		}
		spec.Title = lines[len(lines)-1]
	}
	width := c.line(c.ellipsis(spec.Title, title, column-int(titleSize*0.7)), title, margin, y, height)
	if spec.InProgress {
		size := int(titleSize * 0.42)
		clock(c.img, margin+width+int(titleSize*0.18), y+(height-size)/2-int(titleSize*0.08), size, parseHex(c.p.Primary))
	}
	y += height + 40
	fill(c.img, margin, y, 128, 8, parseHex(c.p.Primary), func(p path) { p.roundRect(0, 0, 128, 8, 4) })
	return y + 8
}

// footer draws the brand, the period and, only when asked for, the profile name.
func (c *canvas) footer(spec Spec) {
	y := c.img.Bounds().Dy() - margin - 72
	fill(c.img, margin, y, 72, 72, parseHex(c.p.Primary), func(p path) { p.roundRect(0, 0, 72, 72, 18) })
	note(c.img, margin+16, y+16, 40, parseHex(c.on()))
	brand := c.style(fontHead500, 44, 1, c.p.Fg)
	used := c.line("TuneTrail", brand, margin+92, y, 72)
	room := column - 92 - used - 40
	period := c.style(fontBody, 36, 0, c.p.FgSecondary)
	text := c.ellipsis(spec.Period, period, room)
	if spec.Profile == "" {
		c.line(text, period, Width-margin-c.measure(text, period), y, 72)
		return
	}
	c.line(text, period, Width-margin-c.measure(text, period), y-8, 46)
	name := c.style(fontBody, 32, 0, c.p.FgSecondary)
	profile := c.ellipsis(spec.Profile, name, room)
	c.line(profile, name, Width-margin-c.measure(profile, name), y+38, 42)
}

// roundedMask is the anti-aliased alpha of a rounded square, used to clip covers.
func roundedMask(size, radius int) *image.Alpha {
	mask := image.NewAlpha(image.Rect(0, 0, size, size))
	r := float64(radius)
	for y := range size {
		for x := range size {
			// Distance beyond the straight part of the edges, zero away from the corners.
			dx := max(r-float64(x)-0.5, float64(x)+0.5-float64(size)+r, 0)
			dy := max(r-float64(y)-0.5, float64(y)+0.5-float64(size)+r, 0)
			alpha := 1.0
			if dx > 0 && dy > 0 {
				alpha = max(0, min(1, r-math.Hypot(dx, dy)+0.5))
			}
			mask.SetAlpha(x, y, color.Alpha{uint8(alpha*255 + 0.5)})
		}
	}
	return mask
}

// cover draws a rounded square cover, or the server placeholder when there is none.
func (c *canvas) cover(ctx context.Context, covers CoverFunc, id uuid.UUID, x, y, size, radius int) error {
	var source image.Image
	if covers != nil && id != uuid.Nil {
		var err error
		if source, err = covers(ctx, id, size); err != nil {
			return err
		}
	}
	rect := image.Rect(x, y, x+size, y+size)
	if source == nil {
		fill(c.img, x, y, size, size, parseHex(c.p.BgTertiary), func(p path) { p.roundRect(0, 0, float64(size), float64(size), float64(radius)) })
		glyph := size * 2 / 5
		note(c.img, x+(size-glyph)/2, y+(size-glyph)/2, glyph, parseHex(c.p.FgTertiary))
		return ctx.Err()
	}
	scaled := imaging.Fill(source, size, size, imaging.Center, imaging.Lanczos)
	draw.DrawMask(c.img, rect, scaled, image.Point{}, roundedMask(size, radius), image.Point{}, draw.Over)
	return ctx.Err()
}

func (c *canvas) top5(ctx context.Context, spec Spec, covers CoverFunc) error {
	y := c.header(spec, titleSize(spec.Format, 96, 104), 18) + 44
	size, gap := 136, 28
	if spec.Format == Stories {
		size, gap = 216, 36
	}
	for i, item := range spec.Items {
		if i == 5 {
			break
		}
		mid := y + size/2
		rank := c.style(fontHead500, 56, 0, c.p.FgTertiary)
		number := fmt.Sprint(i + 1)
		c.line(number, rank, margin+64-c.measure(number, rank), mid-36, 72)
		if err := c.cover(ctx, covers, item.Cover, margin+92, y, size, 24); err != nil {
			return err
		}
		count := c.style(fontBody, 32, 0, c.p.FgSecondary)
		countWidth := c.measure(item.Count, count)
		c.line(item.Count, count, Width-margin-countWidth, mid-22, 44)
		x := margin + 92 + size + 28
		room := Width - margin - countWidth - 28 - x
		name, sub := c.style(fontBody, 44, 0, c.p.Fg), c.style(fontBody, 32, 0, c.p.FgSecondary)
		c.line(c.ellipsis(item.Name, name, room), name, x, mid-50, 54)
		c.line(c.ellipsis(item.Sub, sub, room), sub, x, mid+4, 46)
		y += size + gap
	}
	return nil
}

// month fills the canvas with three equal blocks: artist, album and track.
func (c *canvas) month(ctx context.Context, spec Spec, covers CoverFunc) error {
	start := c.header(spec, titleSize(spec.Format, 96, 104), 18) + 40
	end := c.img.Bounds().Dy() - margin - 130
	size, nameSize := 240, 68.0
	if spec.Format == Stories {
		size, nameSize = 380, 76
	}
	items := spec.Items
	if len(items) > 3 {
		items = items[:3]
	}
	// CSS space-evenly: the free space is split between and around the blocks.
	space := (end - start - len(items)*size) / (len(items) + 1)
	y := start + space
	for _, item := range items {
		if err := c.cover(ctx, covers, item.Cover, margin, y, size, 32); err != nil {
			return err
		}
		x := margin + size + 48
		room := Width - margin - x
		label := c.style(fontHead400, 32, 6, c.label())
		name := c.style(fontHead600, nameSize, 0, c.p.Fg)
		sub := c.style(fontBody, 32, 0, c.p.FgSecondary)
		lines := c.wrap(item.Name, name, room, 2)
		lineHeight := int(nameSize * 1.08)
		textY := y + (size-(42+len(lines)*lineHeight+52))/2
		c.line(c.ellipsis(strings.ToUpper(item.Label), label, room), label, x, textY, 42)
		textY += 42
		for _, line := range lines {
			c.line(line, name, x, textY, lineHeight)
			textY += lineHeight
		}
		c.line(c.ellipsis(item.Sub, sub, room), sub, x, textY+8, 44)
		y += size + space
	}
	return nil
}

func (c *canvas) annual(ctx context.Context, spec Spec, covers CoverFunc) error {
	y := c.header(spec, titleSize(spec.Format, 160, 200), 8)
	valueSize, labelSize, rowGap, statsGap, coverSize, winnerGap := 64.0, 24.0, 32, 40, 112, 16
	if spec.Format == Stories {
		valueSize, labelSize, rowGap, statsGap, coverSize, winnerGap = 96, 28, 56, 56, 160, 24
	}
	y += statsGap
	value := c.style(fontHead600, valueSize, 0, c.p.Fg)
	label := c.style(fontHead400, labelSize, labelSize*0.14, c.p.FgSecondary)
	cell := (column - 32) / 2
	rowHeight := int(valueSize) + int(labelSize*1.4)
	for i, stat := range spec.Stats {
		x := margin + (i%2)*(cell+32)
		rowY := y + (i/2)*(rowHeight+rowGap)
		c.line(c.ellipsis(stat.Value, value, cell), value, x, rowY, int(valueSize))
		c.line(c.ellipsis(strings.ToUpper(stat.Label), label, cell), label, x, rowY+int(valueSize), int(labelSize*1.4))
	}
	rows := (len(spec.Stats) + 1) / 2
	y += rows*(rowHeight+rowGap) - rowGap + statsGap - 8
	for i, item := range spec.Items {
		if i == 3 {
			break
		}
		if err := c.cover(ctx, covers, item.Cover, margin, y, coverSize, 20); err != nil {
			return err
		}
		x := margin + coverSize + 24
		room := Width - margin - x
		name, sub := c.style(fontBody, 44, 0, c.p.Fg), c.style(fontBody, 28, 0, c.p.FgSecondary)
		mid := y + coverSize/2
		c.line(c.ellipsis(item.Name, name, room), name, x, mid-48, 52)
		c.line(c.ellipsis(item.Sub, sub, room), sub, x, mid+6, 40)
		y += coverSize + winnerGap
	}
	return nil
}

func titleSize(f Format, feed, stories float64) float64 {
	if f == Stories {
		return stories
	}
	return feed
}
