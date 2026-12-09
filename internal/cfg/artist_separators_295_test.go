package cfg

import (
	"slices"
	"testing"
)

func TestParseArtistSeparators295(t *testing.T) {
	def := []string{`\s+·\s+`}
	for _, tc := range []struct {
		raw     string
		want    []string
		notices int
	}{
		{"", def, 0},
		{`\s*//\s*;;\s+·\s+`, []string{`\s*//\s*`, `\s+·\s+`}, 0},
		{"(", def, 2}, // ignored pattern + default in use
		{"a*", def, 2},
		{";;", def, 3},
		{" / ;;", []string{" / "}, 1},
		{`x*;; & ;;(;; \+ `, []string{" & ", ` \+ `}, 2},
	} {
		separators, notices := parseArtistSeparators(tc.raw)
		var got []string
		for _, s := range separators {
			got = append(got, s.String())
		}
		if !slices.Equal(got, tc.want) || len(notices) != tc.notices {
			t.Errorf("%q: got %q with notices %q", tc.raw, got, notices)
		}
	}
}

// An invalid value must not fail configuration loading.
func TestLoadConfigInvalidArtistSeparators295(t *testing.T) {
	c, err := loadConfig(func(k string) string {
		if k == ARTIST_SEPARATORS_ENV {
			return "("
		}
		return ""
	}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.artistSeparators) != 1 || c.artistSeparators[0] != defaultArtistSeparator || len(c.notices) == 0 {
		t.Fatalf("separators %v, notices %q", c.artistSeparators, c.notices)
	}
}
