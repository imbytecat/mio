// Package script runs the JavaScript that finds nodes where there is no
// subscription, such as on a web page or behind an API. A script has a function
// main, which gets variables, such as a password, fetches what it needs, and
// returns the nodes. fetch is all that leads out of it, and goes through a client
// that whoever runs the script gives it. A script is stopped when it takes too
// long or too much memory. What is wrong with one is a download.ScriptError.
//
// No other package knows the engine, so that it can be exchanged for another.
package script

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/eventloop"
	"github.com/MoeForge/moejs/webapi"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/logs"
)

const (
	// maxCode is how long a script can be, and maxBody what it returns.
	maxCode = 512 << 10
	maxBody = 16 << 20
	// maxMemory is what it can take while it runs.
	maxMemory = 128 << 20
	// Of what it says besides, this much is kept.
	maxConsole   = 64 << 10
	maxVariables = 50
	maxText      = 300
)

var (
	// maxWork is how long it can compute.
	maxWork = 5 * time.Second
	// maxTime is how long it can run, with all it waits for.
	maxTime = time.Minute
)

// Output is what comes out of a script.
type Output struct {
	// Body is what main returned: a text or a response as it is, anything else as
	// JSON.
	Body []byte
	// Console has what the script wrote there, each on a line of its own.
	Console string
	// Variables are the names of those it asked for.
	Variables []string
}

// Check fails for a script that cannot run.
func Check(code string) error {
	r := runner{}
	return r.run(context.Background(), code, nil)
}

// Run has the main function of a script find nodes, and fetch through client what
// it needs for that. It stops when ctx ends, with the error of that. The output
// also tells what there was before it failed.
func Run(ctx context.Context, code string, env map[string]string, client *http.Client) (Output, error) {
	r := runner{env: env, whole: true}
	err := r.run(ctx, code, client)
	return r.out, err
}

// runner runs a script once.
type runner struct {
	env map[string]string
	// whole says that main is to run, and not just what defines it.
	whole bool
	out   Output

	rt   *moejs.Runtime
	loop *eventloop.Loop
	// done says that main came to an end, or to err.
	done bool
	err  error

	ctx context.Context
	// left is how long it may still compute, since when it does.
	left  time.Duration
	since time.Time
	late  *time.Timer
	works bool
}

// turn has one script compute after the other, but not while they wait for an
// answer.
var turn = make(chan struct{}, 1)

var errSlow = &download.ScriptError{Text: fmt.Sprintf("脚本的计算时间超过 %d 秒，已停止", maxWork/time.Second)}

// work waits for the turn of a script.
func (r *runner) work() error {
	select {
	case turn <- struct{}{}:
	case <-r.ctx.Done():
		return r.ctx.Err()
	}
	r.works, r.since = true, time.Now()
	r.late = time.AfterFunc(r.left, func() { r.loop.Interrupt(errSlow) })
	return nil
}

// rest ends it.
func (r *runner) rest() {
	if r.works {
		r.late.Stop()
		r.works, r.left = false, r.left-time.Since(r.since)
		<-turn
	}
}

func (r *runner) run(awaited context.Context, code string, client *http.Client) (err error) {
	if len(code) > maxCode {
		return &download.ScriptError{Text: fmt.Sprintf("脚本不能超过 %d KB", maxCode>>10)}
	}
	defer logs.Caught(&err)
	ctx, stop := context.WithTimeout(awaited, maxTime)
	defer stop()
	r.ctx, r.left = ctx, maxWork
	// Scripts bring along what an engine is missing, for which its builtins have
	// to be theirs.
	r.rt = moejs.NewRuntime(moejs.Options{MemoryLimit: maxMemory, MutableIntrinsics: true})
	if r.loop, err = eventloop.New(r.rt, eventloop.Options{OnIdle: r.rest, OnWake: r.work}); err != nil {
		return r.explain(err)
	}
	api, err := webapi.Install(r.loop, webapi.Options{Client: client, Context: ctx})
	if err != nil {
		return r.explain(err)
	}
	defer api.Close()
	defer context.AfterFunc(ctx, func() { r.loop.Interrupt(ctx.Err()) })()
	if err = r.work(); err == nil {
		defer r.rest()
		if err = r.loop.Run(func(*moejs.Runtime) error { return r.start(code) }); err == nil {
			err = r.err
		}
	}
	if gone := awaited.Err(); gone != nil {
		r.out = Output{}
		return gone
	}
	if err == nil && r.whole && !r.done {
		// It waits for something that nothing will come of.
		err = errNothing
	}
	return r.explain(err)
}

