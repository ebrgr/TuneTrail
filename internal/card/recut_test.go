package card

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

// demoCover draws a fictional two-colour gradient per ID, as cmd/demo-covers does.
func demoCover(_ context.Context, id uuid.UUID, size int) (image.Image, error) {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	a := color.RGBA{60 + id[15]*37%150, 60 + id[14]*53%150, 60 + id[13]*71%150, 255}
	b := color.RGBA{60 + id[15]*91%150, 60 + id[14]*17%150, 60 + id[13]*29%150, 255}
	for y := range size {
		for x := range size {
			t := float64(x+y) / float64(2*size)
			m := func(p, q uint8) uint8 { return uint8(float64(p)*(1-t) + float64(q)*t) }
			img.SetRGBA(x, y, color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 255})
		}
	}
	return img, nil
}

func recutID(n int) uuid.UUID { return uuid.UUID{13: byte(n * 7), 14: byte(n * 3), 15: byte(n)} }

// recutSample uses the fictional data of `make demo` (profile "ana", 2026).
func recutSample(kind Kind, format Format, palette Palette, accent bool) Spec {
	spec := Spec{Kind: kind, Format: format, Palette: palette, Period: "2026", Kicker: "TuneTrail · 2026"}
	r := &Recut{}
	for i, w := range []int64{105, 79, 77, 70, 66, 63, 62, 60, 60, 56} {
		r.Band = append(r.Band, Segment{Color: []string{"#5a9a5a", "#ad6a8a", "#3f9a8a", "#6a82b8", "#3a9aa0"}[i%5], Weight: w})
	}
	albums := []string{"Janela Verão", "Cinza Atlas", "Sereno Cobre", "Faísca Maré", "Cinza Carrossel", "Faísca Cinza", "Meridiano Meridiano", "Horizonte Verão", "Atlas Cinza", "Atlas Meridiano", "Horizonte Aquário", "Horizonte Vidro", "Cinza Pêndulo", "Pêndulo Pêndulo", "Maré Faísca", "Brasa Neblina"}
	artists := []string{"Violeta Sintética", "Marta Quasar", "Neon Jabuticaba", "Fábrica de Nuvens", "Aurora Paralela"}
	switch kind {
	case KindPoster:
		r.Highlight, r.ShowMinutes, r.Big, r.BigLabel, r.BigSub = "", true, "4.140", "minutos de música", "69 horas do seu ano"
		r.Hero = Item{Label: "artista nº 1", Name: artists[0], Sub: "168 reproduções", Cover: recutID(1)}
		r.Section = "os discos"
		for _, v := range [][2]string{{"1.113", "reproduções"}, {"14", "artistas"}, {"Meridiano de Novo", "faixa mais ouvida"}, {"93 dias", "maior sequência"}, {"3,6 h", "sessão mais longa"}, {"Equilibrado", "perfil de escuta"}} {
			spec.Stats = append(spec.Stats, Stat{v[0], v[1]})
		}
		for i := range 5 {
			spec.Items = append(spec.Items, Item{Name: albums[i], Cover: recutID(i + 2)})
		}
	case KindTrack:
		r.Highlight, r.Big, r.BigLabel, r.BigSub = "a faixa", "28", "reproduções", "de 122 faixas que você ouviu"
		r.Hero = Item{Name: "Meridiano de Novo", Sub: "Marta Quasar", Cover: recutID(3)}
	case KindRecords:
		r.Highlight, r.Section = "os discos", "também em repetição"
		r.Hero = Item{Name: albums[0], Sub: artists[0], Count: "105 reproduções", Cover: recutID(2)}
		for i := 1; i < 5; i++ {
			spec.Items = append(spec.Items, Item{Name: albums[i], Count: "79 reproduções", Cover: recutID(i + 2)})
		}
	case KindFive:
		r.Highlight, r.Big, r.BigLabel, r.BigSub = "os cinco", "14", "artistas no ano", "estes cinco ficaram mais tempo com você"
		r.Weights = []int64{168, 122, 121, 116, 109}
		for i, a := range artists {
			spec.Items = append(spec.Items, Item{Name: a, Count: []string{"168", "122", "121", "116", "109"}[i], Cover: recutID(i + 1)})
		}
		spec.Items[3].Cover = uuid.Nil // an artist without a picture keeps the placeholder
	case KindCollage:
		spec.Title, r.Grid, r.Labels = "Os discos do ano", 4, true
		for i, a := range albums {
			spec.Items = append(spec.Items, Item{Name: a, Sub: artists[i%5], Cover: recutID(i + 2)})
		}
	}
	spec.Recut = r
	if accent {
		spec.Accent = &Accent{Fill: "#a8607e", Fill2: "#7d68e4", Fill3: "#c16301", Label: "#94506d", On: "#0E121C"}
		if palette.Bg == yuu.Bg {
			spec.Accent = &Accent{Fill: "#cb478d", Fill2: "#7d68e4", Fill3: "#c16301", Label: "#d95499", On: "#191310"}
		}
	}
	return spec
}

// TestRecutRender366 renders every recut kind in both formats and themes, checks the
// size and records the render time (there is no PNG cache, so this is the cost per request).
// TUNETRAIL_CARD_OUT=<dir> also writes the images for visual review.
func TestRecutRender366(t *testing.T) {
	fonts := testFonts(t)
	out := os.Getenv("TUNETRAIL_CARD_OUT")
	themes := map[string]Palette{"pearl": pearl, "yuu": yuu}
	for _, kind := range append(RecutKinds, KindMonth) {
		for _, format := range []Format{Feed, Stories} {
			for name, palette := range themes {
				spec := recutSample(kind, format, palette, true)
				if kind == KindMonth {
					spec = sample(KindMonth, format, palette)
					spec.Accent = recutSample(KindTrack, format, palette, true).Accent
				}
				var buf bytes.Buffer
				start := time.Now()
				if err := Render(context.Background(), &buf, spec, fonts, demoCover); err != nil {
					t.Fatalf("%s/%s/%s: %v", kind, format, name, err)
				}
				elapsed := time.Since(start)
				img, err := png.Decode(&buf)
				if err != nil || img.Bounds().Dx() != Width || img.Bounds().Dy() != format.Height() {
					t.Fatalf("%s/%s/%s: bad image %v", kind, format, name, err)
				}
				t.Logf("render %s %s %s: %v", kind, format, name, elapsed.Round(time.Millisecond))
				if out != "" {
					f, _ := os.Create(filepath.Join(out, string(kind)+"-"+string(format)+"-"+name+".png"))
					_ = png.Encode(f, img)
					_ = f.Close()
				}
			}
		}
	}
}

// TestRecutRejects366 refuses a collage without enough covers and an unknown kind.
func TestRecutRejects366(t *testing.T) {
	fonts := testFonts(t)
	spec := recutSample(KindCollage, Feed, pearl, false)
	spec.Recut.Grid = 5
	if err := Render(context.Background(), &bytes.Buffer{}, spec, fonts, demoCover); err == nil {
		t.Fatal("a 5x5 collage with 16 covers must fail")
	}
	spec.Kind = "nope"
	if err := Render(context.Background(), &bytes.Buffer{}, spec, fonts, demoCover); err == nil {
		t.Fatal("unknown kind")
	}
}
