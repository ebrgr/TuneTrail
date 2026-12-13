package sqlite

import (
	"database/sql"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ebrgr/TuneTrail/internal/db"
	"github.com/ebrgr/TuneTrail/internal/testfixtures"
)

// TestIssue302ClientDistributionMeasure exercises the Home aggregation of ISSUE-302 over
// synthetic 100k/1M/3M listens, isolated and under concurrent ingestion, in temporary file
// databases. It is opt-in (ISSUE302_MEASURE=1) and never touches a real database.
func TestIssue302ClientDistributionMeasure(t *testing.T) {
	if os.Getenv("ISSUE302_MEASURE") != "1" {
		t.Skip("set ISSUE302_MEASURE=1 to run the ISSUE-302 measurements")
	}
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	tf := db.Timeframe{From: now.Add(-90 * 24 * time.Hour), To: now, Resolved: true}
	scales := []int{100_000, 1_000_000, 3_000_000}
	var report strings.Builder
	report.WriteString("# ISSUE-302 — medição da agregação por cliente (bancos temporários)\n\n")
	fmt.Fprintf(&report, "Ambiente: %s/%s · driver modernc.org/sqlite · 30 amostras por cenário · %s\n\n",
		runtime.GOOS, runtime.GOARCH, now.Format(time.RFC3339))
	for _, total := range scales {
		s, _, filename := migrationDB(t, currentSchemaVersion)
		testfixtures.Profile(t, s, 1, "perf", "Perf", 1)
		// Inserting tracks auto-creates the matching recordings and occurrences through the
		// identity triggers; the client text is the measured column.
		execSQL(t, s, `INSERT INTO releases(id,various_artists) VALUES(1,0)`)
		execSQL(t, s, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<10)
			INSERT INTO tracks(id,release_id,duration) SELECT i,1,180 FROM n`)
		// 15/12/9/6/3% of five common names, 8% empty and the rest ~470 distinct unknown texts.
		start := time.Now()
		execSQL(t, s, fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM n WHERE i<%d)
			INSERT INTO listens(profile_id,track_id,listened_at,client,origin)
			SELECT 1,1+(i%%10),%d+(i%%7776000),
			 CASE WHEN i%%100<15 THEN 'spotify'
			      WHEN i%%100<27 THEN 'navidrome'
			      WHEN i%%100<36 THEN 'navibeat'
			      WHEN i%%100<42 THEN 'listenbrainz'
			      WHEN i%%100<45 THEN 'plexamp'
			      WHEN i%%100<53 THEN ''
			      ELSE 'player-'||(i%%1000) END,
			 'legacy' FROM n`, total-1, now.Add(-90*24*time.Hour).Unix()))
		fmt.Fprintf(&report, "## %d escutas\n\n- carga: %s\n", total, time.Since(start).Round(time.Millisecond))
		plan := planOf(t, s, `SELECT client,COUNT(*) FROM listens WHERE profile_id=? AND listened_at BETWEEN ? AND ? GROUP BY client`, 1, tf.From.Unix(), tf.To.Unix())
		report.WriteString("- plano: `" + plan + "`\n")
		query := func() time.Duration {
			begin := time.Now()
			if _, err := s.ClientDistribution(db.WithProfile(ctx, 1), tf); err != nil {
				t.Fatal(err)
			}
			return time.Since(begin)
		}
		query() // warm-up
		isolated := sample(t, query, 30)
		report.WriteString(fmt.Sprintf("- isolada: mediana %s · p95 %s · máxima %s\n",
			isolated.median.Round(time.Millisecond), isolated.p95.Round(time.Millisecond), isolated.max.Round(time.Millisecond)))
		// Concurrent ingestion through a second connection, as the production writer would.
		writer, err := sql.Open("sqlite", filename+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		defer writer.Close()
		ingestDone := make(chan struct{})
		go func() {
			defer close(ingestDone)
			for batch := 0; batch < 50; batch++ {
				tx, err := writer.Begin()
				if err != nil {
					return
				}
				for i := 0; i < 1000; i++ {
					if _, err := tx.Exec(`INSERT INTO listens(profile_id,track_id,listened_at,client,origin) VALUES(1,1+(?%10),?,'spotify','legacy')`, i, now.Unix()+int64(batch*1000+i)); err != nil {
						return
					}
				}
				if err := tx.Commit(); err != nil {
					return
				}
			}
		}()
		underLoad := sample(t, query, 30)
		<-ingestDone
		report.WriteString(fmt.Sprintf("- sob ingestão concorrente (50 mil novas escutas): mediana %s · p95 %s · máxima %s\n",
			underLoad.median.Round(time.Millisecond), underLoad.p95.Round(time.Millisecond), underLoad.max.Round(time.Millisecond)))
		var afterLoad, beforeLoad runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&beforeLoad)
		for i := 0; i < 30; i++ {
			query()
		}
		runtime.ReadMemStats(&afterLoad)
		report.WriteString(fmt.Sprintf("- heap por consulta (aproximado): %.1f KB\n",
			float64(afterLoad.HeapAlloc-beforeLoad.HeapAlloc)/30/1024))
		// The existing Home KPI read already scans the same rows for daily buckets: the baseline
		// for a future shared scan is this cost, not zero.
		activity := sample(t, func() time.Duration {
			begin := time.Now()
			if _, err := s.GetListenActivity(ctx, db.ListenActivityOpts{Timeframe: &tf, Timezone: time.UTC, Step: db.StepDay}); err != nil {
				t.Fatal(err)
			}
			return time.Since(begin)
		}, 30)
		report.WriteString(fmt.Sprintf("- leitura diária dos Fatos rápidos (base existente): mediana %s · p95 %s · máxima %s\n\n",
			activity.median.Round(time.Millisecond), activity.p95.Round(time.Millisecond), activity.max.Round(time.Millisecond)))
	}
	report.WriteString("Orçamento preliminar do estudo 094 §8 (a negociar): mediana < 100 ms, p95 < 200 ms no request aquecido.\n")
	if out := os.Getenv("ISSUE302_REPORT"); out != "" {
		if err := os.WriteFile(out, []byte(report.String()), 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Log("\n" + report.String())
}

type durations struct {
	median, p95, max time.Duration
}

func sample(t *testing.T, query func() time.Duration, n int) durations {
	t.Helper()
	all := make([]time.Duration, n)
	for i := range all {
		all[i] = query()
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	return durations{median: all[n/2], p95: all[n*95/100], max: all[n-1]}
}

// planOf reads the SQLite planner description for the production query shape.
func planOf(t *testing.T, s *Sqlite, query string, args ...any) string {
	t.Helper()
	rows, err := s.db.Query(`EXPLAIN QUERY PLAN `+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, detail)
	}
	return strings.Join(lines, " · ")
}
