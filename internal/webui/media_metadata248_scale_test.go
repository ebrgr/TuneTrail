package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestMediaScale248 measures complete media renders with 300,000 profile listens on an isolated fixture.
func TestMediaScale248(t *testing.T) {
	if os.Getenv("TUNETRAIL_SCALE248") == "" {
		t.Skip("opt-in 300k render measurement")
	}
	s := pageStore(t)
	require.NoError(t, s.Exec(`DELETE FROM listens;
 WITH RECURSIVE n(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM n WHERE x<300000)
 INSERT INTO listens(profile_id,track_id,listened_at,event_id) SELECT 1,1+(x%2),1700000000+x,'scale248-'||x FROM n;
 INSERT INTO metadata_sources(source,instance) VALUES('manual','local'),('musicbrainz','scale248');
 INSERT INTO descriptive_metadata(profile_id,occurrence_id,source_id,kind,value,observed_at)
 SELECT 1,1,id,'genre',CASE source WHEN 'manual' THEN 'Manual Jazz' ELSE 'Automatic Rock' END,'2026' FROM metadata_sources;`))
	h, err := NewHandler(s, Options{})
	require.NoError(t, err)
	for _, kind := range []string{"track", "album", "artist"} {
		path := "/alpha/" + kind + "/1?tz=UTC"
		var samples []float64
		for i := 0; i < 16; i++ {
			r := httptest.NewRequest(http.MethodGet, path, nil)
			w := httptest.NewRecorder()
			start := time.Now()
			h.ServeHTTP(w, r)
			elapsed := float64(time.Since(start).Microseconds()) / 1000
			require.Equal(t, 200, w.Code)
			if i >= 4 {
				samples = append(samples, elapsed)
			}
		}
		slices.Sort(samples)
		t.Logf("SCALE248 %s median_ms=%.3f min_ms=%.3f max_ms=%.3f n=%d", kind, (samples[5]+samples[6])/2, samples[0], samples[len(samples)-1], len(samples))
	}
}
