package server

import (
	"context"
	"errors"
	"strings"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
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
	for _, p := range reply.Profiles {
		if key.ProfileID != "" && key.ProfileID != p.Id {
			continue
		}
		out.Profiles = append(out.Profiles, agentProfile{p.Id, p.Name, p.DraftRev, p.Dirty, p.Published.GetNumber(), p.Updated})
	}
	return out, nil
}

type agentTarget struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type agentTargets struct {
	Targets []agentTarget `json:"targets"`
}

func (t agentTools) listTargets(ctx context.Context, _ auth.MCPKey, _ struct{}) (agentTargets, error) {
	reply, err := t.config.ListTargets(ctx, &v1.ListTargetsRequest{})
	if err != nil {
		return agentTargets{}, err
	}
	return agentTargets{Targets: mapSlice(reply.Targets, func(item *v1.Target) agentTarget { return agentTarget{item.Id, item.Name} })}, nil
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
	if in.Version == p.Info.Published.GetNumber() {
		return agentConfig{YAML: p.PublishedBody, Version: in.Version}, nil
	}
	// Look up the local version number in this profile. Never accept an
	// absolute version row ID from a caller.
	versions, err := t.profiles.ListVersions(ctx, &v1.ListVersionsRequest{ProfileId: in.ProfileID})
	if err != nil {
		return agentConfig{}, err
	}
	for _, info := range versions.Versions {
		if info.Number != in.Version {
			continue
		}
		v, err := t.profiles.GetVersion(ctx, &v1.GetVersionRequest{Id: info.Id})
		if err != nil {
			return agentConfig{}, err
		}
		if v.Profile != in.ProfileID {
			return agentConfig{}, errProfileDenied
		}
		return agentConfig{YAML: v.Body, Version: in.Version}, nil
	}
	return agentConfig{}, errors.New("没有找到指定的发布版本")
}

type resolveArg struct {
	selectionArg
	Target  string `json:"target" jsonschema:"要测试的域名、网址或 IP 地址"`
	Network string `json:"network,omitempty" jsonschema:"tcp 或 udp，默认为 tcp"`
}

type agentDecision struct {
	Matched    bool   `json:"matched"`
	Policy     string `json:"policy,omitempty"`
	RuleNumber int32  `json:"rule_number,omitempty"`
	Undecided  int    `json:"undecided"`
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
	res, err := t.config.Resolve(ctx, &v1.ResolveRequest{Text: text, Target: in.Target, Network: network})
	if err != nil {
		if key.Access == auth.MCPInspect {
			return agentDecision{}, errors.New("无法测试分流，请检查目标地址或配置")
		}
		return agentDecision{}, err
	}
	out := agentDecision{Undecided: len(res.Unknown)}
	if res.Match != nil {
		out.Matched = true
		out.Policy = res.Match.Target
		out.RuleNumber = res.Match.Index + 1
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
	Name   string `json:"name"`
	Type   string `json:"type"`
	Source string `json:"source"`
}
type agentNodes struct {
	Total int         `json:"total"`
	Nodes []agentNode `json:"nodes"`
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
	reply, err := t.config.Inspect(ctx, &v1.InspectRequest{Text: text})
	if err != nil {
		return agentNodes{}, err
	}
	if reply.Inspection.Error != "" {
		return agentNodes{}, errors.New(reply.Inspection.Error)
	}
	query := strings.ToLower(strings.TrimSpace(in.Query))
	out := agentNodes{Nodes: []agentNode{}}
	for _, n := range reply.Inspection.Nodes {
		if !strings.Contains(strings.ToLower(n.Name), query) {
			continue
		}
		if out.Total >= in.Offset && len(out.Nodes) < in.Limit {
			out.Nodes = append(out.Nodes, agentNode{n.Name, n.Type, n.Source})
		}
		out.Total++
	}
	return out, nil
}
