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
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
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
	// database is for a Geo database that a file cannot be written without. It
	// is no fault of the config that Mio cannot get one.
	database string
	// consequences says that there is no file for a client also when that
	// follows from something else that is wrong.
	consequences bool
}

var (
	// writing is for someone at work on a config: what is on its way soon
	// comes.
	writing = levels{database: "warning"}
	// publishing is for someone who is done, and has waited.
	publishing = levels{pending: "error", database: "warning"}
	// using is for the devices, which get nothing without one.
	using = levels{database: "error", consequences: true}
)

// assessment is what comes of a config.
type assessment struct {
	config *profile.Config
	supply *library.Supply
	placed *profile.Placed
	// found is what is wrong with it, in the order of the lines. Why a file
	// could not be written comes last.
	found []profile.Diagnostic
	// files are those that could, in the order of the targets.
	files []*v1.TargetReport
}

// assess puts the nodes of a config in place, finds what is wrong with it, and
// writes it for targets. It waits for what Mio has never downloaded for as long
// as ctx lasts.
func (s *Server) assess(ctx context.Context, c *profile.Config, level levels, targets []*target.Target) assessment {
	supply := s.library.Supply(ctx, c)
	placed := c.Place(supply.Nodes)
	a := assessment{config: c, supply: supply, placed: placed,
		found: slices.Concat(placed.Check(), supply.Check(level.pending), c.CheckSources(supply.Sources))}
	for _, t := range target.All {
		a.found = append(a.found, t.Check(c)...)
	}
	slices.SortStableFunc(a.found, func(a, b profile.Diagnostic) int { return cmp.Compare(a.Line, b.Line) })
	// What is missing is among what was found, unless it is on its way.
	if supply.Err() != nil {
		return a
	}
	for _, t := range targets {
		f, err := s.file(ctx, t, c)
		if err == nil {
			a.files = append(a.files, &v1.TargetReport{Target: t.ID, Notes: mapSlice(f.notes, noteMessage)})
			continue
		}
		if errors.As(err, new(unplanned)) {
			if profile.Errors(a.found) == 0 {
				a.found = append(a.found, profile.Diagnostic{Level: "error", Message: "无法生成配置：" + err.Error()})
			}
			break
		}
		d := profile.Diagnostic{Level: "error", Path: []any{t.ID}, Message: "无法生成 " + t.Name + " 配置：" + err.Error()}
		if missing, ok := errors.AsType[library.NoDatabase](err); ok {
			if missing.Status == library.Pending && level.pending == "" {
				continue
			}
			d.Level, d.Code = level.database, profile.Unavailable
		} else if !level.consequences && slices.ContainsFunc(a.found, func(d profile.Diagnostic) bool {
			return d.Level == "error" && d.Concerns(t.ID)
		}) {
			continue
		}
		a.found = append(a.found, d)
	}
	return a
}

// targetsOf are the targets a profile has to work for: those of its devices,
// and those it has settings for. Without any, the first stands for what may
// come.
func (s *Server) targetsOf(c *profile.Config, id string) ([]*target.Target, error) {
	devices, err := s.store.Devices(id)
	if err != nil {
		return nil, err
	}
	var out []*target.Target
	for _, t := range target.All {
		used := slices.ContainsFunc(devices, func(d store.Device) bool { return d.Target == t.ID })
		if used || c.Mentions(t.ID) {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		out = append(out, target.All[0])
	}
	return out, nil
}

func (s *Server) Inspect(ctx context.Context, req *v1.InspectRequest) (*v1.InspectResponse, error) {
	c, err := profile.Parse([]byte(req.Text))
	if err != nil {
		return &v1.InspectResponse{Inspection: unreadable(err)}, nil
	}
	var targets []*target.Target
	if req.ProfileId != "" {
		if targets, err = s.targetsOf(c, req.ProfileId); err != nil {
			return nil, err
		}
	}
	if req.Target != "" {
		t, err := targetFor(req.Target)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(targets, t) {
			targets = append(targets, t)
		}
	}
	ctx, cancel := s.patiently(ctx)
	defer cancel()
	level := publishing
	if !req.Wait {
		ctx, level = library.AtHand, writing
	}
	return &v1.InspectResponse{Inspection: inspection(s.assess(ctx, c, level, targets), req.PreviewProvider)}, nil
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
		Targets: a.files,
	}
	for _, p := range a.config.Proxies {
		ins.Nodes = append(ins.Nodes, nodeMessage(node.Describe(p.Spec)))
	}
	for _, p := range a.config.ProxyProviders {
		for i, n := range a.placed.Nodes[p.Name] {
			d := nodeMessage(n.Summary)
			if d.Provider = p.Name; n.As != n.Name {
				d.Name, d.Original = n.As, n.Name
			}
			ins.Nodes = append(ins.Nodes, d)
			// The nodes that are kept come first there, in the same order.
			if p.Name == provider && n.As != n.Name {
				row := ins.Preview[i].Node
				row.Name, row.Original = n.As, cmp.Or(row.Original, n.Name)
			}
		}
	}
	return ins
}

func ruleMatchMessage(m profile.RuleMatch) *v1.RuleMatch {
	return &v1.RuleMatch{Index: int32(m.Index), Line: int32(m.Line), Group: m.Group, Rule: m.Rule, Outbound: m.Outbound,
		Detail: m.Detail, Reason: m.Reason, Elsewhere: m.Elsewhere}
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
		return nil, badRequest("不支持的网络类型")
	}
	supply := s.library.Supply(library.AtHand, c)
	r := c.Place(supply.Nodes).Resolve(rule.Query{Host: host, IP: ip, Port: port, Network: name}, supply.Sources)
	out := &v1.ResolveResponse{Host: r.Host, Addresses: mapSlice(r.Addresses, netip.Addr.String), Port: int32(port), Network: network,
		Way: r.Way, Unknown: mapSlice(r.Unknown, ruleMatchMessage), Skipped: mapSlice(r.Skipped, ruleMatchMessage), Mode: r.Mode, Clients: r.Clients}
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
