package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
	"github.com/imbytecat/mio/internal/upstream"
)

type Usage struct {
	Upload   int64
	Download int64
	Total    int64
	Expire   int64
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
	Status     string
	Fetched    int64
	Error      string
	Usage      *Usage
	Count      int
	Total      int
	Skipped    int
	Refreshing bool
	// Format is the detected input format of a subscription or rule list.
	Format string
}

var sourceStatuses = map[string]v1.SourceStatus{
	"ok":      v1.SourceStatus_SOURCE_STATUS_OK,
	"stale":   v1.SourceStatus_SOURCE_STATUS_STALE,
	"pending": v1.SourceStatus_SOURCE_STATUS_PENDING,
	"error":   v1.SourceStatus_SOURCE_STATUS_ERROR,
	"local":   v1.SourceStatus_SOURCE_STATUS_LOCAL,
}

func stateMessage(st SourceState) *v1.SourceState {
	m := &v1.SourceState{
		Status: sourceStatuses[st.Status], Fetched: st.Fetched, Error: st.Error,
		Count: int32(st.Count), Total: int32(st.Total), Skipped: int32(st.Skipped), Refreshing: st.Refreshing, Format: st.Format,
	}
	if u := st.Usage; u != nil {
		m.Usage = &v1.Usage{Upload: u.Upload, Download: u.Download, Total: u.Total, Expire: u.Expire}
	}
	return m
}

func diagnosticMessage(d profile.Diagnostic) *v1.Diagnostic {
	out := &v1.Diagnostic{Code: d.Code, Line: int32(d.Line), Message: d.Message, Fix: d.Fix}
	switch d.Level {
	case "warning":
		out.Level = v1.Severity_SEVERITY_WARNING
	case "error":
		out.Level = v1.Severity_SEVERITY_ERROR
	}
	for _, part := range d.Path {
		switch value := part.(type) {
		case int:
			out.Path = append(out.Path, &v1.PathSegment{Segment: &v1.PathSegment_Index{Index: int32(value)}})
		case string:
			out.Path = append(out.Path, &v1.PathSegment{Segment: &v1.PathSegment_Key{Key: value}})
		}
	}
	return out
}

func (s *Server) Inspect(_ context.Context, req *v1.InspectRequest) (*v1.InspectResponse, error) {
	return &v1.InspectResponse{Inspection: s.inspect([]byte(req.Text), req.PreviewProvider)}, nil
}

func (s *Server) inspect(text []byte, provider string) *v1.Inspection {
	ins := &v1.Inspection{RuleSets: map[string]*v1.SourceState{}}
	c, err := profile.Parse(text)
	if err != nil {
		ins.Error = err.Error()
		return ins
	}
	states, placed, preview := s.placeProviders(c, provider)
	ins.Providers, ins.Preview = mapValues(states, stateMessage), preview
	diagnostics := append(c.Check(placed), s.libraryDiagnostics(c)...)
	for _, p := range c.Proxies {
		ins.Nodes = append(ins.Nodes, nodeMessage(node.Describe(p.Spec, "")))
	}
	for _, p := range c.ProxyProviders {
		var renamed []string
		for _, n := range placed[p.Name] {
			d := nodeMessage(n.Summary)
			if n.As != n.Name {
				d.Name, d.Original = n.As, n.Name
				renamed = append(renamed, n.As)
			}
			ins.Nodes = append(ins.Nodes, d)
		}
		if len(renamed) > 0 {
			diagnostics = append(diagnostics, renamedWarning(p, renamed))
		}
	}
	ins.Diagnostics = mapSlice(diagnostics, diagnosticMessage)
	ins.Groups = mapValues(c.Members(placed), func(group profile.GroupMembers) *v1.GroupMembers {
		return &v1.GroupMembers{Members: group.Members, Pending: group.Pending, Through: group.Through}
	})
	for _, p := range c.RuleProviders {
		state, _ := s.ruleState(p)
		ins.RuleSets[p.Name] = stateMessage(state)
	}
	return ins
}

