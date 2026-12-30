package server

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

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

// levels say how bad it is that something is not there.
type levels struct {
	// pending is for what is on its way. Nothing is said of it for "".
	pending string
	// database is for a Geo database Mio has no copy of.
	database string
}

var (
	// editing is for someone at work on a config: what is on its way soon
	// comes.
	editing = levels{database: "warning"}
	// publishing is for someone who is done, and has waited.
	publishing = levels{pending: "error", database: "warning"}
	// using is for the devices, which are waiting for it.
	using = levels{database: "error"}
)

// assessment is what comes of a config.
type assessment struct {
	config *profile.Config
	supply *library.Supply
	placed *profile.Placed
	// found is what is wrong with it, in the order of the lines.
	found []profile.Diagnostic
}

// assess puts the nodes of a config in place and finds what is wrong with it.
// It waits for what Mio has never downloaded for as long as ctx lasts.
func (s *Server) assess(ctx context.Context, lib *library.Library, c *profile.Config, level levels) assessment {
	supply := lib.Supply(ctx, c)
	a := assessment{config: c, supply: supply, placed: supply.Place()}
	a.found = append(a.placed.Check(supply.Sources), supply.Check(level.pending, level.database)...)
	slices.SortStableFunc(a.found, func(a, b profile.Diagnostic) int { return cmp.Compare(a.Line, b.Line) })
	// What is missing is among what was found, unless it is on its way.
	if level == editing || supply.Err() != nil || profile.Errors(a.found) > 0 {
		return a
	}
	// There should be a file of a config without errors. Nobody has to find out
	// on a device that there is none.
	if _, err := s.written(lib, c, asConfig); err != nil {
		a.found = append(a.found, profile.Diagnostic{Level: "error", Message: "无法生成配置：" + err.Error()})
	}
	return a
}

func (s *Server) Inspect(ctx context.Context, req *v1.InspectRequest) (*v1.InspectResponse, error) {
	c, err := profile.Parse([]byte(req.Text))
	if err != nil {
		return &v1.InspectResponse{Inspection: unreadable(err)}, nil
	}
	out, lib := &v1.InspectResponse{}, s.library
	if req.Adopt != nil {
		if out.Adopted, lib, err = s.planned(ctx, adoption{text: req.Text, name: *req.Adopt, move: profile.Adopt}); err != nil {
			return nil, err
		}
		if c, err = profile.Parse([]byte(out.Adopted.Text)); err != nil {
			return nil, err
		}
	}
	ctx, cancel := s.patiently(ctx)
	defer cancel()
	level := publishing
	if !req.Wait {
		ctx, level = library.AtHand, editing
	}
	out.Inspection = inspection(s.assess(ctx, lib, c, level), req.PreviewProvider)
	return out, nil
}

// unreadable says why there is no config in a text.
func unreadable(err error) *v1.Inspection {
	d := profile.Diagnostic{Level: "error", Message: err.Error()}
	if e, ok := errors.AsType[*tree.SyntaxError](err); ok {
		d.Line, d.Message = e.Line, e.Message
	}
	return &v1.Inspection{Error: diagnosticMessage(d)}
}

// inspection explains a config. For one provider, it compares the nodes with
// those in the library.
func inspection(a assessment, provider string) *v1.Inspection {
	ins := &v1.Inspection{
		Diagnostics: mapSlice(a.found, diagnosticMessage),
		Providers:   mapValues(a.supply.Providers, stateMessage),
		RuleSets:    mapValues(a.supply.RuleSets, stateMessage),
		Groups: mapValues(a.placed.Members, func(group profile.GroupMembers) *v1.GroupMembers {
			return &v1.GroupMembers{Members: group.Members, Fallback: group.Fallback, Pending: group.Pending, Through: group.Through}
		}),
		Preview: previewNodes(a.supply.Compare(provider)),
	}
	for i, p := range a.config.Proxies {
		n := nodeMessage(node.Describe(p.Spec))
		n.Index = int32(i)
		if node.Off(p.Spec) {
			ins.Off = append(ins.Off, &v1.OffNode{Node: n, Dropped: v1.DropReason_DROP_REASON_DISABLED})
		} else {
			ins.Nodes = append(ins.Nodes, n)
		}
	}
	placed := func(n profile.ProviderNode, provider string) *v1.Node {
		d, from := nodeMessage(n.Summary), a.supply.Origins[provider][n.At]
		d.Provider, d.Index = provider, int32(from.At)
		if n.As != n.Name {
			d.Name, d.Original = n.As, n.Name
		}
		if from.Name != d.Name {
			d.Given = from.Name
		}
		return d
	}
	for _, p := range a.config.ProxyProviders {
		for _, n := range a.placed.Off[p.Key] {
			from := a.supply.Origins[p.Key][n.At]
			ins.Off = append(ins.Off, &v1.OffNode{Node: placed(n, p.Key), Dropped: dropReasons[from.Dropped], InLibrary: from.InLibrary})
		}
		for i, n := range a.placed.Nodes[p.Key] {
			ins.Nodes = append(ins.Nodes, placed(n, p.Key))
			// The nodes that are kept come first there, in the same order.
			if p.Key == provider && n.As != n.Name {
				row := ins.Preview[i].Node
				row.Name, row.Original = n.As, cmp.Or(row.Original, n.Name)
			}
		}
	}
	return ins
}

