package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
	"github.com/imbytecat/mio/internal/upstream"
)

// How long a download stays current when the config does not say.
const (
	defaultProxyAge = source.DefaultInterval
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

// download is one download a config is compiled from, current for age.
type download struct {
	req upstream.Request
	age time.Duration
}

// proxyDownload is what a proxy-provider downloads: its url, or the
// subscription of the library it uses. False when it downloads nothing.
func (s *Server) proxyDownload(p profile.ProxyProvider) (download, bool) {
	if p.Type != "http" {
		return download{}, false
	}
	src, ok, err := s.librarySource(p)
	if !ok {
		return download{proxyRequest(p), maxAge(p.Interval, defaultProxyAge)}, true
	}
	if err != nil || src.Kind != source.Subscription {
		return download{}, false
	}
	return download{src.Spec.Request(), src.MaxAge()}, true
}

// downloads lists what a config is compiled from.
func (s *Server) downloads(c *profile.Config) []download {
	var out []download
	for _, p := range c.ProxyProviders {
		if d, ok := s.proxyDownload(p); ok {
			out = append(out, d)
		}
	}
	for _, p := range c.RuleProviders {
		if set, err := s.librarySet(p); err == nil && set.Kind == ruleset.Remote {
			out = append(out, download{set.Request(), set.MaxAge()})
		}
	}
	return out
}

// libraryDownloads lists the subscriptions and remote rule lists of the
// libraries. Mio keeps them current whether or not a profile uses them yet.
func (s *Server) libraryDownloads() ([]download, error) {
	list, err := s.librarySources()
	if err != nil {
		return nil, err
	}
	var out []download
	for _, src := range list {
		if src.Kind == source.Subscription {
			out = append(out, download{src.Spec.Request(), src.MaxAge()})
		}
	}
	sets, err := s.libraryRuleSets()
	if err != nil {
		return nil, err
	}
	for _, set := range sets {
		if set.Kind == ruleset.Remote {
			out = append(out, download{set.Request(), set.MaxAge()})
		}
	}
	return out, nil
}

func geoRequest(url string) upstream.Request {
	return upstream.Request{Kind: upstream.KindGeo, URL: url}
}

// ensure downloads what Mio has no copy of yet, all at once.
func (s *Server) ensure(ctx context.Context, list []download) {
	var wg sync.WaitGroup
	for _, d := range list {
		wg.Go(func() { s.fetcher.Ensure(ctx, d.req) })
	}
	wg.Wait()
}

// cached compiles from Mio's copies as they are.
func (s *Server) cached(geoBase string) profile.Sources {
	return profile.Sources{
		ProxyNodes: s.proxyNodes,
		RuleSet:    s.deviceRuleSet,
		GeoBase:    geoBase,
	}
}

// proxyNodes returns the nodes Mio has for an http proxy-provider: what a
// source of the library keeps, or what its download lists.
func (s *Server) proxyNodes(p profile.ProxyProvider) ([]node.Node, error) {
	src, ok, err := s.librarySource(p)
	if err != nil {
		return nil, err
	}
	if ok {
		return s.libraryNodes(src.Spec)
	}
	return s.downloaded(proxyRequest(p))
}

// downloaded returns the nodes of Mio's copy of a subscription.
func (s *Server) downloaded(req upstream.Request) ([]node.Node, error) {
	sn := s.fetcher.State(req)
	if sn == nil || sn.Fetched == 0 {
		if sn != nil && sn.Error != "" {
			return nil, errors.New("下载失败：" + sn.Error)
		}
		return nil, errors.New("还没有下载成功")
	}
	nodes, err := s.proxies(req, sn)
	if err != nil && !errors.Is(err, errNoBody) {
		return nil, fmt.Errorf("的内容无法读取：%w", err)
	}
	return nodes, err
}

// compile renders a config for a target from what Mio has, downloading
// whatever it has no copy of yet: the file devices get, or the same laid
// out for people.
func (s *Server) compile(ctx context.Context, t *target.Target, c *profile.Config, geoBase string, readable bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s.ensure(ctx, s.downloads(c))
	return t.Render(c, s.cached(geoBase), readable)
}

// compiledFile is what a link serves in one format, kept until it would
// come out different.
type compiledFile struct {
	key  string
	body []byte
	gz   []byte
}

// fileKey names the file of a link in one format.
type fileKey struct{ link, target string }

type compiledFiles struct {
	mu    sync.Mutex
	links map[fileKey]*compiledFile
}

func plainError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintln(w, msg)
}

