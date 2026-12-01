package webui

import (
	"strings"
	"testing"
)

// TestMediaMetadataScopeAndAttribution keeps another profile's metadata private.
func TestMediaMetadataScopeAndAttribution(t *testing.T) {
	s := pageStore(t)
	for _, query := range []string{
		`INSERT INTO metadata_sources VALUES(101,'musicbrainz','test')`,
		`INSERT INTO descriptive_metadata(profile_id,occurrence_id,source_id,kind,value,observed_at) VALUES(1,1,101,'genre','Fictional Rock','2026'),(2,1,101,'genre','Private Jazz','2026')`,
	} {
		if err := s.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	h, err := NewHandler(s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	body := pageRequest(h, "/alpha/track/1?tz=UTC").Body.String()
	if !strings.Contains(body, "Fictional Rock") || strings.Contains(body, "Private Jazz") || !strings.Contains(body, "CC BY-NC-SA 3.0") {
		t.Fatal("metadata scope or attribution missing")
	}
}
