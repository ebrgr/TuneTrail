package webui

import (
	"html"
	"regexp"
	"strings"
	"testing"
)

// TestResponsiveNavigationDestinations follows the real links with their selected period and timezone.
func TestResponsiveNavigationDestinations(t *testing.T) {
	h, err := NewHandler(pageStore(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	body := pageRequest(h, "/alpha?period=month&tz=America%2FSao_Paulo").Body.String()
	for _, route := range []string{"/alpha?period=month&tz=America%2FSao_Paulo", "/alpha/chart/top/artists?period=month&tz=America%2FSao_Paulo", "/alpha/rewind", "/alpha/search?period=month&tz=America%2FSao_Paulo"} {
		if !strings.Contains(html.UnescapeString(body), `href="`+route+`"`) {
			t.Fatalf("missing %s", route)
		}
		if w := pageRequest(h, route); w.Code != 200 {
			t.Fatalf("%s: %d", route, w.Code)
		}
	}
	if !strings.Contains(body, `<details class="nav-more">`) || !strings.Contains(body, `popovertarget="theme-panel"`) {
		t.Fatal("missing native disclosure or theme control")
	}
	// ISSUE-154: the history link left the sidebar and Rewind appears once, outside the More menu.
	if strings.Count(body, `href="/alpha/rewind"`) != 1 {
		t.Fatal("rewind must appear exactly once in the navigation")
	}
	// Check both selected period selectors without depending on translated labels.
	re := regexp.MustCompile(`<a href="([^"]+)" aria-current="true">`)
	matches := re.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		t.Fatal("no selected period")
	}
	for _, m := range matches {
		if !strings.Contains(html.UnescapeString(m[1]), "period=month") {
			t.Fatal("period lost", m[1])
		}
	}
}

// TestNavigationHasNoLabelsChoice checks that navigation is icons-only with no choice left (ISSUE-272).
func TestNavigationHasNoLabelsChoice(t *testing.T) {
	h, err := NewHandler(pageStore(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	body := pageRequest(h, "/alpha").Body.String()
	for _, unwanted := range []string{`data-nav-labels`, `name="nav-labels"`, `class="nav-collapse"`} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("unexpected %s", unwanted)
		}
	}
}

// TestMoreGroupsReplaceSecondSidebar checks the visitor baseline without JavaScript; headings are screen-reader only (ISSUE-303).
func TestMoreGroupsReplaceSecondSidebar(t *testing.T) {
	h, err := NewHandler(pageStore(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	body := pageRequest(h, "/alpha").Body.String()
	start := strings.Index(body, `<div class="nav-options">`)
	end := strings.Index(body[start:], `</details>`)
	menu := body[start : start+end]
	for _, want := range []string{`Listening</h2>`, `Appearance</h2>`, `Account</h2>`, `About TuneTrail `, `href="/login?next=%2Falpha"`, `nav-group-title sr-only`} {
		if !strings.Contains(menu, want) {
			t.Fatalf("More missing %s", want)
		}
	}
	for _, obsolete := range []string{`id="nav-admin"`, `sidebar-secondary`, `data-nav-toggle`, `name="nav-layout"`} {
		if strings.Contains(body, obsolete) {
			t.Fatalf("obsolete navigation: %s", obsolete)
		}
	}
}

// TestMoreLinksHistory368 puts the history in the Listening group of More, before Favorites, with
// its own icon and aria-current on the history page, and adds nothing to the dock.
func TestMoreLinksHistory368(t *testing.T) {
	h, err := NewHandler(pageStore(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	link := `<a class="nav-button" href="/alpha/listens?period=all_time"`
	home := pageRequest(h, "/alpha").Body.String()
	more := home[strings.Index(home, `<details class="nav-more">`):]
	more = more[:strings.Index(more, `</details>`)]
	group := more[strings.Index(more, `id="nav-listening-title"`):]
	group = group[:strings.Index(group, `</section>`)]
	history, favorites := strings.Index(group, link), strings.Index(group, `href="/alpha/favorites"`)
	if history < 0 || favorites < history {
		t.Fatalf("history link missing or after Favorites: %d %d", history, favorites)
	}
	if strings.Count(home, link) != 1 {
		t.Fatal("the history must appear once, only inside More")
	}
	if strings.Contains(group[history:favorites], "aria-current") {
		t.Fatal("history must not be current on the Home")
	}
	page := pageRequest(h, "/alpha/listens?view=covers").Body.String()
	if !strings.Contains(page, link+"\n              aria-current=\"page\">") {
		t.Fatal("history must be current on the history page")
	}
	if strings.Contains(pageRequest(h, "/").Body.String(), "/listens?period=all_time") {
		t.Fatal("no history link without a profile")
	}
}
