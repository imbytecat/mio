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
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/imbytecat/mio/internal/store"
)

const (
	KindProxy = "proxy"
	KindRule  = "rule"
	KindGeo   = "geo"
)

// UserAgent matches what Mihomo sends, so subscription services return
// the Clash format.
const UserAgent = "clash.meta/v1.19.35"

// Retry a failed background download only after this long.
const retryAfter = 5 * time.Minute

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
}

// Key identifies a download. Different request headers may yield different
// content, so they are part of the key.
func (r Request) Key() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n", r.Kind, r.URL)
	keys := make([]string, 0, len(r.Header))
	for k := range r.Header {
		keys = append(keys, strings.ToLower(k))
	}
	slices.Sort(keys)
	for _, k := range keys {
		for hk, values := range r.Header {
			if strings.ToLower(hk) == k {
				fmt.Fprintf(h, "%s:%s\n", k, strings.Join(values, ","))
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

type Fetcher struct {
	store   *store.Store
	client  *http.Client
	flights singleflight.Group
	slots   chan struct{}
	ctx     context.Context

	mu      sync.Mutex
	running map[string]bool
}

func New(ctx context.Context, s *store.Store, client *http.Client) *Fetcher {
	return &Fetcher{store: s, client: client, slots: make(chan struct{}, 4), ctx: ctx, running: map[string]bool{}}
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
// download. A failure is recorded but keeps the previous good body.
func (f *Fetcher) Fetch(ctx context.Context, req Request) (*store.Snapshot, error) {
	key := req.Key()
	v, err, _ := f.flights.Do(key, func() (any, error) {
		f.mu.Lock()
		f.running[key] = true
		f.mu.Unlock()
		defer func() {
			f.mu.Lock()
			delete(f.running, key)
			f.mu.Unlock()
		}()
		select {
		case f.slots <- struct{}{}:
			defer func() { <-f.slots }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		attempted := time.Now().Unix()
		body, info, err := f.download(ctx, req)
		if err != nil {
			if perr := f.store.FailSnapshot(key, req.URL, attempted, err.Error()); perr != nil {
				return nil, perr
			}
			return nil, err
		}
		sn := &store.Snapshot{Key: key, URL: req.URL, Info: info, Fetched: attempted, Attempted: attempted, Size: len(body), Body: body}
		if err := f.store.PutSnapshot(sn); err != nil {
			return nil, err
		}
		return sn, nil
	})
	sn, _ := v.(*store.Snapshot)
	return sn, err
}

// Fresh returns content no older than maxAge, downloading when needed. If
// the download fails, the last good copy is returned with no error.
func (f *Fetcher) Fresh(ctx context.Context, req Request, maxAge time.Duration) (*store.Snapshot, error) {
	if st := f.State(req); st != nil && st.Fetched > 0 {
		recent := time.Since(time.Unix(st.Fetched, 0)) < maxAge
		// Do not hammer an upstream that just failed.
		failing := st.Attempted > st.Fetched && time.Since(time.Unix(st.Attempted, 0)) < time.Minute
		if recent || failing {
			if sn := f.Load(req); sn != nil {
				return sn, nil
			}
		}
	}
	sn, err := f.Fetch(ctx, req)
	if err != nil {
		if last := f.Load(req); last != nil {
			return last, nil
		}
		return nil, err
	}
	return sn, nil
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
	f.mu.Lock()
	f.running[req.Key()] = true
	f.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(f.ctx, 2*time.Minute)
		defer cancel()
		f.Fetch(ctx, req)
	}()
	return true
}

func validURL(s string) bool {
	return (strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")) && len(s) > len("https://x.y")
}

var errTooLarge = errors.New("内容超过大小限制")

func (f *Fetcher) download(ctx context.Context, req Request) ([]byte, string, error) {
	if !validURL(req.URL) {
		return nil, "", errors.New("需要完整的 http(s) 地址")
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return nil, "", errors.New("地址格式有误")
	}
	r.Header.Set("User-Agent", UserAgent)
	for k, values := range req.Header {
		r.Header.Del(k)
		for _, v := range values {
			r.Header.Add(k, v)
		}
	}
	resp, err := f.client.Do(r)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, "", errors.New("连接超时")
		}
		return nil, "", errors.New("无法连接：" + shortError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("上游返回 HTTP %d", resp.StatusCode)
	}
	max := limit(req.Kind)
	body, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, "", errors.New("下载中断")
	}
	if int64(len(body)) > max {
		return nil, "", errTooLarge
	}
	if len(body) == 0 {
		return nil, "", errors.New("上游返回了空内容")
	}
	return body, resp.Header.Get("Subscription-Userinfo"), nil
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
	body, _, err := f.download(ctx, Request{Kind: KindProxy, URL: url})
	return body, err
}
