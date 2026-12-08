package logger

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// TestRingEvictsByCountAndBytes covers the two buffer-wide limits and the sequence (ISSUE-294).
func TestRingEvictsByCountAndBytes(t *testing.T) {
	byCount := NewRing(3, 1<<20, 1<<10)
	for _, s := range []string{"a", "b", "c", "d", "e"} {
		byCount.Append(zerolog.InfoLevel, []byte(s+"\n"))
	}
	got := byCount.Snapshot()
	if len(got) != 3 || string(got[0].Line) != "c" || string(got[2].Line) != "e" || got[0].Seq != 3 || got[2].Seq != 5 {
		t.Fatalf("count eviction: %+v", got)
	}
	byBytes := NewRing(100, 10, 10)
	for _, s := range []string{"aaaa", "bbbb", "cccc"} {
		byBytes.Append(zerolog.InfoLevel, []byte(s))
	}
	got = byBytes.Snapshot()
	if len(got) != 2 || string(got[0].Line) != "bbbb" {
		t.Fatalf("byte eviction: %+v", got)
	}
}

// TestRingCopiesInputAndOutput keeps the buffer independent of writers and readers.
func TestRingCopiesInputAndOutput(t *testing.T) {
	r := NewRing(10, 100, 100)
	input := []byte("first")
	r.Append(zerolog.InfoLevel, input)
	input[0] = 'X'
	r.Snapshot()[0].Line[0] = 'Y'
	if line := string(r.Snapshot()[0].Line); line != "first" {
		t.Fatalf("buffer was mutated: %q", line)
	}
}

// TestRingTruncatesOversizedLines keeps the result within the cap and still JSON.
func TestRingTruncatesOversizedLines(t *testing.T) {
	r := NewRing(10, ringMaxBytes, ringMaxLineBytes)
	huge, err := json.Marshal(map[string]any{
		"level": "debug", "time": 1700000000000, "type": "app", "component": "internal/mbz", "request_id": "abc",
		"body": strings.Repeat(`"\é`+"\x01", 100000), "message": strings.Repeat("é", 100000),
	})
	if err != nil {
		t.Fatal(err)
	}
	r.Append(zerolog.DebugLevel, huge)
	line := r.Snapshot()[0].Line
	var fields map[string]any
	if err := json.Unmarshal(line, &fields); err != nil || len(line) > ringMaxLineBytes {
		t.Fatalf("truncated line: %d bytes, %v", len(line), err)
	}
	if fields["truncated"] != true || fields["request_id"] != "abc" || fields["level"] != "debug" ||
		fields["time"].(float64) != 1700000000000 || fields["excerpt"] == "" {
		t.Fatalf("lost common fields: %v", fields["request_id"])
	}
}

// TestRingCountSince counts only recent errors and warnings.
func TestRingCountSince(t *testing.T) {
	r := NewRing(10, 1000, 100)
	now := time.Now()
	r.now = func() time.Time { return now.Add(-2 * time.Hour) }
	r.Append(zerolog.ErrorLevel, []byte("old"))
	r.now = func() time.Time { return now }
	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.FatalLevel, zerolog.WarnLevel, zerolog.InfoLevel, zerolog.NoLevel} {
		r.Append(level, []byte("new"))
	}
	if e, w := r.CountSince(now.Add(-time.Hour)); e != 2 || w != 1 {
		t.Fatalf("errors=%d warnings=%d", e, w)
	}
}

// TestCaptureLeavesOutputUnchanged compares the output with and without capture, in both formats.
func TestCaptureLeavesOutputUnchanged(t *testing.T) {
	write := func(w io.Writer) {
		l := zerolog.New(w)
		l.Warn().Str("k", "v").Msg("hello")
	}
	for name, format := range map[string]func(io.Writer) io.Writer{
		"structured": func(w io.Writer) io.Writer { return w },
		"console":    func(w io.Writer) io.Writer { return zerolog.ConsoleWriter{Out: w} },
	} {
		var plain, captured bytes.Buffer
		ring := NewRing(10, 1000, 500)
		write(format(&plain))
		write(Capture(ring, format(&captured)))
		if plain.String() != captured.String() {
			t.Fatalf("%s output changed: %q != %q", name, plain.String(), captured.String())
		}
		entry := ring.Snapshot()[0]
		if !json.Valid(entry.Line) || entry.Level != zerolog.WarnLevel {
			t.Fatalf("%s capture: %q %v", name, entry.Line, entry.Level)
		}
	}
}

