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
	// ringReservedShare keeps one part in four of the lines and bytes for warnings
	// and above, so a flood of debug or info lines cannot evict them.
	ringReservedShare = 4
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
// bytes and bytes per line. Warnings and above have a reserved part of those
// limits. It is safe for concurrent use and never touches disk.
type Ring struct {
	mu                              sync.Mutex
	routine, important              queue // each one oldest first
	maxLines, maxBytes, maxLineSize int
	seq                             uint64
	now                             func() time.Time
}

// queue is a FIFO of entries with its byte total.
type queue struct {
	entries []Entry
	size    int
}

func (q *queue) push(e Entry) {
	q.entries = append(q.entries, e)
	q.size += len(e.Line)
}

// pop drops the oldest entry; clearing the slot releases its line, and a later
// append reallocates the backing array without the dropped slots.
func (q *queue) pop() {
	q.size -= len(q.entries[0].Line)
	q.entries[0] = Entry{}
	q.entries = q.entries[1:]
}

// NewRing builds a buffer with explicit limits; production code uses Recent.
func NewRing(maxLines, maxBytes, maxLineBytes int) *Ring {
	return &Ring{maxLines: maxLines, maxBytes: maxBytes, maxLineSize: maxLineBytes, now: time.Now}
}

var recent = NewRing(ringMaxLines, ringMaxBytes, ringMaxLineBytes)

// Recent is the process-wide buffer. Its content is lost on restart.
func Recent() *Ring { return recent }

// important reports the levels that have reserved space. Lines without a level
// (audit) are routine.
func important(level zerolog.Level) bool {
	return level >= zerolog.WarnLevel && level <= zerolog.PanicLevel
}

// Append stores a copy of one log line, evicting older ones until both the line
// count and the byte budget hold. The caller may reuse p afterwards.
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
	if r.maxLines == 0 || len(line) > r.maxBytes {
		return
	}
	r.seq++
	entry := Entry{Seq: r.seq, At: r.now(), Level: level, Line: line}
	if important(level) {
		r.important.push(entry)
	} else {
		r.routine.push(entry)
	}
	for len(r.routine.entries)+len(r.important.entries) > r.maxLines || r.routine.size+r.important.size > r.maxBytes {
		r.victim().pop()
	}
}

// victim selects the queue that loses its oldest line. While the important lines
// fit their reserve only routine ones are dropped; beyond it, age decides. The
// caller holds the lock and at least one queue has entries.
func (r *Ring) victim() *queue {
	switch {
	case len(r.important.entries) == 0:
		return &r.routine
	case len(r.routine.entries) == 0:
		return &r.important
	case len(r.important.entries) <= r.maxLines/ringReservedShare && r.important.size <= r.maxBytes/ringReservedShare:
		return &r.routine
	case r.important.entries[0].Seq < r.routine.entries[0].Seq:
		return &r.important
	}
	return &r.routine
}

// Snapshot returns an independent copy of the buffered lines in arrival order,
// so a slow reader never holds back logging.
func (r *Ring) Snapshot() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, b := r.routine.entries, r.important.entries
	out := make([]Entry, 0, len(a)+len(b))
	for len(a) > 0 || len(b) > 0 {
		from := &a
		if len(a) == 0 || len(b) > 0 && b[0].Seq < a[0].Seq {
			from = &b
		}
		entry := (*from)[0]
		*from = (*from)[1:]
		entry.Line = bytes.Clone(entry.Line)
		out = append(out, entry)
	}
	return out
}

// CountSince counts the errors (error and above) and warnings still buffered
// that were written at or after since. Evicted lines are not counted.
func (r *Ring) CountSince(since time.Time) (errors, warnings int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.important.entries {
		switch {
		case e.At.Before(since):
		case e.Level == zerolog.WarnLevel:
			warnings++
		default:
			errors++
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
