package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/imbytecat/mio/internal/mihomo"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/upstream"
)

// How long a download stays current when the config does not say.
const (
	defaultProxyAge = time.Hour
	defaultRuleAge  = 24 * time.Hour
	geoAge          = 24 * time.Hour
)

// How often the background loop looks for outdated downloads.
const refreshEvery = 10 * time.Minute

// How long a download no config uses is kept after its last attempt, so
// what the panel fetched for an edit in progress is still there when saved.
const unusedFor = 24 * time.Hour

func maxAge(interval int, fallback time.Duration) time.Duration {
	if interval > 0 {
		return time.Duration(interval) * time.Second
	}
	return fallback
}

// source is one download a config is compiled from.
type source struct {
	req upstream.Request
	age time.Duration
}

// sources lists the http providers of a config.
func sources(c *mihomo.Config) []source {
	var out []source
	for _, p := range c.ProxyProviders {
		if p.Type == "http" {
			out = append(out, source{proxyRequest(p), maxAge(p.Interval, defaultProxyAge)})
		}
	}
	for _, p := range c.RuleProviders {
		if p.Type == "http" {
			out = append(out, source{ruleRequest(p), maxAge(p.Interval, defaultRuleAge)})
		}
	}
	return out
}

func geoRequest(url string) upstream.Request {
	return upstream.Request{Kind: upstream.KindGeo, URL: url}
}

// ensure downloads the sources Mio has no copy of yet, all at once.
func (s *Server) ensure(ctx context.Context, srcs []source) {
	var wg sync.WaitGroup
	for _, src := range srcs {
		wg.Go(func() { s.fetcher.Ensure(ctx, src.req) })
	}
	wg.Wait()
}

// cached compiles from Mio's copies as they are.
func (s *Server) cached(geoBase string) mihomo.Sources {
	return mihomo.Sources{
		ProxyBody: func(p mihomo.ProxyProvider) ([]byte, error) { return s.copyOf(proxyRequest(p)) },
		RuleBody:  func(p mihomo.RuleProvider) ([]byte, error) { return s.copyOf(ruleRequest(p)) },
		GeoBase:   geoBase,
	}
}

func (s *Server) copyOf(req upstream.Request) ([]byte, error) {
	if sn := s.fetcher.Load(req); sn != nil {
		return sn.Body, nil
	}
	if sn := s.fetcher.State(req); sn != nil && sn.Error != "" {
		return nil, errors.New("下载失败：" + sn.Error)
	}
	return nil, errors.New("还没有下载成功")
}

// compile checks that a config compiles from what Mio has, downloading
// whatever it has no copy of yet.
func (s *Server) compile(ctx context.Context, c *mihomo.Config, geoBase string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s.ensure(ctx, sources(c))
	return c.Compile(s.cached(geoBase), "")
}

// compiledFile is what a link serves, kept until it would come out different.
type compiledFile struct {
	key  string
	body []byte
	gz   []byte
}

type compiledFiles struct {
	mu    sync.Mutex
	links map[string]*compiledFile
}

func plainError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintln(w, msg)
}

// published loads the link and the config devices should receive.
func (s *Server) published(w http.ResponseWriter, r *http.Request) (*store.Link, *store.Profile, *mihomo.Config, bool) {
	link, err := s.store.LinkByToken(r.PathValue("token"))
	if err != nil {
		plainError(w, http.StatusNotFound, "订阅链接无效或已被删除")
		return nil, nil, nil, false
	}
	p, err := s.store.Profile(link.Profile)
	if err != nil {
		plainError(w, http.StatusNotFound, "订阅链接无效或已被删除")
		return nil, nil, nil, false
	}
	if p.Published == nil {
		plainError(w, http.StatusServiceUnavailable, "这份配置还没有发布")
		return nil, nil, nil, false
	}
	c, err := mihomo.Parse([]byte(p.PublishedBody))
	if err != nil {
		plainError(w, http.StatusInternalServerError, "已发布的配置无法读取")
		return nil, nil, nil, false
	}
	return link, p, c, true
}

// deviceConfig serves the compiled config. Mio keeps its copies current in
// the background, so this only waits for a download Mio has never had.
func (s *Server) deviceConfig(w http.ResponseWriter, r *http.Request) {
	link, p, c, ok := s.published(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	srcs := sources(c)
	s.ensure(ctx, srcs)

	// The file changes with the version, the link address and any download.
	base := origin(r) + "/sub/" + url.PathEscape(link.Token)
	h := sha256.New()
	fmt.Fprintf(h, "%d\n%s\n%s\n", p.Published.ID, p.Name, base)
	info := ""
	for _, src := range srcs {
		if sn := s.fetcher.State(src.req); sn != nil {
			fmt.Fprintf(h, "%s %d %d\n", sn.Key, sn.Fetched, sn.Size)
			// Clients show the traffic and expiry of the first subscription.
			if info == "" && src.req.Kind == upstream.KindProxy {
				info = sn.Info
			}
		}
	}
	key := hex.EncodeToString(h.Sum(nil))
	s.files.mu.Lock()
	f := s.files.links[link.ID]
	s.files.mu.Unlock()
	if f == nil || f.key != key {
		v, err, _ := s.flights.Do(key, func() (any, error) {
			header := fmt.Sprintf(" %s · 第 %d 版 · 由 Mio 编译于 %s", p.Name, p.Published.Number, time.Now().Format("2006-01-02 15:04"))
			out, err := c.Compile(s.cached(base+"/geo"), header)
			if err != nil {
				return nil, err
			}
			f := &compiledFile{key: key, body: out, gz: gzipped(out)}
			s.files.mu.Lock()
			s.files.links[link.ID] = f
			s.files.mu.Unlock()
			return f, nil
		})
		if err != nil {
			plainError(w, http.StatusBadGateway, err.Error())
			return
		}
		f = v.(*compiledFile)
	}

	hd := w.Header()
	hd.Set("Content-Type", "text/yaml; charset=utf-8")
	hd.Set("Cache-Control", "no-store")
	hd.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(p.Name+".yaml"))
	hd.Set("Profile-Update-Interval", "12")
	hd.Set("Vary", "Accept-Encoding")
	if info != "" {
		hd.Set("Subscription-Userinfo", info)
	}
	s.store.TouchLink(link.ID, r.UserAgent())
	body := f.body
	if acceptsGzip(r) {
		hd.Set("Content-Encoding", "gzip")
		body = f.gz
	}
	hd.Set("Content-Length", strconv.Itoa(len(body)))
	w.Write(body)
}