// visit records what a device asked a link for, and what came of it.
func (s *Server) visit(r *http.Request, link *store.Link, v store.Visit) {
	v.IP, v.Agent = logs.ClientIP(r), r.UserAgent()
	s.store.Visit(link.ID, v)
}

// published loads the link and the config devices should receive. A device
// that gets nothing for it has the visit v recorded with why.
func (s *Server) published(w http.ResponseWriter, r *http.Request, v store.Visit) (*store.Link, *store.Profile, *profile.Config, bool) {
	link, err := s.store.LinkByToken(r.PathValue("token"))
	var p *store.Profile
	if err == nil {
		p, err = s.store.Profile(link.Profile)
	}
	if errors.Is(err, store.ErrNotFound) {
		// A device still using a deleted or replaced link.
		slog.Warn("设备使用了无效的订阅链接", "ip", logs.ClientIP(r), "ua", userAgent(r))
		plainError(w, http.StatusNotFound, "订阅链接无效或已被删除")
		return nil, nil, nil, false
	}
	if err != nil {
		slog.Error("无法读取订阅链接", "error", err)
		plainError(w, http.StatusInternalServerError, "无法读取数据库")
		return nil, nil, nil, false
	}
	if p.Published == nil {
		slog.Warn("设备拉取了还没有发布的配置", "link", link.Label, "link_id", link.ID, "profile", p.Name,
			"ip", logs.ClientIP(r), "ua", userAgent(r))
		v.Error = "这份配置还没有发布"
		s.visit(r, link, v)
		plainError(w, http.StatusServiceUnavailable, v.Error)
		return nil, nil, nil, false
	}
	c, err := profile.Parse([]byte(p.PublishedBody))
	if err != nil {
		// Not the parse error: it would quote the config, secrets included.
		slog.Error("已发布的配置无法读取", "profile", p.Name, "version", p.Published.Number)
		v.Error, v.Version = "已发布的配置无法读取", p.Published.Number
		s.visit(r, link, v)
		plainError(w, http.StatusInternalServerError, v.Error)
		return nil, nil, nil, false
	}
	return link, p, c, true
}

