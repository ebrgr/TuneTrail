package card

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/image/font/sfnt"
)

func testFonts(t testing.TB) *Fonts {
	t.Helper()
	dir := os.Getenv("TUNETRAIL_WEB_DIR")
	if dir == "" {
		dir = filepath.Join("..", "..", "assets")
	}
	return NewFonts(filepath.Join(dir, "fonts"))
}

// Theme tokens copied from assets/themes/palettes.json: one dark and one light theme.
var (
	yuu   = Palette{"#191310", "#3c2e2a", "#f5ece3", "#cfc3b7", "#a69890", "#e5846a", "#c06b52", "#d0aa38"}
	pearl = Palette{"#FAFAFA", "#D9DDDE", "#0E121C", "#3D4759", "#686f80", "#4D9FEB", "#5796D4", "#c07e10"}
)

func sample(kind Kind, format Format, palette Palette) Spec {
	covers := []uuid.UUID{uuid.MustParse("00000000-0000-0000-0000-000000000001"), uuid.MustParse("00000000-0000-0000-0000-000000000002"), uuid.Nil}
	spec := Spec{Kind: kind, Format: format, Palette: palette, Period: "novembro 2026"}
	switch kind {
	case KindTop5:
		spec.Kicker, spec.Title = "Sua retrospectiva de novembro 2026", "Top 5"
		for i, v := range [][2]string{{"花と光", "米津玄師"}, {"稻香", "周杰伦"}, {"밤편지", "아이유"},
			{"Uma canção com um título muito longo que precisa terminar em reticências", "Coração de São João"}, {"Órbita", "Iara Costa"}} {
			spec.Items = append(spec.Items, Item{Name: v[0], Sub: v[1], Count: "412 reproduções", Cover: covers[i%3]})
		}
	case KindMonth:
		spec.Kicker, spec.Title = "Novembro 2026", "Mais ouvidos"
		spec.Items = []Item{
			{Label: "Artista", Name: "米津玄師", Sub: "412 reproduções · 1.204 min", Cover: covers[0]},
			{Label: "Álbum", Name: "夜に駆けるとても長いアルバムのタイトルで二行を超えるもの", Sub: "188 reproduções · 702 min", Cover: covers[1]},
			{Label: "Música", Name: "밤편지 (Through the Night)", Sub: "96 reproduções · 351 min", Cover: covers[2]},
		}
	case KindAnnual:
		spec.Kicker, spec.Title, spec.InProgress, spec.Period = "Sua retrospectiva", "2026", true, "Até 9 de dezembro 2026"
		spec.Profile = "Mara Silva"
		for _, v := range [][2]string{{"3.108", "minutos"}, {"1.742", "reproduções"}, {"214", "artistas"}, {"96", "álbuns"}, {"368", "faixas"}, {"4,8", "reproduções / dia"}} {
			spec.Stats = append(spec.Stats, Stat{v[0], v[1]})
		}
		spec.Items = []Item{
			{Name: "米津玄師", Sub: "1.284 reproduções · 2.016 min", Cover: covers[0]},
			{Name: "범 내려온다", Sub: "312 reproduções · 1.748 min", Cover: covers[1]},
			{Name: "稻香", Sub: "268 reproduções · 1.102 min", Cover: covers[2]},
		}
	}
	return spec
}

// fakeCovers draws a gradient per ID; the nil ID has no cover and uses the placeholder.
func fakeCovers(_ context.Context, id uuid.UUID, size int) (image.Image, error) {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			img.Set(x, y, color.RGBA{uint8(80 * int(id[15])), uint8(255 * x / size), uint8(255 * y / size), 255})
		}
	}
	return img, nil
}