// placeProviders resolves the device names and, for the requested provider
// only, keeps a comparison with the original library entries.
func (s *Server) placeProviders(c *profile.Config, provider string) (map[string]SourceState, map[string][]profile.ProviderNode, []*v1.PreviewNode) {
	states := map[string]SourceState{}
	known := map[string][]node.Summary{}
	var preview []*v1.PreviewNode
	for _, p := range c.ProxyProviders {
		compare := provider != "" && provider == p.Name
		state, outcomes := s.proxyState(p, compare)
		states[p.Name] = state
		if outcomes == nil {
			continue
		}
		nodes := make([]node.Summary, 0, state.Count)
		for _, o := range outcomes {
			if o.Node != nil {
				nodes = append(nodes, node.Describe(o.Node, p.Name))
			}
		}
		known[p.Name] = nodes
		if compare {
			preview = previewNodes(outcomes)
		}
	}
	placed := c.Place(known)
	// Process lists kept rows first, in the same order as Place. Apply
	// device name disambiguation without losing the original library name.
	if len(preview) == 0 {
		return states, placed, nil
	}
	for i, n := range placed[provider] {
		if n.Name != n.As {
			if preview[i].Node.Original == "" {
				preview[i].Node.Original = n.Name
			}
			preview[i].Node.Name = n.As
		}
	}
	return states, placed, preview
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
		Message: fmt.Sprintf("%s 中有 %d 个节点发生命名冲突，已自动重命名为「%s」%s。可在「节点设置」中添加名称前缀",
			p.Name, len(renamed), strings.Join(examples, "」「"), more)}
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

// proxyState describes a proxy-provider: the state of its source, and the
// nodes devices get from it; nil nodes when they are not known yet. A
// provider without a source of the library has none.
func (s *Server) proxyState(p profile.ProxyProvider, compare bool) (SourceState, []node.Outcome) {
	src, err := s.librarySource(p)
	if err != nil {
		return SourceState{Status: "error", Error: err.Error()}, []node.Outcome{}
	}
	st, outcomes := s.sourceOutcomes(src.Spec)
	if outcomes == nil {
		return st, nil
	}
	// Most providers inherit the library unchanged. Skip a second copy of
	// every mapping unless we need to compare names or apply local settings.
	if !compare && !p.HasNodeRules() {
		st.Total = st.Count
		return st, outcomes
	}
	state, processed := outcomesOf(st, node.Kept(outcomes), p.NodeRules())
	if processed == nil {
		state.Count, state.Total = 0, st.Count
		return state, []node.Outcome{}
	}
	return state, processed
}

func (s *Server) ListTargets(context.Context, *v1.ListTargetsRequest) (*v1.ListTargetsResponse, error) {
	return &v1.ListTargetsResponse{Targets: mapSlice(target.All, func(t *target.Target) *v1.Target {
		return &v1.Target{Id: t.ID, Name: t.Name, Install: t.Install, NativeSettings: t.NativeSettings}
	})}, nil
}

