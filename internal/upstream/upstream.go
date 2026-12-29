// Package upstream downloads subscriptions, rule lists and Geo databases, and
// keeps the last good copy of each so devices and the panel never depend on
// the upstream being reachable at that moment.
package upstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/store"
)

// noun names a kind in log messages.
func noun(kind download.Kind) string {
	switch kind {
	case download.Nodes:
		return "订阅"
	case download.Rules:
		return "规则集"
	case download.Geo:
		return "GEO 数据库"
	}
	return "配置"
}

// userAgent matches what Mihomo sends, so subscription services return
// the Clash format.
const userAgent = "clash.meta/v1.19.36"

// Retry a failed background download only after this long.
const retryAfter = 5 * time.Minute

// timeout bounds one download. Geo databases are tens of megabytes.
func timeout(kind download.Kind) time.Duration {
	if kind == download.Geo {
		return 3 * time.Minute
	}
	return 30 * time.Second
}

func limit(kind download.Kind) int64 {
	switch kind {
	case download.Geo:
		return 64 << 20
	case download.Rules:
		return 32 << 20
	}
	return 16 << 20
}

type Fetcher struct {
	store   *store.Store
	client  *http.Client
	proxied sync.Map // proxy address → *http.Client
	slots   sync.Map // origin → chan struct{}
	titles  sync.Map // key → what the copy calls itself
	ctx     context.Context

	// unsaved has the last failures there was no way to write down, by their
	// key. A full disk must not have Mio download the same all day.
	unsaved sync.Map // key → failure

	// reading is held by whoever makes sense of what was downloaded, see Alone.
	reading sync.Mutex

	mu      sync.Mutex
	flights map[string]*flight // those in progress, by their key
	running sync.WaitGroup     // their attempts
}

// failure is an attempt that came to nothing.
type failure struct {
	attempted int64
	reason    string
}

// flight is a download in progress, which everyone who asks for it shares.
type flight struct {
	req  download.Request   // the latest
	stop context.CancelFunc // ends the attempt at work
	// judged says that the attempt has been checked, and again that what is
	// asked for has changed since.
	judged, again bool
	done          chan struct{}
	// What came of it, once it is done.
	sn  *store.Snapshot
	err error
}

// perHost is how many downloads from one host run at a time. Those from
// others do not wait for a host that hangs.
const perHost = 4

// New makes a Fetcher that stops its downloads when ctx ends.
func New(ctx context.Context, s *store.Store, client *http.Client) *Fetcher {
	own := *client
	own.CheckRedirect = redirected
	if own.Transport == nil {
		own.Transport = http.DefaultTransport
	}
	if t, ok := own.Transport.(*http.Transport); ok {
		own.Transport = newTransport(t)
	}
	return &Fetcher{store: s, client: &own, ctx: ctx, flights: map[string]*flight{}}
}

// Wait returns when no download uses the store any more. Nobody may ask for
// another by then.
func (f *Fetcher) Wait() { f.running.Wait() }

// Go does something about a download to its end, whether or not whoever asked
// for it still waits. Wait waits for it as well.
func (f *Fetcher) Go(work func(ctx context.Context)) { f.running.Go(func() { work(f.ctx) }) }

// State returns what is known about a download, without the body, or nil
// if it was never attempted.
func (f *Fetcher) State(req download.Request) *store.Snapshot {
	key := req.Key()
	sn, err := f.store.SnapshotInfo(key)
	if err != nil {
		sn = nil
	}
	if v, ok := f.unsaved.Load(key); ok {
		if sn == nil {
			sn = &store.Snapshot{Key: key}
		}
		last := v.(failure)
		sn.Attempted, sn.Error = last.attempted, last.reason
	}
	return sn
}

// Load returns the last good copy with its body, or nil if there is none.
func (f *Fetcher) Load(req download.Request) *store.Snapshot {
	sn, err := f.store.Snapshot(req.Key())
	if err != nil || sn.Fetched == 0 {
		return nil
	}
	return sn
}

// Running reports whether a download for req is in progress.
func (f *Fetcher) Running(req download.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.flights[req.Key()] != nil
}

// start has a download run in the background, unless it does already. When what
// is asked for has changed, one that goes another way starts over, and so does
// one that has been checked for what was asked for before. Whoever does not know
// of a change may still ask for that.
func (f *Fetcher) start(req download.Request, changed bool) *flight {
	key := req.Key()
	f.mu.Lock()
	defer f.mu.Unlock()
	fl := f.flights[key]
	switch {
	case fl == nil:
		fl = &flight{req: req, done: make(chan struct{})}
		f.flights[key] = fl
		f.attempt(key, fl)
	case changed:
		was := fl.req
		if fl.req = req; was.Way() != req.Way() {
			fl.again = true
			fl.stop()
		}
		fl.again = fl.again || fl.judged
	}
	return fl
}

