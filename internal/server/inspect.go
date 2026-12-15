package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/mihomo"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/upstream"
)

const defaultGeoSite = "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geosite.dat"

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
//	file     a file on the device, unknown to Mio
type SourceState struct {
	Status     string `json:"status"`
	Fetched    int64  `json:"fetched,omitempty"`
	Error      string `json:"error,omitempty"`
	Usage      *Usage `json:"usage,omitempty"`
	Count      int    `json:"count"`
	Total      int    `json:"total,omitempty"`
	Skipped    int    `json:"skipped,omitempty"`
	Refreshing bool   `json:"refreshing,omitempty"`
}

type Inspection struct {
	Error       string                         `json:"error,omitempty"`
	Diagnostics []mihomo.Diagnostic            `json:"diagnostics"`
	Providers   map[string]SourceState         `json:"providers"`
	RuleSets    map[string]SourceState         `json:"ruleSets"`
	Nodes       []mihomo.Node                  `json:"nodes"`
	Groups      map[string]mihomo.GroupMembers `json:"groups"`
}

func (s *Server) inspect(text []byte) *Inspection {
	ins := &Inspection{Diagnostics: []mihomo.Diagnostic{}, Providers: map[string]SourceState{},
		RuleSets: map[string]SourceState{}, Nodes: []mihomo.Node{}, Groups: map[string]mihomo.GroupMembers{}}
	c, err := mihomo.Parse(text)
	if err != nil {
		ins.Error = err.Error()
		return ins
	}
	ins.Diagnostics = c.Check()
	for _, p := range c.Proxies {
		ins.Nodes = append(ins.Nodes, mihomo.Describe(p.Spec, ""))
	}
	known := map[string][]mihomo.Node{}
	for _, p := range c.ProxyProviders {
		state, nodes := s.proxyState(p)
		ins.Providers[p.Name] = state
		if nodes != nil {
			known[p.Name] = nodes
			ins.Nodes = append(ins.Nodes, nodes...)
		}
	}
	ins.Groups = c.Members(known)
	for _, p := range c.RuleProviders {
		state, _ := s.ruleState(p)
		ins.RuleSets[p.Name] = state
	}
	return ins
}

func proxyRequest(p mihomo.ProxyProvider) upstream.Request {
	return upstream.Request{Kind: upstream.KindProxy, URL: p.URL, Header: p.Header}
}