func ruleMatchMessage(m profile.RuleMatch) *v1.RuleMatch {
	return &v1.RuleMatch{List: m.List, Index: int32(m.Index), Line: int32(m.Line), Group: m.Group, Rule: m.Rule, Outbound: m.Outbound,
		Detail: m.Detail, Reason: m.Reason}
}

func (s *Server) Resolve(_ context.Context, req *v1.ResolveRequest) (*v1.ResolveResponse, error) {
	c, err := profile.Parse([]byte(req.Text))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	host, ip, port, err := profile.ParseDestination(req.Destination)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	network := cmp.Or(req.Network, v1.Network_NETWORK_TCP)
	name, ok := map[v1.Network]string{v1.Network_NETWORK_TCP: "tcp", v1.Network_NETWORK_UDP: "udp"}[network]
	if !ok {
		return nil, badRequest("network 应为 tcp 或 udp")
	}
	supply := s.library.Supply(library.AtHand, c)
	r := supply.Place().Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: name}, supply.Sources)
	out := &v1.ResolveResponse{Host: r.Host, Addresses: mapSlice(r.Addresses, netip.Addr.String), Port: int32(port), Network: network,
		Way: r.Way, Unknown: mapSlice(r.Unknown, ruleMatchMessage), Skipped: mapSlice(r.Skipped, ruleMatchMessage), Mode: r.Mode}
	if r.Host != host {
		out.Asked = host
	}
	if r.Match != nil {
		out.Match = ruleMatchMessage(*r.Match)
	}
	return out, nil
}

func (s *Server) ConvertRules(_ context.Context, req *v1.ConvertRulesRequest) (*v1.ConvertRulesResponse, error) {
	if len(req.Text) > maxDraftBytes {
		return nil, badRequest("内容超过 8 MB")
	}
	parts, skipped := profile.ReadRules(req.Text)
	return &v1.ConvertRulesResponse{Parts: mapSlice(parts, func(p profile.CopiedRules) *v1.ConvertedRules {
		return &v1.ConvertedRules{Group: p.Group, Note: p.Note, Disabled: p.Disabled, Rules: mapSlice(p.Rules, func(r profile.CopiedRule) *v1.ConvertedRule {
			return &v1.ConvertedRule{Type: r.Type, Value: r.Value, Options: r.Options, Outbound: r.Outbound, Builtin: r.Builtin, Note: r.Note, Disabled: r.Disabled}
		})}
	}), Skipped: skippedRules(skipped, func(string) bool { return true })}, nil
}

func (s *Server) ConvertNodes(_ context.Context, req *v1.ConvertNodesRequest) (*v1.ConvertNodesResponse, error) {
	parsed, err := node.ParsePasted(req.Text)
	if err != nil {
		return nil, badRequest(err.Error())
	}
	out := make([]*v1.ConvertedProxy, 0, len(parsed.Nodes))
	for _, n := range parsed.Nodes {
		text, err := node.Text(n)
		if err != nil {
			continue
		}
		d := node.Describe(n)
		out = append(out, &v1.ConvertedProxy{Yaml: text, Name: d.Name, Type: d.Type, Server: d.Server, Port: int32(d.Port)})
	}
	return &v1.ConvertNodesResponse{Format: parsed.Format.Label(), Proxies: out, Skipped: mapSlice(parsed.Skipped, skippedMessage)}, nil
}