// deviceConfig serves the compiled config, for Mihomo unless the link asks
// for another client with ?format=. Mio keeps its copies current in the
// background, so this only waits for a download Mio has never had.
func (s *Server) deviceConfig(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	t, known := target.Lookup(format)
	v := store.Visit{Kind: store.VisitConfig, Name: format}
	if known {
		v.Name = t.ID
	}
	link, p, c, ok := s.published(w, r, v)
	if !ok {
		return
	}
	if !known {
		v.Error = fmt.Sprintf("不支持的格式「%s」，可以用：%s", format, strings.Join(target.IDs(), "、"))
		s.visit(r, link, v)
		plainError(w, http.StatusBadRequest, v.Error)
		return
	}
	v.Version = p.Published.Number
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	list := s.downloads(c)
	s.ensure(ctx, list)

	// The file changes with the format, the version, the link address, the
	// sources of the library it uses and any download.
	base := origin(r) + "/sub/" + url.PathEscape(link.Token)
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%d\n%s\n", t.ID, p.Published.ID, base)
	for _, pp := range c.ProxyProviders {
		if src, ok, _ := s.librarySource(pp); ok && src != nil {
			fmt.Fprintf(h, "%s %s\n", src.ID, encodeSpec(src.Spec))
		}
	}
	for _, rp := range c.RuleProviders {
		if set, err := s.librarySet(rp); err == nil {
			fmt.Fprintf(h, "%s %s\n", set.ID, encodeRuleSet(set.Spec))
		}
	}
	for _, d := range list {
		if sn := s.fetcher.State(d.req); sn != nil {
			fmt.Fprintf(h, "%s %s\n", sn.Key, sn.Hash)
		}
	}
	info := s.usageInfo(c, p.Usage)
	key := hex.EncodeToString(h.Sum(nil))
	fk := fileKey{link.ID, t.ID}
	s.files.mu.Lock()
	f := s.files.links[fk]
	s.files.mu.Unlock()
	if f == nil || f.key != key {
		done, err, _ := s.flights.Do(key, func() (any, error) {
			out, err := t.Render(c, s.cached(base+"/geo"), false)
			if err != nil {
				return nil, err
			}
			f := &compiledFile{key: key, body: out, gz: gzipped(out)}
			s.files.mu.Lock()
			s.files.links[fk] = f
			s.files.mu.Unlock()
			return f, nil
		})
		if err != nil {
			slog.Error("无法为设备编译配置", "link", link.Label, "link_id", link.ID, "profile", p.Name,
				"version", p.Published.Number, "format", t.ID, "error", err)
			v.Error = err.Error()
			s.visit(r, link, v)
			plainError(w, http.StatusBadGateway, v.Error)
			return
		}
		f = done.(*compiledFile)
	}
	slog.Info("设备拉取配置", "link", link.Label, "link_id", link.ID, "profile", p.Name,
		"version", p.Published.Number, "format", t.ID, "ip", logs.ClientIP(r), "ua", userAgent(r))

	hd := w.Header()
	hd.Set("Content-Type", t.ContentType)
	hd.Set("Cache-Control", "no-store")
	hd.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(p.Name+t.Ext))
	hd.Set("Profile-Update-Interval", "12")
	hd.Set("Vary", "Accept-Encoding")
	if info != "" {
		hd.Set("Subscription-Userinfo", info)
	}
	s.visit(r, link, v)
	body := f.body
	if acceptsGzip(r) {
		hd.Set("Content-Encoding", "gzip")
		body = f.gz
	}
	hd.Set("Content-Length", strconv.Itoa(len(body)))
	w.Write(body)
}

// UsageAll shows devices the traffic of every subscription added up.
const UsageAll = "*"

// usageInfo is the Subscription-Userinfo devices get, which clients show as
// traffic and expiry: the chosen provider's, all of them added up, or the
// first subscription that reports one when the choice is unset or gone.
func (s *Server) usageInfo(c *profile.Config, choice string) string {
	var infos []string
	for _, p := range c.ProxyProviders {
		d, ok := s.proxyDownload(p)
		if !ok {
			continue
		}
		sn := s.fetcher.State(d.req)
		if sn == nil || sn.Info == "" {
			continue
		}
		if p.Name == choice {
			return sn.Info
		}
		infos = append(infos, sn.Info)
	}
	switch {
	case len(infos) == 0:
		return ""
	case choice == UsageAll && len(infos) > 1:
		return sumUsage(infos)
	}
	return infos[0]
}

