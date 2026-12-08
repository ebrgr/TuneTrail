package webassets

import (
	"encoding/json"
	"html/template"
	"strings"
	"testing"
)

// TestReleaseNews follows file order through the numbering transition and ignores unpublished notes.
func TestReleaseNews(t *testing.T) {
	source := "# Changelog\n\n## [Unreleased]\n\n- Future\n\n## [0.0.144]\n\n- <script>alert(1)</script>\n\n## [0.0.143]\n\n- No user-visible changes (ISSUE-1).\n\n## [0.142]\n\n- Old\n\n## [0.111]\n\n- Older\n"
	news := releaseNews(source, "0.0.144")
	var versions []NewsVersion
	if err := json.Unmarshal([]byte(news.Versions), &versions); err != nil {
		t.Fatal(err)
	}
	if len(versions) != 4 || versions[2].Version != "0.142" || versions[1].Visible {
		t.Fatalf("versions: %+v", versions)
	}
	if len(news.Entries) != 3 || strings.Contains(news.Entries[0].Text, "Future") {
		t.Fatalf("entries: %+v", news.Entries)
	}
	var output strings.Builder
	tmpl := template.Must(template.New("escape").Parse("{{range .Entries}}{{.Text}}{{end}}"))
	if err := tmpl.Execute(&output, news); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "<script>") || !strings.Contains(output.String(), "&lt;script&gt;") {
		t.Fatal(output.String())
	}
	old := releaseNews(source, "0.142")
	if len(old.Entries) != 2 || old.Entries[0].Version != "0.142" {
		t.Fatalf("downgrade: %+v", old)
	}
	if len(releaseNews(source, "unknown").Entries) != 0 {
		t.Fatal("unknown running version exposed future notes")
	}
}

// TestNewsBounds caps both the number of releases and Unicode characters.
func TestNewsBounds(t *testing.T) {
	source := "\n## [current]\n\n- " + strings.Repeat("é", newsCharacterLimit+1)
	news := releaseNews(source, "current")
	if len([]rune(news.Entries[0].Text)) != newsCharacterLimit || !news.Entries[0].Truncated {
		t.Fatal("character cap")
	}
	source = "\n## [current]\n\n- New\n" + strings.Repeat("\n## [older]\n\n- Old\n", 20)
	if got := len(releaseNews(source, "current").Entries); got != newsVersionLimit {
		t.Fatalf("got %d entries", got)
	}
}
