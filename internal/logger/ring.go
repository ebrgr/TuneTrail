package logger

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// Fixed limits of the in-memory log buffer read by /admin/logs (ISSUE-294).
// They are deliberately not configurable.
const (
	ringMaxLines     = 5000
	ringMaxBytes     = 8 << 20
	ringMaxLineBytes = 64 << 10
)

// Entry is one buffered log line: the JSON object zerolog produced, without the
// trailing newline, plus what the reader needs without decoding it.
type Entry struct {
	Seq   uint64
	At    time.Time
	Level zerolog.Level
	Line  []byte
}

// Ring keeps the most recent log lines in memory, bounded by line count, total
// bytes and bytes per line. It is safe for concurrent use and never touches disk.
type Ring struct {
	mu                    sync.Mutex
	entries               []Entry // circular, len == maximum line count
	start, count, size    int
	maxBytes, maxLineSize int
	seq                   uint64
	now                   func() time.Time
}

// NewRing builds a buffer with explicit limits; production code uses Recent.
func NewRing(maxLines, maxBytes, maxLineBytes int) *Ring {
	return &Ring{entries: make([]Entry, maxLines), maxBytes: maxBytes, maxLineSize: maxLineBytes, now: time.Now}
}

var recent = NewRing(ringMaxLines, ringMaxBytes, ringMaxLineBytes)

// Recent is the process-wide buffer. Its content is lost on restart.
func Recent() *Ring { return recent }

// Append stores a copy of one log line, evicting the oldest ones until both the
// line count and the byte budget hold. The caller may reuse p afterwards.
func (r *Ring) Append(level zerolog.Level, p []byte) {
	line := bytes.TrimRight(p, "\n")
	if len(line) == 0 {
		return
	}
	// Shrink and copy outside the lock; only the bookkeeping is serialized.
	if len(line) > r.maxLineSize {
		line = truncateLine(line, r.maxLineSize)
	} else {
		line = bytes.Clone(line)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.entries) == 0 || len(line) > r.maxBytes {
		return
	}
	for r.count > 0 && (r.count == len(r.entries) || r.size+len(line) > r.maxBytes) {
		r.size -= len(r.entries[r.start].Line)
		r.entries[r.start] = Entry{}
		r.start = (r.start + 1) % len(r.entries)
		r.count--
	}
	r.seq++
	r.entries[(r.start+r.count)%len(r.entries)] = Entry{Seq: r.seq, At: r.now(), Level: level, Line: line}
	r.count++
	r.size += len(line)
}

// Snapshot returns an independent copy of the buffered lines, oldest first, so
// a slow reader never holds back logging.
func (r *Ring) Snapshot() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Entry, r.count)
	for i := range out {
		out[i] = r.entries[(r.start+i)%len(r.entries)]
		out[i].Line = bytes.Clone(out[i].Line)
	}
	return out
}

// CountSince counts the errors (error and above) and warnings still buffered
// that were written at or after since. Evicted lines are not counted.
func (r *Ring) CountSince(since time.Time) (errors, warnings int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := 0; i < r.count; i++ {
		e := &r.entries[(r.start+i)%len(r.entries)]
		if e.At.Before(since) {
			continue
		}
		switch e.Level {
		case zerolog.ErrorLevel, zerolog.FatalLevel, zerolog.PanicLevel:
			errors++
		case zerolog.WarnLevel:
			warnings++
		}
	}
	return errors, warnings
}

// truncateLine rebuilds an oversized line as a smaller JSON object, because
// cutting the raw bytes would leave invalid JSON. It keeps the common fields and
// an excerpt of the original line, and marks the result as truncated.
func truncateLine(line []byte, limit int) []byte {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(line, &fields)
	kept := map[string]any{"truncated": true, "original_bytes": len(line)}
	for name, max := range map[string]int{
		zerolog.TimestampFieldName: 64, zerolog.LevelFieldName: 16, "type": 32, "component": 128,
		"profile": 128, "request_id": 64, zerolog.MessageFieldName: limit / 16,
	} {
		raw, ok := fields[name]
		if !ok {
			continue
		}
		var text string
		if json.Unmarshal(raw, &text) == nil {
			kept[name] = clip(text, max)
		} else if len(raw) <= max {
			kept[name] = raw // the numeric timestamp
		}
	}
	// JSON escaping can expand the excerpt, so halve it until the object fits.
	for size := limit / 2; ; size /= 2 {
		kept["excerpt"] = clip(string(line), size)
		var out bytes.Buffer
		encoder := json.NewEncoder(&out)
		encoder.SetEscapeHTML(false)
		err := encoder.Encode(kept)
		encoded := bytes.TrimRight(out.Bytes(), "\n")
		if err == nil && len(encoded) <= limit {
			return bytes.Clone(encoded)
		}
		if size == 0 {
			return []byte(`{"truncated":true}`)
		}
	}
}

// clip cuts text to at most max bytes without leaving a broken UTF-8 rune.
func clip(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return strings.ToValidUTF8(text[:max], "")
}

// capture copies every line into the buffer and forwards it unchanged to the
// configured output, so the console or JSON format on stdout is not affected.
type capture struct {
	ring *Ring
	next io.Writer
}

// Capture wraps the final log writer. zerolog hands it the JSON form of each
// event even when next renders it as console text.
func Capture(ring *Ring, next io.Writer) zerolog.LevelWriter { return capture{ring, next} }

func (c capture) Write(p []byte) (int, error) {
	c.ring.Append(zerolog.NoLevel, p)
	return c.next.Write(p)
}

func (c capture) WriteLevel(level zerolog.Level, p []byte) (int, error) {
	c.ring.Append(level, p)
	if next, ok := c.next.(zerolog.LevelWriter); ok {
		return next.WriteLevel(level, p)
	}
	return c.next.Write(p)
}
