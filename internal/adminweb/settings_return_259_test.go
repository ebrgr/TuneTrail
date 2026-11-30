package adminweb

import "testing"

// TestSettingsReturns259 permits only exact read pages with no query.
func TestSettingsReturns259(t *testing.T) {
	for _, section := range ServerSettingsSections {
		path := "/admin/settings/" + section.ID
		if SafeReturn(path) != path || SafeLanguageReturn(path) != path {
			t.Errorf("tab rejected: %s", path)
		}
	}
	if SafeReturn("/admin/settings") != "/admin/settings" {
		t.Fatal("base rejected")
	}
	for _, path := range []string{"/admin/settings?", "/admin/settings?profile=1", "/admin/settings/images?x=1", "/admin/settings/save", "/admin/settings/relay", "/admin/settings/subsonic/test", "/admin/settings/enrichment/test/musicbrainz", "/admin/settings/unknown", "/admin/settings/images/"} {
		if got := SafeReturn(path); got != "" {
			t.Errorf("unsafe return %q: %q", path, got)
		}
		if got := SafeLanguageReturn(path); got != "" {
			t.Errorf("unsafe language return %q: %q", path, got)
		}
	}
}
