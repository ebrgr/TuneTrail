package coveraccent

// Contrast floors (ISSUE-366): text in the accent colour, and fills (rules, bars, dots, logo).
const (
	TextContrast = 4.5
	FillContrast = 3.1 // 3:1 plus a margin, so rounding never lands on the limit
	// TintShare is the share of the accent mixed into the "Now playing" surface.
	TintShare = 0.14
)

// Theme holds the theme tokens the accent is solved against, as #rrggbb.
type Theme struct{ Bg, BgSecondary, Fg, FgSecondary string }

// Colors is one palette resolved for one theme.
type Colors struct {
	Fill, Fill2, Fill3 string // >= FillContrast against Bg
	Tint               string // TintShare of Fill over BgSecondary
	Text               string // >= TextContrast against Tint
	Label              string // >= TextContrast against Bg
	On                 string // Fg or Bg, whichever reads better on Fill
}

// dark reports a light-on-dark theme.
func (t Theme) dark() bool {
	bg, _ := parseHex(t.Bg)
	fg, _ := parseHex(t.Fg)
	return luminance(bg) < luminance(fg)
}

// solve moves the lightness away from the surface, keeping hue and as much chroma as
// fits sRGB, until the contrast reaches target. It returns false when it cannot.
func solve(c OKLCH, surface string, target float64, dark bool) (string, bool) {
	step := -0.01
	if dark {
		step = 0.01
	}
	for i := 0; i < 80 && c.L >= 0.15 && c.L <= 0.98; i++ {
		if hex := c.Hex(); Contrast(hex, surface) >= target {
			return hex, true
		}
		c.L += step
	}
	return "", false
}

// For resolves a palette for a theme; false means the theme keeps its own colours.
func For(p Palette, t Theme) (Colors, bool) {
	if _, ok := parseHex(t.Bg); !ok {
		return Colors{}, false
	}
	if _, ok := parseHex(t.BgSecondary); !ok {
		return Colors{}, false
	}
	dark := t.dark()
	var fills [paletteSize]string
	for i, c := range p {
		hex, ok := solve(c, t.Bg, FillContrast, dark)
		if !ok {
			return Colors{}, false
		}
		fills[i] = hex
	}
	out := Colors{Fill: fills[0], Fill2: fills[1], Fill3: fills[2], Tint: t.BgSecondary}
	// The theme's own text must stay readable on the tint; a lighter tint, then none,
	// is used for themes whose secondary text is close to the limit.
	for _, share := range []float64{TintShare, TintShare * 0.7} {
		tint := Mix(fills[0], t.BgSecondary, share)
		if Contrast(t.Fg, tint) >= TextContrast && Contrast(t.FgSecondary, tint) >= TextContrast {
			out.Tint = tint
			break
		}
	}
	var ok bool
	if out.Text, ok = solve(p[0], out.Tint, TextContrast, dark); !ok {
		return Colors{}, false
	}
	if out.Label, ok = solve(p[0], t.Bg, TextContrast, dark); !ok {
		return Colors{}, false
	}
	out.On = t.Bg
	if Contrast(t.Fg, out.Fill) > Contrast(t.Bg, out.Fill) {
		out.On = t.Fg
	}
	return out, true
}
