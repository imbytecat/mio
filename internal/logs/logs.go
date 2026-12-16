// Package logs is Mio's log. Records go to stderr as text or JSON, and the
// most recent ones stay in memory for the panel. Every record is redacted on
// the way, so the links of subscriptions and devices, which carry tokens,
// never reach either.
package logs

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Keep is how many records the panel can show.
const Keep = 1000

// Entry is a record as the panel shows it.
type Entry struct {
	// Seq orders entries, also across restarts: it is the time in
	// microseconds, raised when needed to stay increasing.
	Seq   int64
	Time  int64 // unix milliseconds
	Level string
	Msg   string
	Attrs []Field
}

// Field is an attribute. Keys inside groups are joined with dots.
type Field struct {
	Key   string
	Value string
}

var current atomic.Pointer[recorder]

func init() { current.Store(newRecorder(slog.LevelInfo, Keep)) }

// ParseLevel reads debug, info, warn or error.
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("日志级别 %q 无效，可选 debug、info、warn、error", s)
}

// LevelName is "debug", "info", "warn" or "error".
func LevelName(l slog.Level) string {
	switch {
	case l < slog.LevelInfo:
		return "debug"
	case l < slog.LevelWarn:
		return "info"
	case l < slog.LevelError:
		return "warn"
	}
	return "error"
}

// Setup sends slog's default logger, and with it the standard log package,
// to w as "text" or "json", recording min and above, and starts keeping
// records for the panel.
func Setup(w io.Writer, min slog.Level, format string) error {
	opts := &slog.HandlerOptions{Level: min}
	var out slog.Handler
	switch format {
	case "text":
		out = slog.NewTextHandler(w, opts)
	case "json":
		out = slog.NewJSONHandler(w, opts)
	default:
		return fmt.Errorf("日志格式 %q 无效，可选 text、json", format)
	}
	rec := newRecorder(min, Keep)
	current.Store(rec)
	slog.SetDefault(slog.New(&handler{out: out, rec: rec}))
	return nil
}

// Level is the lowest level being recorded.
func Level() slog.Level { return current.Load().level }

// Recent returns the kept records newer than seq, oldest first.
func Recent(seq int64) []Entry { return current.Load().since(seq) }

// Since is the time elapsed since start, rounded to what is worth reading.
func Since(start time.Time) time.Duration {
	d := time.Since(start)
	switch {
	case d < time.Millisecond:
		return d.Round(time.Microsecond)
	case d < time.Second:
		return d.Round(100 * time.Microsecond)
	}
	return d.Round(time.Millisecond)
}

// recorder keeps the most recent entries in a ring.
type recorder struct {
	level slog.Level

	mu      sync.Mutex
	buf     []Entry
	next    int // where the next entry goes
	full    bool
	last    int64
	changed chan struct{}
}

func newRecorder(level slog.Level, size int) *recorder {
	return &recorder{level: level, buf: make([]Entry, size)}
}

func (r *recorder) add(t time.Time, level slog.Level, msg string, attrs []Field) {
	if t.IsZero() {
		t = time.Now()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last = max(t.UnixMicro(), r.last+1)
	r.buf[r.next] = Entry{Seq: r.last, Time: t.UnixMilli(), Level: LevelName(level), Msg: msg, Attrs: attrs}
	r.next = (r.next + 1) % len(r.buf)
	if r.next == 0 {
		r.full = true
	}
	if r.changed != nil {
		close(r.changed)
		r.changed = nil
	}
}

// Watch returns one consistent snapshot and a notification that the
// snapshot is stale. Slow readers never block writers or grow a queue.
func Watch(after int64) ([]Entry, <-chan struct{}) {
	r := current.Load()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.changed == nil {
		r.changed = make(chan struct{})
	}
	return r.sinceLocked(after), r.changed
}

func (r *recorder) since(seq int64) []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sinceLocked(seq)
}

func (r *recorder) sinceLocked(seq int64) []Entry {
	n, start := r.next, 0
	if r.full {
		n, start = len(r.buf), r.next
	}
	out := []Entry{}
	for i := range n {
		if e := r.buf[(start+i)%len(r.buf)]; e.Seq > seq {
			out = append(out, e)
		}
	}
	return out
}

// handler redacts each record, keeps it and passes it on to out.
type handler struct {
	out    slog.Handler
	rec    *recorder
	attrs  []Field // added with WithAttrs
	prefix string  // the open groups, each followed by a dot
}

func (h *handler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.rec.level
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	clean := slog.NewRecord(r.Time, r.Level, Redact(r.Message), r.PC)
	fields := slices.Clone(h.attrs)
	r.Attrs(func(a slog.Attr) bool {
		a = redactAttr(a)
		clean.AddAttrs(a)
		fields = flatten(fields, h.prefix, a)
		return true
	})
	if fields == nil {
		fields = []Field{}
	}
	h.rec.add(r.Time, r.Level, clean.Message, fields)
	return h.out.Handle(ctx, clean)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	clean := make([]slog.Attr, len(attrs))
	fields := slices.Clone(h.attrs)
	for i, a := range attrs {
		clean[i] = redactAttr(a)
		fields = flatten(fields, h.prefix, clean[i])
	}
	next := *h
	next.out = h.out.WithAttrs(clean)
	next.attrs = fields
	return &next
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := *h
	next.out = h.out.WithGroup(name)
	next.prefix = h.prefix + name + "."
	return &next
}

func flatten(fields []Field, prefix string, a slog.Attr) []Field {
	if a.Equal(slog.Attr{}) {
		return fields
	}
	if a.Value.Kind() != slog.KindGroup {
		return append(fields, Field{Key: prefix + a.Key, Value: text(a.Value)})
	}
	if a.Key != "" {
		prefix += a.Key + "."
	}
	for _, g := range a.Value.Group() {
		fields = flatten(fields, prefix, g)
	}
	return fields
}

func text(v slog.Value) string {
	if v.Kind() == slog.KindTime {
		return v.Time().Format(time.RFC3339)
	}
	return v.String()
}
