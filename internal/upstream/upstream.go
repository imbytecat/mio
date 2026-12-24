// Package upstream downloads subscriptions, rule lists and geo data, and
// keeps the last good copy of each so devices and the panel never depend on
// the upstream being reachable at that moment.
package upstream

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/store"
)

const (
	KindProxy = "proxy"
	KindRule  = "rule"
	KindGeo   = "geo"
	// A whole config imported from a link, downloaded once.
	kindConfig = "config"
)

// noun names a kind in log messages.
func noun(kind string) string {
	switch kind {
	case KindProxy:
		return "订阅"
	case KindRule:
		return "规则集"
	case KindGeo:
		return "GEO 数据库"
	}
	return "配置"
}

// UserAgent matches what Mihomo sends, so subscription services return
// the Clash format.
const UserAgent = "clash.meta/v1.19.35"

// Retry a failed background download only after this long.
const retryAfter = 5 * time.Minute

// timeout bounds one download. Geo databases are tens of megabytes.
func timeout(kind string) time.Duration {
	if kind == KindGeo {
		return 3 * time.Minute
	}
	return 30 * time.Second
}

func limit(kind string) int64 {
	switch kind {
	case KindGeo:
		return 64 << 20
	case KindRule:
		return 32 << 20
	}
	return 16 << 20
}

type Request struct {
	Kind   string
	URL    string
	Header map[string][]string
	// Proxy is the address to download through instead of the one the
	// environment names (HTTPS_PROXY and the like). It is not part of the
	// key: the content is the same whichever way it comes.
	Proxy string
	// Check fails for content that is not what the address is for, such as a
	// page with an error. The last good copy stays then, as after a failed
	// download.
	Check func(body []byte) error
}

// ParseProxy checks the address of a download proxy.
func ParseProxy(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err == nil && u.Host != "" {
		switch u.Scheme {
		case "http", "https", "socks5", "socks5h":
			return u, nil
		}
	}
	return nil, errors.New("代理地址格式应为 http://主机:端口 或 socks5://主机:端口")
}

