package logs

import (
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestCaught(t *testing.T) {
	if err := Setup(io.Discard, slog.LevelInfo, "text"); err != nil {
		t.Fatal(err)
	}
	var list []int
	first := func() int { return list[0] }
	run := func() (n int, err error) {
		defer Caught(&err)
		return first(), nil
	}
	if _, err := run(); err != ErrCrash {
		t.Fatalf("error: %v", err)
	}
	all := Recent(0)
	said := all[len(all)-1]
	fields := map[string]string{}
	for _, f := range said.Attrs {
		fields[f.Key] = f.Value
	}
	if said.Level != LevelName(slog.LevelError) || !strings.Contains(fields["error"], "index out of range") {
		t.Errorf("log: %+v", said)
	}
	if way := fields["stack"]; !strings.HasPrefix(way, "logs.TestCaught.func1 (crash_test.go:") ||
		!strings.Contains(way, " ← logs.TestCaught.func2 (crash_test.go:") {
		t.Errorf("stack: %s", way)
	}

	fine := func() (err error) {
		defer Caught(&err)
		return io.EOF
	}
	if err := fine(); err != io.EOF {
		t.Errorf("an error of its own: %v", err)
	}
}
