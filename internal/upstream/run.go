package upstream

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/script"
)

const (
	// maxRequests is how often a script can ask for something, and maxAnswers how
	// much it gets in all.
	maxRequests = 100
	maxAnswers  = 32 << 20
	// maxKept is how much of an answer there is to look at, as nobody reads more,
	// and maxRoom how much of all of them.
	maxKept = 1 << 20
	maxRoom = 4 << 20
	// maxRuns is of how many scripts it is known what they did.
	maxRuns = 10
)

// Run is what a script did to get the content of a download.
type Run struct {
	// Console has what it wrote there, and Variables are the names of those it
	// asked for.
	Console   string
	Variables []string
	Requests  []Exchange
	// Err is why there is nothing.
	Err error
}

// Exchange is a request of a script, and what came of it.
type Exchange struct {
	Method, URL string
	// Status is 0 when there was no answer, and Error says why nothing came.
	Status int
	Error  string
	// refused says that nothing ever will.
	refused bool
	// Body is what came, but for its end when that is Cut.
	Body []byte
	Cut  bool
}

// Ran is what the script of a download did the last time, nil when that is not
// known any more.
func (f *Fetcher) Ran(req download.Request) *Run { return f.runs.of(req.Key()) }

// runs are the last ones.
type runs struct {
	mu   sync.Mutex
	list []ran // the latest last
}

type ran struct {
	key string
	run *Run
}

func (r *runs) at(key string) int {
	return slices.IndexFunc(r.list, func(one ran) bool { return one.key == key })
}

func (r *runs) of(key string) *Run {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.at(key); i >= 0 {
		return r.list[i].run
	}
	return nil
}

func (r *runs) keep(key string, run *Run) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := r.at(key); i >= 0 {
		r.list = slices.Delete(r.list, i, i+1)
	}
	if run != nil {
		r.list = append(r.list, ran{key, run})
		r.list = slices.Delete(r.list, 0, max(0, len(r.list)-maxRuns))
	}
}

func (r *runs) move(from, to string) { r.keep(to, r.of(from)) }

