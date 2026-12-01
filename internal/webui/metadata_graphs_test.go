package webui

import (
	"strings"
	"testing"
)

// TestMetadataHomeGraphs checks coverage, SVG bars, decade bins and ordering before recent listens.
func TestMetadataHomeGraphs(t *testing.T) {
	s := pageStore(t)
	if err := s.Exec(`INSERT INTO metadata_sources VALUES(101,'manual','test'); INSERT INTO descriptive_metadata(profile_id,occurrence_id,source_id,kind,value,observed_at) VALUES(1,1,101,'genre','Fictional Rock','2026'),(1,1,101,'recording_year','1985','2026')`); err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	body := pageRequest(h, "/alpha?period=all_time&tz=UTC").Body.String()
	for _, text := range []string{"fictional rock", "1980s", "2020s", "Before 1960", "Based on 2 of 3 listens", "metadata-bar"} {
		if !strings.Contains(body, text) {
			t.Fatal("missing", text)
		}
	}
	if strings.Index(body, "metadata-graph") > strings.Index(body, `class="last-played"`) {
		t.Fatal("graphs after history")
	}
}
