package server

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/source"
)

// The node library: subscriptions and sets of nodes written by hand that
// every profile can use, through proxy-providers whose url is
// mio://sources/<id>. Mio filters and renames their nodes itself, and devices
// get what comes of it.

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
		return source.Spec{}, badRequest("国旗设置无效")
	}
	spec := source.Spec{
		Name: in.Name, Kind: kind, URL: in.Url, Proxy: in.Proxy, Interval: int(in.IntervalSeconds), Nodes: in.Nodes,
		Header: mapValues(in.Header, func(h *v1.HeaderValues) []string { return h.GetValues() }),
		Processing: node.Processing{
			Filter: in.Filter, ExcludeFilter: in.ExcludeFilter, ExcludeType: in.ExcludeType,
			Flag: flag, Prefix: in.Prefix, Suffix: in.Suffix, Set: in.Set,
			Rename: mapSlice(in.Rename, func(r *v1.Rename) node.Rename { return node.Rename{Pattern: r.GetPattern(), Target: r.GetTarget()} }),
		},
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
		Rename: mapSlice(in.Rename, func(r node.Rename) *v1.Rename { return &v1.Rename{Pattern: r.Pattern, Target: r.Target} }),
	}
}

// what names a kind of source in messages.
func what(kind source.Kind) string {
	if kind == source.Nodes {
		return "自建节点"
	}
	return "订阅"
}

// logSource names a source in log attributes, without its address.
func logSource(src *library.Source) []any {
	attrs := []any{"source", src.Spec.Name, "source_id", src.ID}
	if src.Spec.Kind == source.Subscription {
		attrs = append(attrs, "origin", logs.Origin(src.Spec.URL))
	}
	return attrs
}

// sourceMessage describes a source. users has who uses what in the library.
func (s *Server) sourceMessage(src *library.Source, users map[string][]string) *v1.Source {
	st, _, _ := s.library.Nodes(src)
	return &v1.Source{Id: src.ID, Rev: src.Rev, Spec: sourceSpecMessage(src.Spec), State: stateMessage(st), Users: users[src.ID],
		Created: src.Created, Updated: src.Updated}
}

func (s *Server) sourceView(src *library.Source) (*v1.Source, error) {
	users, err := s.library.Users()
	if err != nil {
		return nil, err
	}
	return s.sourceMessage(src, users), nil
}

func (s *Server) ListSources(context.Context, *v1.ListSourcesRequest) (*v1.ListSourcesResponse, error) {
	list, err := s.library.Sources.List()
	if err != nil {
		return nil, err
	}
	users, err := s.library.Users()
	if err != nil {
		return nil, err
	}
	return &v1.ListSourcesResponse{Sources: mapSlice(list, func(src *library.Source) *v1.Source { return s.sourceMessage(src, users) })}, nil
}

// addSource adds a source to the library.
func (s *Server) addSource(spec source.Spec) (*library.Source, error) {
	src, err := s.library.Sources.Add(spec)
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
	src, err := s.addSource(spec)
	if err != nil {
		return nil, err
	}
	view, err := s.sourceView(src)
	return &v1.CreateSourceResponse{Source: view}, err
}

func (s *Server) UpdateSource(ctx context.Context, req *v1.UpdateSourceRequest) (*v1.UpdateSourceResponse, error) {
	old, err := s.library.Sources.Get(req.Id)
	if err != nil {
		return nil, err
	}
	spec, err := sourceSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	if spec.Kind != old.Spec.Kind {
		return nil, badRequest("不能修改节点来源的类型")
	}
	src, err := s.library.Sources.Update(ctx, old.ID, req.Rev, spec)
	if err != nil {
		return nil, err
	}
	attrs := logSource(src)
	if old.Spec.Name != spec.Name {
		attrs = append(attrs, "was", old.Spec.Name)
	}
	slog.Info("已修改"+what(spec.Kind), attrs...)
	view, err := s.sourceView(src)
	return &v1.UpdateSourceResponse{Source: view}, err
}

func (s *Server) DeleteSource(_ context.Context, req *v1.DeleteSourceRequest) (*v1.DeleteSourceResponse, error) {
	src, err := s.library.Sources.Get(req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.DeleteSourceResponse{}, s.deleteSource(src)
}

func (s *Server) deleteSource(src *library.Source) error {
	if err := s.library.Sources.Delete(src.ID); err != nil {
		return err
	}
	slog.Info("已删除"+what(src.Spec.Kind), logSource(src)...)
	return nil
}

// RefreshSource downloads a subscription now.
func (s *Server) RefreshSource(ctx context.Context, req *v1.RefreshSourceRequest) (*v1.RefreshSourceResponse, error) {
	src, err := s.library.Sources.Get(req.Id)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	s.library.Sources.Refresh(ctx, src)
	view, err := s.sourceView(src)
	return &v1.RefreshSourceResponse{Source: view}, err
}

var statuses = map[library.Status]v1.SourceStatus{
	library.Local:   v1.SourceStatus_SOURCE_STATUS_LOCAL,
	library.Current: v1.SourceStatus_SOURCE_STATUS_OK,
	library.Stale:   v1.SourceStatus_SOURCE_STATUS_STALE,
	library.Pending: v1.SourceStatus_SOURCE_STATUS_PENDING,
	library.Failed:  v1.SourceStatus_SOURCE_STATUS_ERROR,
	library.Missing: v1.SourceStatus_SOURCE_STATUS_MISSING,
}

func stateMessage(st library.State) *v1.SourceState {
	return &v1.SourceState{
		Status: statuses[st.Status], Fetched: st.Fetched, Changed: st.Changed, Error: st.Error, Refreshing: st.Refreshing, Format: st.Format,
		Usage: parseUsage(st.Info), Count: int32(st.Count), Total: int32(st.Total), Skipped: int32(st.Skipped),
	}
}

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

var dropReasons = map[string]v1.DropReason{
	"exclude-type":   v1.DropReason_DROP_REASON_TYPE,
	"exclude-filter": v1.DropReason_DROP_REASON_EXCLUDE,
	"filter":         v1.DropReason_DROP_REASON_FILTER,
	"dialer-proxy":   v1.DropReason_DROP_REASON_DIALER,
}

func nodeMessage(n node.Summary) *v1.Node {
	return &v1.Node{Name: n.Name, Type: n.Type, Server: n.Server, Port: int32(n.Port), Dialer: n.Dialer, Udp: n.UDP}
}

func previewNodes(outcomes []node.Outcome) []*v1.PreviewNode {
	return mapSlice(outcomes, func(o node.Outcome) *v1.PreviewNode {
		item := o.Node
		if item == nil {
			item = o.Source
		}
		n := nodeMessage(node.Describe(item))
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
	if err := spec.Processing.Check(); err != nil {
		return nil, library.Invalid{Err: err}
	}
	st, outcomes, skipped := s.library.PreviewNodes(req.Id, spec)
	return &v1.PreviewSourceResponse{State: stateMessage(st), Title: st.Title, Nodes: previewNodes(outcomes), Skipped: mapSlice(skipped, skippedMessage)}, nil
}
