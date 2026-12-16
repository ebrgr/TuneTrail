package card

import (
	"context"
	"fmt"
	"image/color"
	"strings"
)

// The recut kinds (ISSUE-366): four yearly story cards and a cover collage. They share
// the header, the footer and the cover drawing of the original three models.
const (
	KindPoster  Kind = "poster"  // minutes, top artist, six totals, five albums
	KindTrack   Kind = "track"   // the most played track
	KindRecords Kind = "records" // the most played album and four more
	KindFive    Kind = "five"    // five artists with proportional bars
	KindCollage Kind = "collage" // a 3x3 to 5x5 grid of album covers
)

// RecutKinds lists the kinds of recut.go in the order of the share page.
var RecutKinds = []Kind{KindPoster, KindTrack, KindRecords, KindFive, KindCollage}

// Accent carries the cover colours of a card, already solved for the card theme.
type Accent struct{ Fill, Fill2, Fill3, Label, On string }

// Segment is one slice of the colour band: the colour of a cover and its plays.
type Segment struct {
	Color  string
	Weight int64
}

// Recut is the content of the recut kinds that Spec has no field for. Every string is
// already localized.
type Recut struct {
	Highlight     string // last part of the kicker, drawn in the label colour
	Big, BigLabel string // the large figure and its caption
	BigSub        string // the line under the caption
	Hero          Item   // top artist (poster), track, or album (records)
	Section       string // caption of the album row (poster) or of the four albums (records)
	Weights       []int64
	Band          []Segment
	Grid          int  // collage side, 3 to 5
	Labels        bool // collage: names over the covers
	ShowMinutes   bool // poster: false hides the minutes block (too few known durations)
	MinutesPrefix string
}

// withAccent swaps the theme accent entries for the cover colours.
func (p Palette) withAccent(a *Accent) Palette {
	if a == nil {
		return p
	}
	p.Primary, p.PrimaryDim, p.AccentDim = a.Fill, a.Fill2, a.Fill3
	return p
}

// label is the colour of accent text: the solved cover label, else the theme primary.
func (c *canvas) label() string {
	if c.accent != nil && c.accent.Label != "" {
		return c.accent.Label
	}
	return c.p.Primary
}

// on is the glyph colour over Primary.
func (c *canvas) on() string {
	if c.accent != nil && c.accent.On != "" {
		return c.accent.On
	}
	return c.p.Bg
}

// recut dispatches the kinds of this file.
func (c *canvas) recut(ctx context.Context, spec Spec, covers CoverFunc) error {
	r := spec.Recut
	if r == nil {
		return fmt.Errorf("unknown card %q", spec.Kind)
	}
	var err error
	switch spec.Kind {
	case KindPoster:
		err = c.poster(ctx, spec, r, covers)
	case KindTrack:
		err = c.track(ctx, spec, r, covers)
	case KindRecords:
		err = c.records(ctx, spec, r, covers)
	case KindFive:
		err = c.five(ctx, spec, r, covers)
	case KindCollage:
		err = c.collage(ctx, spec, r, covers)
	default:
		return fmt.Errorf("unknown card %q", spec.Kind)
	}
	if err != nil {
		return err
	}
	// The collage is all covers already; the band would only repeat them.
	if spec.Kind != KindCollage {
		c.band(r.Band)
	}
	return ctx.Err()
}

// bottom is the y where the band starts; content must end above it.
func (c *canvas) bottom() int { return c.img.Bounds().Dy() - margin - 72 - 56 - 20 }

// kicker draws the uppercase kicker, with its highlight in the label colour.
func (c *canvas) kicker(spec Spec, r *Recut) int {
	s := c.style(fontHead400, 36, 8, c.p.FgSecondary)
	text := strings.ToUpper(spec.Kicker)
	if r.Highlight != "" {
		text += " · "
	}
	w := c.line(c.ellipsis(text, s, column), s, margin, top, 44)
	if r.Highlight != "" {
		// Text is trimmed before drawing, so the space after the separator is added here.
		w += c.measure("a a", s) - c.measure("aa", s)
	}
	if r.Highlight != "" && w < column {
		h := s
		h.color = parseHex(c.label())
		c.line(c.ellipsis(strings.ToUpper(r.Highlight), h, column-w), h, margin+w, top, 44)
	}
	return top + 44
}

// centered draws one line centered on the canvas and returns its height.
func (c *canvas) centered(text string, s style, y, height int) int {
	text = c.ellipsis(text, s, column)
	c.line(text, s, (Width-c.measure(text, s))/2, y, height)
	return height
}

