// Package script runs the JavaScript that finds nodes in what an address has
// instead of a subscription. A script has a function main, which gets the
// content and variables, such as a password, and returns the nodes. It reaches
// nothing else, be it a file or another address, and is stopped when it takes
// too long or too much memory.
//
// No other package knows the engine, so that it can be exchanged for another.
package script

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/MoeForge/moejs"

	"github.com/imbytecat/mio/internal/logs"
)

const (
	// maxCode is how long a script can be, and maxBody what it returns.
	maxCode = 256 << 10
	maxBody = 16 << 20
	// maxMemory is what it can take while it runs.
	maxMemory = 128 << 20
	// Of what it says besides, this much is kept.
	maxConsole   = 64 << 10
	maxVariables = 50
	maxText      = 300
)

// maxTime is how long it can run.
var maxTime = 5 * time.Second

// Error is what is wrong with a script, or went wrong in it.
type Error struct {
	// Line is where, 0 when that is not known.
	Line int
	Text string
	// slow is for one that took too long.
	slow bool
}

func (e *Error) Error() string { return e.Text }

// Unfinished reports whether a script was stopped on its way: it took too long,
// or nobody waits for it any more. It may well come to an end the next time.
func Unfinished(err error) bool {
	e := (*Error)(nil)
	return errors.As(err, &e) && e.slow || Abandoned(err)
}

// Abandoned reports whether a script was stopped because its context ended.
func Abandoned(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// Output is what comes out of a script.
type Output struct {
	// Body is what main returned: a text as it is, anything else as JSON.
	Body []byte
	// Console has what the script wrote there, each on a line of its own.
	Console string
	// Variables are the names of those it asked for.
	Variables []string
}

// Check fails for a script that cannot run.
func Check(code string) error {
	_, err := run(context.Background(), code, nil, nil)
	return err
}

// Run has the main function of a script read what was downloaded, as the text a
// browser would take it for. It stops when ctx ends, with the error of that. The
// output also tells what there was before it failed.
func Run(ctx context.Context, code string, content []byte, env map[string]string) (Output, error) {
	text := strings.ToValidUTF8(strings.TrimPrefix(string(content), "\ufeff"), "\ufffd")
	return run(ctx, code, &text, env)
}

// alone has one script run after the other, so that they take the memory of one.
var alone sync.Mutex

// run starts a script, and calls its main function when there is a content.
func run(awaited context.Context, code string, content *string, env map[string]string) (out Output, err error) {
	if len(code) > maxCode {
		return out, &Error{Text: fmt.Sprintf("解析脚本不能超过 %d KB", maxCode>>10)}
	}
	alone.Lock()
	defer alone.Unlock()
	defer logs.Caught(&err)
	ctx, stop := context.WithTimeout(awaited, maxTime)
	defer stop()
	// Scripts bring along what an engine is missing, for which its builtins have
	// to be theirs.
	rt := moejs.NewRuntime(moejs.Options{MemoryLimit: maxMemory, MutableIntrinsics: true})
	err = rt.RunContext(ctx, func(*moejs.Runtime) error {
		script, err := moejs.CompileScriptWith(file, code, moejs.CompileOptions{Context: ctx})
		if err != nil {
			return err
		}
		given, err := out.listen(rt, env)
		if err != nil {
			return err
		}
		if _, err = rt.RunScript(script); err != nil {
			return err
		}
		main, err := rt.RunScript(findMain)
		if err != nil {
			return err
		}
		if main.IsUndefined() {
			return &Error{Text: "解析脚本缺少 main 函数"}
		}
		if content == nil {
			return nil
		}
		result, err := rt.CallFunction(main, moejs.Undefined(), moejs.String(*content), given)
		if err != nil {
			return err
		}
		return out.take(rt, result)
	})
	if gone := awaited.Err(); gone != nil {
		return Output{}, gone
	}
	return out, explain(rt, err)
}

// file is what a script is called where it says where something is in it.
const file = "解析脚本"

//go:embed setup.js
var setupCode string

var (
	setup    = own("setup.js", setupCode)
	findMain = own("main.js", "typeof main === 'function' ? main : undefined")
)

// own compiles a script of Mio itself.
func own(name, code string) *moejs.Script {
	s, err := moejs.CompileScript(name, code)
	if err != nil {
		panic(err)
	}
	return s
}

// listen makes a runtime ready for a script, and gives the variables for its main
// function.
func (o *Output) listen(rt *moejs.Runtime, env map[string]string) (moejs.Value, error) {
	if env == nil {
		env = map[string]string{}
	}
	given, err := rt.FromGo(env)
	if err != nil {
		return given, err
	}
	args := []moejs.Value{given}
	for _, hear := range []func(string){o.write, o.ask} {
		f, err := rt.FromGo(moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			hear(args[0].AsString().String())
			return moejs.Undefined(), nil
		}))
		if err != nil {
			return f, err
		}
		args = append(args, f)
	}
	prepare, err := rt.RunScript(setup)
	if err != nil {
		return prepare, err
	}
	return rt.CallFunction(prepare, moejs.Undefined(), args...)
}

