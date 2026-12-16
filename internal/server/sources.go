package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect/v2"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
)

// The node library: subscriptions and sets of nodes written by hand that
// every profile can use, through proxy-providers whose url is
// mio://sources/<id>. Mio processes their nodes itself, so devices get them
// filtered and renamed whatever their client supports.

func (s *Server) ListRegions(context.Context, *v1.ListRegionsRequest) (*v1.ListRegionsResponse, error) {
	return &v1.ListRegionsResponse{Notices: node.Notices, Regions: mapSlice(node.Regions, func(r node.Region) *v1.Region {
		return &v1.Region{Code: r.Code, Flag: r.Flag, Name: r.Name, Pattern: r.Pattern}
	})}, nil
}

func (s *Server) ReorderSources(_ context.Context, req *v1.ReorderSourcesRequest) (*v1.ReorderSourcesResponse, error) {
	return &v1.ReorderSourcesResponse{}, s.store.ReorderEntries(store.Sources, req.Ids)
}

func (s *Server) DeleteSource(_ context.Context, req *v1.DeleteSourceRequest) (*v1.DeleteSourceResponse, error) {
	return &v1.DeleteSourceResponse{}, s.deleteSource(req.Id)
}

var sourceKinds = map[source.Kind]v1.SourceKind{
	source.Subscription: v1.SourceKind_SOURCE_KIND_SUBSCRIPTION,
	source.Nodes:        v1.SourceKind_SOURCE_KIND_NODES,
}
var flagModes = map[string]v1.FlagMode{
	"":              v1.FlagMode_FLAG_MODE_UNSPECIFIED,
	node.FlagAdd:    v1.FlagMode_FLAG_MODE_ADD,
	node.FlagRemove: v1.FlagMode_FLAG_MODE_REMOVE,
}

func sourceSpec(in *v1.SourceSpec) (source.Spec, error) {
	if in == nil {
		return source.Spec{}, badRequest("缺少节点来源")
	}
	kind, ok := enumKey(sourceKinds, in.Kind)
	if !ok {
		return source.Spec{}, badRequest("请选择节点来源类型")
	}
	flag, ok := enumKey(flagModes, in.Flag)
	if !ok {
		return source.Spec{}, badRequest("无效的旗帜设置")
	}
	spec := source.Spec{
		Name: in.Name, Kind: kind, URL: in.Url, Proxy: in.Proxy, Interval: int(in.IntervalSeconds), Nodes: in.Nodes,
		Filter: in.Filter, ExcludeFilter: in.ExcludeFilter, ExcludeType: in.ExcludeType,
		Flag: flag, Prefix: in.Prefix, Suffix: in.Suffix, Set: in.Set,
		Header: mapValues(in.Header, func(h *v1.HeaderValues) []string { return h.GetValues() }),
		Rename: mapSlice(in.Rename, func(r *v1.Rename) source.Rename { return source.Rename{Pattern: r.GetPattern(), Target: r.GetTarget()} }),
	}
	spec.Clean()
	return spec, nil
}

func sourceSpecMessage(in source.Spec) *v1.SourceSpec {
	return &v1.SourceSpec{
		Name: in.Name, Kind: sourceKinds[in.Kind], Url: in.URL, Proxy: in.Proxy, IntervalSeconds: int32(in.Interval), Nodes: in.Nodes,
		Filter: in.Filter, ExcludeFilter: in.ExcludeFilter, ExcludeType: in.ExcludeType, Flag: flagModes[in.Flag],
		Prefix: in.Prefix, Suffix: in.Suffix, Set: in.Set,
		Header: mapValues(in.Header, func(values []string) *v1.HeaderValues { return &v1.HeaderValues{Values: values} }),
		Rename: mapSlice(in.Rename, func(r source.Rename) *v1.Rename { return &v1.Rename{Pattern: r.Pattern, Target: r.Target} }),
	}
}

