package webui

import "testing"

// TestHourGraphMarksOnlyThePeak covers ISSUE-367: one highlighted spoke, none when empty.
func TestHourGraphMarksOnlyThePeak(t *testing.T) {
	var counts [24]int64
	counts[21], counts[8] = 9, 4
	g := buildHourGraph(counts)
	peaks := 0
	for i, row := range g.Rows {
		if row.Peak {
			peaks++
			if i != 21 {
				t.Fatalf("peak at %d", i)
			}
		}
	}
	if peaks != 1 || g.Peak != "21:00" || g.PeakCount != 9 {
		t.Fatalf("peak %d %s %d", peaks, g.Peak, g.PeakCount)
	}
	for _, row := range buildHourGraph([24]int64{}).Rows {
		if row.Peak {
			t.Fatal("empty clock has a peak")
		}
	}
}