func (c *canvas) caption(text string, x, y, width int, hex string) {
	s := c.style(fontHead400, 30, 5, hex)
	c.line(c.ellipsis(strings.ToUpper(text), s, width), s, x, y, 40)
}

// band draws the cover colours of the most played albums, widths proportional to plays.
func (c *canvas) band(segments []Segment) {
	var total int64
	for _, s := range segments {
		total += max(s.Weight, 0)
	}
	if total == 0 {
		return
	}
	const gap, height = 6, 20
	room := column - gap*(len(segments)-1)
	x, y := margin, c.bottom()
	for i, s := range segments {
		w := int(float64(room) * float64(max(s.Weight, 0)) / float64(total))
		if i == len(segments)-1 {
			w = margin + column - x
		}
		w = max(w, height/2)
		if x+w > margin+column {
			w = margin + column - x
		}
		if w > 0 {
			fill(c.img, x, y, w, height, parseHex(s.Color), func(p path) { p.roundRect(0, 0, float64(w), height, height/2) })
		}
		x += w + gap
		if x >= margin+column {
			break
		}
	}
}

func (c *canvas) poster(ctx context.Context, spec Spec, r *Recut, covers CoverFunc) error {
	stories := spec.Format == Stories
	y := c.kicker(spec, r)
	if r.ShowMinutes {
		big := 270.0
		if !stories {
			big = 180
		}
		y += 40
		c.line(r.MinutesPrefix+r.Big, c.style(fontHead600, big, 0, c.p.Fg), margin-6, y, int(big))
		y += int(big) + 16
		c.caption(r.BigLabel, margin, y, column, c.p.FgSecondary)
		y += 40
		if stories {
			y += 8
			c.line(c.ellipsis(r.BigSub, c.style(fontBody, 44, 0, c.p.FgSecondary), column), c.style(fontBody, 44, 0, c.p.FgSecondary), margin, y, 56)
			y += 56
		}
	}
	// Top artist.
	size := 170
	if !stories {
		size = 120
	}
	y += 50
	if err := c.cover(ctx, covers, r.Hero.Cover, margin, y, size, 28); err != nil {
		return err
	}
	x := margin + size + 40
	room := Width - margin - x
	name := c.style(fontHead600, 78, 0, c.p.Fg)
	if !stories {
		name.size = 64
	}
	block := 40 + int(name.size) + 46
	ty := y + (size-block)/2
	c.caption(r.Hero.Label, x, ty, room, c.label())
	c.line(c.ellipsis(r.Hero.Name, name, room), name, x, ty+40, int(name.size))
	sub := c.style(fontBody, 36, 0, c.p.FgSecondary)
	c.line(c.ellipsis(r.Hero.Sub, sub, room), sub, x, ty+40+int(name.size), 46)
	y += size + 40
	fill(c.img, margin, y, column, 2, parseHex(c.p.BgTertiary), func(p path) { p.roundRect(0, 0, column, 2, 1) })
	y += 2 + 44
	// Six totals in two columns.
	value := c.style(fontHead600, 64, 0, c.p.Fg)
	label := c.style(fontHead400, 28, 4, c.p.FgSecondary)
	rowGap := 52
	if !stories {
		value.size, label.size, rowGap = 52, 24, 30
	}
	cell := (column - 40) / 2
	rowHeight := int(value.size) + 44
	for i, stat := range spec.Stats {
		sx := margin + (i%2)*(cell+40)
		sy := y + (i/2)*(rowHeight+rowGap)
		c.line(c.ellipsis(stat.Value, value, cell), value, sx, sy, int(value.size))
		c.line(c.ellipsis(strings.ToUpper(stat.Label), label, cell), label, sx, sy+int(value.size)+4, 40)
	}
	y += (len(spec.Stats)+1)/2*(rowHeight+rowGap) - rowGap
	// The album row only fits the story format.
	if !stories || len(spec.Items) == 0 {
		return nil
	}
	const gap = 24
	cover := (column - gap*4) / 5
	rowY := c.bottom() - 60 - cover
	if rowY < y+40 {
		return nil
	}
	c.caption(r.Section, margin, rowY-60, column, c.p.FgSecondary)
	for i, item := range spec.Items {
		if i == 5 {
			break
		}
		if err := c.cover(ctx, covers, item.Cover, margin+i*(cover+gap), rowY, cover, 20); err != nil {
			return err
		}
	}
	return nil
}

