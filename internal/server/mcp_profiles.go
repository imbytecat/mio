package server

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect/v2"

	"github.com/imbytecat/mio/docs"
	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// The public MCP shapes deliberately omit device tokens, raw subscription
// URLs and node credentials. Returning a generated panel message wholesale
// would expose any sensitive fields added to it in the future.
type agentProfile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Revision    int64  `json:"revision"`
	Unpublished bool   `json:"unpublished_changes"`
	Published   int32  `json:"published_version"`
	Errors      int    `json:"published_errors"`
	Warnings    int    `json:"published_warnings"`
	Updated     int64  `json:"updated_at"`
}

type agentProfiles struct {
	Profiles []agentProfile `json:"profiles"`
}

func (t agentTools) listProfiles(ctx context.Context, key auth.MCPKey, _ struct{}) (agentProfiles, error) {
	out := agentProfiles{Profiles: []agentProfile{}}
	reply, err := t.profiles.ListProfiles(ctx, &v1.ListProfilesRequest{})
	if err != nil {
		return out, err
	}
	found, err := t.profiles.ListProblems(ctx, &v1.ListProblemsRequest{ProfileId: key.ProfileID})
	if err != nil {
		return out, err
	}
	problems := map[string][]*v1.Diagnostic{}
	for _, p := range found.Profiles {
		problems[p.ProfileId] = p.Problems
	}
	for _, p := range reply.Profiles {
		if key.ProfileID != "" && key.ProfileID != p.Id {
			continue
		}
		item := agentProfile{ID: p.Id, Name: p.Name, Revision: p.DraftRev, Unpublished: p.Dirty, Published: p.Published.GetNumber(), Updated: p.Updated}
		for _, d := range problems[p.Id] {
			if d.Level == v1.Severity_SEVERITY_ERROR {
				item.Errors++
			} else {
				item.Warnings++
			}
		}
		out.Profiles = append(out.Profiles, item)
	}
	return out, nil
}

type agentGuide struct {
	Markdown string `json:"markdown"`
}

func (t agentTools) guide(context.Context, auth.MCPKey, struct{}) (agentGuide, error) {
	return agentGuide{docs.Config}, nil
}

// agentSetting is a setting of one client, by its place in the profile's
// section for the client.
type agentSetting struct {
	Path    []string `json:"path"`
	Label   string   `json:"label"`
	Hint    string   `json:"hint,omitempty"`
	Kind    string   `json:"kind"`
	Default string   `json:"default,omitempty"`
	Values  []string `json:"values,omitempty"`
	Groups  []string `json:"group_types_or_strategies,omitempty"`
}
type agentTarget struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Requires      string         `json:"requires,omitempty"`
	Settings      []agentSetting `json:"settings"`
	GroupSettings []agentSetting `json:"group_settings"`
}
type agentTargets struct {
	Targets []agentTarget `json:"targets"`
}

func (t agentTools) listTargets(ctx context.Context, _ auth.MCPKey, _ struct{}) (agentTargets, error) {
	reply, err := t.config.ListTargets(ctx, &v1.ListTargetsRequest{})
	if err != nil {
		return agentTargets{}, err
	}
	setting := func(set *v1.Setting) agentSetting {
		kind, _ := enumKey(settingKinds, set.Kind)
		return agentSetting{set.Path, set.Label, set.Hint, kind, set.Default, mapSlice(set.Options, (*v1.SettingOption).GetValue), set.Groups}
	}
	return agentTargets{Targets: mapSlice(reply.Targets, func(item *v1.Target) agentTarget {
		out := agentTarget{ID: item.Id, Name: item.Name, Requires: item.Requires, Settings: []agentSetting{}, GroupSettings: mapSlice(item.GroupSettings, setting)}
		for _, g := range item.Settings {
			out.Settings = append(out.Settings, mapSlice(g.Settings, setting)...)
		}
		return out
	})}, nil
}

type profileArg struct {
	ProfileID string `json:"profile_id" jsonschema:"mio_list_profiles 返回的配置 ID"`
}
type selectionArg struct {
	profileArg
	Published bool `json:"published,omitempty" jsonschema:"设为 true 可使用最新发布版本，默认使用草稿"`
}

var errProfileDenied = errors.New("没有访问该配置的权限")

