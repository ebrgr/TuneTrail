package webassets

import (
	"strings"
	"testing"
)

// TestReleaseNews preserves source bytes while selecting by changelog order, never semver.
func TestReleaseNews(t *testing.T) {
	latest := "## [0.0.144] - 2026-12-08\n\n### Added\n\n- Use `?version=2` <img src=x onerror=alert(1)> (ISSUE-289).\n  Continued  with  spacing.\n\n"
	source := "# Changelog\n\n## [Unreleased]\n\n- Future\n\n" + latest + "## [0.0.143]\n\n- No user-visible changes (ISSUE-1).\n\n## [0.142]\n\n- Old\n\n## [0.111]\n\n- Older\n"
	news := releaseNews(source, "0.0.144")
	if len(news.Versions) != 4 || news.Versions[2].Version != "0.142" || news.Versions[1].Visible {
		t.Fatalf("versions: %+v", news.Versions)
	}
	if len(news.Entries) != 3 || news.Entries[0].Text != latest {
		t.Fatalf("source text changed: %+v", news.Entries)
	}
	old := releaseNews(source, "0.142")
	if len(old.Entries) != 2 || old.Entries[0].Version != "0.142" {
		t.Fatalf("downgrade: %+v", old)
	}
	if len(releaseNews(source, "unknown").Entries) != 0 {
		t.Fatal("unknown version exposed future notes")
	}
	// CRLF, indentation and the final newline must also remain byte-for-byte intact.
	crlf := strings.ReplaceAll(latest, "\n", "\r\n")
	if got := releaseNews(crlf, "0.0.144").Entries[0].Text; got != crlf {
		t.Fatalf("CRLF changed: %q", got)
	}
}

// TestNewsBounds counts the original headings, whitespace and Unicode within the text cap.
func TestNewsBounds(t *testing.T) {
	source := "## [current]\n\n- " + strings.Repeat("é", newsCharacterLimit+1)
	news := releaseNews(source, "current")
	if len([]rune(news.Entries[0].Text)) != newsCharacterLimit || !news.Entries[0].Truncated || news.Entries[0].Text != string([]rune(source)[:newsCharacterLimit]) {
		t.Fatal("source character cap")
	}
	source = "## [current]\n\n- New\n" + strings.Repeat("\n## [older]\n\n- Old\n", 20)
	if got := len(releaseNews(source, "current").Entries); got != newsVersionLimit {
		t.Fatalf("got %d entries", got)
	}
}