// loadSource reads a source of the library.
func (s *Server) loadSource(id string) (*source.Source, error) {
	row, err := s.store.Entry(store.Sources, id)
	if err != nil {
		return nil, err
	}
	return decodeSource(row)
}

func decodeSource(row *store.Entry) (*source.Source, error) {
	var spec source.Spec
	if err := json.Unmarshal([]byte(row.Spec), &spec); err != nil {
		return nil, store.ErrStorage
	}
	spec.Name = row.Name
	return &source.Source{ID: row.ID, Spec: spec, Created: row.Created, Updated: row.Updated}, nil
}

// encodeSpec is how a spec is stored; the name has a column of its own.
func encodeSpec(spec source.Spec) string {
	spec.Name = ""
	b, _ := json.Marshal(spec)
	return string(b)
}

// librarySources reads the whole library, skipping what does not decode.
func (s *Server) librarySources() ([]*source.Source, error) {
	rows, err := s.store.Entries(store.Sources)
	if err != nil {
		return nil, err
	}
	out := make([]*source.Source, 0, len(rows))
	for i := range rows {
		if src, err := decodeSource(&rows[i]); err == nil {
			out = append(out, src)
		}
	}
	return out, nil
}

// what names a kind of source in messages.
func what(kind source.Kind) string {
	if kind == source.Nodes {
		return "节点"
	}
	return "订阅"
}

// logSource names a source in log attributes, without its address.
func logSource(src *source.Source) []any {
	attrs := []any{"source", src.Name, "source_id", src.ID}
	if src.Kind == source.Subscription {
		attrs = append(attrs, "origin", logs.Origin(src.URL))
	}
	return attrs
}

func (s *Server) sourceView(src *source.Source) (*v1.Source, error) {
	st, _ := s.sourceOutcomes(src.Spec)
	users, err := s.store.ProfilesMentioning(source.Ref(src.ID))
	if err != nil {
		return nil, err
	}
	return &v1.Source{Id: src.ID, Spec: sourceSpecMessage(src.Spec), State: stateMessage(st), Users: users, Created: src.Created, Updated: src.Updated}, nil
}

