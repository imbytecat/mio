package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
	"github.com/imbytecat/mio/internal/upstream"
)

// How long a copy of a Geo database stays current.
const geoAge = 24 * time.Hour

// How often the background loop looks for outdated downloads.
const refreshEvery = 10 * time.Minute

// How long a download no config uses is kept after its last attempt, so
// what the panel fetched for an edit in progress is still there when saved.
const unusedFor = 24 * time.Hour

// downloads lists what a config is compiled from.
func (s *Server) downloads(c *profile.Config) []upstream.Request {
	var out []upstream.Request
	for _, p := range c.ProxyProviders {
		if src, err := s.librarySource(p); err == nil && src.Spec.Kind == source.Subscription {
			out = append(out, src.Spec.Request())
		}
	}
	for _, p := range c.RuleProviders {
		if set, err := s.librarySet(p); err == nil && set.Spec.Kind == ruleset.Remote {
			out = append(out, set.Spec.Request())
		}
	}
	return out
}

// download is a download of the libraries, current for age.
type download struct {
	req upstream.Request
	age time.Duration
}

// libraryDownloads lists the subscriptions and remote rule lists of the
// libraries. Mio keeps them current whether or not a profile uses them yet.
func (s *Server) libraryDownloads() ([]download, error) {
	sources, err := s.sources.List()
	if err != nil {
		return nil, err
	}
	sets, err := s.ruleSets.List()
	if err != nil {
		return nil, err
	}
	var out []download
	for _, src := range sources {
		if src.Spec.Kind == source.Subscription {
			out = append(out, download{src.Spec.Request(), src.Spec.MaxAge()})
		}
	}
	for _, set := range sets {
		if set.Spec.Kind == ruleset.Remote {
			out = append(out, download{set.Spec.Request(), set.Spec.MaxAge()})
		}
	}
	return out, nil
}

// ensure downloads what Mio has no copy of yet, all at once.
func (s *Server) ensure(ctx context.Context, list []upstream.Request) {
	var wg sync.WaitGroup
	for _, req := range list {
		wg.Go(func() { s.fetcher.Ensure(ctx, req) })
	}
	wg.Wait()
}

// copies hands out what Mio has a copy of. Only a Geo database is waited
// for when there is none yet: few configs and formats need one, which shows
// when they ask for it.
func (s *Server) copies(ctx context.Context, c *profile.Config, geoBase string) profile.Sources {
	site, ip := c.GeoURL("geosite"), c.GeoURL("geoip")
	return profile.Sources{
		ProxyNodes: s.proxyNodes,
		RuleSet:    s.providerRules,
		GeoSite: sync.OnceValues(func() (*profile.GeoSite, error) {
			s.fetcher.Ensure(ctx, geoRequest(site))
			return loadGeo(s, site, profile.LoadGeoSite)
		}),
		GeoIP: sync.OnceValues(func() (*profile.GeoIP, error) {
			s.fetcher.Ensure(ctx, geoRequest(ip))
			return loadGeo(s, ip, profile.LoadGeoIP)
		}),
		GeoBase: geoBase,
	}
}

// copyOf describes Mio's copy of a download, or says why there is none.
func (s *Server) copyOf(req upstream.Request) (*store.Snapshot, error) {
	sn := s.fetcher.State(req)
	switch {
	case sn != nil && sn.Fetched > 0:
		return sn, nil
	case sn != nil && sn.Error != "":
		return nil, errors.New("下载失败：" + sn.Error)
	}
	return nil, errors.New("尚未成功下载")
}

// proxyNodes returns the nodes devices get from a proxy-provider, from
// Mio's copy as it is.
func (s *Server) proxyNodes(p profile.ProxyProvider) ([]node.Node, error) {
	src, err := s.librarySource(p)
	if err != nil {
		return nil, err
	}
	var raw node.Result
	if src.Spec.Kind == source.Nodes {
		raw, err = src.Spec.Local()
	} else {
		raw, err = s.downloaded(src.Spec.Request())
	}
	if err != nil {
		return nil, err
	}
	outcomes, err := node.Process(raw.Nodes, src.Spec.Rules())
	return node.Kept(outcomes), err
}

