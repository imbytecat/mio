package server

import (
	"cmp"
	"container/list"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"
	"golang.org/x/sync/singleflight"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
	"github.com/imbytecat/mio/internal/upstream"
)

// parseUsage reads "upload=1; download=2; total=3; expire=4".
func parseUsage(info string) *v1.Usage {
	if info == "" {
		return nil
	}
	u := &v1.Usage{}
	for part := range strings.SplitSeq(info, ";") {
		k, v, _ := strings.Cut(part, "=")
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

// broken marks the state of something Mio has no use of, and says why.
func broken(st *v1.SourceState, err error) *v1.SourceState {
	st.Status, st.Error = v1.SourceStatus_SOURCE_STATUS_ERROR, err.Error()
	return st
}

func diagnosticMessage(d profile.Diagnostic) *v1.Diagnostic {
	out := &v1.Diagnostic{Code: d.Code, Path: pathMessage(d.Path), Line: int32(d.Line), Message: d.Message, Fix: d.Fix}
	switch d.Level {
	case "warning":
		out.Level = v1.Severity_SEVERITY_WARNING
	case "error":
		out.Level = v1.Severity_SEVERITY_ERROR
	}
	return out
}

func pathMessage(path []any) []*v1.PathSegment {
	return mapSlice(path, func(part any) *v1.PathSegment {
		if i, ok := part.(int); ok {
			return &v1.PathSegment{Segment: &v1.PathSegment_Index{Index: int32(i)}}
		}
		return &v1.PathSegment{Segment: &v1.PathSegment_Key{Key: part.(string)}}
	})
}

func (s *Server) Inspect(_ context.Context, req *v1.InspectRequest) (*v1.InspectResponse, error) {
	return &v1.InspectResponse{Inspection: s.inspect([]byte(req.Text), req.PreviewProvider)}, nil
}

func (s *Server) inspect(text []byte, provider string) *v1.Inspection {
	ins := &v1.Inspection{RuleSets: map[string]*v1.SourceState{}}
	c, err := profile.Parse(text)
	if e, ok := errors.AsType[*profile.SyntaxError](err); ok {
		ins.Error = diagnosticMessage(profile.Diagnostic{Level: "error", Line: e.Line, Message: e.Message})
		return ins
	}
	var placed map[string][]profile.ProviderNode
	ins.Providers, placed, ins.Preview = s.placeProviders(c, provider)
	ins.Diagnostics = mapSlice(s.diagnose(c, placed, s.atHand(c)), diagnosticMessage)
	for _, p := range c.Proxies {
		ins.Nodes = append(ins.Nodes, nodeMessage(node.Describe(p.Spec, "")))
	}
	for _, p := range c.ProxyProviders {
		for _, n := range placed[p.Name] {
			d := nodeMessage(n.Summary)
			if n.As != n.Name {
				d.Name, d.Original = n.As, n.Name
			}
			ins.Nodes = append(ins.Nodes, d)
		}
	}
	ins.Groups = mapValues(c.Members(placed), func(group profile.GroupMembers) *v1.GroupMembers {
		return &v1.GroupMembers{Members: group.Members, Pending: group.Pending, Through: group.Through}
	})
	for _, p := range c.RuleProviders {
		ins.RuleSets[p.Name], _ = s.ruleState(p)
	}
	return ins
}

// diagnose checks a config by itself, against the libraries and against the
// Geo databases and rule sets src has. The problems are in the order of the
// lines they are about.
func (s *Server) diagnose(c *profile.Config, placed map[string][]profile.ProviderNode, src profile.Sources) []profile.Diagnostic {
	out := slices.Concat(c.Check(placed), s.libraryDiagnostics(c), c.CheckSources(src))
	for _, p := range c.ProxyProviders {
		var renamed []string
		for _, n := range placed[p.Name] {
			if n.As != n.Name {
				renamed = append(renamed, n.As)
			}
		}
		if len(renamed) > 0 {
			out = append(out, renamedWarning(p, renamed))
		}
	}
	slices.SortStableFunc(out, func(a, b profile.Diagnostic) int { return cmp.Compare(a.Line, b.Line) })
	return out
}

// placeProviders resolves the device names and, for the requested provider
// only, keeps a comparison with the original library entries.
func (s *Server) placeProviders(c *profile.Config, provider string) (map[string]*v1.SourceState, map[string][]profile.ProviderNode, []*v1.PreviewNode) {
	states := map[string]*v1.SourceState{}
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
func (s *Server) snapshotState(req upstream.Request) (*v1.SourceState, *store.Snapshot) {
	sn := s.fetcher.State(req)
	switch {
	case sn != nil && sn.Fetched > 0:
	case s.fetcher.Prefetch(req):
		return &v1.SourceState{Status: v1.SourceStatus_SOURCE_STATUS_PENDING}, nil
	case sn != nil && sn.Error != "":
		return broken(&v1.SourceState{}, errors.New(sn.Error)), nil
	default:
		return broken(&v1.SourceState{}, errors.New("地址无效")), nil
	}
	st := &v1.SourceState{Status: v1.SourceStatus_SOURCE_STATUS_OK, Fetched: sn.Fetched, Error: sn.Error, Refreshing: s.fetcher.Running(req)}
	if sn.Error != "" {
		st.Status = v1.SourceStatus_SOURCE_STATUS_STALE
	}
	return st, sn
}

// proxyState describes a proxy-provider: the state of its source, and the
// nodes devices get from it; nil nodes when they are not known yet. A
// provider without a source of the library has none.
func (s *Server) proxyState(p profile.ProxyProvider, compare bool) (*v1.SourceState, []node.Outcome) {
	src, err := s.librarySource(p)
	if err != nil {
		return broken(&v1.SourceState{}, err), []node.Outcome{}
	}
	st, outcomes := s.sourceOutcomes(src.Spec)
	if outcomes == nil {
		return st, nil
	}
	// Most providers inherit the library unchanged. Skip a second copy of
	// every mapping unless we need to compare names or apply local settings.
	st.Total = st.Count
	if !compare && !p.HasNodeRules() {
		return st, outcomes
	}
	if outcomes = outcomesOf(st, node.Kept(outcomes), p.NodeRules()); outcomes == nil {
		st.Count = 0
		return st, []node.Outcome{}
	}
	return st, outcomes
}

var settingKinds = map[string]v1.SettingKind{
	target.Switch: v1.SettingKind_SETTING_KIND_SWITCH,
	target.Choice: v1.SettingKind_SETTING_KIND_CHOICE,
	target.Text:   v1.SettingKind_SETTING_KIND_TEXT,
	target.Number: v1.SettingKind_SETTING_KIND_NUMBER,
	target.List:   v1.SettingKind_SETTING_KIND_LIST,
}

func settingMessage(set target.Setting) *v1.Setting {
	return &v1.Setting{
		Path: set.Path, Label: set.Label, Hint: set.Hint, Kind: settingKinds[set.Kind], Default: set.Default,
		Options: mapSlice(set.Options, func(o target.Option) *v1.SettingOption {
			return &v1.SettingOption{Value: o.Value, Label: o.Label}
		}),
	}
}

func (s *Server) ListTargets(context.Context, *v1.ListTargetsRequest) (*v1.ListTargetsResponse, error) {
	return &v1.ListTargetsResponse{Targets: mapSlice(target.All, func(t *target.Target) *v1.Target {
		return &v1.Target{
			Id: t.ID, Name: t.Name, Requires: t.Requires, Install: t.Install, Extension: t.Ext,
			Settings: mapSlice(t.Settings, func(g target.SettingGroup) *v1.SettingGroup {
				return &v1.SettingGroup{Title: g.Title, Settings: mapSlice(g.Settings, settingMessage)}
			}),
			GroupSettings: mapSlice(t.GroupSettings, settingMessage),
		}
	})}, nil
}

func ruleMatchMessage(m profile.RuleMatch) *v1.RuleMatch {
	return &v1.RuleMatch{Index: int32(m.Index), Line: int32(m.Line), Group: m.Group, Rule: m.Rule, Target: m.Target,
		Detail: m.Detail, Reason: m.Reason}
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
	network := cmp.Or(req.Network, v1.Network_NETWORK_TCP)
	name, ok := map[v1.Network]string{v1.Network_NETWORK_TCP: "tcp", v1.Network_NETWORK_UDP: "udp"}[network]
	if !ok {
		return nil, badRequest("不支持的网络类型")
	}
	r := c.Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: name}, s.atHand(c))
	out := &v1.ResolveResponse{Host: host, Port: int32(port), Network: network, Unknown: mapSlice(r.Unknown, ruleMatchMessage)}
	if ip.IsValid() {
		out.Ip = ip.String()
	}
	if r.Match != nil {
		out.Match = ruleMatchMessage(*r.Match)
	}
	return out, nil
}

// atHand is what the panel can say right away about what a config depends
// on. What Mio has no copy of starts to download.
func (s *Server) atHand(c *profile.Config) profile.Sources {
	return profile.Sources{
		RuleSet: func(p profile.RuleProvider) (*profile.RuleSet, error) {
			state, set := s.ruleState(p)
			switch {
			case set != nil:
				return set, nil
			case state.Status == v1.SourceStatus_SOURCE_STATUS_PENDING:
				return nil, errors.New("正在下载")
			}
			return nil, errors.New(state.Error)
		},
		GeoSite: sync.OnceValues(func() (*profile.GeoSite, error) {
			return loadGeo(s, c.GeoURL("geosite"), profile.LoadGeoSite)
		}),
		GeoIP: sync.OnceValues(func() (*profile.GeoIP, error) {
			return loadGeo(s, c.GeoURL("geoip"), profile.LoadGeoIP)
		}),
	}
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

var noteKinds = map[string]v1.NoteKind{
	target.Lost:    v1.NoteKind_NOTE_KIND_LOST,
	target.Changed: v1.NoteKind_NOTE_KIND_CHANGED,
}

// Compile returns the file devices get for a text, and what the format has
// no words for.
func (s *Server) Compile(ctx context.Context, req *v1.CompileRequest) (*v1.CompileResponse, error) {
	base, _ := ctx.Value(originKey{}).(string)
	t, ok := target.Lookup(req.Format)
	if !ok {
		return nil, badRequest("不支持输出格式「" + req.Format + "」")
	}
	c, err := profile.Parse([]byte(req.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	file, notes, err := s.compile(ctx, t, c, base+"/sub/<令牌>/geo")
	if geo, ok := errors.AsType[errGeo](err); ok && geo.pending {
		return nil, err
	}
	if err != nil {
		return nil, badRequest(err.Error())
	}
	return &v1.CompileResponse{
		Text: string(file), Bytes: int64(len(file)), Gzip: int64(len(gzipped(file))),
		Notes: mapSlice(notes, func(n target.Note) *v1.Note {
			return &v1.Note{Kind: noteKinds[n.Kind], Path: pathMessage(n.Path), Message: n.Message}
		}),
	}, nil
}

// parseCache keeps what downloads were parsed into, so repeated inspections
// neither reload nor re-read large lists. It has one version of each
// download, and drops those not used for longest when all of them together
// get too large.
type parseCache struct {
	flights singleflight.Group

	mu    sync.Mutex
	max   int
	size  int
	items map[string]*list.Element
	// order has every *cached, the last used first.
	order list.List
}

type cached struct {
	key, version string
	value        any
	err          error
	size         int
}

// Sizes are in bytes of source text, which takes four to eight times the
// memory once parsed. maxParsed is plenty for the lists people use.
const (
	maxParsed = 64 << 20
	// itemSize is what an item takes besides its content.
	itemSize = 4 << 10
	// entrySize is about the length of a line in a rule list, to measure
	// compressed lists by.
	entrySize = 32
)

func newParseCache(max int) *parseCache {
	return &parseCache{max: max, items: map[string]*list.Element{}}
}

var errNoBody = errors.New("下载内容已丢失，请刷新")

// get returns the value of key as of version, from load when the cache has
// none or another one. load also says how large the value is.
func (pc *parseCache) get(key, version string, load func() (any, int, error)) (any, error) {
	pc.mu.Lock()
	if e, ok := pc.items[key]; ok {
		if c := e.Value.(*cached); c.version == version {
			pc.order.MoveToFront(e)
			pc.mu.Unlock()
			return c.value, c.err
		}
	}
	pc.mu.Unlock()
	// Clients ask for many parts of one download at once.
	v, err, _ := pc.flights.Do(key+"\n"+version, func() (any, error) {
		v, size, err := load()
		if errors.Is(err, errNoBody) {
			return nil, err
		}
		pc.mu.Lock()
		defer pc.mu.Unlock()
		if e, ok := pc.items[key]; ok {
			pc.drop(e)
		}
		c := &cached{key, version, v, err, size + itemSize}
		pc.items[key] = pc.order.PushFront(c)
		pc.size += c.size
		// The new value stays however large it is, as it is in use.
		for pc.size > pc.max && pc.order.Len() > 1 {
			pc.drop(pc.order.Back())
		}
		return v, err
	})
	return v, err
}

func (pc *parseCache) drop(e *list.Element) {
	c := pc.order.Remove(e).(*cached)
	delete(pc.items, c.key)
	pc.size -= c.size
}

// parsed returns the parsed body of the download described by sn, which
// carries no body itself.
func (s *Server) parsed(kind string, req upstream.Request, sn *store.Snapshot, parse func([]byte) (any, error)) (any, error) {
	return s.cache.get(kind+":"+req.Key(), sn.Hash, func() (any, int, error) {
		full := s.fetcher.Load(req)
		if full == nil {
			return nil, 0, errNoBody
		}
		v, err := parse(full.Body)
		size := len(full.Body)
		if set, ok := v.(*profile.RuleSet); ok && set != nil {
			size = max(size, set.Count()*entrySize)
		}
		return v, size, err
	})
}

func (s *Server) proxies(req upstream.Request, sn *store.Snapshot) (node.Result, error) {
	v, err := s.parsed("p", req, sn, func(body []byte) (any, error) {
		r, err := node.Parse(body)
		// The text of an entry has an address and a password in it, which
		// nobody needs to see to know which one it is.
		r.Skipped = r.Refused()
		for i := range r.Skipped {
			r.Skipped[i].Text = r.Skipped[i].Name
		}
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