// Key identifies a download. Different request headers may yield different
// content, so they are part of the key.
func (r Request) Key() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n", r.Kind, r.URL)
	for _, k := range slices.Sorted(maps.Keys(r.Header)) {
		fmt.Fprintf(h, "%s: %q\n", http.CanonicalHeaderKey(k), r.Header[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

type Fetcher struct {
	store   *store.Store
	client  *http.Client
	proxied sync.Map // proxy address → *http.Client
	flights singleflight.Group
	slots   sync.Map // origin → chan struct{}
	ctx     context.Context

	mu      sync.Mutex
	running map[string]bool
}

// perHost is how many downloads from one host run at a time. Those from
// others do not wait for a host that hangs.
const perHost = 4

func New(ctx context.Context, s *store.Store, client *http.Client) *Fetcher {
	return &Fetcher{store: s, client: client, ctx: ctx, running: map[string]bool{}}
}

// State returns what is known about a download, without the body, or nil
// if it was never attempted.
func (f *Fetcher) State(req Request) *store.Snapshot {
	sn, err := f.store.SnapshotInfo(req.Key())
	if err != nil {
		return nil
	}
	return sn
}

// Load returns the last good copy with its body, or nil if there is none.
func (f *Fetcher) Load(req Request) *store.Snapshot {
	sn, err := f.store.Snapshot(req.Key())
	if err != nil || sn.Fetched == 0 {
		return nil
	}
	return sn
}

// Running reports whether a download for req is in progress.
func (f *Fetcher) Running(req Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running[req.Key()]
}

// Fetch downloads now. Concurrent calls for the same request share one
// download, which goes on when those who wait for it are gone. A failure is
// recorded but keeps the previous good body.
func (f *Fetcher) Fetch(ctx context.Context, req Request) (*store.Snapshot, error) {
	key := req.Key()
	flight := f.flights.DoChan(key, func() (any, error) {
		ctx := f.ctx
		f.mu.Lock()
		f.running[key] = true
		f.mu.Unlock()
		defer func() {
			f.mu.Lock()
			delete(f.running, key)
			f.mu.Unlock()
		}()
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
		if err == nil && req.Check != nil {
			err = req.Check(res.body)
		}
		// What failed is tried again some time after it did.
		attempted := time.Now().Unix()
		if err != nil {
			// Shutting down is not the upstream's fault.
			if ctx.Err() != nil {
				slog.Debug(noun(req.Kind)+"下载已取消", "kind", req.Kind, "source", logs.Origin(req.URL))
				return nil, err
			}
			logDownload(req, start, res, err)
			if perr := f.store.FailSnapshot(key, attempted, err.Error()); perr != nil {
				slog.Error("无法记录下载结果", "kind", req.Kind, "source", logs.Origin(req.URL), "error", perr)
				return nil, perr
			}
			return nil, err
		}
		logDownload(req, start, res, nil)
		sn := &store.Snapshot{Key: key, Info: res.info, Fetched: attempted, Attempted: attempted, Body: res.body}
		if err := f.store.PutSnapshot(sn); err != nil {
			slog.Error("无法保存下载的内容", "kind", req.Kind, "source", logs.Origin(req.URL), "error", err)
			return nil, err
		}
		return sn, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-flight:
		sn, _ := res.Val.(*store.Snapshot)
		return sn, res.Err
	}
}

// Ensure downloads now when there is no good copy yet, unless that failed
// within the last minute.
func (f *Fetcher) Ensure(ctx context.Context, req Request) {
	sn := f.State(req)
	if sn != nil && (sn.Fetched > 0 || time.Since(time.Unix(sn.Attempted, 0)) < time.Minute) {
		return
	}
	f.Fetch(ctx, req)
}

// Prefetch downloads in the background when there is no copy yet, or the
// last attempt failed a while ago. It reports whether a download is running.
func (f *Fetcher) Prefetch(req Request) bool {
	if !validURL(req.URL) {
		return false
	}
	if f.Running(req) {
		return true
	}
	sn := f.State(req)
	if sn != nil && (sn.Fetched > 0 || time.Since(time.Unix(sn.Attempted, 0)) < retryAfter) {
		return false
	}
	f.background(req)
	return true
}

// Refetch downloads again in the background even when the copy is current,
// after the way to download changed.
func (f *Fetcher) Refetch(req Request) {
	if validURL(req.URL) && !f.Running(req) {
		f.background(req)
	}
}

func (f *Fetcher) background(req Request) {
	f.mu.Lock()
	f.running[req.Key()] = true
	f.mu.Unlock()
	go f.Fetch(f.ctx, req)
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
	u, err := ParseProxy(proxy)
	if err != nil {
		return nil, err
	}
	base, ok := f.client.Transport.(*http.Transport)
	if !ok {
		base = http.DefaultTransport.(*http.Transport)
	}
	t := base.Clone()
	t.Proxy = http.ProxyURL(u)
	c := *f.client
	c.Transport = t
	actual, _ := f.proxied.LoadOrStore(proxy, &c)
	return actual.(*http.Client), nil
}

func validURL(s string) bool {
	return (strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")) && len(s) > len("https://x.y")
}

var errTooLarge = errors.New("内容超过大小限制")

// response is what a download got. status is 0 when no response came.
type response struct {
	body   []byte
	info   string
	status int
}

// logDownload records how a download went. Only the scheme and host of the
// link are logged: its path or query often holds a token.
func logDownload(req Request, start time.Time, res response, err error) {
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

func (f *Fetcher) download(ctx context.Context, req Request) (response, error) {
	if !validURL(req.URL) {
		return response{}, errors.New("需要完整的 HTTP 或 HTTPS 地址")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout(req.Kind))
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return response{}, errors.New("地址格式有误")
	}
	r.Header.Set("User-Agent", UserAgent)
	for k, values := range req.Header {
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
		via := ""
		if req.Proxy != "" {
			via = "通过代理"
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return response{}, errors.New(via + "连接超时")
		}
		return response{}, errors.New(via + "无法连接：" + shortError(err))
	}
	defer resp.Body.Close()
	res := response{status: resp.StatusCode}
	if resp.StatusCode != http.StatusOK {
		return res, fmt.Errorf("上游返回 HTTP %d", resp.StatusCode)
	}
	max := limit(req.Kind)
	body, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return res, errors.New("下载中断")
	}
	if int64(len(body)) > max {
		return res, errTooLarge
	}
	if len(body) == 0 {
		return res, errors.New("上游返回空内容")
	}
	res.body, res.info = body, resp.Header.Get("Subscription-Userinfo")
	return res, nil
}

// shortError keeps the cause but drops the URL, which may hold a token.
func shortError(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	if len(msg) > 120 {
		msg = msg[:120]
	}
	return msg
}

// Get downloads a URL once without caching it, for importing a whole config.
func (f *Fetcher) Get(ctx context.Context, url string) ([]byte, error) {
	req := Request{Kind: kindConfig, URL: url}
	start := time.Now()
	res, err := f.download(ctx, req)
	logDownload(req, start, res, err)
	return res.body, err
}
