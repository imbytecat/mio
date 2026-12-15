package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
	"github.com/imbytecat/mio/internal/upstream"
)

type Usage struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	Total    int64 `json:"total"`
	Expire   int64 `json:"expire"`
}

// parseUsage reads "upload=1; download=2; total=3; expire=4".
func parseUsage(info string) *Usage {
	if info == "" {
		return nil
	}
	u := &Usage{}
	for _, part := range strings.Split(info, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		n, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
		switch strings.TrimSpace(k) {
		case "upload":
			u.Upload = int64(n)
		case "download":
			u.Download = int64(n)
		case "total":
			u.Total = int64(n)
		case "expire":
			u.Expire = int64(n)
		}
	}
	return u
}

// SourceState describes a proxy-provider or rule-provider.
//
//	ok       content known
//	stale    content known, but the latest download failed
//	pending  downloading for the first time
//	error    no content, the download failed
//	local    inline content
type SourceState struct {
	Status     string `json:"status"`
	Fetched    int64  `json:"fetched,omitempty"`
	Error      string `json:"error,omitempty"`
	Usage      *Usage `json:"usage,omitempty"`
	Count      int    `json:"count"`
	Total      int    `json:"total,omitempty"`
	Skipped    int    `json:"skipped,omitempty"`
	Refreshing bool   `json:"refreshing,omitempty"`
	// Format names what a rule list was written for.
	Format string `json:"format,omitempty"`
}

type Inspection struct {
	Error       string                          `json:"error,omitempty"`
	Diagnostics []profile.Diagnostic            `json:"diagnostics"`
	Providers   map[string]SourceState          `json:"providers"`
	RuleSets    map[string]SourceState          `json:"ruleSets"`
	Nodes       []deviceNode                    `json:"nodes"`
	Groups      map[string]profile.GroupMembers `json:"groups"`
}

// deviceNode is a node of the config as devices get it.
type deviceNode struct {
	node.Summary
	// Original is the node's name in its provider, when devices get it
	// under another because that one is taken.
	Original string `json:"original,omitempty"`
}

func (s *Server) inspect(text []byte) *Inspection {
	ins := &Inspection{Diagnostics: []profile.Diagnostic{}, Providers: map[string]SourceState{},
		RuleSets: map[string]SourceState{}, Nodes: []deviceNode{}, Groups: map[string]profile.GroupMembers{}}
	c, err := profile.Parse(text)
	if err != nil {
		ins.Error = err.Error()
		return ins
	}
	ins.Diagnostics = append(c.Check(), s.libraryDiagnostics(c)...)
	for _, p := range c.Proxies {
		ins.Nodes = append(ins.Nodes, deviceNode{Summary: node.Describe(p.Spec, "")})
	}
	known := map[string][]node.Summary{}
	for _, p := range c.ProxyProviders {
		state, nodes := s.proxyState(p)
		ins.Providers[p.Name] = state
		if nodes != nil {
			known[p.Name] = nodes
		}
	}
	placed := c.Place(known)
	for _, p := range c.ProxyProviders {
		var renamed []string
		for _, n := range placed[p.Name] {
			d := deviceNode{Summary: n.Summary}
			if n.As != n.Name {
				d.Name, d.Original = n.As, n.Name
				renamed = append(renamed, n.As)
			}
			ins.Nodes = append(ins.Nodes, d)
		}
		if len(renamed) > 0 {
			ins.Diagnostics = append(ins.Diagnostics, renamedWarning(p, renamed))
		}
	}
	ins.Groups = c.Members(placed)
	for _, p := range c.RuleProviders {
		state, _ := s.ruleState(p)
		ins.RuleSets[p.Name] = state
	}
	return ins
}

