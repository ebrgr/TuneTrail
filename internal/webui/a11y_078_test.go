package webui

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests for the ISSUE-078 accessibility fixes. Each one fails on the pre-fix
// baseline: the home document had no h1, section titles were h3 under an h1,
// the listens table had no column headers, shipped palettes carried text below
// WCAG AA contrast, and the generic focus ring was one pixel wide.

func TestHomeDocumentHasH1(t *testing.T) {
	h, err := NewHandler(pageStore(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	body := pageRequest(h, "/alpha?period=all_time").Body.String()
	if !strings.Contains(body, `<h1 class="profile-name">`) {
		t.Fatal("home document has no h1 for the profile name")
	}
	if strings.Count(body, "<h1") != 1 {
		t.Fatal("home document must have exactly one h1")
	}
}

func TestSectionTitlesUseH2(t *testing.T) {
	h, err := NewHandler(pageStore(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/alpha?period=all_time", "/alpha/artist/1", "/alpha/track/1", "/alpha/album/1"} {
		body := pageRequest(h, path).Body.String()
		if !strings.Contains(body, `<h2 class="section-title`) {
			t.Fatalf("%s: sections are not h2", path)
		}
		if strings.Contains(body, `<h3 class="section-title`) {
			t.Fatalf("%s: h3 section titles skip the h2 level", path)
		}
	}
}

func TestListensTableHasScopedHeaders(t *testing.T) {
	h, err := NewHandler(pageStore(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/alpha/listens", "/alpha?period=all_time"} {
		body := pageRequest(h, path).Body.String()
		start := strings.Index(body, `<table class="listens">`)
		if start < 0 {
			t.Fatalf("%s: listens table missing", path)
		}
		table := body[start:]
		if strings.Count(table, `scope="col"`) < 3 {
			t.Fatalf("%s: listens table lacks three scoped column headers", path)
		}
		if !strings.Contains(table, `<thead>`) {
			t.Fatalf("%s: listens table lacks a thead", path)
		}
	}
}

// srgbLuminance returns WCAG relative luminance for a #rrggbb colour.
func srgbLuminance(hex string) float64 {
	if len(hex) != 7 || hex[0] != '#' {
		return math.NaN()
	}
	channel := func(offset int) float64 {
		v := 0
		for _, c := range hex[offset : offset+2] {
			v *= 16
			switch {
			case c >= '0' && c <= '9':
				v += int(c - '0')
			case c >= 'a' && c <= 'f':
				v += int(c-'a') + 10
			case c >= 'A' && c <= 'F':
				v += int(c-'A') + 10
			}
		}
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(1) + 0.7152*channel(3) + 0.0722*channel(5)
}

func contrastRatio(a, b string) float64 {
	la, lb := srgbLuminance(a), srgbLuminance(b)
	hi, lo := math.Max(la, lb), math.Min(la, lb)
	return (hi + 0.05) / (lo + 0.05)
}

// mix channels of two #rrggbb colours with weight t on the first colour.
func mixHex(a, b string, t float64) string {
	ch := func(offset int) int {
		p := func(h string) int {
			v := 0
			for _, c := range h[offset : offset+2] {
				v *= 16
				switch {
				case c >= '0' && c <= '9':
					v += int(c - '0')
				case c >= 'a' && c <= 'f':
					v += int(c-'a') + 10
				case c >= 'A' && c <= 'F':
					v += int(c-'A') + 10
				}
			}
			return v
		}
		return int(math.Round(float64(p(a))*t + float64(p(b))*(1-t)))
	}
	return string([]byte{'#',
		"0123456789abcdef"[ch(1)/16], "0123456789abcdef"[ch(1)%16],
		"0123456789abcdef"[ch(3)/16], "0123456789abcdef"[ch(3)%16],
		"0123456789abcdef"[ch(5)/16], "0123456789abcdef"[ch(5)%16]})
}

func TestThemeTextContrastAA(t *testing.T) {
	root := filepath.Join("..", "..")
	data, err := os.ReadFile(filepath.Join(root, "assets", "themes", "palettes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var palettes map[string]map[string]string
	if err := json.Unmarshal(data, &palettes); err != nil {
		t.Fatal(err)
	}
	if len(palettes) < 12 {
		t.Fatalf("expected the twelve shipped themes, got %d", len(palettes))
	}
	for name, p := range palettes {
		// Text tokens must reach 4.5:1 on the page background and on cards.
		for _, tok := range []string{"fg", "fgSecondary", "fgTertiary", "error"} {
			for _, surface := range []string{"bg", "bgSecondary"} {
				if ratio := contrastRatio(p[tok], p[surface]); ratio < 4.5 {
					t.Errorf("%s: %s on %s = %.2f:1, below AA text contrast", name, tok, surface, ratio)
				}
			}
		}
		// Accent labels (.primary, .rank.primary) mix 55% primary toward fg.
		mixed := mixHex(p["primary"], p["fg"], 0.55)
		for _, surface := range []string{"bg", "bgSecondary"} {
			if ratio := contrastRatio(mixed, p[surface]); ratio < 4.5 {
				t.Errorf("%s: primary text mix on %s = %.2f:1, below AA text contrast", name, surface, ratio)
			}
		}
	}
}

func TestGenericFocusIndicatorMeetsAA(t *testing.T) {
	root := filepath.Join("..", "..")
	css, err := os.ReadFile(filepath.Join(root, "assets", "css", "ui", "base.css"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(css)
	if !strings.Contains(text, ":is(a,button,input,select,textarea):focus-visible") {
		t.Fatal("generic focus rule missing")
	}
	block := text[strings.Index(text, ":is(a,button,input,select,textarea):focus-visible"):]
	block = block[:strings.Index(block, "}")+1]
	if !strings.Contains(block, "outline: 2px") {
		t.Fatalf("generic focus ring is not two pixels: %q", block)
	}
	if !strings.Contains(block, "outline-offset: 2px") {
		t.Fatal("generic focus ring lost its offset")
	}
	for _, need := range []string{".primary", ".rank.primary"} {
		if need == ".rank.primary" {
			other, err := os.ReadFile(filepath.Join(root, "assets", "css", "ui", "components", "media-list.css"))
			if err != nil {
				t.Fatal(err)
			}
			text = string(other)
		}
		if !strings.Contains(text, need) || !strings.Contains(text, "color-mix") {
			t.Fatalf("%s: accent label must mix toward the text colour", need)
		}
	}
	adminCSS, err := os.ReadFile(filepath.Join(root, "assets", "css", "admin", "admin.css"))
	if err != nil {
		t.Fatal(err)
	}
	// Shared document tabs own their text colors; ordinary administration links retain the AA mix.
	for _, rule := range []string{".admin-main a:not(:where(.underline-tabs a)) {\n", ".admin-sidebar>a[aria-current] {\n"} {
		start := strings.Index(string(adminCSS), rule)
		if start < 0 || !strings.Contains(string(adminCSS)[start:start+400], "color-mix") {
			t.Fatalf("%q: administration link must mix toward the text colour", strings.TrimSpace(rule))
		}
	}
}

// TestFocusNotObscuredScrollPadding covers WCAG 2.2 SC 2.4.11 (Focus Not Obscured,
// Minimum, AA): focus-driven scrolling must stop above the fixed bottom dock and the
// sticky settings save bar so a focused element is never entirely covered.
func TestFocusNotObscuredScrollPadding(t *testing.T) {
	root := filepath.Join("..", "..")
	shell, err := os.ReadFile(filepath.Join(root, "assets", "css", "ui", "layout", "shell.css"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(shell), "scroll-padding-bottom: calc(var(--nav-bottom) + var(--space-4))") {
		t.Fatal("shell.css: html must reserve scroll padding above the fixed bottom dock")
	}
	settings, err := os.ReadFile(filepath.Join(root, "assets", "css", "admin", "settings.css"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(settings), "html:has(.admin-main .settings-actions)") ||
		!strings.Contains(string(settings), "scroll-padding-bottom: calc(var(--nav-bottom,0px) + 7rem)") {
		t.Fatal("settings.css: html must reserve scroll padding above the sticky save bar")
	}
	home, err := os.ReadFile(filepath.Join(root, "assets", "css", "ui", "pages", "home.css"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(home), "html:has(.home .period-selector)") ||
		!strings.Contains(string(home), "scroll-padding-top: calc(var(--space-2) + 8rem)") {
		t.Fatal("home.css: html must reserve scroll padding below the sticky period selector")
	}
}
