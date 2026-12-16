package card

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// sampleExtra returns fictional data for the ISSUE-367 cards.
func sampleExtra(kind Kind) *Extra {
	ticks := []string{"Jan 26", "", "Mar", "", "May", "", "Jul", "", "Sep", "", "Nov", ""}
	switch kind {
	case KindGenres:
		up := []float64{0.30, 0.20, 0.10, 0, 0.10, 0.20, 0.25, 0.30, 0.20, 0.10, 0.05, 0.10}
		mid := []float64{0.50, 0.45, 0.40, 0.35, 0.45, 0.50, 0.55, 0.50, 0.45, 0.40, 0.35, 0.40}
		low := []float64{0.70, 0.80, 0.90, 1, 0.90, 0.80, 0.75, 0.70, 0.80, 0.90, 0.95, 0.90}
		return &Extra{Ticks: ticks, Bands: []Band{{Color: 0, Upper: up, Lower: mid}, {Color: 1, Upper: mid, Lower: low}},
			Legend: []Item{{Name: "Brazilian", Count: "58%"}, {Name: "Rock", Count: "42%"}}, Note: "64% of the plays have a genre."}
	case KindPhases:
		return &Extra{Ticks: ticks, Note: "Longest phase: Lua de Cobre, Mar–Aug (120 plays).", Rows: []PhaseRow{
			{Name: "Lua de Cobre", Blocks: [][2]float64{{2.0 / 12, 8.0 / 12}}, Shares: []float64{0.6}},
			{Name: "Rio Sem Mapa", Blocks: [][2]float64{{0, 2.0 / 12}, {10.0 / 12, 1}}, Shares: []float64{0.3, 0.2}},
		}}
	default:
		return &Extra{Cols: 26, RowsN: 12, Tiles: []Tile{{Col: 6, Row: 6, Level: 1}, {Col: 10, Row: 2, Level: 0.4}, {Col: 2, Row: 2}},
			Legend: []Item{{Name: "Brazil", Count: "120 plays"}, {Name: "United Kingdom", Count: "40 plays"}}}
	}
}

// TestRenderExtras367 draws the three extra cards in both formats and refuses a spec
// without data, so an empty card can never be served.
func TestRenderExtras367(t *testing.T) {
	fonts := testFonts(t)
	for _, kind := range []Kind{KindGenres, KindPhases, KindCountries} {
		for _, format := range []Format{Feed, Stories} {
			spec := Spec{Kind: kind, Format: format, Palette: yuu, Kicker: "Your 2026 Rewind", Title: "Extra", Period: "2026", Extra: sampleExtra(kind)}
			var out bytes.Buffer
			if err := Render(context.Background(), &out, spec, fonts, nil); err != nil {
				t.Fatal(kind, format, err)
			}
			img, err := png.Decode(bytes.NewReader(out.Bytes()))
			if err != nil || img.Bounds().Size() != image.Pt(Width, format.Height()) {
				t.Fatal(kind, format, err)
			}
			if dir := os.Getenv("TUNETRAIL_CARD_SAMPLES"); dir != "" {
				_ = os.WriteFile(filepath.Join(dir, string(kind)+"-"+string(format)+".png"), out.Bytes(), 0o644)
			}
			spec.Extra = nil
			if err := Render(context.Background(), &bytes.Buffer{}, spec, fonts, nil); !errors.Is(err, errNoExtra) {
				t.Errorf("%s without data: %v", kind, err)
			}
		}
	}
}

// TestSeriesColor367 keeps the theme primary for the first family and distinct colours after it.
func TestSeriesColor367(t *testing.T) {
	seen := map[[3]uint8]bool{}
	for i := range 8 {
		c := SeriesColor(pearl, i)
		key := [3]uint8{c.R, c.G, c.B}
		if seen[key] {
			t.Fatalf("colour %d repeats", i)
		}
		seen[key] = true
	}
	if SeriesColor(pearl, 0) != parseHex(pearl.Primary) {
		t.Error("the largest family keeps the theme primary")
	}
}