// renamedWarning says that devices get nodes of a provider under other
// names, because nodes, groups or earlier providers took theirs.
func renamedWarning(p profile.ProxyProvider, renamed []string) profile.Diagnostic {
	examples := renamed[:min(len(renamed), 2)]
	more := ""
	if len(renamed) > len(examples) {
		more = " 等"
	}
	return profile.Diagnostic{Level: "warning", Line: p.Line, Path: []any{"proxy-providers", p.Name},
		Message: fmt.Sprintf("代理集合 %s 有 %d 个节点和前面的节点或策略组重名，设备上会叫「%s」%s；想分清的话，给它加个名称前缀",
			p.Name, len(renamed), strings.Join(examples, "」「"), more)}
}

func proxyRequest(p profile.ProxyProvider) upstream.Request {
	return upstream.Request{Kind: upstream.KindProxy, URL: p.URL, Header: p.Header}
}

// snapshotState fills the download part of a state. It returns the snapshot,
// without body, when content is available.
func (s *Server) snapshotState(req upstream.Request) (SourceState, *store.Snapshot) {
	var st SourceState
	sn := s.fetcher.State(req)
	if sn == nil || sn.Fetched == 0 {
		if s.fetcher.Prefetch(req) {
			st.Status = "pending"
			return st, nil
		}
		st.Status = "error"
		st.Error = "地址无效"
		if sn != nil && sn.Error != "" {
			st.Error = sn.Error
		}
		return st, nil
	}
	st.Status = "ok"
	st.Fetched = sn.Fetched
	if sn.Error != "" && sn.Attempted > sn.Fetched {
		st.Status = "stale"
		st.Error = sn.Error
	}
	st.Refreshing = s.fetcher.Running(req)
	return st, sn
}

// proxySource returns the proxies a provider lists before filtering, nil when
// its content is unknown.
func (s *Server) proxySource(p profile.ProxyProvider) (SourceState, []map[string]any) {
	switch p.Type {
	case "inline":
		if p.Payload == nil {
			return SourceState{Status: "local"}, []map[string]any{}
		}
		return SourceState{Status: "local"}, p.Payload
	case "http":
		// A source of the library gives what its processing keeps.
		if src, ok, err := s.librarySource(p); ok {
			if err != nil {
				return SourceState{Status: "error", Error: err.Error()}, nil
			}
			st, outcomes := s.sourceOutcomes(src.Spec)
			if outcomes == nil {
				return st, nil
			}
			return st, kept(outcomes)
		}
		req := proxyRequest(p)
		st, sn := s.snapshotState(req)
		if sn == nil {
			return st, nil
		}
		st.Usage = parseUsage(sn.Info)
		raw, err := s.proxies(req, sn)
		if err != nil {
			st.Status, st.Error = "error", err.Error()
			return st, nil
		}
		return st, raw
	}
	return SourceState{Status: "error", Error: "type 需要是 http 或 inline"}, nil
}

// proxyOutcomes runs a provider over its proxies, nil when they are unknown.
func (s *Server) proxyOutcomes(p profile.ProxyProvider) (SourceState, []node.Outcome) {
	st, raw := s.proxySource(p)
	if raw == nil {
		return st, nil
	}
	return outcomesOf(st, raw, p.Rules())
}

// proxyState returns nil nodes when the provider's content is unknown.
func (s *Server) proxyState(p profile.ProxyProvider) (SourceState, []node.Summary) {
	st, outcomes := s.proxyOutcomes(p)
	if outcomes == nil {
		return st, nil
	}
	nodes := make([]node.Summary, 0, st.Count)
	for _, o := range outcomes {
		if o.Node != nil {
			nodes = append(nodes, node.Describe(o.Node, p.Name))
		}
	}
	return st, nodes
}

func (s *Server) toolRoutes(api *http.ServeMux) {
	api.HandleFunc("POST /api/inspect", s.admin(withBody(func(_ *http.Request, b struct{ Text string }) (any, error) {
		return s.inspect([]byte(b.Text)), nil
	})))
	api.HandleFunc("POST /api/refresh", s.admin(withBody(s.refresh)))
	api.HandleFunc("POST /api/resolve", s.admin(withBody(s.resolve)))
	api.HandleFunc("POST /api/convert", s.admin(withBody(s.convert)))
	api.HandleFunc("POST /api/compile", s.admin(withBody(s.compilePreview)))
	api.HandleFunc("GET /api/geosite", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		g, err := s.geosite(r.URL.Query().Get("url"))
		if err != nil {
			return map[string]any{"codes": []string{}, "error": err.Error()}, nil
		}
		return map[string]any{"codes": g.Codes()}, nil
	}))
}