func (s *Server) ListSources(context.Context, *v1.ListSourcesRequest) (*v1.ListSourcesResponse, error) {
	list, err := s.librarySources()
	if err != nil {
		return nil, err
	}
	out := make([]*v1.Source, 0, len(list))
	for _, src := range list {
		v, err := s.sourceView(src)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return &v1.ListSourcesResponse{Sources: out}, nil
}

// checkSpec reports what keeps a spec from being saved.
func (s *Server) checkSpec(spec source.Spec) error {
	if err := spec.Validate(); err != nil {
		return badRequest(err.Error())
	}
	// Devices of every profile using it would stop getting updates.
	if st, outcomes := s.sourceOutcomes(spec); outcomes != nil && st.Count == 0 && st.Total > 0 {
		return badRequest("筛选后无可用节点，请调整筛选条件")
	}
	return nil
}

func (s *Server) CreateSource(_ context.Context, req *v1.CreateSourceRequest) (*v1.CreateSourceResponse, error) {
	spec, err := sourceSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	if err := s.checkSpec(spec); err != nil {
		return nil, err
	}
	row, err := s.store.CreateEntry(store.Sources, spec.Name, encodeSpec(spec))
	if err != nil {
		return nil, err
	}
	src, err := decodeSource(row)
	if err != nil {
		return nil, err
	}
	slog.Info("已添加"+what(src.Kind), logSource(src)...)
	view, err := s.sourceView(src)
	return &v1.CreateSourceResponse{Source: view}, err
}

func (s *Server) UpdateSource(_ context.Context, req *v1.UpdateSourceRequest) (*v1.UpdateSourceResponse, error) {
	old, err := s.loadSource(req.Id)
	if err != nil {
		return nil, err
	}
	spec, err := sourceSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	if spec.Kind != old.Kind {
		return nil, badRequest("无法更改节点来源类型")
	}
	if err := s.checkSpec(spec); err != nil {
		return nil, err
	}
	if err := s.store.UpdateEntry(store.Sources, old.ID, spec.Name, encodeSpec(spec)); err != nil {
		return nil, err
	}
	src, err := s.loadSource(old.ID)
	if err != nil {
		return nil, err
	}
	attrs := logSource(src)
	if old.Name != src.Name {
		attrs = append(attrs, "was", old.Name)
	}
	slog.Info("已修改"+what(src.Kind), attrs...)
	// A new link starts downloading when it is first shown; a new proxy
	// gets its try now rather than at the next update.
	if src.Kind == source.Subscription && src.URL == old.URL && src.Proxy != old.Proxy {
		s.fetcher.Refetch(src.Request())
	}
	view, err := s.sourceView(src)
	return &v1.UpdateSourceResponse{Source: view}, err
}

func (s *Server) deleteSource(id string) error {
	src, err := s.loadSource(id)
	if err != nil {
		return err
	}
	users, err := s.store.ProfilesMentioning(source.Ref(id))
	if err != nil {
		return err
	}
	if len(users) > 0 {
		this := "该订阅"
		if src.Kind == source.Nodes {
			this = "该节点组"
		}
		return connect.Errorf(connect.CodeFailedPrecondition, "「%s」仍引用%s，请先从相关配置中移除", strings.Join(users, "」「"), this)
	}
	if err := s.store.DeleteEntry(store.Sources, id); err != nil {
		return err
	}
	slog.Info("已删除"+what(src.Kind), logSource(src)...)
	return nil
}

// refreshSource downloads a subscription now.
func (s *Server) RefreshSource(ctx context.Context, req *v1.RefreshSourceRequest) (*v1.RefreshSourceResponse, error) {
	src, err := s.loadSource(req.Id)
	if err != nil {
		return nil, err
	}
	if src.Kind == source.Subscription {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		s.fetcher.Fetch(ctx, src.Spec.Request())
	}
	view, err := s.sourceView(src)
	return &v1.RefreshSourceResponse{Source: view}, err
}

// sourceNodes returns the nodes of a source before its processing, nil when
// they are unknown. A subscription without a copy starts downloading.
func (s *Server) sourceNodes(spec source.Spec) (SourceState, []node.Node) {
	if spec.Kind == source.Nodes {
		r, err := spec.Local()
		if err != nil {
			return SourceState{Status: "error", Error: err.Error()}, nil
		}
		return SourceState{Status: "local"}, r.Nodes
	}
	req := spec.Request()
	st, sn := s.snapshotState(req)
	if sn == nil {
		return st, nil
	}
	st.Usage = parseUsage(sn.Info)
	parsed, err := s.proxies(req, sn)
	if err != nil {
		st.Status, st.Error = "error", err.Error()
		return st, nil
	}
	st.Format = parsed.Format.Label()
	return st, parsed.Nodes
}

// sourceOutcomes runs a source's processing over its nodes, nil when they
// are unknown.
func (s *Server) sourceOutcomes(spec source.Spec) (SourceState, []node.Outcome) {
	st, raw := s.sourceNodes(spec)
	if raw == nil {
		return st, nil
	}
	return outcomesOf(st, raw, spec.Rules())
}

// outcomesOf processes nodes and counts what is kept into st.
func outcomesOf(st SourceState, raw []node.Node, rules node.Rules) (SourceState, []node.Outcome) {
	outcomes, err := node.Process(raw, rules)
	if err != nil {
		st.Status, st.Error = "error", err.Error()
		return st, nil
	}
	st.Total, st.Count = len(raw), 0
	for _, o := range outcomes {
		if o.Node != nil {
			st.Count++
		}
	}
	if outcomes == nil {
		outcomes = []node.Outcome{}
	}
	return st, outcomes
}

// libraryNodes returns the nodes devices get from a source, from Mio's
// copies as they are.
func (s *Server) libraryNodes(spec source.Spec) ([]node.Node, error) {
	var raw []node.Node
	if spec.Kind == source.Nodes {
		r, err := spec.Local()
		if err != nil {
			return nil, err
		}
		raw = r.Nodes
	} else {
		var err error
		if raw, err = s.downloaded(spec.Request()); err != nil {
			return nil, err
		}
	}
	outcomes, err := node.Process(raw, spec.Rules())
	if err != nil {
		return nil, err
	}
	return node.Kept(outcomes), nil
}

var errUnknownSource = errors.New("引用的来源不存在，可能已被删除")

// errNoSource is a slot, see source.Slot.
var errNoSource = errors.New("尚未关联节点来源")

// errNotLibrary is a provider written into the config.
var errNotLibrary = errors.New("为内联定义，请先导入节点库")

// librarySource resolves the source of the library a proxy-provider uses.
func (s *Server) librarySource(p profile.ProxyProvider) (*source.Source, error) {
	if p.Slot() {
		return nil, errNoSource
	}
	id, ok := p.Library()
	if !ok {
		return nil, errNotLibrary
	}
	src, err := s.loadSource(id)
	if errors.Is(err, store.ErrNotFound) {
		err = errUnknownSource
	}
	return src, err
}

// libraryDiagnostics reports providers using what the libraries do not
// have.
func (s *Server) libraryDiagnostics(c *profile.Config) []profile.Diagnostic {
	var out []profile.Diagnostic
	for _, p := range c.ProxyProviders {
		if _, err := s.librarySource(p); errors.Is(err, errUnknownSource) {
			out = append(out, profile.Diagnostic{Code: profile.MissingSource, Level: "error", Line: p.Line, Path: []any{"proxy-providers", p.Name},
				Message: p.Name + " " + err.Error()})
		}
	}
	for _, p := range c.RuleProviders {
		if _, err := s.librarySet(p); errors.Is(err, errUnknownRuleSet) {
			out = append(out, profile.Diagnostic{Level: "error", Line: p.Line, Path: []any{"rule-providers", p.Name},
				Message: "规则集 " + p.Name + " " + err.Error()})
		}
	}
	return out
}

var dropReasons = map[string]v1.DropReason{
	"type":      v1.DropReason_DROP_REASON_TYPE,
	"exclude":   v1.DropReason_DROP_REASON_EXCLUDE,
	"filter":    v1.DropReason_DROP_REASON_FILTER,
	"duplicate": v1.DropReason_DROP_REASON_DUPLICATE,
}

func nodeMessage(n node.Summary) *v1.Node {
	return &v1.Node{Name: n.Name, Type: n.Type, Server: n.Server, Port: int32(n.Port), Dialer: n.Dialer, Udp: n.UDP, Source: n.Source}
}

func previewNodes(outcomes []node.Outcome) []*v1.PreviewNode {
	return mapSlice(outcomes, func(o node.Outcome) *v1.PreviewNode {
		item := o.Node
		if item == nil {
			item = o.Source
		}
		n := nodeMessage(node.Describe(item, ""))
		if n.Name != o.Name {
			n.Original = o.Name
		}
		return &v1.PreviewNode{Index: int32(o.Index), Dropped: dropReasons[o.Dropped], Node: n}
	})
}

func skippedMessage(sk node.Skipped) *v1.Skipped {
	return &v1.Skipped{Line: int32(sk.Line), Text: sk.Text, Reason: sk.Reason}
}

func (s *Server) PreviewSource(_ context.Context, req *v1.PreviewSourceRequest) (*v1.PreviewSourceResponse, error) {
	spec, err := sourceSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	out := &v1.PreviewSourceResponse{}
	if spec.Kind == source.Nodes {
		if r, err := spec.Local(); err == nil {
			out.Skipped = mapSlice(r.Skipped, skippedMessage)
		}
	}
	state, outcomes := s.sourceOutcomes(spec)
	out.State = stateMessage(state)
	out.Nodes = previewNodes(outcomes)
	return out, nil
}
