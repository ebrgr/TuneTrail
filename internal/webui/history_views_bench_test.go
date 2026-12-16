package webui

import (
	"testing"
	"time"
)

// BenchmarkHistoryViews368 measures the sessions and covers views over a large fictional history:
// 240,000 listens, one every three minutes in groups of twenty with an hour between groups.
// Run it with: go test ./internal/webui -run '^$' -bench HistoryViews368 -benchmem
func BenchmarkHistoryViews368(b *testing.B) {
	s := pageStore(b)
	start := time.Now().AddDate(-3, 0, 0).Unix()
	if err := s.Exec(`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i < 239999)
		INSERT INTO listens(profile_id,track_id,listened_at,event_id,origin)
		SELECT 1, 1 + i % 2, ? + (i / 20) * (20 * 180 + 3600) + (i % 20) * 180, 'bench-' || i, 'listenbrainz_api' FROM n`, start); err != nil {
		b.Fatal(err)
	}
	h, err := NewHandler(s, Options{})
	if err != nil {
		b.Fatal(err)
	}
	for _, path := range []string{
		"/alpha/listens?period=all_time&view=sessions",
		"/alpha/listens?period=all_time&view=sessions&order=longest",
		"/alpha/listens?period=year&view=sessions&order=longest",
		"/alpha/listens?period=all_time&view=covers",
		"/alpha/listens?period=all_time",
	} {
		b.Run(path, func(b *testing.B) {
			for b.Loop() {
				if w := pageRequest(h, path); w.Code != 200 {
					b.Fatal(w.Code)
				}
			}
		})
	}
}