// attempt has a flight try once, and again if it has to. The caller holds mu.
func (f *Fetcher) attempt(key string, fl *flight) {
	ctx, stop := context.WithCancel(f.ctx)
	req := fl.req
	fl.stop, fl.judged, fl.again = stop, false, false
	f.running.Go(func() {
		defer stop()
		sn, err := f.fetch(ctx, key, req, func(body []byte) error {
			// What is good may have changed on the way.
			f.mu.Lock()
			fl.judged = true
			check := fl.req.Check
			f.mu.Unlock()
			if check == nil {
				return nil
			}
			return check(body)
		})
		f.mu.Lock()
		defer f.mu.Unlock()
		if fl.again && f.ctx.Err() == nil {
			f.attempt(key, fl)
			return
		}
		delete(f.flights, key)
		fl.sn, fl.err = sn, err
		close(fl.done)
	})
}

// Alone waits for its turn to make sense of what was downloaded, which takes
// many times the memory for as long as it lasts. done ends it.
func (f *Fetcher) Alone() (done func()) {
	f.reading.Lock()
	return f.reading.Unlock
}

// passes checks what was downloaded, which may be anything.
func (f *Fetcher) passes(body []byte, check func(body []byte) error) (err error) {
	defer f.Alone()()
	defer logs.Caught(&err)
	return check(body)
}

// fetch downloads once and keeps what came of it.
func (f *Fetcher) fetch(ctx context.Context, key string, req download.Request, check func(body []byte) error) (*store.Snapshot, error) {
	slots, _ := f.slots.LoadOrStore(logs.Origin(req.URL), make(chan struct{}, perHost))
	slot := slots.(chan struct{})
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	start := time.Now()
	res, err := f.download(ctx, req)
	if err == nil {
		err = f.passes(res.body, check)
	}
	// What failed is tried again some time after it did.
	attempted := time.Now().Unix()
	if err != nil {
		// Being stopped is not the upstream's fault.
		if ctx.Err() != nil {
			slog.Debug(noun(req.Kind)+"下载已取消", "kind", req.Kind, "source", logs.Origin(req.URL))
			return nil, err
		}
		logDownload(req, start, res, err)
		f.fail(key, failure{attempted, err.Error()})
		return nil, err
	}
	logDownload(req, start, res, nil)
	sn := &store.Snapshot{Key: key, Way: req.Way(), Info: res.info, Fetched: attempted, Attempted: attempted, Body: res.body}
	if err := f.store.PutSnapshot(sn); err != nil {
		slog.Error("无法保存下载的内容", "kind", req.Kind, "source", logs.Origin(req.URL), "error", err)
		f.fail(key, failure{attempted, err.Error()})
		return nil, err
	}
	f.unsaved.Delete(key)
	f.titles.Store(key, res.title)
	return sn, nil
}

// fail records an attempt that came to nothing.
func (f *Fetcher) fail(key string, last failure) {
	if f.store.FailSnapshot(key, last.attempted, last.reason) == nil {
		f.unsaved.Delete(key)
	} else {
		f.unsaved.Store(key, last)
	}
}

// Fetch downloads now. Concurrent calls for the same request share one
// download, which goes on when those who wait for it are gone. A failure is
// recorded but keeps the previous good body.
func (f *Fetcher) Fetch(ctx context.Context, req download.Request) (*store.Snapshot, error) {
	fl := f.start(req, false)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-fl.done:
		return fl.sn, fl.err
	}
}

// passed reports whether some time has gone by since a moment. It has for a
// moment to come, which only a clock that was set back knows of.
func passed(since int64, age time.Duration) bool {
	d := time.Since(time.Unix(since, 0))
	return d < 0 || d >= age
}

// Forever is an age nothing reaches.
const Forever = time.Duration(math.MaxInt64)

// recent reports whether there is a copy no older than age.
func recent(sn *store.Snapshot, age time.Duration) bool {
	return sn != nil && sn.Fetched > 0 && !passed(sn.Fetched, age)
}

// Outdated reports whether there is something to download: there is no copy
// that is no older than age and what req asks for, or the last attempt to get
// another one failed.
func (f *Fetcher) Outdated(req download.Request, age time.Duration) bool {
	if req.Off {
		return false
	}
	sn := f.State(req)
	return !recent(sn, age) || sn.Way != req.Way() || sn.Error != ""
}

// Obtain sees to it that there is what req asks for now, no older than age,
// whatever its copy is of. What another download of the same got will do; the
// copy is taken from it then.
func (f *Fetcher) Obtain(req, same download.Request, age time.Duration) {
	// One that is on its way gets what was asked for before.
	running := !req.Off && f.Running(req)
	if f.Outdated(req, age) {
		f.take(req, same, age)
	}
	if running || f.Outdated(req, age) {
		f.refetch(req)
	}
}

func (f *Fetcher) take(req, from download.Request, age time.Duration) {
	sn := f.Load(from)
	if !recent(sn, age) || req.Check != nil && f.passes(sn.Body, req.Check) != nil {
		return
	}
	f.store.MoveSnapshot(sn.Key, req.Key())
}