func gzipped(b []byte) []byte {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.Write(b)
	zw.Close()
	return buf.Bytes()
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q, ok := strings.CutPrefix(strings.TrimSpace(params), "q=")
		if !ok {
			return true
		}
		v, err := strconv.ParseFloat(q, 64)
		return err == nil && v > 0
	}
	return false
}

// deviceGeo serves Mio's copy of a Geo database the config points at.
func (s *Server) deviceGeo(w http.ResponseWriter, r *http.Request) {
	_, _, c, ok := s.published(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !slices.Contains(mihomo.GeoNames, name) {
		plainError(w, http.StatusNotFound, "没有这个 Geo 数据库")
		return
	}
	req := geoRequest(c.GeoURL(name))
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	s.fetcher.Ensure(ctx, req)
	sn := s.fetcher.Load(req)
	if sn == nil {
		plainError(w, http.StatusBadGateway, "Geo 数据库暂时下载不到，Mio 也没有存档")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, name, time.Unix(sn.Fetched, 0), bytes.NewReader(sn.Body))
}

// KeepFresh downloads again whatever published configs are compiled from
// once it is older than its interval, so devices get current content without
// waiting for an upstream, and forgets what nothing uses anymore. It returns
// when ctx ends.
func (s *Server) KeepFresh(ctx context.Context) {
	t := time.NewTicker(refreshEvery)
	defer t.Stop()
	for {
		s.refreshPublished(ctx)
		s.prune()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) refreshPublished(ctx context.Context) {
	list, err := s.store.Profiles()
	if err != nil {
		return
	}
	due := map[string]upstream.Request{}
	for _, info := range list {
		if info.Published == nil {
			continue
		}
		p, err := s.store.Profile(info.ID)
		if err != nil {
			continue
		}
		c, err := mihomo.Parse([]byte(p.PublishedBody))
		if err != nil {
			continue
		}
		for _, src := range sources(c) {
			if s.outdated(src.req, src.age) {
				due[src.req.Key()] = src.req
			}
		}
		// Only the databases devices actually downloaded: Mio has a copy.
		for _, name := range mihomo.GeoNames {
			req := geoRequest(c.GeoURL(name))
			if sn := s.fetcher.State(req); sn != nil && sn.Fetched > 0 && s.outdated(req, geoAge) {
				due[req.Key()] = req
			}
		}
	}
	var wg sync.WaitGroup
	for _, req := range due {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			s.fetcher.Fetch(ctx, req)
		})
	}
	wg.Wait()
}

// outdated reports whether Mio's copy is older than age, or missing.
func (s *Server) outdated(req upstream.Request, age time.Duration) bool {
	sn := s.fetcher.State(req)
	return sn == nil || time.Since(time.Unix(sn.Fetched, 0)) >= age
}

// prune deletes the downloads no draft or published config uses once nobody
// has tried them for unusedFor, and the compiled files of deleted links.
func (s *Server) prune() {
	list, err := s.store.Profiles()
	if err != nil {
		return
	}
	used := []string{}
	known := true // whether used is complete
	links := map[string]bool{}
	for _, info := range list {
		p, err := s.store.Profile(info.ID)
		if err != nil {
			return
		}
		texts := []string{p.Draft}
		if p.Published != nil {
			texts = append(texts, p.PublishedBody)
		}
		for _, text := range texts {
			c, err := mihomo.Parse([]byte(text))
			if err != nil {
				// A config that does not parse may still name anything.
				known = false
				continue
			}
			for _, src := range sources(c) {
				used = append(used, src.req.Key())
			}
			for _, name := range mihomo.GeoNames {
				used = append(used, geoRequest(c.GeoURL(name)).Key())
			}
		}
		ls, err := s.store.Links(info.ID)
		if err != nil {
			return
		}
		for _, l := range ls {
			links[l.ID] = true
		}
	}
	if known {
		s.store.PruneSnapshots(used, time.Now().Add(-unusedFor).Unix())
	}
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	for id := range s.files.links {
		if !links[id] {
			delete(s.files.links, id)
		}
	}
}