// sumUsage adds up traffic; the expiry is the earliest, the one to renew
// first.
func sumUsage(infos []string) string {
	var sum Usage
	for _, info := range infos {
		u := parseUsage(info)
		sum.Upload += u.Upload
		sum.Download += u.Download
		sum.Total += u.Total
		if u.Expire > 0 && (sum.Expire == 0 || u.Expire < sum.Expire) {
			sum.Expire = u.Expire
		}
	}
	out := fmt.Sprintf("upload=%d; download=%d; total=%d", sum.Upload, sum.Download, sum.Total)
	if sum.Expire > 0 {
		out += fmt.Sprintf("; expire=%d", sum.Expire)
	}
	return out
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
	name := r.PathValue("name")
	v := store.Visit{Kind: store.VisitGeo, Name: name}
	link, p, c, ok := s.published(w, r, v)
	if !ok {
		return
	}
	if !slices.Contains(profile.GeoNames, name) {
		v.Error = "没有这个 Geo 数据库"
		s.visit(r, link, v)
		plainError(w, http.StatusNotFound, v.Error)
		return
	}
	req := geoRequest(c.GeoURL(name))
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	s.fetcher.Ensure(ctx, req)
	sn := s.fetcher.Load(req)
	if sn == nil {
		slog.Error("设备要的 Geo 数据库下载不到，也没有存档", "name", name, "source", logs.Origin(req.URL),
			"link", link.Label, "link_id", link.ID, "profile", p.Name)
		v.Error = "Geo 数据库暂时下载不到，Mio 也没有存档"
		s.visit(r, link, v)
		plainError(w, http.StatusBadGateway, v.Error)
		return
	}
	slog.Info("设备下载 Geo 数据库", "name", name, "link", link.Label, "link_id", link.ID, "profile", p.Name,
		"ip", logs.ClientIP(r), "ua", userAgent(r))
	s.visit(r, link, v)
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
		slog.Error("后台刷新：无法读取配置列表", "error", err)
		return
	}
	due := map[string]upstream.Request{}
	library, err := s.libraryDownloads()
	if err != nil {
		slog.Error("后台刷新：无法读取订阅库", "error", err)
	}
	for _, d := range library {
		if s.outdated(d.req, d.age) {
			due[d.req.Key()] = d.req
		}
	}
	for _, info := range list {
		if info.Published == nil {
			continue
		}
		p, err := s.store.Profile(info.ID)
		if err != nil {
			slog.Error("后台刷新：无法读取配置", "profile", info.Name, "error", err)
			continue
		}
		c, err := profile.Parse([]byte(p.PublishedBody))
		if err != nil {
			slog.Error("后台刷新：已发布的配置无法读取", "profile", info.Name)
			continue
		}
		for _, d := range s.downloads(c) {
			if s.outdated(d.req, d.age) {
				due[d.req.Key()] = d.req
			}
		}
		// Only the databases devices actually downloaded: Mio has a copy.
		for _, name := range profile.GeoNames {
			req := geoRequest(c.GeoURL(name))
			if sn := s.fetcher.State(req); sn != nil && sn.Fetched > 0 && s.outdated(req, geoAge) {
				due[req.Key()] = req
			}
		}
	}
	if len(due) == 0 {
		slog.Debug("后台刷新：所有下载都还新")
		return
	}
	start := time.Now()
	var failed atomic.Int32
	var wg sync.WaitGroup
	for _, req := range due {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			if _, err := s.fetcher.Fetch(ctx, req); err != nil {
				failed.Add(1)
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	// Each download logs its own result.
	slog.Info("后台刷新完成", "total", len(due), "failed", failed.Load(), "duration", logs.Since(start))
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
		slog.Error("清理：无法读取配置列表", "error", err)
		return
	}
	library, err := s.libraryDownloads()
	if err != nil {
		slog.Error("清理：无法读取订阅库", "error", err)
		return
	}
	used := []string{}
	for _, d := range library {
		used = append(used, d.req.Key())
	}
	known := true // whether used is complete
	links := map[string]bool{}
	for _, info := range list {
		p, err := s.store.Profile(info.ID)
		if err != nil {
			slog.Error("清理：无法读取配置", "profile", info.Name, "error", err)
			return
		}
		texts := []string{p.Draft}
		if p.Published != nil {
			texts = append(texts, p.PublishedBody)
		}
		for _, text := range texts {
			c, err := profile.Parse([]byte(text))
			if err != nil {
				// A config that does not parse may still name anything.
				known = false
				continue
			}
			for _, d := range s.downloads(c) {
				used = append(used, d.req.Key())
			}
			for _, name := range profile.GeoNames {
				used = append(used, geoRequest(c.GeoURL(name)).Key())
			}
		}
		ls, err := s.store.Links(info.ID)
		if err != nil {
			slog.Error("清理：无法读取订阅链接", "profile", info.Name, "error", err)
			return
		}
		for _, l := range ls {
			links[l.ID] = true
		}
	}
	if !known {
		slog.Debug("清理：有配置无法解析，暂不清理下载")
	} else if n, err := s.store.PruneSnapshots(used, time.Now().Add(-unusedFor).Unix()); err != nil {
		slog.Error("清理：无法删除不再使用的下载", "error", err)
	} else if n > 0 {
		slog.Info("已清理不再使用的下载", "count", n)
	}
	s.files.mu.Lock()
	defer s.files.mu.Unlock()
	for k := range s.files.links {
		if !links[k.link] {
			delete(s.files.links, k)
		}
	}
}
