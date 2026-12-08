package webassets

import (
	"strings"
	"testing"
)

// TestReleaseNews follows file order through both schemes and omits unpublished/invisible notes.
func TestReleaseNews(t *testing.T) {
	source := "# Changelog\n\n## [Unreleased]\n\n- Future\n\n## [0.0.144]\n\n- New\n\n## [0.0.143]\n\n- No user-visible changes (ISSUE-1).\n\n## [0.142]\n\n- Old\n\n## [0.111]\n\n- Older\n"
	news := releaseNews(source, "0.0.144")
	if len(news.Versions) != 4 || news.Versions[2].Version != "0.142" || news.Versions[1].Visible {
		t.Fatalf("versions: %+v", news.Versions)
	}
	if len(news.Entries) != 3 || news.Entries[0].Blocks[0].Items[0] != "New" {
		t.Fatalf("entries: %+v", news.Entries)
	}
	old := releaseNews(source, "0.142")
	if len(old.Entries) != 2 || old.Entries[0].Version != "0.142" {
		t.Fatalf("downgrade: %+v", old)
	}
	if len(releaseNews(source, "unknown").Entries) != 0 {
		t.Fatal("unknown version exposed future notes")
	}
}

// TestNewsBounds caps release count and Unicode characters before formatting.
func TestNewsBounds(t *testing.T) {
	news := releaseNews("\n## [current]\n\n- "+strings.Repeat("é", newsCharacterLimit+1), "current")
	if len([]rune(news.Entries[0].Blocks[0].Items[0])) != newsCharacterLimit-2 || !news.Entries[0].Truncated {
		t.Fatal("character cap")
	}
	source := "\n## [current]\n\n- New\n" + strings.Repeat("\n## [older]\n\n- Old\n", 20)
	if got := len(releaseNews(source, "current").Entries); got != newsVersionLimit {
		t.Fatalf("got %d entries", got)
	}
}

// TestNewsBlocks removes Markdown delimiters without interpreting HTML or losing continuations.
func TestNewsBlocks(t *testing.T) {
	blocks := newsBlocks("### Added\n\n- Use `?version=2` and <img src=x onerror=alert(1)>\n  continued & safe")
	if len(blocks) != 2 || blocks[0].Heading != "Added" || blocks[1].Items[0] != "Use ?version=2 and <img src=x onerror=alert(1)> continued & safe" {
		t.Fatalf("blocks: %+v", blocks)
	}
}