// All tools addressing a profile must resolve it here before using its
// content or revision. Ignore any profile identifier from the YAML itself.
func (t agentTools) profile(ctx context.Context, key auth.MCPKey, id string) (*v1.Profile, error) {
	if id == "" || key.ProfileID != "" && key.ProfileID != id {
		return nil, errProfileDenied
	}
	reply, err := t.profiles.GetProfile(ctx, &v1.GetProfileRequest{Id: id})
	if err != nil {
		return nil, err
	}
	return reply.Profile, nil
}

func (t agentTools) selected(ctx context.Context, key auth.MCPKey, in selectionArg) (*v1.Profile, string, error) {
	p, err := t.profile(ctx, key, in.ProfileID)
	if err != nil {
		return nil, "", err
	}
	if in.Published {
		if p.Info.Published == nil {
			return nil, "", errors.New("配置尚未发布")
		}
		return p, p.PublishedBody, nil
	}
	return p, p.Draft, nil
}

type versionSummary struct {
	Number  int32  `json:"number"`
	Created int64  `json:"created_at"`
	Size    int64  `json:"bytes"`
	Note    string `json:"note,omitempty"`
}

type agentVersions struct {
	Versions []versionSummary `json:"versions"`
}

func (t agentTools) listVersions(ctx context.Context, key auth.MCPKey, in profileArg) (agentVersions, error) {
	if _, err := t.profile(ctx, key, in.ProfileID); err != nil {
		return agentVersions{}, err
	}
	reply, err := t.profiles.ListVersions(ctx, &v1.ListVersionsRequest{ProfileId: in.ProfileID})
	if err != nil {
		return agentVersions{}, err
	}
	return agentVersions{Versions: mapSlice(reply.Versions, func(v *v1.VersionInfo) versionSummary {
		out := versionSummary{Number: v.Number, Created: v.Created, Size: v.Size}
		if key.Access >= auth.MCPRead {
			out.Note = v.Note
		}
		return out
	})}, nil
}

type getConfigArg struct {
	profileArg
	Version int32 `json:"version,omitempty" jsonschema:"读取此配置的发布版本号，省略或填 0 读取草稿"`
}
type agentConfig struct {
	YAML     string `json:"yaml"`
	Revision int64  `json:"revision,omitempty"`
	Version  int32  `json:"version,omitempty"`
}

func (t agentTools) getConfig(ctx context.Context, key auth.MCPKey, in getConfigArg) (agentConfig, error) {
	p, err := t.profile(ctx, key, in.ProfileID)
	if err != nil {
		return agentConfig{}, err
	}
	if in.Version == 0 {
		return agentConfig{YAML: p.Draft, Revision: p.Info.DraftRev}, nil
	}
	v, err := t.profiles.GetVersion(ctx, &v1.GetVersionRequest{ProfileId: in.ProfileID, Number: in.Version})
	if connect.CodeOf(err) == connect.CodeNotFound {
		return agentConfig{}, errors.New("没有找到指定的发布版本")
	}
	return agentConfig{YAML: v.GetBody(), Version: in.Version}, err
}

type resolveArg struct {
	selectionArg
	Destination string `json:"destination" jsonschema:"要测试的域名、网址或 IP 地址"`
	Network     string `json:"network,omitempty" jsonschema:"tcp 或 udp，默认为 tcp"`
}

