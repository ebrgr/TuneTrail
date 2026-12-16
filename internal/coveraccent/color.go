// Package coveraccent derives a theme-safe accent from a cover (ISSUE-366).
//
// A cover is reduced to 40x40 pixels; near-grey, near-black and near-white pixels are
// ignored, the rest is summed by chroma into 24 hue bands of 15 degrees, and the three
// strongest bands at least 40 degrees apart become the palette, in OKLCH. For a given
// theme the palette is then moved only in lightness until it reaches the required
// WCAG contrast. Nothing here reads files or the database.
package coveraccent

import (
	"fmt"
	"math"
	"strconv"
)

// OKLCH is a colour in the OKLCH space: lightness 0..1, chroma, hue in degrees.
type OKLCH struct{ L, C, H float64 }

// rgb holds linear-light sRGB components, 0..1.
type rgb [3]float64

func toLinear(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func fromLinear(c float64) float64 {
	if c <= 0.0031308 {
		return 12.92 * c
	}
	return 1.055*math.Pow(c, 1/2.4) - 0.055
}

// oklab converts linear sRGB to OKLab (Björn Ottosson's published matrices).
func oklab(c rgb) (L, a, b float64) {
	l := math.Cbrt(0.4122214708*c[0] + 0.5363325363*c[1] + 0.0514459929*c[2])
	m := math.Cbrt(0.2119034982*c[0] + 0.6806995451*c[1] + 0.1073969566*c[2])
	s := math.Cbrt(0.0883024619*c[0] + 0.2817188376*c[1] + 0.6299787005*c[2])
	return 0.2104542553*l + 0.793617785*m - 0.0040720468*s,
		1.9779984951*l - 2.428592205*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.808675766*s
}

func linearFromOklab(L, a, b float64) rgb {
	l := math.Pow(L+0.3963377774*a+0.2158037573*b, 3)
	m := math.Pow(L-0.1055613458*a-0.0638541728*b, 3)
	s := math.Pow(L-0.0894841775*a-1.291485548*b, 3)
	return rgb{4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.707614701*s}
}

// fromSRGB converts 8-bit sRGB to OKLCH.
func fromSRGB(r, g, b uint8) OKLCH {
	L, A, B := oklab(rgb{toLinear(float64(r) / 255), toLinear(float64(g) / 255), toLinear(float64(b) / 255)})
	h := math.Atan2(B, A) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return OKLCH{L, math.Hypot(A, B), h}
}

// Hex gamut-maps the colour by lowering chroma until it fits sRGB, and returns #rrggbb.
func (o OKLCH) Hex() string {
	c := o.C
	for {
		a, b := c*math.Cos(o.H*math.Pi/180), c*math.Sin(o.H*math.Pi/180)
		lin := linearFromOklab(o.L, a, b)
		if inGamut(lin) || c <= 0 {
			return hexOf(lin)
		}
		c = max(0, c-0.004)
	}
}

func inGamut(c rgb) bool {
	for _, v := range c {
		if v < -0.0005 || v > 1.0005 {
			return false
		}
	}
	return true
}

func hexOf(c rgb) string {
	var out [3]int
	for i, v := range c {
		out[i] = int(math.Round(fromLinear(min(1, max(0, v))) * 255))
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

// parseHex reads #rrggbb into linear sRGB.
func parseHex(s string) (rgb, bool) {
	if len(s) != 7 || s[0] != '#' {
		return rgb{}, false
	}
	n, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return rgb{}, false
	}
	return rgb{toLinear(float64(n>>16&255) / 255), toLinear(float64(n>>8&255) / 255), toLinear(float64(n&255) / 255)}, true
}

func luminance(c rgb) float64 { return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2] }

// Contrast is the WCAG 2.x contrast ratio of two #rrggbb colours (1 when either is invalid).
func Contrast(a, b string) float64 {
	x, okA := parseHex(a)
	y, okB := parseHex(b)
	if !okA || !okB {
		return 1
	}
	hi, lo := luminance(x), luminance(y)
	if lo > hi {
		hi, lo = lo, hi
	}
	return (hi + 0.05) / (lo + 0.05)
}

// Mix is CSS color-mix(in oklab, a p, b) for #rrggbb colours, with p in 0..1.
func Mix(a, b string, p float64) string {
	x, _ := parseHex(a)
	y, _ := parseHex(b)
	l1, a1, b1 := oklab(x)
	l2, a2, b2 := oklab(y)
	return hexOf(linearFromOklab(l1*p+l2*(1-p), a1*p+a2*(1-p), b1*p+b2*(1-p)))
}
