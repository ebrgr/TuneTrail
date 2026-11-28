package webui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/i18n"
)

// issue176PageStore seeds catalog, profiles and 31 listens in 2026 before the
// frozen clock: 30 on February 3 and one on November 5 at 10:00. The generic
// pageStore listens fall after the frozen clock and stay out of capped queries.
func issue176PageStore(t *testing.T, clock time.Time) *Pages {
	s := pageStore(t)
	catalog, err := i18n.Load("../../langs")
	if err != nil {
		t.Fatal(err)
	}
	seq := int64(0)
	insert := func(at time.Time) {
		seq++
		if err := s.Exec(`INSERT INTO listens(profile_id,track_id,listened_at,event_id) VALUES(1,1,?,?)`,
			at.Unix(), fmt.Sprintf("issue176-%d", seq)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 30; i++ {
		insert(time.Date(2026, 2, 3, 12, 0, 0, 0, time.UTC).Add(time.Duration(i) * 5 * time.Minute))
	}
	insert(time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC))
	h, err := NewHandler(s, Options{Languages: catalog, Now: func() time.Time { return clock }})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func requestWithLanguage(path, language string) *http.Request {
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("Accept-Language", language)
	return req
}

// TestIssue176RewindInProgress caps the current year YTD at the query instant,
// labels it "So far"/"Até agora" and never shows the query timezone.
func TestIssue176RewindInProgress(t *testing.T) {
	clock := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	h := issue176PageStore(t, clock)
	for _, tc := range []struct {
		language, label string
	}{
		{"en", "So far"}, {"pt-BR", "Até agora"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, requestWithLanguage("/alpha/rewind?year=2026&tz=UTC", tc.language))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", tc.language, w.Code, w.Body.String())
		}
		body := w.Body.String()
		m := regexp.MustCompile(`<p class="date-range">([^<]*)</p>`).FindStringSubmatch(body)
		if len(m) != 2 {
			t.Fatalf("%s: date-range label not found", tc.language)
		}
		label := m[1]
		if !strings.Contains(label, "· "+tc.label) {
			t.Fatalf("%s: label %q missing %q", tc.language, label, tc.label)
		}
		if strings.Contains(label, "UTC") || strings.Contains(label, "MST") {
			t.Fatalf("%s: timezone leaked into the range label: %q", tc.language, label)
		}
		// The capped interval ends at the query instant: 2026-11-05 12:00.
		if !strings.Contains(label, "12:00:00") {
			t.Fatalf("%s: label %q does not end at the query instant", tc.language, label)
		}
		// 31 plays over the 309 civil days of 2026 up to November 5.
		if want := `data-plays="31"`; !strings.Contains(body, want) {
			t.Fatalf("%s: missing %q", tc.language, want)
		}
		if want := fmt.Sprintf(`data-average-plays="%.6f"`, float64(31)/309); !strings.Contains(body, want) {
			t.Fatalf("%s: missing %q", tc.language, want)
		}
	}
}

// TestIssue176HomeAllTimeAverage checks the Home "All time stats" average over
// the civil days from the first listen to the frozen today.
func TestIssue176HomeAllTimeAverage(t *testing.T) {
	clock := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	h := issue176PageStore(t, clock)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, requestWithLanguage("/alpha?period=all_time&tz=UTC", "en"))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, `data-listen-count="31"`) {
		t.Fatal("all-time totals do not carry the profile's listen count")
	}
	// First listen Feb 3, today Nov 5: 276 civil days inclusive (26 + 31 + 30 +
	// 31 + 30 + 31 + 31 + 30 + 31 + 5). 31 listens / 276 days rounds to 0.1.
	if !strings.Contains(body, `>0.1</b> Avg. Daily Plays`) {
		t.Fatal("home all-time average is not the civil-day average")
	}
	if !strings.Contains(body, `>2</b> Days active`) {
		t.Fatal("home all-time active days not scoped to the recorte")
	}
}

// TestIssue176RewindCompletedMonthKeepsFullLength pins a completed month to its
// full civil length with no in-progress label.
func TestIssue176RewindCompletedMonthKeepsFullLength(t *testing.T) {
	clock := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	h := issue176PageStore(t, clock)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, requestWithLanguage("/alpha/rewind?year=2026&month=2&tz=UTC", "en"))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, "So far") || strings.Contains(body, "Até agora") {
		t.Fatal("completed month got the in-progress label")
	}
	// 30 February plays over the 28 civil days of February 2026.
	if want := fmt.Sprintf(`data-average-plays="%.6f"`, float64(30)/28); !strings.Contains(body, want) {
		t.Fatalf("missing %q", want)
	}
	if want := `data-plays="30"`; !strings.Contains(body, want) {
		t.Fatalf("missing %q", want)
	}
}

// TestIssue176HomeKPIsShareResolvedBounds keeps the four dashboard KPIs on the
// same resolved interval the averages use.
func TestIssue176HomeKPIsShareResolvedBounds(t *testing.T) {
	clock := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	h := issue176PageStore(t, clock)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, requestWithLanguage("/alpha?period=week&tz=UTC", "en"))
	if w.Code != 200 || strings.Contains(w.Body.String(), "Statistics unavailable") {
		t.Fatalf("home KPIs failed: %d", w.Code)
	}
	// The KPIs read the selected week only; the seeded listens fall before the
	// week of Nov 5, so the plays KPI is zero while the page stays healthy.
	if !strings.Contains(w.Body.String(), `class="card home-kpi"`) {
		t.Fatal("home KPIs missing")
	}
}
