package card

import (
	"image"
	"image/color"
	"strings"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

// style describes one text role of the mockup; tracking is extra space per character in px.
type style struct {
	font     string
	size     float64
	tracking float64
	color    color.RGBA
}

// maxTextRunes bounds the layout work spent on a single catalog name.
const maxTextRunes = 300

// clean composes accents (there is no text shaping) and drops control and format characters.
func clean(text string) []rune {
	out := []rune{}
	for _, r := range norm.NFC.String(strings.Join(strings.Fields(text), " ")) {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r) {
			continue
		}
		if out = append(out, r); len(out) == maxTextRunes {
			break
		}
	}
	return out
}

func px(v float64) fixed.Int26_6 { return fixed.Int26_6(v * 64) }

// walk measures a run and, when dst is set, draws it at the given baseline.
func (c *canvas) walk(runes []rune, s style, dst *image.RGBA, x, baseline int) int {
	var source *image.Uniform
	if dst != nil {
		source = image.NewUniform(s.color)
	}
	dot := fixed.P(x, baseline)
	for _, r := range runes {
		f, ok := c.faces.pick(s.font, s.size, r)
		if !ok {
			continue
		}
		if dst != nil {
			d := font.Drawer{Dst: dst, Src: source, Face: f.face, Dot: dot}
			d.DrawString(string(r))
		}
		advance, _ := f.face.GlyphAdvance(r)
		dot.X += advance + px(s.tracking)
	}
	return (dot.X - fixed.I(x)).Ceil()
}

func (c *canvas) measure(text string, s style) int { return c.walk(clean(text), s, nil, 0, 0) }

// ellipsis cuts by measured width, never by character count.
func (c *canvas) ellipsis(text string, s style, width int) string {
	runes := clean(text)
	if c.walk(runes, s, nil, 0, 0) <= width {
		return string(runes)
	}
	// Binary search the longest prefix that still fits with the ellipsis.
	low, high := 0, len(runes)
	for low < high {
		middle := (low + high + 1) / 2
		if c.measure(strings.TrimSpace(string(runes[:middle]))+"…", s) <= width {
			low = middle
		} else {
			high = middle - 1
		}
	}
	return strings.TrimSpace(string(runes[:low])) + "…"
}

func breakable(r rune) bool {
	return r == ' ' || unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana)
}

// wrap returns at most maxLines lines. It breaks at spaces and, for text without them
// (Japanese, Chinese), between characters; the last line ends in an ellipsis.
func (c *canvas) wrap(text string, s style, width, maxLines int) []string {
	runes := clean(text)
	lines := []string{}
	for len(runes) > 0 {
		if len(lines) == maxLines-1 || c.walk(runes, s, nil, 0, 0) <= width {
			return append(lines, c.ellipsis(string(runes), s, width))
		}
		cut := 1
		for cut < len(runes) && c.walk(runes[:cut+1], s, nil, 0, 0) <= width {
			cut++
		}
		// A word is not split while there is an earlier space; ideographs and
		// syllables of text written without spaces may break anywhere.
		if !breakable(runes[cut-1]) && !breakable(runes[cut]) {
			for i := cut; i > 0; i-- {
				if runes[i] == ' ' {
					cut = i
					break
				}
			}
		}
		lines = append(lines, strings.TrimSpace(string(runes[:cut])))
		runes = []rune(strings.TrimSpace(string(runes[cut:])))
	}
	return lines
}

// line draws one line inside a CSS-like box of the given height starting at top, and
// returns the width drawn.
func (c *canvas) line(text string, s style, x, top, height int) int {
	f, ok := c.faces.get(s.font, s.size)
	if !ok {
		return 0
	}
	m := f.face.Metrics()
	baseline := top + (height-(m.Ascent+m.Descent).Ceil())/2 + m.Ascent.Ceil()
	return c.walk(clean(text), s, c.img, x, baseline)
}