type refreshRequest struct {
	Text    string   `json:"text"`
	Proxies []string `json:"proxies"`
	Rules   []string `json:"rules"`
	All     bool     `json:"all"`
}

// refresh downloads the named providers of the given config now, then
// returns a fresh inspection.
func (s *Server) refresh(r *http.Request, b refreshRequest) (any, error) {
	c, err := profile.Parse([]byte(b.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	var reqs []upstream.Request
	for _, p := range c.ProxyProviders {
		if d, ok := s.proxyDownload(p); ok && (b.All || slices.Contains(b.Proxies, p.Name)) {
			reqs = append(reqs, d.req)
		}
	}
	for _, p := range c.RuleProviders {
		if set, err := s.librarySet(p); err == nil && set.Kind == ruleset.Remote && (b.All || slices.Contains(b.Rules, p.Name)) {
			reqs = append(reqs, set.Request())
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, req := range reqs {
		wg.Go(func() { s.fetcher.Fetch(ctx, req) })
	}
	wg.Wait()
	return s.inspect([]byte(b.Text)), nil
}

type resolveRequest struct {
	Text    string `json:"text"`
	Target  string `json:"target"`
	Network string `json:"network"`
}

func (s *Server) resolve(_ *http.Request, b resolveRequest) (any, error) {
	c, err := profile.Parse([]byte(b.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	host, ip, port, err := profile.ParseTarget(b.Target)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	network := "tcp"
	if b.Network == "udp" {
		network = "udp"
	}
	sets := func(name string) (*profile.RuleSet, string) {
		p := c.RuleProvider(name)
		if p == nil {
			return nil, "规则集合 " + name + " 不存在"
		}
		st, set := s.ruleState(*p)
		if set != nil {
			return set, ""
		}
		if st.Status == "pending" {
			return nil, "规则集合 " + name + " 正在下载"
		}
		return nil, "规则集合 " + name + " " + st.Error
	}
	var once sync.Once
	var geo *profile.GeoSite
	var geoErr error
	geosite := func(code, host string) (bool, error) {
		once.Do(func() { geo, geoErr = s.geosite(c.GeoURL("geosite")) })
		if geoErr != nil {
			return false, geoErr
		}
		return geo.Match(code, host)
	}
	return c.Resolve(profile.Query{Host: host, IP: ip, Port: port, Network: network}, sets, geosite), nil
}

var errGeoPending = errors.New("geosite 数据正在下载，稍后再试")

// geosite loads the geosite data the config points at, or the default.
func (s *Server) geosite(url string) (*profile.GeoSite, error) {
	if url == "" {
		url = profile.DefaultGeoURL("geosite")
	}
	req := upstream.Request{Kind: upstream.KindGeo, URL: url}
	sn := s.fetcher.State(req)
	if sn == nil || sn.Fetched == 0 {
		if s.fetcher.Prefetch(req) {
			return nil, errGeoPending
		}
		if sn != nil && sn.Error != "" {
			return nil, errors.New("geosite 数据下载失败：" + sn.Error)
		}
		return nil, errors.New("geosite 地址无效")
	}
	v, err := s.parsed("g", req, sn, func(body []byte) (any, error) { return profile.LoadGeoSite(body) })
	g, _ := v.(*profile.GeoSite)
	return g, err
}

type convertedProxy struct {
	YAML   string `json:"yaml"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Server string `json:"server,omitempty"`
	Port   int    `json:"port,omitempty"`
}

func (s *Server) convert(_ *http.Request, b struct{ Text string }) (any, error) {
	parsed, err := node.ParsePasted(b.Text)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	out := make([]convertedProxy, 0, len(parsed.Nodes))
	for i, item := range profile.ProxyYAML(parsed.Nodes) {
		text, err := yaml.Marshal(item)
		if err != nil {
			continue
		}
		d := node.Describe(parsed.Nodes[i], "")
		out = append(out, convertedProxy{YAML: strings.TrimSpace(string(text)), Name: d.Name, Type: d.Type, Server: d.Server, Port: d.Port})
	}
	skipped := parsed.Skipped
	if skipped == nil {
		skipped = []node.Skipped{}
	}
	return map[string]any{"proxies": out, "skipped": skipped}, nil
}

// preview is what devices get for a config in a format: laid out for
// people, with the size of the file itself.
type preview struct {
	Text  string `json:"text"`
	Bytes int    `json:"bytes"`
	// Gzip is what the file takes on the way, compressed.
	Gzip int `json:"gzip"`
}

// compilePreview shows what devices get for a config in a format.
func (s *Server) compilePreview(r *http.Request, b struct{ Text, Format string }) (any, error) {
	t, ok := target.Lookup(b.Format)
	if !ok {
		return nil, badRequest("不支持的格式「" + b.Format + "」")
	}
	compile := func(readable bool) ([]byte, error) {
		c, err := profile.Parse([]byte(b.Text))
		if err != nil {
			return nil, badRequest(err.Error())
		}
		out, err := s.compile(r.Context(), t, c, origin(r)+"/sub/<令牌>/geo", readable)
		if err != nil {
			return nil, badRequest(err.Error())
		}
		return out, nil
	}
	text, err := compile(true)
	if err != nil {
		return nil, err
	}
	file, err := compile(false)
	if err != nil {
		return nil, err
	}
	return preview{Text: string(text), Bytes: len(file), Gzip: len(gzipped(file))}, nil
}

// parseCache keeps parsed upstream content keyed by download, so repeated
// inspections neither reload nor re-read large lists.
type parseCache struct {
	mu    sync.Mutex
	max   int
	keys  []string
	items map[string]cached
}

type cached struct {
	value any
	err   error
}

func newParseCache(max int) *parseCache {
	return &parseCache{max: max, items: map[string]cached{}}
}

var errNoBody = errors.New("下载内容已丢失，请刷新")

func (pc *parseCache) get(key string, load func() (any, error)) (any, error) {
	pc.mu.Lock()
	if c, ok := pc.items[key]; ok {
		pc.mu.Unlock()
		return c.value, c.err
	}
	pc.mu.Unlock()
	v, err := load()
	if errors.Is(err, errNoBody) {
		return nil, err
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if _, ok := pc.items[key]; !ok {
		pc.keys = append(pc.keys, key)
		if len(pc.keys) > pc.max {
			delete(pc.items, pc.keys[0])
			pc.keys = pc.keys[1:]
		}
	}
	pc.items[key] = cached{v, err}
	return v, err
}

// parsed returns the parsed body of the download described by sn, which
// carries no body itself.
func (s *Server) parsed(kind string, req upstream.Request, sn *store.Snapshot, parse func([]byte) (any, error)) (any, error) {
	key := kind + ":" + sn.Hash
	return s.cache.get(key, func() (any, error) {
		full := s.fetcher.Load(req)
		if full == nil {
			return nil, errNoBody
		}
		return parse(full.Body)
	})
}

func (s *Server) proxies(req upstream.Request, sn *store.Snapshot) ([]map[string]any, error) {
	v, err := s.parsed("p", req, sn, func(body []byte) (any, error) {
		r, err := node.Parse(body)
		return r.Nodes, err
	})
	list, _ := v.([]node.Node)
	return list, err
}

func (s *Server) ruleSet(req upstream.Request, sn *store.Snapshot, behavior string) (*profile.RuleSet, error) {
	v, err := s.parsed("r:"+behavior, req, sn, func(body []byte) (any, error) {
		return profile.ParseRuleSet(behavior, body)
	})
	set, _ := v.(*profile.RuleSet)
	return set, err
}