func (o *Output) write(line string) {
	switch left := maxConsole - len(o.Console); {
	case left <= 0:
	case len(line) < left:
		o.Console += line + "\n"
	default:
		o.Console += strings.ToValidUTF8(line[:left], "") + "…\n"
	}
}

func (o *Output) ask(name string) {
	if name != "" && utf8.RuneCountInString(name) <= 64 && len(o.Variables) < maxVariables && !slices.Contains(o.Variables, name) {
		o.Variables = append(o.Variables, name)
	}
}

// take keeps what main returned, or its promise came to.
func (o *Output) take(rt *moejs.Runtime, v moejs.Value) (err error) {
	if state, result, ok := moejs.PromiseResult(v); ok {
		if v = result; state == moejs.PromiseRejected {
			return &moejs.Exception{Value: v}
		}
	}
	switch {
	case v.IsNullish():
		return &Error{Text: "解析脚本的 main 函数未返回内容"}
	case v.IsString():
		o.Body = []byte(v.AsString().String())
	default:
		if o.Body, err = rt.AppendJSON(nil, v); err != nil {
			return err
		}
	}
	if len(o.Body) > maxBody {
		o.Body = nil
		return &Error{Text: fmt.Sprintf("解析脚本返回的内容超过 %d MB", maxBody>>20)}
	}
	return nil
}

// explain says what went wrong to whoever wrote the script.
func explain(rt *moejs.Runtime, err error) error {
	var (
		known   *Error
		syntax  *moejs.SyntaxError
		thrown  *moejs.Exception
		stopped *moejs.InterruptedError
	)
	switch {
	case err == nil:
		return nil
	case errors.As(err, &known):
		return known
	case errors.As(err, &syntax):
		return at(syntax.Line, "SyntaxError: "+syntax.Message)
	case errors.Is(err, moejs.ErrMemoryLimit):
		return &Error{Text: fmt.Sprintf("解析脚本使用的内存超过 %d MB，已停止", maxMemory>>20)}
	case errors.As(err, &stopped), errors.Is(err, context.DeadlineExceeded):
		return &Error{Text: fmt.Sprintf("解析脚本运行超过 %d 秒，已停止", maxTime/time.Second), slow: true}
	case errors.As(err, &thrown):
		return at(lineOf(rt.StackTrace(thrown)), strings.TrimPrefix(thrown.Error(), "Error: "))
	}
	slog.Error("无法运行解析脚本", "error", err)
	return &Error{Text: "解析脚本无法运行，详情见日志"}
}

// frame is a place in a script, as the stack of an error has it.
var frame = regexp.MustCompile(`(?m)^ +at .*?` + file + `:(\d+):`)

// lineOf finds the line in a stack, which has the places last, behind a message
// of any length. It is 0 without one.
func lineOf(stack string) int {
	line := 0
	if found := frame.FindStringSubmatch(stack[max(0, len(stack)-maxCode):]); found != nil {
		line, _ = strconv.Atoi(found[1])
	}
	return line
}

// at is an error in a line of a script, or somewhere in it for 0.
func at(line int, what string) *Error {
	left := maxText
	for i := range what {
		if left--; left < 0 {
			what = what[:i] + "…"
			break
		}
	}
	where := "解析脚本"
	if line > 0 {
		where += fmt.Sprintf("第 %d 行", line)
	}
	return &Error{Line: line, Text: where + "：" + what}
}
