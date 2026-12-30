package server

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/agent"
	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/upstream"
)

// The node library: subscriptions, scripts and sets of nodes written by hand
// that every profile can use, through proxy-providers whose url is
// mio://sources/<id>. Mio filters and renames their nodes itself, and devices
// get what comes of it.

func (s *Server) ListRegions(context.Context, *v1.ListRegionsRequest) (*v1.ListRegionsResponse, error) {
	return &v1.ListRegionsResponse{Notices: node.Notices, Personal: node.Personal, Regions: mapSlice(node.Regions, func(r node.Region) *v1.Region {
		return &v1.Region{Code: r.Code, Flag: r.Flag, Name: r.Name, Pattern: r.Pattern}
	})}, nil
}

var sourceKinds = map[source.Kind]v1.SourceKind{
	source.Subscription: v1.SourceKind_SOURCE_KIND_SUBSCRIPTION,
	source.Script:       v1.SourceKind_SOURCE_KIND_SCRIPT,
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
		Key: in.Key, Name: in.Name, Kind: kind, Disabled: in.Disabled, URL: in.Url, Proxy: in.Proxy, Interval: int(in.IntervalSeconds), Nodes: in.Nodes,
		Header: mapValues(in.Header, func(h *v1.HeaderValues) []string { return h.GetValues() }),
		Script: in.Script,
		Variables: mapValues(in.Variables, func(v *v1.Variable) source.Variable {
			return source.Variable{Value: v.GetValue(), Secret: v.GetSecret()}
		}),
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
		Key: in.Key, Name: in.Name, Kind: sourceKinds[in.Kind], Disabled: in.Disabled, Url: in.URL, Proxy: in.Proxy, IntervalSeconds: int32(in.Interval), Nodes: in.Nodes,
		Filter: in.Filter, ExcludeFilter: in.ExcludeFilter, ExcludeType: in.ExcludeType, Flag: flagModes[in.Flag],
		Prefix: in.Prefix, Suffix: in.Suffix, Set: in.Set,
		Header:    mapValues(in.Header, func(values []string) *v1.HeaderValues { return &v1.HeaderValues{Values: values} }),
		Script:    in.Script,
		Variables: mapValues(in.Variables, func(v source.Variable) *v1.Variable { return &v1.Variable{Value: v.Value, Secret: v.Secret} }),
		Rename:    mapSlice(in.Rename, func(r node.Rename) *v1.Rename { return &v1.Rename{Pattern: r.Pattern, Target: r.Target} }),
	}
}