type agentDecision struct {
	Matched  bool   `json:"matched"`
	Outbound string `json:"outbound,omitempty"`
	// Path is where that leads, by way of the members groups use by default.
	Path       []string `json:"path,omitempty"`
	RuleNumber int32    `json:"rule_number,omitempty"`
	Line       int32    `json:"line,omitempty"`
	Rule       string   `json:"rule,omitempty"`
	Group      string   `json:"group,omitempty"`
	// Entry is what in a rule set or Geo database matched.
	Entry string `json:"matched_entry,omitempty"`
	// Undecided counts the rules before the match that only a device can
	// decide. They may match first there.
	Undecided      int            `json:"undecided"`
	UndecidedRules []agentWaiting `json:"undecided_rules,omitempty"`
	// Skipped are the rules before the match that fit as well, but lead where
	// the connection does not go.
	SkippedRules []agentWaiting `json:"skipped_rules,omitempty"`
	// Host and Addresses are what the rules see because of the config's hosts.
	Host      string   `json:"host,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
	// Mode is that of a config that does not go by rules.
	Mode string `json:"mode,omitempty"`
	// OtherRules are the clients whose sections have rules of their own.
	OtherRules []string `json:"clients_with_own_rules,omitempty"`
}
type agentWaiting struct {
	Line   int32  `json:"line"`
	Rule   string `json:"rule"`
	Reason string `json:"reason"`
}

func (t agentTools) resolve(ctx context.Context, key auth.MCPKey, in resolveArg) (agentDecision, error) {
	_, text, err := t.selected(ctx, key, in.selectionArg)
	if err != nil {
		return agentDecision{}, err
	}
	network := v1.Network_NETWORK_TCP
	switch strings.ToLower(in.Network) {
	case "udp":
		network = v1.Network_NETWORK_UDP
	case "", "tcp":
	default:
		return agentDecision{}, errors.New("网络类型仅支持 tcp 或 udp")
	}
	res, err := t.config.Resolve(ctx, &v1.ResolveRequest{Text: text, Destination: in.Destination, Network: network})
	if err != nil {
		if key.Access == auth.MCPInspect {
			return agentDecision{}, errors.New("无法测试分流，请检查要测试的地址或配置")
		}
		return agentDecision{}, err
	}
	out := agentDecision{Undecided: len(res.Unknown), Mode: res.Mode, OtherRules: res.Clients}
	if res.Match != nil {
		out.Matched = true
		out.Outbound = res.Match.Outbound
		out.RuleNumber = res.Match.Index + 1
		out.Line = res.Match.Line
	}
	// Rules are part of the draft.
	if key.Access >= auth.MCPRead {
		out.Rule, out.Group, out.Entry, out.Path = res.Match.GetRule(), res.Match.GetGroup(), res.Match.GetDetail(), res.Way
		first := func(list []*v1.RuleMatch) []agentWaiting {
			return mapSlice(list[:min(len(list), 20)], func(r *v1.RuleMatch) agentWaiting { return agentWaiting{r.Line, r.Rule, r.Reason} })
		}
		out.UndecidedRules, out.SkippedRules = first(res.Unknown), first(res.Skipped)
		if res.Asked != "" {
			out.Host = res.Host
		}
		if res.Host != "" {
			out.Addresses = res.Addresses
		}
	}
	return out, nil
}

type listNodesArg struct {
	selectionArg
	Query  string `json:"query,omitempty" jsonschema:"按节点名称查询"`
	Offset int    `json:"offset,omitempty" jsonschema:"跳过匹配项数，默认 0"`
	Limit  int    `json:"limit,omitempty" jsonschema:"最多返回 100 项，默认 50"`
}
type agentNode struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Provider string `json:"provider"`
}
type agentNodes struct {
	Total int         `json:"total"`
	Nodes []agentNode `json:"nodes"`
	// Missing says of which providers there are none, and why.
	Missing []string `json:"missing,omitempty"`
}

func (t agentTools) listNodes(ctx context.Context, key auth.MCPKey, in listNodesArg) (agentNodes, error) {
	_, text, err := t.selected(ctx, key, in.selectionArg)
	if err != nil {
		return agentNodes{}, err
	}
	if in.Offset < 0 || in.Limit < 0 || in.Limit > 100 {
		return agentNodes{}, errors.New("分页参数无效")
	}
	if in.Limit == 0 {
		in.Limit = 50
	}
	reply, err := t.config.Inspect(ctx, &v1.InspectRequest{Text: text, Wait: true})
	if err != nil {
		return agentNodes{}, err
	}
	if e := reply.Inspection.Error; e != nil {
		return agentNodes{}, &tree.SyntaxError{Line: int(e.Line), Message: e.Message}
	}
	query := strings.ToLower(strings.TrimSpace(in.Query))
	out := agentNodes{Nodes: []agentNode{}}
	for _, n := range reply.Inspection.Nodes {
		if !strings.Contains(strings.ToLower(n.Name), query) {
			continue
		}
		if out.Total >= in.Offset && len(out.Nodes) < in.Limit {
			out.Nodes = append(out.Nodes, agentNode{n.Name, n.Type, n.Provider})
		}
		out.Total++
	}
	for _, d := range reply.Inspection.Diagnostics {
		if (d.Code == profile.Unavailable || d.Code == profile.MissingSource) && strings.HasPrefix(placeOf(d.Path), "proxy-providers.") {
			out.Missing = append(out.Missing, d.Message)
		}
	}
	return out, nil
}