// useRingLogger routes the global logger to a fresh buffer and restores the levels afterwards.
func useRingLogger(t *testing.T) *Ring {
	t.Helper()
	ring := NewRing(ringMaxLines, ringMaxBytes, ringMaxLineBytes)
	saved, level := *Get(), zerolog.GlobalLevel()
	*Get() = *New(Capture(ring, io.Discard), zerolog.TraceLevel)
	t.Cleanup(func() {
		SetBaseLevel(level)
		*Get() = saved
	})
	return ring
}

// TestTemporaryDebugLevel checks the override, the automatic return and the audit lines,
// which must be written even when the configured level is error.
func TestTemporaryDebugLevel(t *testing.T) {
	ring := useRingLogger(t)
	SetBaseLevel(zerolog.ErrorLevel)
	Get().Debug().Msg("dropped")
	StartTemporaryDebug(time.Hour, "root")
	Get().Debug().Msg("kept")
	if s := CurrentLevel(); s.Current != zerolog.DebugLevel || s.Base != zerolog.ErrorLevel || s.Until.IsZero() {
		t.Fatalf("override: %+v", s)
	}
	RestoreLevel("root")
	if s := CurrentLevel(); s.Current != zerolog.ErrorLevel || !s.Until.IsZero() {
		t.Fatalf("restore: %+v", s)
	}
	StartTemporaryDebug(10*time.Millisecond, "root")
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(joined(ring), "expired") {
		if time.Now().After(deadline) {
			t.Fatal("level did not expire")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if zerolog.GlobalLevel() != zerolog.ErrorLevel {
		t.Fatalf("level after expiry: %v", zerolog.GlobalLevel())
	}
	all := joined(ring)
	if strings.Contains(all, "dropped") || !strings.Contains(all, "kept") ||
		strings.Count(all, `"type":"audit"`) != 4 || !strings.Contains(all, `"actor":"root"`) {
		t.Fatalf("lines: %s", all)
	}
}

// TestStaleTimerKeepsNewerOverride ignores the expiry of a replaced override.
func TestStaleTimerKeepsNewerOverride(t *testing.T) {
	useRingLogger(t)
	SetBaseLevel(zerolog.WarnLevel)
	StartTemporaryDebug(time.Hour, "root")
	levels.Lock()
	stale := levels.generation
	levels.Unlock()
	StartTemporaryDebug(time.Hour, "root")
	expireTemporaryLevel(stale)
	if zerolog.GlobalLevel() != zerolog.DebugLevel {
		t.Fatal("stale timer restored the level")
	}
}

// TestBufferAndLevelConcurrency is meant for -race: writers, readers and level changes at once.
func TestBufferAndLevelConcurrency(t *testing.T) {
	ring := useRingLogger(t)
	SetBaseLevel(zerolog.InfoLevel)
	var wg sync.WaitGroup
	run := func(f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				f()
			}
		}()
	}
	for range 4 {
		run(func() { Get().Info().Msg("line"); Get().Debug().Msg("detail") })
		run(func() { ring.Snapshot(); ring.CountSince(time.Now().Add(-time.Hour)); CurrentLevel() })
	}
	// Long enough that no timer outlives the test; expiry has its own tests.
	run(func() { StartTemporaryDebug(time.Hour, "root") })
	run(func() { RestoreLevel("root") })
	wg.Wait()
	last := uint64(0)
	for _, e := range ring.Snapshot() {
		if e.Seq <= last || !json.Valid(e.Line) {
			t.Fatalf("sequence or JSON broken at %d: %s", e.Seq, e.Line)
		}
		last = e.Seq
	}
}

func joined(r *Ring) string {
	var b strings.Builder
	for _, e := range r.Snapshot() {
		b.Write(e.Line)
		b.WriteByte('\n')
	}
	return b.String()
}
