package webui

import (
	"context"
	"fmt"
	"html/template"
	"strings"

	"github.com/ebrgr/TuneTrail/imagecache"
	"github.com/ebrgr/TuneTrail/internal/coveraccent"
)

// accentThemes are the themes whose "Now playing" block takes the cover colour (ISSUE-366).
// The browser chooses the theme, so the server sends one set of variables per theme and
// CSS picks the set of the active one; any other theme keeps today's look.
var accentThemes = []string{"pearl", "yuu"}

// playingAccent returns the inline custom properties of the "Now playing" block, or ""
// when the cover has no viable colour (grey art, no art, unreadable cache).
func playingAccent(ctx context.Context, cover string) template.CSS {
	p, ok := imagecache.CoverAccentURL(ctx, cover)
	if !ok {
		return ""
	}
	return accentCSS(p)
}

// accentCSS solves one cover palette for every accent theme; "" if any theme fails.
func accentCSS(p coveraccent.Palette) template.CSS {
	var b strings.Builder
	for _, name := range accentThemes {
		t := palettes[name]
		c, ok := coveraccent.For(p, themeTokens(t))
		if !ok {
			return ""
		}
		border := coveraccent.Mix(c.Fill, t["bgTertiary"], 0.38)
		// Every value is a #rrggbb produced by coveraccent, never text from the catalog.
		fmt.Fprintf(&b, "--cap-%[1]s-fill:%[2]s;--cap-%[1]s-fill-2:%[3]s;--cap-%[1]s-text:%[4]s;--cap-%[1]s-tint:%[5]s;--cap-%[1]s-border:%[6]s;",
			name, c.Fill, c.Fill2, c.Text, c.Tint, border)
	}
	return template.CSS(b.String())
}

// themeTokens picks the tokens the accent is solved against.
func themeTokens(t Palette) coveraccent.Theme {
	return coveraccent.Theme{Bg: t["bg"], BgSecondary: t["bgSecondary"], Fg: t["fg"], FgSecondary: t["fgSecondary"]}
}
