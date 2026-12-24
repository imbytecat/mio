package logs

import (
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestSparing(t *testing.T) {
	var out strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)
	synctest.Test(t, func(t *testing.T) {
		s := NewSparing()
		for i := range 1000 {
			s.Warn("refused", "ip", i)
		}
		if n := strings.Count(out.String(), "\n"); n != sparingBurst || strings.Contains(out.String(), "omitted") {
			t.Errorf("%d lines:\n%s", n, out.String())
		}
		time.Sleep(sparingEvery)
		out.Reset()
		s.Warn("refused", "ip", "last")
		s.Warn("refused", "ip", "more")
		if got := out.String(); !strings.Contains(got, "ip=last omitted=990") || strings.Contains(got, "more") {
			t.Errorf("then:\n%s", got)
		}
	})
}
