package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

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

func (s *Server) sourceRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/sources", s.admin(func(http.ResponseWriter, *http.Request) (any, error) {
		return s.sourceViews()
	}))
	api.HandleFunc("POST /api/sources", s.admin(withBody(s.createSource)))
	api.HandleFunc("POST /api/sources/order", s.admin(withBody(func(_ *http.Request, b struct{ IDs []string }) (any, error) {
		return nil, s.store.ReorderEntries(store.Sources, b.IDs)
	})))
	api.HandleFunc("PUT /api/sources/{id}", s.admin(withBody(s.updateSource)))
	api.HandleFunc("DELETE /api/sources/{id}", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.deleteSource(r.PathValue("id"))
	}))
	api.HandleFunc("POST /api/sources/{id}/refresh", s.admin(s.refreshSource))
	api.HandleFunc("POST /api/preview/source", s.admin(withBody(s.previewSource)))
	api.HandleFunc("GET /api/regions", s.admin(func(http.ResponseWriter, *http.Request) (any, error) {
		return regions{node.Regions, node.Notices}, nil
	}))
}

// regions is what the panel offers to pick nodes by: the regions Mio
// recognizes and the notices subscriptions put among nodes.
type regions struct {
	Regions []node.Region `json:"regions"`
	Notices string        `json:"notices"`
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

// sourceView is a source as the panel lists it.
type sourceView struct {
	*source.Source
	State SourceState `json:"state"`
	// Users names the profiles that use the source, in their draft or
	// published version.
	Users []string `json:"users"`
}

func (s *Server) sourceView(src *source.Source) (sourceView, error) {
	st, _ := s.sourceOutcomes(src.Spec)
	users, err := s.store.ProfilesMentioning(source.Ref(src.ID))
	if err != nil {
		return sourceView{}, err
	}
	return sourceView{Source: src, State: st, Users: users}, nil
}

func (s *Server) sourceViews() ([]sourceView, error) {
	list, err := s.librarySources()
	if err != nil {
		return nil, err
	}
	out := make([]sourceView, 0, len(list))
	for _, src := range list {
		v, err := s.sourceView(src)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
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

func (s *Server) createSource(_ *http.Request, spec source.Spec) (any, error) {
	spec.Clean()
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
	return s.sourceView(src)
}

func (s *Server) updateSource(r *http.Request, spec source.Spec) (any, error) {
	old, err := s.loadSource(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	spec.Clean()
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
	return s.sourceView(src)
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
		return apiError{http.StatusConflict, fmt.Sprintf("「%s」仍引用%s，请先从相关配置中移除", strings.Join(users, "」「"), this)}
	}
	if err := s.store.DeleteEntry(store.Sources, id); err != nil {
		return err
	}
	slog.Info("已删除"+what(src.Kind), logSource(src)...)
	return nil
}

// refreshSource downloads a subscription now.
func (s *Server) refreshSource(_ http.ResponseWriter, r *http.Request) (any, error) {
	src, err := s.loadSource(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if src.Kind == source.Subscription {
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		s.fetcher.Fetch(ctx, src.Spec.Request())
	}
	return s.sourceView(src)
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

// kept lists the nodes outcomes keep.
func kept(outcomes []node.Outcome) []node.Node {
	out := make([]node.Node, 0, len(outcomes))
	for _, o := range outcomes {
		if o.Node != nil {
			out = append(out, o.Node)
		}
	}
	return out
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
	return kept(outcomes), nil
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

// previewNode is one node of a source being edited.
type previewNode struct {
	Index int `json:"index"`
	node.Summary
	// Original is the name in the source, when the source renames it.
	Original string `json:"original,omitempty"`
	// Dropped says why the source leaves the node out, see node.Outcome.
	Dropped string `json:"dropped,omitempty"`
}

// previewNodes lists outcomes as the panel shows them; never nil.
func previewNodes(outcomes []node.Outcome) []previewNode {
	out := make([]previewNode, 0, len(outcomes))
	for _, o := range outcomes {
		n := previewNode{Index: o.Index, Dropped: o.Dropped}
		if o.Node != nil {
			n.Summary = node.Describe(o.Node, "")
		} else {
			n.Summary = node.Describe(o.Source, "")
		}
		if n.Name != o.Name {
			n.Original = o.Name
		}
		out = append(out, n)
	}
	return out
}

type sourcePreview struct {
	State SourceState   `json:"state"`
	Nodes []previewNode `json:"nodes"`
	// Skipped lists what a set written by hand has that is not a node.
	Skipped []node.Skipped `json:"skipped"`
}

// previewSource shows what a source being edited gives devices: the kept
// nodes under their final names, then the ones it leaves out. A
// subscription seen for the first time starts downloading.
func (s *Server) previewSource(_ *http.Request, b struct{ Spec source.Spec }) (any, error) {
	spec := b.Spec
	spec.Clean()
	out := sourcePreview{Skipped: []node.Skipped{}}
	if spec.Kind == source.Nodes {
		if r, err := spec.Local(); err == nil && r.Skipped != nil {
			out.Skipped = r.Skipped
		}
	}
	var outcomes []node.Outcome
	out.State, outcomes = s.sourceOutcomes(spec)
	out.Nodes = previewNodes(outcomes)
	return out, nil
}