func (c *canvas) track(ctx context.Context, spec Spec, r *Recut, covers CoverFunc) error {
	stories := spec.Format == Stories
	y := c.kicker(spec, r)
	size, big, gap := 600, 240.0, 70
	if !stories {
		size, big, gap = 420, 150, 44
	}
	y += gap
	if err := c.cover(ctx, covers, r.Hero.Cover, (Width-size)/2, y, size, 32); err != nil {
		return err
	}
	y += size + gap
	title := c.style(fontHead600, 76, 0, c.p.Fg)
	lines := c.wrap(r.Hero.Name, title, column, 2)
	if !stories {
		title.size = 64
		lines = c.wrap(r.Hero.Name, title, column, 1)
	}
	for _, l := range lines {
		y += c.centered(l, title, y, int(title.size*1.05))
	}
	y += 14
	y += c.centered(r.Hero.Sub, c.style(fontBody, 46, 0, c.p.FgSecondary), y, 56)
	y += gap - 10
	y += c.centered(r.Big, c.style(fontHead600, big, 0, c.p.Fg), y, int(big))
	y += 14
	label := c.style(fontHead400, 30, 5, c.p.FgSecondary)
	y += c.centered(strings.ToUpper(r.BigLabel), label, y, 40)
	y += 14
	c.centered(r.BigSub, c.style(fontBody, 36, 0, c.p.FgSecondary), y, 46)
	return nil
}

func (c *canvas) records(ctx context.Context, spec Spec, r *Recut, covers CoverFunc) error {
	stories := spec.Format == Stories
	y := c.kicker(spec, r)
	size, gap := 528, 64
	if !stories {
		size, gap = 330, 36
	}
	y += gap
	if err := c.cover(ctx, covers, r.Hero.Cover, (Width-size)/2, y, size, 32); err != nil {
		return err
	}
	y += size + gap - 8
	title := c.style(fontHead600, 72, 0, c.p.Fg)
	if !stories {
		title.size = 60
	}
	y += c.centered(r.Hero.Name, title, y, int(title.size*1.05))
	y += 10
	y += c.centered(r.Hero.Sub, c.style(fontBody, 44, 0, c.p.FgSecondary), y, 54)
	y += 6
	c.centered(r.Hero.Count, c.style(fontHead500, 42, 0, c.label()), y, 52)
	if len(spec.Items) == 0 {
		return nil
	}
	const cgap = 26
	cover := (column - cgap*3) / 4
	if !stories {
		cover = 150
	}
	rowY := c.bottom() - 50 - 46 - 40 - cover
	c.caption(r.Section, margin, rowY-58, column, c.p.FgSecondary)
	cell := (column - cgap*3) / 4
	name, sub := c.style(fontBody, 34, 0, c.p.Fg), c.style(fontBody, 28, 0, c.p.FgSecondary)
	for i, item := range spec.Items {
		if i == 4 {
			break
		}
		x := margin + i*(cell+cgap)
		if err := c.cover(ctx, covers, item.Cover, x, rowY, cover, 22); err != nil {
			return err
		}
		c.line(c.ellipsis(item.Name, name, cell), name, x, rowY+cover+12, 42)
		c.line(c.ellipsis(item.Count, sub, cell), sub, x, rowY+cover+54, 38)
	}
	return nil
}

func (c *canvas) five(ctx context.Context, spec Spec, r *Recut, covers CoverFunc) error {
	stories := spec.Format == Stories
	y := c.kicker(spec, r)
	big, size, rowGap := 250.0, 130, 44
	if !stories {
		big, size, rowGap = 160, 100, 28
	}
	y += 40
	c.line(r.Big, c.style(fontHead600, big, 0, c.p.Fg), margin-4, y, int(big))
	y += int(big) + 16
	c.caption(r.BigLabel, margin, y, column, c.p.FgSecondary)
	y += 40
	if stories {
		y += 8
		sub := c.style(fontBody, 44, 0, c.p.FgSecondary)
		c.line(c.ellipsis(r.BigSub, sub, column), sub, margin, y, 56)
		y += 56
	}
	y += 60
	var top int64 = 1
	if len(r.Weights) > 0 {
		top = max(r.Weights[0], 1)
	}
	rest := mixHex(c.p.FgSecondary, c.p.Bg, 0.7)
	trackColor := mixHex(c.p.FgTertiary, c.p.Bg, 0.45)
	for i, item := range spec.Items {
		if i == 5 {
			break
		}
		if err := c.cover(ctx, covers, item.Cover, margin, y, size, 26); err != nil {
			return err
		}
		x := margin + size + 34
		room := Width - margin - x
		rank := c.style(fontHead400, 34, 0, c.p.FgTertiary)
		number := fmt.Sprintf("%02d", i+1)
		rw := c.line(number, rank, x, y+8, 60) + 20
		name := c.style(fontHead600, 56, 0, c.p.Fg)
		if !stories {
			name.size = 44
		}
		c.line(c.ellipsis(item.Name, name, room-rw), name, x+rw, y, 64)
		count := c.style(fontBody, 40, 0, c.p.FgSecondary)
		cw := c.measure(item.Count, count)
		barY := y + 64 + 18
		barW := room - cw - 24
		c.line(item.Count, count, Width-margin-cw, barY-16, 50)
		fill(c.img, x, barY, barW, 18, trackColor, func(p path) { p.roundRect(0, 0, float64(barW), 18, 9) })
		var weight int64
		if i < len(r.Weights) {
			weight = r.Weights[i]
		}
		w := max(18, int(float64(barW)*float64(max(weight, 0))/float64(top)))
		barColor := rest
		if i == 0 {
			barColor = parseHex(c.p.Primary)
		}
		fill(c.img, x, barY, min(w, barW), 18, barColor, func(p path) { p.roundRect(0, 0, float64(min(w, barW)), 18, 9) })
		y += size + rowGap
	}
	return nil
}

