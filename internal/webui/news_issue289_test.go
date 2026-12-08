package webui

import (
	"github.com/ebrgr/TuneTrail/internal/webassets"
	"regexp"
	"strings"
	"testing"
)

var newsDialogPattern = regexp.MustCompile(`(?s)<dialog id="news-dialog".*?</dialog>`)

// withoutNews excludes release prose from broad error-leak assertions on page data.
func withoutNews(body string) string { return newsDialogPattern.ReplaceAllString(body, "") }

// TestNewsAvailableToVisitors verifies native markup and the no-script history destination.
func TestNewsAvailableToVisitors(t *testing.T) {
	h, err := NewHandler(pageStore(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/alpha"} {
		w := pageRequest(h, path)
		body := w.Body.String()
		for _, want := range []string{`id="news-dialog"`, `aria-labelledby="news-title"`, `method="dialog"`, `data-news-open`, `https://github.com/ebrgr/TuneTrail/blob/main/CHANGELOG.md`, `/web-assets/news.js?v=`} {
			if w.Code != 200 || !strings.Contains(body, want) {
				t.Fatalf("%s missing %s (status %d)", path, want, w.Code)
			}
		}
	}
}

// TestNewsEscapesChangelog exercises the actual shared template with hostile Markdown text.
func TestNewsEscapesChangelog(t *testing.T) {
	tmpl, err := loadTemplates("/web-assets")
	if err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	news := webassets.News{Current: "0.0.1", Versions: `[{"Version":"0.0.1","Visible":true}]`, Entries: []webassets.NewsEntry{{Version: "0.0.1", Text: "### <script>alert(1)</script>\n\n- <img src=x onerror=alert(2)>\n  continued & safe"}}}
	if err := tmpl.ExecuteTemplate(&output, "partial/news", news); err != nil {
		t.Fatal(err)
	}
	body := output.String()
	if strings.Contains(body, "<script>") || strings.Contains(body, "<img src=x") || !strings.Contains(body, "&lt;img") || !strings.Contains(body, "continued &amp; safe") {
		t.Fatal("release text was not preserved as escaped text")
	}
}
