package webui

import (
	"bytes"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/i18n"
)

// TestHomeCompactTooltips preserves precise accessible bounds while shortening visual labels.
func TestHomeCompactTooltips(t *testing.T) {
	base, err := loadTemplates("/web-assets")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := i18n.Load("../../langs")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 12, 9, 0, 34, 53, 0, time.UTC)
	intervals := []db.ListenInterval{{From: from, To: from.Add(time.Hour)}}
	tipPattern := regexp.MustCompile(`data-tip="([^"]*)"`)
	for _, lang := range []string{"en", "pt-BR"} {
		req := httptest.NewRequest("GET", "/", nil)
		req.AddCookie(&http.Cookie{Name: "tunetrail_language", Value: lang})
		tpl, err := localizedTemplates(base, catalog.Resolve(req))
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ unit, prefix string }{{"hour", "00:34–01:34"}, {"day", "12/09"}, {"month", "Dec/2026"}} {
			prefix := tc.prefix
			if lang == "pt-BR" && tc.unit == "day" {
				prefix = "09/12"
			}
			if lang == "pt-BR" && tc.unit == "month" {
				prefix = "dez/2026"
			}
			for _, minutes := range []bool{true, false} {
				g := buildHomeBars(intervals, []bool{true}, []db.ListenDistribution{{Listens: 2, Seconds: 360}}, minutes)
				g.Unit = tc.unit
				var out bytes.Buffer
				if err := tpl.ExecuteTemplate(&out, "partial/home-bars", g); err != nil {
					t.Fatal(err)
				}
				body := out.String()
				match := tipPattern.FindStringSubmatch(body)
				if len(match) != 2 {
					t.Fatal("missing tooltip")
				}
				got := strings.Join(strings.Fields(html.UnescapeString(match[1])), " ")
				value := "2 plays"
				if lang == "pt-BR" {
					value = "2 reproduções"
				}
				if minutes {
					value = "6.0 min"
					if lang == "pt-BR" {
						value = "6,0 min"
					}
				}
				if got != prefix+" · "+value {
					t.Fatalf("%s %s: %q", lang, tc.unit, got)
				}
				if !strings.Contains(body, `datetime="2026-12-09T00:34:53Z"`) || !strings.Contains(body, "00:34:53") {
					t.Fatal("lost exact accessible bounds")
				}
			}
		}
		// All-time is deliberately unchanged until the user chooses its labeling policy.
		g := buildHomeBars(intervals, []bool{true}, []db.ListenDistribution{{Listens: 2, Seconds: 360}}, true)
		g.Strip = true
		g.Unit = "day"
		var out bytes.Buffer
		if err := tpl.ExecuteTemplate(&out, "partial/home-bars", g); err != nil {
			t.Fatal(err)
		}
		match := tipPattern.FindStringSubmatch(out.String())
		if len(match) != 2 || !strings.Contains(match[1], "00:34:53") || !strings.Contains(match[1], "360 s") {
			t.Fatal("all-time tooltip changed before approval")
		}
	}
}
