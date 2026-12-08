package webui

import (
	"context"
	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/i18n"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestFingerprintMeasures262 covers hand-calculated samples, missing credits, clipping and civil days across DST.
func TestFingerprintMeasures262(t *testing.T) {
	loc, _ := time.LoadLocation("America/New_York")
	tf := db.Timeframe{From: time.Date(2026, 3, 1, 0, 0, 0, 0, loc), To: time.Date(2026, 3, 31, 23, 59, 59, 0, loc), Resolved: true, Timezone: loc}
	for _, tc := range []struct {
		name                        string
		a                           db.ListeningFingerprint
		active, newArtists, artists int
		want                        [5]float64
	}{
		{"one", db.ListeningFingerprint{Plays: 1, Recordings: 1, RecordingSquares: 1, ArtistCredits: 1, TopArtistCredits: 1}, 1, 1, 1, [5]float64{100.0 / 31, 100, 0, 0, 100}},
		{"same", db.ListeningFingerprint{Plays: 2, Recordings: 1, RecordingSquares: 4, ArtistCredits: 2, TopArtistCredits: 2}, 1, 0, 1, [5]float64{100.0 / 31, 0, 50, 0, 100}},
		{"different", db.ListeningFingerprint{Plays: 2, Recordings: 2, RecordingSquares: 2, ArtistCredits: 2, TopArtistCredits: 1}, 2, 1, 2, [5]float64{200.0 / 31, 50, 0, 50, 50}},
		{"skew", db.ListeningFingerprint{Plays: 10, Recordings: 3, RecordingSquares: 66, ArtistCredits: 10, TopArtistCredits: 8}, 3, 2, 4, [5]float64{300.0 / 31, 50, 70, 34, 80}},
		{"balanced", db.ListeningFingerprint{Plays: 10, Recordings: 3, RecordingSquares: 34, ArtistCredits: 10, TopArtistCredits: 4}, 3, 2, 4, [5]float64{300.0 / 31, 50, 70, 66, 40}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.a.ActiveDays, tc.a.NewArtists, tc.a.Artists = tc.active, tc.newArtists, tc.artists
			got := buildListeningFingerprint(tc.a, tf)
			if !got.Complete || len(got.Measures) != 5 || strings.Contains(got.Points, "NaN") {
				t.Fatalf("invalid radar: %+v", got)
			}
			for i, m := range got.Measures {
				if math.Abs(float64(m.Value)-tc.want[i]) > .0001 {
					t.Errorf("%s=%v want %v", m.Key, m.Value, tc.want[i])
				}
			}
		})
	}
	if buildListeningFingerprint(db.ListeningFingerprint{}, tf) != nil {
		t.Fatal("empty radar")
	}
	a := db.ListeningFingerprint{Plays: 1, Recordings: 1, RecordingSquares: 1, ActiveDays: 1}
	missing := buildListeningFingerprint(a, tf)
	if missing.Complete || missing.Measures[1].Available || missing.Measures[4].Available || !missing.Measures[3].Available {
		t.Fatal("missing credits became zeros")
	}
	a.ActiveDays = 4
	tf.To = time.Date(2026, 3, 8, 12, 0, 0, 0, loc)
	if got := buildListeningFingerprint(a, tf).Measures[0].Value; got != 50 {
		t.Fatalf("partial DST: %v", got)
	}
	a.ActiveDays = 1
	tf = db.Timeframe{From: time.Unix(db.DatedListenStart-86400, 0), To: time.Unix(db.DatedListenStart+86400-1, 0), Resolved: true, Timezone: time.UTC}
	if got := buildListeningFingerprint(a, tf).Measures[0].Value; got != 100 {
		t.Fatalf("cutoff day: %v", got)
	}
	a.FirstDated = db.DatedListenStart
	tf = db.Timeframe{Period: db.PeriodAllTime, To: time.Unix(db.DatedListenStart+86400*3-1, 0), Resolved: true, Timezone: time.UTC}
	if got := buildListeningFingerprint(a, tf).Measures[0].Value; math.Abs(float64(got)-100.0/3) > .0001 {
		t.Fatalf("all-time days: %v", got)
	}
}

type fingerprintReadSpy struct {
	ReadStore
	calls int
}

// GetListeningFingerprint observes that only authorized Rewind requests add the new aggregate.
func (s *fingerprintReadSpy) GetListeningFingerprint(ctx context.Context, tf db.Timeframe, includeDiscovery bool) (db.ListeningFingerprint, error) {
	s.calls++
	return s.ReadStore.GetListeningFingerprint(ctx, tf, includeDiscovery)
}

// TestFingerprintHTML262 checks both languages, server HTML and visibility before the additional read.
func TestFingerprintHTML262(t *testing.T) {
	s := pageStore(t)
	if err := s.Exec(`INSERT INTO listens(profile_id,track_id,listened_at) VALUES(1,1,1768003200),(1,1,1768089600),(1,3,1768176000)`); err != nil {
		t.Fatal(err)
	}
	spy := &fingerprintReadSpy{ReadStore: s}
	catalog, err := i18n.Load("../../langs")
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(spy, Options{Languages: catalog, Now: func() time.Time { return time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "pt-BR"} {
		r := httptest.NewRequest("GET", "/alpha/rewind?year=2026&month=1&tz=UTC", nil)
		r.AddCookie(&http.Cookie{Name: "tunetrail_language", Value: lang})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("status %d", w.Code)
		}
		b := w.Body.String()
		for _, want := range []string{`viewBox="0 0 320 280"`, `class="radar-data"`, `class="fingerprint-values"`, `scope="row"`, `aria-labelledby="radar-title radar-desc"`} {
			if !strings.Contains(b, want) {
				t.Errorf("%s missing %s", lang, want)
			}
		}
		if strings.Contains(b, "ZgotmplZ") || strings.Contains(b, "NaN") {
			t.Fatal("invalid SVG")
		}
		if lang == "pt-BR" && (!strings.Contains(b, "Constância") || !strings.Contains(b, "Concentração") || !strings.Contains(b, "33,3%")) {
			t.Fatal("missing Portuguese values")
		}
	}
	before := spy.calls
	if w := pageRequest(h, "/alpha?period=all_time"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if spy.calls != before+1 {
		t.Fatal("Home must use one shared aggregate")
	}
	before = spy.calls
	if err := s.Exec(`UPDATE listening_profiles SET require_login=1 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	w := pageRequest(h, "/alpha/rewind?year=2026&month=1&tz=UTC")
	if w.Code != 404 || spy.calls != before || strings.Contains(w.Body.String(), "fingerprint-values") {
		t.Fatal("private fingerprint exposed")
	}
	privateHome := pageRequest(h, "/alpha?period=all_time")
	if privateHome.Code != 404 || spy.calls != before {
		t.Fatal("private Home queried fingerprint")
	}
	empty := pageRequest(h, "/empty/rewind?year=2026&month=1&tz=UTC")
	if empty.Code != 200 || strings.Contains(empty.Body.String(), "fingerprint-values") || spy.calls != before {
		t.Fatal("empty radar rendered or queried")
	}
}