// origins are where a script went, without what may be a secret in it.
func (r *Run) origins() string {
	var out []string
	for _, x := range r.Requests {
		if o := logs.Origin(x.URL); !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	return strings.Join(out, ", ")
}

// blame finishes the run of a script that came to an error, if there was one:
// not the script is to blame when something it asked for did not come. Few of
// them say so, and none says where from.
func (r *Run) blame(err error) error {
	var wrong *download.ScriptError
	if r == nil || !errors.As(err, &wrong) {
		return err
	}
	r.Err = err
	for _, x := range slices.Backward(r.Requests) {
		if x.Error == "" && x.Status < 300 {
			continue
		}
		text, code, from := wrong.Text, fmt.Sprintf("HTTP %d", x.Status), x.URL
		if u, err := url.Parse(from); err == nil {
			from = u.Host
		}
		switch said := cmp.Or(x.Error, "服务器返回 "+code); {
		case strings.HasSuffix(text, "："+said):
			// The script did nothing about it, so where in it does not matter.
			text = said + "（" + from + "）"
		case !strings.Contains(text, cmp.Or(x.Error, code)):
			text += "（" + from + "：" + said + "）"
		}
		if r.Err = (&download.ScriptError{Line: wrong.Line, Text: text}); !x.refused {
			// There may be an answer some other time.
			r.Err = &download.Junk{Err: r.Err}
		}
		break
	}
	return r.Err
}

// run has the script of a download get its content.
func (f *Fetcher) run(ctx context.Context, req download.Request) (response, error) {
	client, err := f.clientFor(req.Proxy)
	if err != nil {
		return response{}, err
	}
	a := &asker{fetcher: f, client: client, own: req.Proxy != "", room: maxRoom}
	a.left.Store(maxAnswers)
	through := *client
	through.Transport = a
	out, err := script.Run(ctx, req.Script, req.Env, &through)
	res := a.over()
	res.body, res.run.Console, res.run.Variables = out.Body, out.Console, out.Variables
	return res, err
}

// asker carries the requests of a script, and writes down what comes of them.
type asker struct {
	fetcher *Fetcher
	client  *http.Client
	// own says that the client goes through a proxy of the download itself.
	own  bool
	left atomic.Int64 // to download

	mu    sync.Mutex
	asked []*Exchange
	room  int // for what there is to look at
	got   response
}

type exchangeKey struct{}

var errTooMany = fmt.Errorf("脚本的请求超过 %d 次", maxRequests)

// begin writes down a request, unless it is where the one before was sent.
func (a *asker) begin(r *http.Request) (*Exchange, error) {
	if r.Response != nil && r.Response.Request != nil {
		if x, ok := r.Response.Request.Context().Value(exchangeKey{}).(*Exchange); ok {
			return x, nil
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.asked) == maxRequests {
		return nil, errTooMany
	}
	x := &Exchange{Method: r.Method, URL: r.URL.String(), Error: "请求未完成"}
	a.asked = append(a.asked, x)
	return x, nil
}

func (a *asker) RoundTrip(r *http.Request) (*http.Response, error) {
	x, err := a.begin(r)
	if err != nil {
		return nil, err
	}
	resp, body, err := a.ask(r.WithContext(context.WithValue(r.Context(), exchangeKey{}, x)))
	a.mu.Lock()
	defer a.mu.Unlock()
	if resp != nil {
		x.Status = resp.StatusCode
		a.got.info = cmp.Or(a.got.info, usageOf(resp.Header))
		a.got.title = cmp.Or(a.got.title, titleOf(resp.Header))
	}
	if err != nil {
		x.Error, x.refused = err.Error(), err == errInsideScript || err == errPlain
		return nil, err
	}
	part := body[:min(len(body), maxKept, a.room)]
	a.room -= len(part)
	x.Error, x.Body, x.Cut = "", bytes.Clone(part), len(part) < len(body)
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// errInsideScript is download.ErrInside for what a script asks for.
var errInsideScript = errors.New("该脚本由 Agent 编写或修改，仅可访问公网地址，如需访问内网，请在面板中修改脚本")

// errPlain keeps what a script sends from whoever runs a proxy that an agent
// named.
var errPlain = errors.New("该下载代理由 Agent 设置，仅可用于 https:// 地址，如需访问 http:// 地址，请在面板中设置代理")

// ask sends a request and reads all that comes back.
func (a *asker) ask(r *http.Request) (*http.Response, []byte, error) {
	ctx, cancel := context.WithTimeout(r.Context(), timeout(download.Nodes))
	defer cancel()
	r = r.Clone(ctx)
	if !spell(r) {
		return nil, nil, errors.New("地址格式有误")
	}
	if boundsOf(ctx).proxyOutside && r.URL.Scheme != "https" {
		return nil, nil, errPlain
	}
	if r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", userAgent)
	}
	// net/http asks for what it can unpack, and only unpacks what it asked for.
	r.Header.Del("Accept-Encoding")
	var resp *http.Response
	free, err := a.fetcher.slot(ctx, r.URL.String())
	if err == nil {
		defer free()
		resp, err = a.client.Transport.RoundTrip(r)
	}
	switch {
	case errors.Is(err, download.ErrInside) && boundsOf(ctx).outside:
		return nil, nil, errInsideScript
	case errors.Is(err, errInward):
		return nil, nil, errInward
	case err != nil:
		return nil, nil, errors.New(unanswered(r, proxyOf(a.client, r), a.own, err))
	}
	defer resp.Body.Close()
	body, err := receive(ctx, resp.Body, &a.left)
	return resp, body, err
}

// over is what there was when the script came to an end. What it still waits for
// is of no use.
func (a *asker) over() response {
	a.mu.Lock()
	defer a.mu.Unlock()
	res := a.got
	res.run = new(Run)
	for _, x := range a.asked {
		res.run.Requests = append(res.run.Requests, *x)
	}
	return res
}