func render(t testing.TB, fonts *Fonts, spec Spec) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := Render(context.Background(), &out, spec, fonts, fakeCovers); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// TestFontInventory099 pins the font files to the inventory of backlog/evidencias/099.
func TestFontInventory099(t *testing.T) {
	fonts := testFonts(t)
	for name, want := range map[string]string{
		fontHead400:  "f0d22ae34443b2fd9437f528ac52718b0e9b2569f866c6f43ee89122a3b01d6a",
		fontHead500:  "4e40c2ab9c8de16ede791f5f29ae02fc0be60877378d659924a31fafb127bf90",
		fontHead600:  "8509055f2e6075a0e96d28585aad8ed00161bdedb6e49dd11278b7d65c3fb7d0",
		fontBody:     "5a2728ff94598c006a0f262d367216598076dc269fe20f78044843ef08b3842f",
		fontFallback: "68a3fc98800b2a27b371f2fb79991daf3633bd89309d4ffaa6946fd587f375b5",
	} {
		data, err := os.ReadFile(filepath.Join(fonts.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != want {
			t.Errorf("%s: unexpected SHA-256", name)
		}
	}
}

// TestFontCoverage099 verifies the per-character choice: Latin text keeps the card
// fonts and Japanese, Chinese and Korean come from the fallback.
func TestFontCoverage099(t *testing.T) {
	s := &faces{fonts: testFonts(t), open: map[faceKey]face{}}
	defer s.close()
	var buf sfnt.Buffer
	check := func(name, text string, fallback bool) {
		t.Helper()
		for _, r := range text {
			f, ok := s.pick(name, 40, r)
			if !ok {
				t.Fatal(s.err)
			}
			if index, err := f.font.GlyphIndex(&buf, r); err != nil || index == 0 {
				t.Errorf("%s: no glyph for %q", name, r)
			}
			if got := f.font == s.fonts.parsed[fontFallback]; got != fallback {
				t.Errorf("%s %q: fallback=%v", name, r, got)
			}
		}
	}
	for _, name := range []string{fontHead400, fontHead500, fontHead600, fontBody} {
		check(name, "AZaz09çãõáéíóúâêôàüÇÃÉ…·", false)
		check(name, "花と光カタカナ", true)    // Japanese
		check(name, "周杰伦稻香陳奕迅臺灣", true) // simplified and traditional Chinese
		check(name, "아이유밤편지", true)     // Korean
	}
}

func TestRenderFormats099(t *testing.T) {
	fonts := testFonts(t)
	for _, kind := range []Kind{KindTop5, KindMonth, KindAnnual} {
		for _, format := range []Format{Feed, Stories} {
			data := render(t, fonts, sample(kind, format, yuu))
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if got := img.Bounds().Size(); got != image.Pt(Width, format.Height()) {
				t.Errorf("%s %s: %v", kind, format, got)
			}
			if len(data) > MaxOutput {
				t.Errorf("%s %s: %d bytes", kind, format, len(data))
			}
			if !bytes.Equal(data, render(t, fonts, sample(kind, format, yuu))) {
				t.Errorf("%s %s: rendering is not deterministic", kind, format)
			}
		}
	}
}

// TestRenderChanges099 checks that the optional elements reach the pixels.
func TestRenderChanges099(t *testing.T) {
	fonts := testFonts(t)
	base := sample(KindAnnual, Feed, yuu)
	original := render(t, fonts, base)
	for name, change := range map[string]func(*Spec){
		"clock":   func(s *Spec) { s.InProgress = false },
		"profile": func(s *Spec) { s.Profile = "" },
		"theme":   func(s *Spec) { s.Palette = pearl },
		"cjk":     func(s *Spec) { s.Items[0].Name = "米津玄帥" },
	} {
		spec := sample(KindAnnual, Feed, yuu)
		change(&spec)
		if bytes.Equal(original, render(t, fonts, spec)) {
			t.Errorf("%s did not change the image", name)
		}
	}
}

// TestRenderMemory099 bounds the allocations of the largest cards with fonts loaded.
func TestRenderMemory099(t *testing.T) {
	fonts := testFonts(t)
	for _, kind := range []Kind{KindTop5, KindMonth, KindAnnual} {
		spec := sample(kind, Stories, yuu)
		render(t, fonts, spec) // parse the fonts outside the measurement
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		var out bytes.Buffer
		// No covers function: the real one is bounded by the image pipeline.
		if err := Render(context.Background(), &out, spec, fonts, nil); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		total := (after.TotalAlloc - before.TotalAlloc) >> 20
		t.Logf("%s stories: %d MiB allocated, %d KiB output", kind, total, out.Len()>>10)
		if total > 64 {
			t.Errorf("%s allocated %d MiB", kind, total)
		}
	}
}

func TestEllipsisAndWrap099(t *testing.T) {
	c := &canvas{faces: &faces{fonts: testFonts(t), open: map[faceKey]face{}}}
	defer c.faces.close()
	s := style{font: fontBody, size: 44}
	for _, text := range []string{strings.Repeat("palavra ", 80), strings.Repeat("夜に駆ける", 60), strings.Repeat("W", 400)} {
		cut := c.ellipsis(text, s, 500)
		if !strings.HasSuffix(cut, "…") || c.measure(cut, s) > 500 {
			t.Errorf("ellipsis %q: %d px", cut, c.measure(cut, s))
		}
		lines := c.wrap(text, s, 500, 2)
		if len(lines) != 2 || !strings.HasSuffix(lines[1], "…") {
			t.Fatalf("wrap: %q", lines)
		}
		for _, line := range lines {
			if c.measure(line, s) > 500 {
				t.Errorf("line too wide: %q", line)
			}
		}
	}
	// Words stay whole even when the only space comes early in the line.
	if lines := c.wrap("밤 Throughout", s, c.measure("밤 Through", s), 2); lines[0] != "밤" {
		t.Errorf("word split: %q", lines)
	}
	if got := c.ellipsis("Café​", s, 500); got != "Café" {
		t.Errorf("composition: %q", got)
	}
}

func TestCancelledRender099(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Render(ctx, io.Discard, sample(KindTop5, Feed, yuu), testFonts(t), fakeCovers); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// TestGate099 covers the concurrency cap, the bounded queue, timeout, cancellation and
// the output limit.
func TestGate099(t *testing.T) {
	g := NewGate(2, 1, time.Minute, 16)
	release := make(chan struct{})
	started := make(chan struct{}, 3)
	var running, peak int
	var mu sync.Mutex
	work := func(context.Context, io.Writer) error {
		mu.Lock()
		running++
		peak = max(peak, running)
		mu.Unlock()
		started <- struct{}{}
		<-release
		mu.Lock()
		running--
		mu.Unlock()
		return nil
	}
	results := make(chan error, 3)
	for range 3 {
		go func() { _, err := g.Do(context.Background(), work); results <- err }()
	}
	<-started
	<-started
	for len(g.admitted) != 3 {
		runtime.Gosched()
	}
	if _, err := g.Do(context.Background(), work); !errors.Is(err, ErrBusy) {
		t.Fatalf("full queue: %v", err)
	}
	close(release)
	for range 3 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if peak != 2 {
		t.Fatalf("peak concurrency %d", peak)
	}

	// A waiting request that is cancelled frees its place; so does a timeout.
	small := NewGate(1, 1, 30*time.Millisecond, 16)
	block, entered := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := small.Do(context.Background(), func(ctx context.Context, _ io.Writer) error { close(entered); <-block; <-ctx.Done(); return nil })
		done <- err
	}()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	nothing := func(context.Context, io.Writer) error { return nil }
	if _, err := small.Do(ctx, nothing); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	if _, err := small.Do(context.Background(), nothing); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queue timeout: %v", err)
	}
	close(block)
	if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("work past the deadline: %v", err)
	}
	if len(small.admitted) != 0 || len(small.active) != 0 {
		t.Fatal("slots not released")
	}
	if _, err := small.Do(context.Background(), func(_ context.Context, w io.Writer) error {
		_, err := w.Write(make([]byte, 17))
		return err
	}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("output limit: %v", err)
	}
	data, err := small.Do(context.Background(), func(_ context.Context, w io.Writer) error { _, err := w.Write([]byte("ok")); return err })
	if err != nil || string(data) != "ok" {
		t.Fatal(data, err)
	}
}

// TestCaptures099 writes review images when TUNETRAIL_CARD_CAPTURES names a folder.
func TestCaptures099(t *testing.T) {
	dir := os.Getenv("TUNETRAIL_CARD_CAPTURES")
	if dir == "" {
		t.Skip("set TUNETRAIL_CARD_CAPTURES to write the card captures")
	}
	fonts := testFonts(t)
	for theme, palette := range map[string]Palette{"yuu": yuu, "pearl": pearl} {
		for _, kind := range []Kind{KindTop5, KindMonth, KindAnnual} {
			for _, format := range []Format{Feed, Stories} {
				name := filepath.Join(dir, string(kind)+"-"+string(format)+"-"+theme+".png")
				if err := os.WriteFile(name, render(t, fonts, sample(kind, format, palette)), 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