func ruleRequest(p mihomo.RuleProvider) upstream.Request {
	return upstream.Request{Kind: upstream.KindRule, URL: p.URL, Header: p.Header}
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

// proxyState returns nil nodes when the provider's content is unknown.
func (s *Server) proxyState(p mihomo.ProxyProvider) (SourceState, []mihomo.Node) {
	var raw []map[string]any
	var st SourceState
	switch p.Type {
	case "inline":
		st.Status = "local"
		raw = p.Payload
	case "http":
		req := proxyRequest(p)
		var sn *store.Snapshot
		st, sn = s.snapshotState(req)
		if sn == nil {
			return st, nil
		}
		st.Usage = parseUsage(sn.Info)
		parsed, err := s.proxies(req, sn)
		if err != nil {
			st.Status, st.Error = "error", err.Error()
			return st, nil
		}
		raw = parsed
	case "file":
		return SourceState{Status: "file"}, nil
	default:
		return SourceState{Status: "error", Error: "type 无效"}, nil
	}
	kept, err := mihomo.ApplyProvider(p, raw)
	if err != nil {
		st.Status, st.Error = "error", err.Error()
		return st, nil
	}
	st.Total, st.Count = len(raw), len(kept)
	nodes := make([]mihomo.Node, len(kept))
	for i, m := range kept {
		nodes[i] = mihomo.Describe(m, p.Name)
	}
	return st, nodes
}

func (s *Server) ruleState(p mihomo.RuleProvider) (SourceState, *mihomo.RuleSet) {
	switch p.Type {
	case "inline":
		set, err := mihomo.InlineRuleSet(p.Behavior, p.Payload)
		if err != nil {
			return SourceState{Status: "error", Error: err.Error()}, nil
		}
		return SourceState{Status: "local", Count: set.Count(), Skipped: set.Skipped}, set
	case "http":
		req := ruleRequest(p)
		st, sn := s.snapshotState(req)
		if sn == nil {
			return st, nil
		}
		set, err := s.ruleSet(req, sn, p.Behavior, p.Format)
		if err != nil {
			st.Status, st.Error = "error", err.Error()
			return st, nil
		}
		st.Count, st.Skipped = set.Count(), set.Skipped
		return st, set
	case "file":
		return SourceState{Status: "file"}, nil
	}
	return SourceState{Status: "error", Error: "type 无效"}, nil
}

func (s *Server) toolRoutes(api *http.ServeMux) {
	api.HandleFunc("POST /api/inspect", s.admin(withBody(func(_ *http.Request, b struct{ Text string }) (any, error) {
		return s.inspect([]byte(b.Text)), nil
	})))
	api.HandleFunc("POST /api/refresh", s.admin(withBody(s.refresh)))
	api.HandleFunc("POST /api/resolve", s.admin(withBody(s.resolve)))
	api.HandleFunc("POST /api/convert", s.admin(withBody(s.convert)))
	api.HandleFunc("POST /api/render", s.admin(withBody(s.renderPreview)))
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
	c, err := mihomo.Parse([]byte(b.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	var reqs []upstream.Request
	for _, p := range c.ProxyProviders {
		if p.Type == "http" && (b.All || slices.Contains(b.Proxies, p.Name)) {
			reqs = append(reqs, proxyRequest(p))
		}
	}
	for _, p := range c.RuleProviders {
		if p.Type == "http" && (b.All || slices.Contains(b.Rules, p.Name)) {
			reqs = append(reqs, ruleRequest(p))
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, req := range reqs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.fetcher.Fetch(ctx, req)
		}()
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
	c, err := mihomo.Parse([]byte(b.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	host, ip, port, err := mihomo.ParseTarget(b.Target)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	network := "tcp"
	if b.Network == "udp" {
		network = "udp"
	}
	sets := func(name string) (*mihomo.RuleSet, string) {
		p := c.RuleProvider(name)
		if p == nil {
			return nil, "规则集合 " + name + " 不存在"
		}
		st, set := s.ruleState(*p)
		if set != nil {
			return set, ""
		}
		switch st.Status {
		case "pending":
			return nil, "规则集合 " + name + " 正在下载"
		case "file":
			return nil, "规则集合 " + name + " 是设备上的本地文件"
		}
		return nil, "规则集合 " + name + " 无法读取：" + st.Error
	}
	var once sync.Once
	var geo *mihomo.GeoSite
	var geoErr error
	geosite := func(code, host string) (bool, error) {
		once.Do(func() { geo, geoErr = s.geosite(c.GeoSiteURL()) })
		if geoErr != nil {
			return false, geoErr
		}
		return geo.Match(code, host)
	}
	return c.Resolve(mihomo.Query{Host: host, IP: ip, Port: port, Network: network}, sets, geosite), nil
}

var errGeoPending = errors.New("geosite 数据正在下载，稍后再试")

// geosite loads the geosite data the config points at, or the default.
func (s *Server) geosite(url string) (*mihomo.GeoSite, error) {
	if url == "" {
		url = defaultGeoSite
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
	v, err := s.parsed("g", req, sn, func(body []byte) (any, error) { return mihomo.LoadGeoSite(body) })
	g, _ := v.(*mihomo.GeoSite)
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
	proxies, skipped, err := mihomo.ReadPasted(b.Text)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	out := make([]convertedProxy, 0, len(proxies))
	for i, node := range mihomo.ProxyYAML(proxies) {
		text, err := yaml.Marshal(node)
		if err != nil {
			continue
		}
		d := mihomo.Describe(proxies[i], "")
		out = append(out, convertedProxy{YAML: strings.TrimSpace(string(text)), Name: d.Name, Type: d.Type, Server: d.Server, Port: d.Port})
	}
	return map[string]any{"proxies": out, "skipped": skipped}, nil
}

func (s *Server) renderPreview(r *http.Request, b struct{ Text, Mode string }) (any, error) {
	c, err := mihomo.Parse([]byte(b.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	if !store.ValidMode(b.Mode) {
		return nil, badRequest("请选择链接模式")
	}
	out, err := c.Render(mihomo.RenderOptions{
		Mode: b.Mode, Base: origin(r) + "/sub/<令牌>",
		ProxyBody: func(p mihomo.ProxyProvider) []byte { return s.body(proxyRequest(p)) },
		RuleBody:  func(p mihomo.RuleProvider) []byte { return s.body(ruleRequest(p)) },
	})
	if err != nil {
		return nil, badRequest(err.Error())
	}
	return map[string]string{"yaml": string(out)}, nil
}

func (s *Server) body(req upstream.Request) []byte {
	if sn := s.fetcher.Load(req); sn != nil {
		return sn.Body
	}
	return nil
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
	key := kind + ":" + sn.Key + ":" + strconv.FormatInt(sn.Fetched, 10)
	return s.cache.get(key, func() (any, error) {
		full := s.fetcher.Load(req)
		if full == nil {
			return nil, errNoBody
		}
		return parse(full.Body)
	})
}

func (s *Server) proxies(req upstream.Request, sn *store.Snapshot) ([]map[string]any, error) {
	v, err := s.parsed("p", req, sn, func(body []byte) (any, error) { return mihomo.ReadProviderProxies(body) })
	list, _ := v.([]map[string]any)
	return list, err
}

func (s *Server) ruleSet(req upstream.Request, sn *store.Snapshot, behavior, format string) (*mihomo.RuleSet, error) {
	v, err := s.parsed("r:"+behavior+":"+format, req, sn, func(body []byte) (any, error) {
		return mihomo.ParseRuleSet(behavior, format, body)
	})
	set, _ := v.(*mihomo.RuleSet)
	return set, err
}
