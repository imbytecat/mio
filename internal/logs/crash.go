package logs

import (
	"errors"
	"fmt"
	"log/slog"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrCrash is what a crash of Mio is to whoever asked for something.
var ErrCrash = errors.New("Mio 内部错误，详情见日志")

// Caught has the function that defers it return a crash as an error, so that
// what else Mio does goes on. The log says where it was.
func Caught(err *error) {
	if v := recover(); v != nil {
		slog.Error("Mio 内部错误", "error", fmt.Sprint(v), "stack", stack())
		*err = ErrCrash
	}
}

// stack is the way to where a panic was, from there on, in one line.
func stack() string {
	const most = 12
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(0, pcs)])
	var way []string
	for more := true; more && len(way) < most; {
		var f runtime.Frame
		f, more = frames.Next()
		switch {
		case f.Function == "runtime.gopanic":
			// What was before is about the panic itself.
			way = nil
		case !strings.HasPrefix(f.Function, "runtime."):
			way = append(way, fmt.Sprintf("%s (%s:%d)", path.Base(f.Function), filepath.Base(f.File), f.Line))
		}
	}
	return strings.Join(way, " ← ")
}
