package webassets

import "strings"

const newsVersionLimit = 10
const newsCharacterLimit = 20000

type NewsVersion struct {
	Version string
	Visible bool
}

type NewsEntry struct {
	Version   string
	Blocks    []NewsBlock
	Truncated bool
}

type News struct {
	Current  string
	Versions []NewsVersion
	Entries  []NewsEntry
}

// releaseNews follows changelog order across numbering schemes and excludes unpublished notes.
// Release prose remains plain data, rendered by the browser only through textContent.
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
		news.Entries = append(news.Entries, NewsEntry{Version: name, Blocks: newsBlocks(string(text)), Truncated: truncated})
	}
	news.Versions = versions
	return news
}

// NewsBlock supports only changelog headings and list items, all rendered as escaped text.
type NewsBlock struct {
	Heading string
	Items   []string
}

// newsBlocks supports headings and lists as text and removes Markdown code delimiters.
func newsBlocks(text string) []NewsBlock {
	var blocks []NewsBlock
	for _, line := range strings.Split(strings.ReplaceAll(text, "`", ""), "\n") {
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