// downloaded reads Mio's copy of a subscription.
func (s *Server) downloaded(req upstream.Request) (node.Result, error) {
	sn, err := s.copyOf(req)
	if err != nil {
		return node.Result{}, err
	}
	r, err := s.proxies(req, sn)
	if err != nil && !errors.Is(err, errNoBody) {
		err = fmt.Errorf("的内容无法读取：%w", err)
	}
	return r, err
}

// compile writes the file devices get for a config from what Mio has,
// downloading whatever it has no copy of yet, and notes what the format has
// no words for.
func (s *Server) compile(ctx context.Context, t *target.Target, c *profile.Config, geoBase string) ([]byte, []target.Note, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s.ensure(ctx, s.downloads(c))
	plan, err := c.Plan(s.copies(ctx, c, geoBase))
	if err != nil {
		return nil, nil, err
	}
	return t.Render(plan)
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
		// A device still using a deleted or replaced link, or a stranger.
		s.strangers.Warn("设备订阅链接无效", "ip", logs.ClientIP(r), "client", clientLabel(r))
		plainError(w, http.StatusNotFound, "订阅链接无效或已被删除")
		return nil, nil, nil, false
	}
	if err != nil {
		slog.Error("无法读取订阅链接", "error", err)
		plainError(w, http.StatusInternalServerError, "无法读取数据库")
		return nil, nil, nil, false
	}
	if p.Published == nil {
		slog.Warn("设备请求未发布的配置", "link", link.Label, "link_id", link.ID, "profile", p.Name,
			"ip", logs.ClientIP(r), "client", clientLabel(r))
		v.Error = "配置尚未发布"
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
		v.Error = fmt.Sprintf("不支持输出格式「%s」，可用格式为 %s", format, strings.Join(profile.Sections, "、"))
		s.visit(r, link, v)
		plainError(w, http.StatusBadRequest, v.Error)
		return
	}
	v.Version = p.Published.Number
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	list := s.downloads(c)
	s.ensure(ctx, list)
	// Some formats write categories of these out.
	list = append(list, geoRequest(c.GeoURL("geosite")), geoRequest(c.GeoURL("geoip")))

	// The file changes with the format, the version, the link address, the
	// entries of the libraries it uses and any download.
	base := origin(r) + "/sub/" + url.PathEscape(link.Token)
	h := sha256.New()
	enc := json.NewEncoder(h)
	enc.Encode([]any{t.ID, p.Published.ID, base})
	for _, pp := range c.ProxyProviders {
		if src, err := s.librarySource(pp); err == nil {
			enc.Encode(src.Spec)
		}
	}
	for _, rp := range c.RuleProviders {
		if set, err := s.librarySet(rp); err == nil {
			enc.Encode(set.Spec)
		}
	}
	for _, req := range list {
		if sn := s.fetcher.State(req); sn != nil {
			enc.Encode(sn.Hash)
		}
	}
	info := s.usageInfo(c, p.Usage)
	key := hex.EncodeToString(h.Sum(nil))
	fk := fileKey{link.ID, t.ID}
	last, _ := s.files.Load(fk)
	f, _ := last.(*compiledFile)
	if f == nil || f.key != key {
		done, err, _ := s.flights.Do(key, func() (any, error) {
			// Others may wait for this file after the first device left.
			out, _, err := s.compile(context.WithoutCancel(ctx), t, c, base+"/geo")
			if err != nil {
				return nil, err
			}
			f := &compiledFile{key: key, body: out, gz: gzipped(out)}
			s.files.Store(fk, f)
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
		"version", p.Published.Number, "format", t.ID, "ip", logs.ClientIP(r), "client", clientLabel(r))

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

// usageAll shows devices the traffic of every subscription added up.
const usageAll = "*"

// usageInfo is the Subscription-Userinfo devices get, which clients show as
// traffic and expiry: the chosen provider's, all of them added up, or the
// first subscription that reports one when the choice is unset or gone.
func (s *Server) usageInfo(c *profile.Config, choice string) string {
	var infos []string
	for _, p := range c.ProxyProviders {
		src, err := s.librarySource(p)
		if err != nil || src.Spec.Kind != source.Subscription {
			continue
		}
		sn := s.fetcher.State(src.Spec.Request())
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
	case choice == usageAll && len(infos) > 1:
		return sumUsage(infos)
	}
	return infos[0]
}

// sumUsage adds up traffic; the expiry is the earliest, the one to renew
// first.
func sumUsage(infos []string) string {
	var sum v1.Usage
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
	for part := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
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

// deviceGeo serves Mio's copy of a Geo database the config points at, or a
// category of one as a rule set.
func (s *Server) deviceGeo(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	v := store.Visit{Kind: store.VisitGeo, Name: name}
	link, p, c, ok := s.published(w, r, v)
	if !ok {
		return
	}
	fail := func(status int, reason string) {
		v.Error = reason
		s.visit(r, link, v)
		plainError(w, status, reason)
	}
	database := name
	kind, code, part := target.GeoSet(name)
	if part {
		database = strings.ToLower(kind)
	}
	if !slices.Contains(profile.GeoNames, database) {
		fail(http.StatusNotFound, "指定的 GEO 数据库不存在")
		return
	}
	req := geoRequest(c.GeoURL(database))
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	s.fetcher.Ensure(ctx, req)
	sn, err := s.copyOf(req)
	if err != nil {
		slog.Error("设备请求的 GEO 数据库没有可用缓存", "name", name, "source", logs.Origin(req.URL),
			"link", link.Label, "link_id", link.ID, "profile", p.Name, "error", err)
		fail(http.StatusBadGateway, "GEO 数据库"+err.Error())
		return
	}
	attrs := []any{"name", name, "link", link.Label, "link_id", link.ID, "profile", p.Name,
		"ip", logs.ClientIP(r), "client", clientLabel(r)}
	var body []byte
	if part {
		if body, err = s.geoSet(s.copies(ctx, c, ""), sn, kind, code); err != nil {
			fail(http.StatusBadGateway, err.Error())
			return
		}
		if body == nil {
			fail(http.StatusNotFound, "GEO 数据库里没有这个分类")
			return
		}
		// A device downloads one for every category its rules name. That
		// says no more than the visit for the config that names them.
		slog.Debug("设备下载 GEO 分类", attrs...)
	} else {
		if sn = s.fetcher.Load(req); sn == nil {
			fail(http.StatusBadGateway, errNoBody.Error())
			return
		}
		body = sn.Body
		slog.Info("设备下载 GEO 数据库", attrs...)
		s.visit(r, link, v)
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", `"`+sn.Hash+`"`)
	http.ServeContent(w, r, name, time.Unix(sn.Fetched, 0), bytes.NewReader(body))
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
	check := func(req upstream.Request, age time.Duration) {
		if sn := s.fetcher.State(req); sn == nil || time.Since(time.Unix(sn.Fetched, 0)) >= age {
			due[req.Key()] = req
		}
	}
	library, err := s.libraryDownloads()
	if err != nil {
		slog.Error("后台刷新：无法读取共享库", "error", err)
	}
	for _, d := range library {
		check(d.req, d.age)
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
		// Only the databases devices actually downloaded: Mio has a copy.
		for _, name := range profile.GeoNames {
			req := geoRequest(c.GeoURL(name))
			if _, err := s.copyOf(req); err == nil {
				check(req, geoAge)
			}
		}
	}
	if len(due) == 0 {
		slog.Debug("后台刷新：所有缓存均在有效期内")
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
		slog.Error("清理：无法读取共享库", "error", err)
		return
	}
	var used []string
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
		slog.Debug("清理：配置解析失败，已跳过缓存清理")
	} else if n, err := s.store.PruneSnapshots(used, time.Now().Add(-unusedFor).Unix()); err != nil {
		slog.Error("清理：无法清理未引用的缓存", "error", err)
	} else if n > 0 {
		slog.Info("已清理未引用的缓存", "count", n)
	}
	s.files.Range(func(k, _ any) bool {
		if !links[k.(fileKey).link] {
			s.files.Delete(k)
		}
		return true
	})
}
