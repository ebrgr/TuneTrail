package webui

import (
	"context"
	"fmt"
	"github.com/ebrgr/TuneTrail/internal/db"
	"strconv"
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
	for _, text := range []string{"fictional rock", "1980s", "2020s", "Before 1960", "Based on 2 of 3 listens", "metadata-bar", `<ul class="card metadata-bars">`, `<summary>Values</summary>`, `rx="4"`} {
		if !strings.Contains(body, text) {
			t.Fatal("missing", text)
		}
	}
	if strings.Index(body, "metadata-graph") > strings.Index(body, `class="last-played"`) {
		t.Fatal("graphs after history")
	}
}

// rankedBars212 supplies enough categories to exercise the bounded fade.
type rankedBars212 struct{ ReadStore }

func (r rankedBars212) MetadataCharts(context.Context, db.Timeframe) ([]db.MetadataChartRow, error) {
	var rows []db.MetadataChartRow
	for i := 0; i < 10; i++ {
		rows = append(rows, db.MetadataChartRow{Chart: "genres", Value: fmt.Sprintf("genre-%d", i), Count: int64(10 - i), Covered: 10})
	}
	return rows, nil
}

// TestMetadataBarEmphasis212 keeps the first three strong and the rest progressively muted.
func TestMetadataBarEmphasis212(t *testing.T) {
	h := &Pages{store: rankedBars212{}}
	p := &LivePage{Page: Page{Profile: &Profile{Slug: "fictional"}, Period: "all_time"}, Timezone: "UTC"}
	if err := h.loadMetadataGraphs(t.Context(), p, 10); err != nil {
		t.Fatal(err)
	}
	bars := p.MetadataGraphs[0].Bars
	if len(bars) != 10 {
		t.Fatal("bars missing")
	}
	previous := 1.0
	for i, bar := range bars {
		value, err := strconv.ParseFloat(bar.Opacity, 64)
		if err != nil {
			t.Fatal(err)
		}
		if i < 3 && value != 1 {
			t.Fatal("top three not emphasized")
		}
		if i >= 3 && (value >= previous || value < 0.72) {
			t.Fatal("invalid fade", i, value)
		}
		previous = value
	}
}