// RefreshProviders downloads the named providers and returns a new inspection.
func (s *Server) RefreshProviders(ctx context.Context, req *v1.RefreshProvidersRequest) (*v1.RefreshProvidersResponse, error) {
	c, err := profile.Parse([]byte(req.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	var reqs []upstream.Request
	for _, p := range c.ProxyProviders {
		if src, err := s.librarySource(p); err == nil && src.Kind == source.Subscription && (req.All || slices.Contains(req.Proxies, p.Name)) {
			reqs = append(reqs, src.Request())
		}
	}
	for _, p := range c.RuleProviders {
		if set, err := s.librarySet(p); err == nil && set.Kind == ruleset.Remote && (req.All || slices.Contains(req.Rules, p.Name)) {
			reqs = append(reqs, set.Request())
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, req := range reqs {
		wg.Go(func() { s.fetcher.Fetch(ctx, req) })
	}
	wg.Wait()
	return &v1.RefreshProvidersResponse{Inspection: s.inspect([]byte(req.Text), "")}, nil
}

func ruleMatchMessage(m profile.RuleMatch) *v1.RuleMatch {
	return &v1.RuleMatch{Index: int32(m.Index), Rule: m.Rule, Target: m.Target, Detail: m.Detail, Reason: m.Reason}
}

func (s *Server) Resolve(_ context.Context, req *v1.ResolveRequest) (*v1.ResolveResponse, error) {
	c, err := profile.Parse([]byte(req.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	host, ip, port, err := profile.ParseTarget(req.Target)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	network := "tcp"
	networkType := v1.Network_NETWORK_TCP
	switch req.Network {
	case v1.Network_NETWORK_UDP:
		network, networkType = "udp", v1.Network_NETWORK_UDP
	case v1.Network_NETWORK_TCP, v1.Network_NETWORK_UNSPECIFIED:
	default:
		return nil, badRequest("不支持的网络类型")
	}
	sets := func(name string) (*profile.RuleSet, string) {
		p := c.RuleProvider(name)
		if p == nil {
			return nil, "规则集 " + name + " 不存在"
		}
		st, set := s.ruleState(*p)
		if set != nil {
			return set, ""
		}
		if st.Status == "pending" {
			return nil, "规则集 " + name + " 正在下载"
		}
		return nil, "规则集 " + name + " " + st.Error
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
	r := c.Resolve(profile.Query{Host: host, IP: ip, Port: port, Network: network}, sets, geosite)
	out := &v1.ResolveResponse{Host: r.Host, Ip: r.IP, Port: int32(r.Port), Network: networkType, Unknown: mapSlice(r.Unknown, ruleMatchMessage)}
	if r.Match != nil {
		out.Match = ruleMatchMessage(*r.Match)
	}
	return out, nil
}

var errGeoPending = errors.New("GeoSite 数据正在下载，稍后再试")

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
			return nil, errors.New("GeoSite 数据下载失败：" + sn.Error)
		}
		return nil, errors.New("GeoSite 地址无效")
	}
	v, err := s.parsed("g", req, sn, func(body []byte) (any, error) { return profile.LoadGeoSite(body) })
	g, _ := v.(*profile.GeoSite)
	return g, err
}

func (s *Server) ConvertNodes(_ context.Context, req *v1.ConvertNodesRequest) (*v1.ConvertNodesResponse, error) {
	parsed, err := node.ParsePasted(req.Text)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	out := make([]*v1.ConvertedProxy, 0, len(parsed.Nodes))
	for i, item := range profile.ProxyYAML(parsed.Nodes) {
		text, err := yaml.Marshal(item)
		if err != nil {
			continue
		}
		d := node.Describe(parsed.Nodes[i], "")
		out = append(out, &v1.ConvertedProxy{Yaml: strings.TrimSpace(string(text)), Name: d.Name, Type: d.Type, Server: d.Server, Port: int32(d.Port)})
	}
	return &v1.ConvertNodesResponse{Format: parsed.Format.Label(), Proxies: out, Skipped: mapSlice(parsed.Skipped, skippedMessage)}, nil
}

// Compile returns a readable preview and sizes for the actual device file.
func (s *Server) Compile(ctx context.Context, req *v1.CompileRequest) (*v1.CompileResponse, error) {
	base, _ := ctx.Value(originKey{}).(string)
	t, ok := target.Lookup(req.Format)
	if !ok {
		return nil, badRequest("不支持输出格式「" + req.Format + "」")
	}
	compile := func(readable bool) ([]byte, error) {
		c, err := profile.Parse([]byte(req.Text))
		if err != nil {
			return nil, badRequest(err.Error())
		}
		out, err := s.compile(ctx, t, c, base+"/sub/<令牌>/geo", readable)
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
	return &v1.CompileResponse{Text: string(text), Bytes: int64(len(file)), Gzip: int64(len(gzipped(file)))}, nil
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

func (s *Server) proxies(req upstream.Request, sn *store.Snapshot) (node.Result, error) {
	v, err := s.parsed("p", req, sn, func(body []byte) (any, error) {
		r, err := node.Parse(body)
		// Skip records can contain the original subscription text.
		r.Skipped = nil
		return r, err
	})
	list, _ := v.(node.Result)
	return list, err
}

func (s *Server) ruleSet(req upstream.Request, sn *store.Snapshot, behavior string) (*profile.RuleSet, error) {
	v, err := s.parsed("r:"+behavior, req, sn, func(body []byte) (any, error) {
		return profile.ParseRuleSet(behavior, body)
	})
	set, _ := v.(*profile.RuleSet)
	return set, err
}
