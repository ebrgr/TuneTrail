package webui

import (
	"context"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/ebrgr/TuneTrail/internal/coveraccent"
)

// TestPlayingAccent366 emits both theme sets for a coloured cover, nothing for a grey
// one or a missing one, and only colours that keep the contrast floors of coveraccent.
func TestPlayingAccent366(t *testing.T) {
	shareHandler(t, pageStore(t)) // loads the theme palettes
	plain := func(c color.RGBA) coveraccent.Palette {
		img := image.NewRGBA(image.Rect(0, 0, 64, 64))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
		}
		p, ok := coveraccent.Extract(img)
		if !ok {
			t.Fatal("no accent for", c)
		}
		return p
	}
	css := string(accentCSS(plain(color.RGBA{40, 150, 170, 255})))
	for _, theme := range accentThemes {
		for _, v := range []string{"fill", "fill-2", "text", "tint", "border"} {
			if !strings.Contains(css, "--cap-"+theme+"-"+v+":#") {
				t.Fatalf("missing %s %s: %s", theme, v, css)
			}
		}
	}
	value := func(name string) string {
		rest := css[strings.Index(css, name+":")+len(name)+1:]
		return rest[:strings.Index(rest, ";")]
	}
	for _, theme := range accentThemes {
		if c := coveraccent.Contrast(value("--cap-"+theme+"-fill"), palettes[theme]["bg"]); c < coveraccent.FillContrast {
			t.Errorf("%s fill %.2f", theme, c)
		}
		if c := coveraccent.Contrast(value("--cap-"+theme+"-text"), value("--cap-"+theme+"-tint")); c < coveraccent.TextContrast {
			t.Errorf("%s text %.2f", theme, c)
		}
	}
	if css := playingAccent(context.Background(), ""); css != "" {
		t.Fatal("no cover, no accent")
	}
	// The block renders the attribute only with an accent: the fixture covers have none.
	if body := pageRequest(shareHandler(t, shareStore(t)), "/alpha").Body.String(); strings.Contains(body, "data-accent") {
		t.Fatal("no cover colour keeps today's look")
	}
}
