package extras

import (
	"math"
	"slices"
	"strings"
)

// Tile places one country on the schematic world grid of the origins map (ISSUE-367).
// The coordinates were drawn for TuneTrail (no third-party map data): one square per
// country in its approximate position, 26 columns by 12 rows.
type Tile struct {
	Code     string
	Col, Row int
}

const (
	GridCols = 26
	GridRows = 12
)

var tiles = []Tile{
	{"CA", 2, 1}, {"IS", 9, 1}, {"NO", 11, 1}, {"SE", 12, 1}, {"FI", 13, 1}, {"EE", 14, 1}, {"LV", 15, 1}, {"RU", 16, 1},
	{"US", 2, 2}, {"IE", 9, 2}, {"GB", 10, 2}, {"DK", 11, 2}, {"PL", 12, 2}, {"LT", 13, 2}, {"UA", 14, 2}, {"BY", 15, 2}, {"KZ", 16, 2}, {"MN", 19, 2},
	{"MX", 2, 3}, {"CU", 4, 3}, {"BE", 9, 3}, {"NL", 10, 3}, {"DE", 11, 3}, {"CZ", 12, 3}, {"HU", 13, 3}, {"RO", 14, 3}, {"TR", 15, 3}, {"GE", 16, 3}, {"CN", 19, 3}, {"KR", 21, 3}, {"JP", 22, 3},
	{"GT", 2, 4}, {"CR", 3, 4}, {"PA", 4, 4}, {"PT", 9, 4}, {"FR", 10, 4}, {"CH", 11, 4}, {"AT", 12, 4}, {"RS", 13, 4}, {"GR", 14, 4}, {"IL", 15, 4}, {"IR", 16, 4}, {"PK", 17, 4}, {"IN", 18, 4}, {"TW", 20, 4},
	{"CO", 5, 5}, {"VE", 6, 5}, {"ES", 10, 5}, {"IT", 11, 5}, {"HR", 12, 5}, {"SI", 13, 5}, {"EG", 14, 5}, {"SA", 15, 5}, {"AE", 16, 5}, {"BD", 18, 5}, {"TH", 19, 5}, {"VN", 20, 5}, {"PH", 21, 5},
	{"EC", 4, 6}, {"BR", 6, 6}, {"MA", 9, 6}, {"DZ", 10, 6}, {"TN", 11, 6}, {"LY", 12, 6}, {"BG", 13, 6}, {"SD", 14, 6}, {"LK", 18, 6}, {"MY", 19, 6},
	{"PE", 4, 7}, {"BO", 5, 7}, {"NG", 10, 7}, {"ET", 13, 7}, {"KE", 15, 7}, {"SG", 19, 7}, {"ID", 20, 7},
	{"PY", 5, 8}, {"UY", 6, 8}, {"GH", 10, 8}, {"CD", 12, 8}, {"TZ", 14, 8}, {"AU", 22, 8},
	{"CL", 4, 9}, {"AR", 5, 9}, {"AO", 11, 9}, {"ZM", 12, 9}, {"MZ", 14, 9}, {"NZ", 24, 9},
	{"NA", 11, 10}, {"ZW", 12, 10}, {"MG", 14, 10}, {"ZA", 12, 11},
}

// Tiles returns the grid, one entry per mapped country.
func Tiles() []Tile { return slices.Clone(tiles) }

// Mapped reports whether a country code has a square on the grid.
func Mapped(code string) bool {
	code = strings.ToUpper(code)
	return slices.ContainsFunc(tiles, func(t Tile) bool { return t.Code == code })
}

// Intensity maps a country's plays to 0.22..1 by sqrt(plays/peak), like the heatmap.
func Intensity(plays, peak int64) float64 {
	if plays <= 0 || peak <= 0 {
		return 0
	}
	return 0.22 + 0.78*math.Sqrt(min(1, float64(plays)/float64(peak)))
}
