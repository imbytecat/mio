package server

import (
	"context"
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

type sourceEntry = store.Entry[source.Spec]

// what names a kind of source in messages.
func what(kind source.Kind) string {
	if kind == source.Nodes {
		return "节点组"
	}
	return "订阅"
}

// logSource names a source in log attributes, without its address.
func logSource(src *sourceEntry) []any {
	attrs := []any{"source", src.Spec.Name, "source_id", src.ID}
	if src.Spec.Kind == source.Subscription {
		attrs = append(attrs, "origin", logs.Origin(src.Spec.URL))
	}
	return attrs
}

func (s *Server) sourceView(src *sourceEntry) (*v1.Source, error) {
	st, _ := s.sourceOutcomes(src.Spec)
	users, err := s.store.ProfilesMentioning(source.Ref(src.ID))
	if err != nil {
		return nil, err
	}
	return &v1.Source{Id: src.ID, Spec: sourceSpecMessage(src.Spec), State: st, Users: users, Created: src.Created, Updated: src.Updated}, nil
}

func (s *Server) ListSources(context.Context, *v1.ListSourcesRequest) (*v1.ListSourcesResponse, error) {
	list, err := s.sources.List()
	if err != nil {
		return nil, err
	}
	out := &v1.ListSourcesResponse{}
	for _, src := range list {
		view, err := s.sourceView(src)
		if err != nil {
			return nil, err
		}
		out.Sources = append(out.Sources, view)
	}
	return out, nil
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

// addSource adds a source to the library.
func (s *Server) addSource(spec source.Spec) (*sourceEntry, error) {
	src, err := s.sources.Add(spec)
	if err != nil {
		return nil, err
	}
	slog.Info("已添加"+what(spec.Kind), logSource(src)...)
	return src, nil
}

func (s *Server) CreateSource(_ context.Context, req *v1.CreateSourceRequest) (*v1.CreateSourceResponse, error) {
	spec, err := sourceSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	if err := s.checkSpec(spec); err != nil {
		return nil, err
	}
	src, err := s.addSource(spec)
	if err != nil {
		return nil, err
	}
	view, err := s.sourceView(src)
	return &v1.CreateSourceResponse{Source: view}, err
}

func (s *Server) UpdateSource(_ context.Context, req *v1.UpdateSourceRequest) (*v1.UpdateSourceResponse, error) {
	old, err := s.sources.Get(req.Id)
	if err != nil {
		return nil, err
	}
	spec, err := sourceSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	if spec.Kind != old.Spec.Kind {
		return nil, badRequest("无法更改节点来源类型")
	}
	if err := s.checkSpec(spec); err != nil {
		return nil, err
	}
	src, err := s.sources.Update(old.ID, spec)
	if err != nil {
		return nil, err
	}
	attrs := logSource(src)
	if old.Spec.Name != spec.Name {
		attrs = append(attrs, "was", old.Spec.Name)
	}
	slog.Info("已修改"+what(spec.Kind), attrs...)
	// A new link starts downloading when it is first shown; a new proxy
	// gets its try now rather than at the next update.
	if spec.Kind == source.Subscription && spec.URL == old.Spec.URL && spec.Proxy != old.Spec.Proxy {
		s.fetcher.Refetch(spec.Request())
	}
	view, err := s.sourceView(src)
	return &v1.UpdateSourceResponse{Source: view}, err
}

// unused refuses to delete from a library what profiles use, by its address.
func (s *Server) unused(ref, what string) error {
	users, err := s.store.ProfilesMentioning(ref)
	if err == nil && len(users) > 0 {
		err = connect.Errorf(connect.CodeFailedPrecondition, "「%s」仍引用该%s，请先从相关配置中移除", strings.Join(users, "」「"), what)
	}
	return err
}

func (s *Server) DeleteSource(_ context.Context, req *v1.DeleteSourceRequest) (*v1.DeleteSourceResponse, error) {
	src, err := s.sources.Get(req.Id)
	if err != nil {
		return nil, err
	}
	if err := s.unused(source.Ref(src.ID), what(src.Spec.Kind)); err != nil {
		return nil, err
	}
	if err := s.sources.Delete(src.ID); err != nil {
		return nil, err
	}
	slog.Info("已删除"+what(src.Spec.Kind), logSource(src)...)
	return &v1.DeleteSourceResponse{}, nil
}

// RefreshSource downloads a subscription now.
func (s *Server) RefreshSource(ctx context.Context, req *v1.RefreshSourceRequest) (*v1.RefreshSourceResponse, error) {
	src, err := s.sources.Get(req.Id)
	if err != nil {
		return nil, err
	}
	if src.Spec.Kind == source.Subscription {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		s.fetcher.Fetch(ctx, src.Spec.Request())
	}
	view, err := s.sourceView(src)
	return &v1.RefreshSourceResponse{Source: view}, err
}

// sourceNodes returns what a source has before its processing, no nodes at
// all when they are unknown. A subscription without a copy starts
// downloading.
func (s *Server) sourceNodes(spec source.Spec) (*v1.SourceState, node.Result) {
	if spec.Kind == source.Nodes {
		r, err := spec.Local()
		if err != nil {
			return broken(&v1.SourceState{}, err), node.Result{}
		}
		return &v1.SourceState{Status: v1.SourceStatus_SOURCE_STATUS_LOCAL, Skipped: int32(len(r.Skipped))}, r
	}
	req := spec.Request()
	st, sn := s.snapshotState(req)
	if sn == nil {
		return st, node.Result{}
	}
	st.Usage = parseUsage(sn.Info)
	r, err := s.proxies(req, sn)
	if err != nil {
		return broken(st, err), node.Result{}
	}
	st.Format, st.Skipped = r.Format.Label(), int32(len(r.Skipped))
	return st, r
}

// sourceOutcomes runs a source's processing over its nodes, nil when they
// are unknown.
func (s *Server) sourceOutcomes(spec source.Spec) (*v1.SourceState, []node.Outcome) {
	st, r := s.sourceNodes(spec)
	return st, outcomesOf(st, r.Nodes, spec.Rules())
}

// outcomesOf processes nodes and counts what is kept into st. What is not
// known stays nil.
func outcomesOf(st *v1.SourceState, raw []node.Node, rules node.Rules) []node.Outcome {
	if raw == nil {
		return nil
	}
	outcomes, err := node.Process(raw, rules)
	if err != nil {
		broken(st, err)
		return nil
	}
	st.Total, st.Count = int32(len(raw)), int32(len(node.Kept(outcomes)))
	return outcomes
}

var errUnknownSource = errors.New("引用的来源不存在，可能已被删除")

// errNoSource is a slot, see source.Slot.
var errNoSource = errors.New("尚未关联节点来源")

// errNotLibrary is a provider written into the config.
var errNotLibrary = errors.New("为内联定义，请先导入节点库")

// librarySource resolves the source of the library a proxy-provider uses.
func (s *Server) librarySource(p profile.ProxyProvider) (*sourceEntry, error) {
	if p.Slot() {
		return nil, errNoSource
	}
	id, ok := p.Library()
	if !ok {
		return nil, errNotLibrary
	}
	src, err := s.sources.Get(id)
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
	state, r := s.sourceNodes(spec)
	return &v1.PreviewSourceResponse{
		Nodes: previewNodes(outcomesOf(state, r.Nodes, spec.Rules())), State: state, Skipped: mapSlice(r.Skipped, skippedMessage),
	}, nil
}
