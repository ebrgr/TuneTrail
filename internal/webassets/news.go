package webassets

import (
	"encoding/json"
	"strings"

	"github.com/ebrgr/TuneTrail"
	"github.com/ebrgr/TuneTrail/internal/version"
)

const newsVersionLimit = 10
const newsCharacterLimit = 20000

type NewsVersion struct {
	Version string
	Visible bool
}

type NewsEntry struct {
	Version, Text string
	Truncated     bool
}

type News struct {
	Current  string
	Versions string
	Entries  []NewsEntry
}

// News uses changelog order across both historical numbering schemes, never semver order.
func (n Nav) News() News { return releaseNews(tunetrail.Changelog, version.Current) }

// releaseNews includes only published releases at or before the running version.
// Plain strings are escaped by html/template; Markdown is deliberately not rendered as HTML.
func releaseNews(source, current string) News {
	news := News{Current: current}
	var versions []NewsVersion
	started := false
	remaining := newsCharacterLimit
	for _, section := range strings.Split(source, "\n## [")[1:] {
		name, body, ok := strings.Cut(section, "]")
		if !ok || name == "Unreleased" {
			continue
		}
		if name == current {
			started = true
		}
		if !started {
			continue
		}
		_, body, _ = strings.Cut(body, "\n")
		var lines []string
		visible := false
		for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
			if strings.Contains(line, "No user-visible changes") {
				continue
			}
			if strings.HasPrefix(line, "- ") {
				visible = true
			}
			lines = append(lines, line)
		}
		versions = append(versions, NewsVersion{Version: name, Visible: visible})
		if !visible || len(news.Entries) == newsVersionLimit || remaining == 0 {
			continue
		}
		text := []rune(strings.TrimSpace(strings.Join(lines, "\n")))
		truncated := len(text) > remaining
		if truncated {
			text = text[:remaining]
		}
		remaining -= len(text)
		news.Entries = append(news.Entries, NewsEntry{Version: name, Text: string(text), Truncated: truncated})
	}
	// JSON encoding this fixed string/bool structure cannot fail.
	data, _ := json.Marshal(versions)
	news.Versions = string(data)
	return news
}

// NewsBlock supports only changelog headings and list items, all rendered as escaped text.
type NewsBlock struct {
	Heading string
	Items   []string
}

// Blocks turns the small changelog convention into semantic headings and lists, without raw HTML.
func (e NewsEntry) Blocks() []NewsBlock {
	var blocks []NewsBlock
	for _, line := range strings.Split(e.Text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "### ") {
			blocks = append(blocks, NewsBlock{Heading: strings.TrimPrefix(line, "### ")})
		} else if strings.HasPrefix(line, "- ") {
			if len(blocks) == 0 || blocks[len(blocks)-1].Heading != "" {
				blocks = append(blocks, NewsBlock{})
			}
			last := &blocks[len(blocks)-1]
			last.Items = append(last.Items, strings.TrimPrefix(line, "- "))
		} else if len(blocks) > 0 && len(blocks[len(blocks)-1].Items) > 0 {
			last := &blocks[len(blocks)-1]
			last.Items[len(last.Items)-1] += " " + line
		}
	}
	return blocks
}