// Ensure downloads now when there is no good copy yet, for as long as ctx
// lasts. What failed within the last minute it leaves alone, unless someone is
// at it again.
func (f *Fetcher) Ensure(ctx context.Context, req download.Request) {
	if ctx.Err() != nil || req.Off {
		return
	}
	if sn := f.State(req); sn == nil || sn.Fetched == 0 && (passed(sn.Attempted, time.Minute) || f.Running(req)) {
		f.Fetch(ctx, req)
	}
}

// Prefetch downloads in the background when there is no copy younger than
// age, unless that failed a short while ago. It reports whether a download is
// running.
func (f *Fetcher) Prefetch(req download.Request, age time.Duration) bool {
	if req.Off || !download.ValidURL(req.URL) {
		return false
	}
	if f.Running(req) {
		return true
	}
	if sn := f.State(req); recent(sn, age) || sn != nil && sn.Error != "" && !passed(sn.Attempted, retryAfter) {
		return false
	}
	f.start(req, false)
	return true
}

// refetch downloads in the background whatever there is, for a request that
// may be another one than before.
func (f *Fetcher) refetch(req download.Request) {
	if download.ValidURL(req.URL) {
		f.start(req, true)
	}
}

// clientFor returns the client that downloads through a proxy, or Mio's
// own one without.
func (f *Fetcher) clientFor(proxy string) (*http.Client, error) {
	if proxy == "" {
		return f.client, nil
	}
	if c, ok := f.proxied.Load(proxy); ok {
		return c.(*http.Client), nil
	}
	u, err := download.ParseProxy(proxy)
	if err != nil {
		return nil, err
	}
	own, ok := f.client.Transport.(*transport)
	if !ok {
		own = newTransport(http.DefaultTransport.(*http.Transport))
	}
	base := own.Transport.Clone()
	base.Proxy = http.ProxyURL(u)
	through := newTransport(base)
	through.lookup = own.lookup
	c := *f.client
	c.Transport = through
	actual, _ := f.proxied.LoadOrStore(proxy, &c)
	return actual.(*http.Client), nil
}

var errTooLarge = errors.New("内容超过大小限制")

// response is what a download got. status is 0 when no response came.
type response struct {
	body        []byte
	info, title string
	status      int
}

// logDownload records how a download went. Only the scheme and host of the
// link are logged: its path or query often holds a token.
func logDownload(req download.Request, start time.Time, res response, err error) {
	attrs := []any{"kind", req.Kind, "source", logs.Origin(req.URL)}
	if res.status != 0 {
		attrs = append(attrs, "status", res.status)
	}
	if err != nil {
		slog.Warn(noun(req.Kind)+"下载失败", append(attrs, "duration", logs.Since(start), "error", err)...)
		return
	}
	slog.Info(noun(req.Kind)+"下载成功", append(attrs, "bytes", len(res.body), "duration", logs.Since(start))...)
}

func (f *Fetcher) download(ctx context.Context, req download.Request) (response, error) {
	if !download.ValidURL(req.URL) {
		return response{}, errors.New("地址需要以 http:// 或 https:// 开头")
	}
	if err := req.Stays(); err != nil {
		return response{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout(req.Kind))
	defer cancel()
	start := &hop{outside: req.Outside, proxyOutside: req.ProxyOutside}
	r, err := http.NewRequestWithContext(context.WithValue(ctx, hopKey{}, start), http.MethodGet, req.URL, nil)
	if err != nil || !spell(r) {
		return response{}, errors.New("地址格式有误")
	}
	r.Header.Set("User-Agent", userAgent)
	for k, values := range req.Header {
		switch http.CanonicalHeaderKey(k) {
		case "Host":
			// net/http wants it somewhere else.
			if len(values) > 0 {
				r.Host = values[0]
			}
			continue
		case "Accept-Encoding":
			// It asks for what it can unpack, and only unpacks what it asked
			// for.
			continue
		}
		r.Header.Del(k)
		for _, v := range values {
			r.Header.Add(k, v)
		}
	}
	client, err := f.clientFor(req.Proxy)
	if err != nil {
		return response{}, err
	}
	resp, err := client.Do(r)
	if err != nil {
		return response{}, errors.New(unanswered(r, proxyOf(client, r), req.Proxy != "", err))
	}
	defer resp.Body.Close()
	res := response{status: resp.StatusCode}
	if resp.StatusCode != http.StatusOK {
		return res, fmt.Errorf("服务器返回 HTTP %d", resp.StatusCode)
	}
	max := limit(req.Kind)
	body, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return res, errors.New("下载超时")
	}
	if err != nil {
		return res, errors.New("下载中断")
	}
	if int64(len(body)) > max {
		return res, errTooLarge
	}
	if len(body) == 0 {
		return res, errors.New("服务器没有返回内容")
	}
	res.body, res.info, res.title = body, usageOf(resp.Header), titleOf(resp.Header)
	return res, nil
}

// Get downloads a URL once without caching it, for importing a whole config.
// outside keeps that out of private networks.
func (f *Fetcher) Get(ctx context.Context, url string, outside bool) ([]byte, error) {
	req := download.Request{Kind: download.Config, URL: url, Outside: outside}
	start := time.Now()
	res, err := f.download(ctx, req)
	logDownload(req, start, res, err)
	return res.body, err
}