// collage draws an n x n grid of covers, with names over the covers when asked.
func (c *canvas) collage(ctx context.Context, spec Spec, r *Recut, covers CoverFunc) error {
	n := r.Grid
	if n < 3 || n > 5 || len(spec.Items) < n*n {
		return fmt.Errorf("collage needs %d covers, has %d", n*n, len(spec.Items))
	}
	y := c.header(spec, titleSize(spec.Format, 96, 104), 18) + 48
	side := min(column, c.img.Bounds().Dy()-margin-72-48-y)
	gap := 8
	cell := (side - gap*(n-1)) / n
	side = cell*n + gap*(n-1)
	x0 := (Width - side) / 2
	radius := map[int]int{3: 20, 4: 16, 5: 12}[n]
	fontSize := map[int]float64{3: 34, 4: 27, 5: 21}[n] * float64(cell) / float64((column-gap*(n-1))/n)
	for i := 0; i < n*n; i++ {
		item := spec.Items[i]
		x, cy := x0+(i%n)*(cell+gap), y+(i/n)*(cell+gap)
		if err := c.cover(ctx, covers, item.Cover, x, cy, cell, radius); err != nil {
			return err
		}
		if r.Labels {
			c.coverLabel(item, x, cy, cell, radius, fontSize)
		}
	}
	return nil
}

// coverLabel darkens the bottom of a cell and writes the album and artist in white, which
// keeps at least 7:1 over any artwork.
func (c *canvas) coverLabel(item Item, x, y, cell, radius int, size float64) {
	pad := int(size * 0.6)
	height := int(size*2.6) + pad*2
	top := y + cell - height
	mask := roundedMask(cell, radius)
	for py := top; py < y+cell; py++ {
		// 0 at the top of the shade to 82% black at its lower half.
		shade := min(1, float64(py-top)/float64(height)*2) * 0.82
		for px := x; px < x+cell; px++ {
			// The rounded corners of the cover stay untouched.
			a := shade * float64(mask.AlphaAt(px-x, py-y).A) / 255
			o := c.img.RGBAAt(px, py)
			c.img.SetRGBA(px, py, color.RGBA{uint8(float64(o.R) * (1 - a)), uint8(float64(o.G) * (1 - a)), uint8(float64(o.B) * (1 - a)), 255})
		}
	}
	name := style{fontHead600, size, 0, color.RGBA{255, 255, 255, 255}}
	sub := style{fontBody, size * 0.8, 0, color.RGBA{230, 230, 230, 255}}
	room := cell - pad*2
	c.line(c.ellipsis(item.Name, name, room), name, x+pad, y+cell-pad-int(size*2.3), int(size*1.25))
	c.line(c.ellipsis(item.Sub, sub, room), sub, x+pad, y+cell-pad-int(size*1.05), int(size*1.05))
}

// mixHex blends a over b (share of a), both #rrggbb.
func mixHex(a, b string, share float64) color.RGBA {
	x, y := parseHex(a), parseHex(b)
	m := func(p, q uint8) uint8 { return uint8(float64(p)*share + float64(q)*(1-share) + 0.5) }
	return color.RGBA{m(x.R, y.R), m(x.G, y.G), m(x.B, y.B), 255}
}
