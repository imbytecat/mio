package logs

import (
	"log/slog"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// A few lines at once, then one every ten seconds.
const (
	sparingBurst = 10
	sparingEvery = 10 * time.Second
)

// Sparing logs what anyone can cause, such as wrong passwords. Someone who
// tries thousands of them does not push everything else out of the log.
type Sparing struct {
	mu      sync.Mutex
	lines   *rate.Limiter
	omitted int
}

func NewSparing() *Sparing {
	return &Sparing{lines: rate.NewLimiter(rate.Every(sparingEvery), sparingBurst)}
}

// Warn logs a warning, or counts it for the next one that is logged.
func (s *Sparing) Warn(msg string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.lines.Allow() {
		s.omitted++
		return
	}
	if s.omitted > 0 {
		args = append(args, "omitted", s.omitted)
		s.omitted = 0
	}
	slog.Warn(msg, args...)
}
