package webassets

import (
	"math"
	"regexp"
	"strconv"
	"testing"
)

// TestMilestoneBadgeContrast303 checks the actual bundled group colors against both pill text colors.
func TestMilestoneBadgeContrast303(t *testing.T) {
	snapshot, err := Open(t.Context(), distribution(t))
	if err != nil {
		t.Fatal(err)
	}
	css, err := snapshot.read("public/static/ui.css")
	if err != nil {
		t.Fatal(err)
	}
	groups := regexp.MustCompile(`\.milestone-([a-z]+)\s*\{\s*--milestone-light:(#[0-9a-f]{6});\s*--milestone-dark:(#[0-9a-f]{6});`).FindAllStringSubmatch(string(css), -1)
	if len(groups) != 7 {
		t.Fatalf("expected seven group palettes, got %d", len(groups))
	}
	surfaces := regexp.MustCompile(`--milestone-icon-bg:(#[0-9a-f]{6})`).FindAllStringSubmatch(string(css), -1)
	if len(surfaces) != 2 {
		t.Fatalf("expected dark and light foreground colors, got %v", surfaces)
	}
	luminance := func(hex string) float64 {
		var result float64
		for i, weight := range []float64{.2126, .7152, .0722} {
			n, err := strconv.ParseUint(hex[1+i*2:3+i*2], 16, 8)
			if err != nil {
				t.Fatal(err)
			}
			v := float64(n) / 255
			if v <= .04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+.055)/1.055, 2.4)
			}
			result += v * weight
		}
		return result
	}
	for _, g := range groups {
		// Light backgrounds use the dark group tone and light text; dark themes invert that pairing.
		for _, pair := range [][2]string{{g[2], surfaces[1][1]}, {g[3], surfaces[0][1]}} {
			a, b := luminance(pair[0]), luminance(pair[1])
			ratio := (max(a, b) + .05) / (min(a, b) + .05)
			if ratio < 4.5 {
				t.Errorf("%s background %s/text %s: %.2f:1, need 4.5:1", g[1], pair[0], pair[1], ratio)
			}
			t.Logf("%s background %s/text %s: %.2f:1", g[1], pair[0], pair[1], ratio)
		}
	}
}