var errNothing = &download.ScriptError{Text: "脚本的 main 函数未返回内容"}

// start runs a script to where it has a main function, and then that.
func (r *runner) start(code string) error {
	ctx, stop := context.WithTimeout(r.ctx, r.left)
	defer stop()
	script, err := moejs.CompileScriptWith(file, code, moejs.CompileOptions{Context: ctx})
	if err != nil {
		return err
	}
	call, err := r.prepare()
	if err != nil {
		return err
	}
	if _, err = r.rt.RunScript(script); err != nil {
		return err
	}
	main, err := r.rt.RunScript(findMain)
	if err != nil {
		return err
	}
	if main.IsUndefined() {
		return &download.ScriptError{Text: "脚本缺少 main 函数"}
	}
	if !r.whole {
		r.loop.StopNoWait()
		return nil
	}
	_, err = r.rt.CallFunction(call, moejs.Undefined(), main)
	return err
}

// file is what a script is called where it says where something is in it.
const file = "脚本"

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

// prepare makes the runtime ready for a script, and gives what calls main.
func (r *runner) prepare() (moejs.Value, error) {
	env := r.env
	if env == nil {
		env = map[string]string{}
	}
	given, err := r.rt.FromGo(env)
	if err != nil {
		return given, err
	}
	args := []moejs.Value{given}
	for _, told := range []func(args []moejs.Value) error{
		func(args []moejs.Value) error { r.out.write(args[0].AsString().String()); return nil },
		func(args []moejs.Value) error { r.out.ask(args[0].AsString().String()); return nil },
		func(args []moejs.Value) error {
			err := r.out.take(r.rt, args[0])
			if errors.As(err, new(*moejs.Exception)) {
				// It is an error like any other in the script.
				return err
			}
			r.end(err)
			return nil
		},
		func(args []moejs.Value) error {
			r.end(at(lineOf(args[1].AsString().String()), args[0].AsString().String()))
			return nil
		},
	} {
		f, err := r.rt.FromGo(moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			return moejs.Undefined(), told(args)
		}))
		if err != nil {
			return f, err
		}
		args = append(args, f)
	}
	call, err := r.rt.RunScript(setup)
	if err != nil {
		return call, err
	}
	return r.rt.CallFunction(call, moejs.Undefined(), args...)
}

// end is when main has come to an end. What it left running is of no use.
func (r *runner) end(err error) {
	r.done, r.err = true, err
	r.loop.StopNoWait()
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

// take keeps what main returned.
func (o *Output) take(rt *moejs.Runtime, v moejs.Value) (err error) {
	switch {
	case v.IsNullish():
		return errNothing
	case v.IsString():
		o.Body = []byte(v.AsString().String())
	default:
		if o.Body, err = rt.AppendJSON(nil, v); err != nil {
			o.Body = nil
			return err
		}
	}
	if len(o.Body) > maxBody {
		o.Body = nil
		return &download.ScriptError{Text: fmt.Sprintf("脚本返回的内容超过 %d MB", maxBody>>20)}
	}
	return nil
}

// explain says what went wrong to whoever wrote the script.
func (r *runner) explain(err error) error {
	var (
		known   *download.ScriptError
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
		return &download.ScriptError{Text: fmt.Sprintf("脚本使用的内存超过 %d MB，已停止", maxMemory>>20)}
	case r.ctx.Err() != nil:
		return &download.ScriptError{Text: fmt.Sprintf("脚本运行超过 %d 秒，已停止", maxTime/time.Second)}
	case errors.As(err, &stopped), errors.Is(err, context.DeadlineExceeded):
		return errSlow
	case errors.As(err, &thrown):
		return at(lineOf(r.rt.StackTrace(thrown)), thrown.Error())
	}
	slog.Error("无法运行脚本", "error", err)
	return &download.ScriptError{Text: "脚本无法运行，详情见日志"}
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
func at(line int, what string) *download.ScriptError {
	what = strings.TrimPrefix(what, "Error: ")
	left := maxText
	for i := range what {
		if left--; left < 0 {
			what = what[:i] + "…"
			break
		}
	}
	where := "脚本"
	if line > 0 {
		where += fmt.Sprintf("第 %d 行", line)
	}
	return &download.ScriptError{Line: line, Text: where + "：" + what}
}