// what names a kind of source in messages.
func what(kind source.Kind) string {
	switch kind {
	case source.Nodes:
		return "自建节点"
	case source.Script:
		return "脚本"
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
func (s *Server) sourceMessage(src *library.Source, users map[string]store.InUse) *v1.Source {
	st, _, _ := s.library.Nodes(src)
	return &v1.Source{Id: src.ID, Rev: src.Rev, Spec: sourceSpecMessage(src.Spec), State: stateMessage(st),
		Users: users[src.ID].Profiles, Shares: users[src.ID].Shares, Created: src.Created, Updated: src.Updated}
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

// outside tells whether something has to come from outside of private networks.
// What an agent names does, until someone names another address in the panel.
func outside(ctx context.Context, address, old string, was bool) bool {
	if address == old {
		return was
	}
	return agent.Asks(ctx)
}

// hostHeader is the server a source asks for with a header, "" for the one in
// its address.
func hostHeader(spec source.Spec) string {
	for name, values := range spec.Header {
		if strings.EqualFold(name, "Host") {
			return strings.Join(values, " ")
		}
	}
	return ""
}

// whence tells apart where sources get their nodes from: an address, where a
// proxy goes by the Host header, or a script.
func whence(spec source.Spec) string {
	if spec.Kind == source.Script {
		return spec.Script
	}
	return spec.URL + " " + hostHeader(spec)
}

// guard keeps the download of a source out of private networks as far as an
// agent has a say in it. was is what there was before.
func guard(ctx context.Context, spec *source.Spec, was source.Spec) error {
	if spec.Kind != was.Kind {
		was = source.Spec{}
	}
	// An agent is not told the link of a source, nor most of its headers. Whoever
	// it names as the host would get them.
	if host := hostHeader(*spec); agent.Asks(ctx) && was.URL != "" && host != "" && host != hostHeader(was) {
		return badRequest("请求头 Host 决定订阅链接的接收方，请用户在面板中设置")
	}
	from, before := whence(*spec), whence(was)
	spec.Outside = outside(ctx, from, before, was.Outside)
	if agent.Asks(ctx) && !maps.Equal(spec.Env(), was.Env()) {
		// The script may find an address in them.
		spec.Outside = true
	}
	spec.ProxyOutside = spec.Proxy != "" && outside(ctx, spec.Proxy, was.Proxy, was.ProxyOutside)
	// Links and headers are as good as passwords, and without TLS any proxy reads
	// them.
	if agent.Asks(ctx) && spec.ProxyOutside && (from != before || spec.Proxy != was.Proxy) && strings.HasPrefix(strings.ToLower(spec.URL), "http:") {
		return badRequest("下载 http:// 链接时，代理可读取其中的内容。请改用 https:// 链接，或请用户在面板中设置代理")
	}
	return nil
}

// addSource adds a source to the library, or to a plan. key is the one it gets
// if it has none and this can be one.
func (s *Server) addSource(ctx context.Context, to *library.Library, spec source.Spec, key string) (*library.Source, error) {
	if err := guard(ctx, &spec, source.Spec{}); err != nil {
		return nil, err
	}
	src, err := to.Sources.Add(spec, key)
	if err == nil && to == s.library {
		slog.Info("已添加"+what(spec.Kind), logSource(src)...)
	}
	return src, err
}

func (s *Server) CreateSource(ctx context.Context, req *v1.CreateSourceRequest) (*v1.CreateSourceResponse, error) {
	spec, err := sourceSpec(req.Spec)
	if err != nil {
		return nil, err
	}
	if req.ValidateOnly {
		if err := guard(ctx, &spec, source.Spec{}); err != nil {
			return nil, err
		}
		spec, err := s.library.Sources.Try(ctx, "", 0, spec)
		return &v1.CreateSourceResponse{Source: &v1.Source{Spec: sourceSpecMessage(spec)}}, err
	}
	src, err := s.addSource(ctx, s.library, spec, "")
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
	if (spec.Kind == source.Nodes) != (old.Spec.Kind == source.Nodes) {
		return nil, badRequest("自建节点与订阅、脚本不能互相转换")
	}
	if err := guard(ctx, &spec, old.Spec); err != nil {
		return nil, err
	}
	if req.ValidateOnly {
		spec, err := s.library.Sources.Try(ctx, old.ID, req.Rev, spec)
		return &v1.UpdateSourceResponse{Source: &v1.Source{Spec: sourceSpecMessage(spec)}}, err
	}
	src, err := s.library.Sources.Update(ctx, old.ID, req.Rev, spec)
	if err != nil {
		return nil, err
	}
	attrs, did := logSource(src), "已修改"
	if old.Spec.Name != src.Spec.Name {
		attrs = append(attrs, "was", old.Spec.Name)
	}
	if old.Spec.Key != src.Spec.Key {
		attrs = append(attrs, "key", src.Spec.Key, "key_was", old.Spec.Key)
	}
	if old.Spec.Disabled != spec.Disabled {
		did = map[bool]string{true: "已停用", false: "已启用"}[spec.Disabled]
	}
	slog.Info(did+what(spec.Kind), attrs...)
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

func (s *Server) ReorderSources(_ context.Context, req *v1.ReorderSourcesRequest) (*v1.ReorderSourcesResponse, error) {
	return &v1.ReorderSourcesResponse{}, s.library.Sources.Reorder(req.Ids)
}

// RefreshSource downloads a subscription, or runs a script, now.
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
	library.Off:     v1.SourceStatus_SOURCE_STATUS_DISABLED,
	library.Untried: v1.SourceStatus_SOURCE_STATUS_UNTRIED,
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
	node.Disabled:    v1.DropReason_DROP_REASON_DISABLED,
}

func nodeMessage(n node.Summary) *v1.Node {
	return &v1.Node{Name: n.Name, Type: n.Type, Server: n.Server, Port: int32(n.Port), Dialer: n.Dialer, Udp: n.UDP}
}

func previewNodes(outcomes []node.Outcome) []*v1.PreviewNode {
	return mapSlice(outcomes, func(o node.Outcome) *v1.PreviewNode {
		item := o.Node
		if o.Dropped != "" {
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

func runMessage(run *upstream.Run) *v1.ScriptRun {
	if run == nil {
		return nil
	}
	out := &v1.ScriptRun{Console: run.Console, Variables: run.Variables, Requests: mapSlice(run.Requests, func(x upstream.Exchange) *v1.ScriptRequest {
		return &v1.ScriptRequest{Method: x.Method, Url: x.URL, Status: int32(x.Status), Error: x.Error}
	})}
	if bad := (*download.ScriptError)(nil); errors.As(run.Err, &bad) {
		out.Error, out.Line = bad.Text, int32(bad.Line)
		out.Temporary = errors.As(run.Err, new(*download.Junk))
	}
	return out
}

// previewed is a spec that is not saved yet, for the source with an ID or, for
// "", for a new one.
func (s *Server) previewed(ctx context.Context, id string, in *v1.SourceSpec) (source.Spec, error) {
	spec, err := sourceSpec(in)
	if err != nil {
		return spec, err
	}
	var was source.Spec
	if old, err := s.library.Sources.Get(id); err == nil {
		was = old.Spec
	}
	return spec, guard(ctx, &spec, was)
}

func (s *Server) PreviewSource(ctx context.Context, req *v1.PreviewSourceRequest) (*v1.PreviewSourceResponse, error) {
	spec, err := s.previewed(ctx, req.Id, req.Spec)
	if err != nil {
		return nil, err
	}
	if err := spec.Processing.Check(); err != nil {
		return nil, library.Invalid{Err: err}
	}
	if req.Run {
		if spec.Script == "" {
			return nil, library.Invalid{Err: source.ErrNoScript}
		}
		s.library.Run(req.Id, spec)
	}
	st, outcomes, skipped := s.library.PreviewNodes(req.Id, spec)
	nodes := previewNodes(outcomes)
	personal := strings.Split(node.Personal, "|")
	for i, o := range outcomes {
		if n := nodes[i]; o.Dropped == "" && !slices.Contains(personal, n.Node.Type) {
			_, linked := node.Link(o.Node)
			n.MihomoOnly = !linked
		}
	}
	return &v1.PreviewSourceResponse{State: stateMessage(st), Title: st.Title, Nodes: nodes, Skipped: mapSlice(skipped, skippedMessage),
		Script: runMessage(st.Run)}, nil
}

// maxContent is how much of a download there is to look at. Nobody reads more.
const maxContent = 1 << 20

func (s *Server) GetSourceContent(ctx context.Context, req *v1.GetSourceContentRequest) (*v1.GetSourceContentResponse, error) {
	spec, err := s.previewed(ctx, req.Id, req.Spec)
	if err != nil {
		return nil, err
	}
	body, cut := s.library.Downloaded(req.Id, spec, int(req.Request))
	if len(body) > maxContent {
		body, cut = body[:maxContent], true
	}
	return &v1.GetSourceContentResponse{Text: strings.ToValidUTF8(string(body), "\ufffd"), Cut: cut}, nil
}
