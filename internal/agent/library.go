package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// The library is shared. A key for a single profile sees what that uses, and
// changes what no other does. What a published version uses reaches devices at
// once, so changing it takes a key that can publish.

// entry is something in the library. Where it is downloaded from stays out,
// as the link of a subscription is as good as a password.
type entry struct {
	// Ref is missing for what a dry run would add.
	Ref string `json:"ref,omitempty"`
	// ID is what configs call it. The Geo databases have none.
	ID     string `json:"id,omitempty"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Note   string `json:"note,omitempty"`
	Status string `json:"status"`
	// Refreshing says that it is being downloaded, Error why the last download
	// failed.
	Refreshing bool   `json:"refreshing,omitempty"`
	Error      string `json:"error,omitempty"`
	// Count is how many nodes, rules or categories there are, Skipped how many
	// lines are none, or none that can be used.
	Count   *int32 `json:"count,omitempty"`
	Skipped int32  `json:"skipped,omitempty"`
	Updated string `json:"updated_at"`
	// What a subscription says of itself.
	Used    int64  `json:"used_bytes,omitempty"`
	Total   int64  `json:"total_bytes,omitempty"`
	Expires string `json:"expires_at,omitempty"`
	// Users are the profiles that use it, and Shares are for others who get the
	// nodes of a source.
	Users  []string `json:"used_by,omitzero"`
	Shares []string `json:"shared_with,omitempty"`
}

func entryOf(ref, id, name, kind string, changed int64, st *v1.SourceState, users []string) entry {
	out := entry{Ref: ref, ID: id, Name: name, Kind: kind, Refreshing: st.Refreshing, Error: st.Error, Count: &st.Count, Skipped: st.Skipped,
		Updated: moment(changed), Users: users, Status: word(st.Status, "SOURCE_STATUS_")}
	if st.Status != v1.SourceStatus_SOURCE_STATUS_LOCAL {
		out.Updated = moment(st.Fetched)
	}
	if u := st.Usage; u != nil {
		out.Used, out.Total, out.Expires = u.Upload+u.Download, u.Total, moment(u.Expire)
	}
	return out
}

const (
	subscription = v1.SourceKind_SOURCE_KIND_SUBSCRIPTION
	scripted     = v1.SourceKind_SOURCE_KIND_SCRIPT
	ownNodes     = v1.SourceKind_SOURCE_KIND_NODES
	remoteSet    = v1.RuleSetKind_RULE_SET_KIND_REMOTE
	manualSet    = v1.RuleSetKind_RULE_SET_KIND_MANUAL
)

var sourceKinds = map[v1.SourceKind]source.Kind{subscription: source.Subscription, scripted: source.Script, ownNodes: source.Nodes}

func sourceEntry(src *v1.Source) entry {
	out := entryOf(refTo(src.Id, source.Ref), src.Spec.Key, src.Spec.Name, string(sourceKinds[src.Spec.Kind]), src.Updated, src.State, src.Users)
	out.Shares = src.Shares
	return out
}

func setEntry(set *v1.RuleSet) entry {
	kind := ruleset.Manual
	if set.Spec.Kind == remoteSet {
		kind = ruleset.Remote
	}
	out := entryOf(refTo(set.Id, ruleset.Ref), set.Spec.Key, set.Spec.Name, string(kind), set.Updated, set.State, set.Users)
	out.Note = set.Spec.Note
	return out
}

// refTo is the ref of an entry, "" for one that is not in the library.
func refTo(id string, ref func(id string) string) string {
	if id == "" {
		return ""
	}
	return ref(id)
}

// known are the entries a key may know of, each with the profiles among its
// users that it may know of.
func (t *tools) known(ctx context.Context, key auth.MCPKey) (sources []*v1.Source, sets []*v1.RuleSet, err error) {
	all, err := t.sources.ListSources(ctx, &v1.ListSourcesRequest{})
	if err != nil {
		return nil, nil, err
	}
	lists, err := t.sets.ListRuleSets(ctx, &v1.ListRuleSetsRequest{})
	if err != nil {
		return nil, nil, err
	}
	if !t.single {
		return all.Sources, lists.RuleSets, nil
	}
	own, err := t.find(ctx, key, "")
	if err != nil {
		return nil, nil, err
	}
	hidden := func(users []string) bool { return !slices.Contains(users, own.Name) }
	return slices.DeleteFunc(all.Sources, func(src *v1.Source) bool { return hidden(src.Users) }),
		slices.DeleteFunc(lists.RuleSets, func(set *v1.RuleSet) bool { return hidden(set.Users) }), nil
}

// told is an entry without the names of profiles and shares that a key cannot
// access.
func (t *tools) told(ctx context.Context, key auth.MCPKey, list ...entry) ([]entry, error) {
	profiles, err := t.visible(ctx, key)
	for i := range list {
		if !t.shares() {
			list[i].Shares = nil
		}
		list[i].Users = slices.DeleteFunc(slices.Clone(list[i].Users), func(name string) bool {
			return !slices.ContainsFunc(profiles, func(p *v1.ProfileInfo) bool { return p.Name == name })
		})
		if list[i].Users == nil {
			list[i].Users = []string{}
		}
	}
	return list, err
}

type library struct {
	Sources  []entry       `json:"sources"`
	RuleSets []entry       `json:"rule_sets"`
	Geo      []geoDatabase `json:"geo_databases"`
}

func (t *tools) listLibrary(ctx context.Context, key auth.MCPKey, _ struct{}) (library, error) {
	sources, sets, err := t.known(ctx, key)
	if err != nil {
		return library{}, err
	}
	out := library{Sources: mapSlice(sources, sourceEntry), RuleSets: mapSlice(sets, setEntry)}
	if out.Sources, err = t.told(ctx, key, out.Sources...); err != nil {
		return library{}, err
	}
	if out.RuleSets, err = t.told(ctx, key, out.RuleSets...); err != nil {
		return library{}, err
	}
	out.Geo, err = t.geoDatabases(ctx)
	return out, err
}

type listRegionsArg struct {
	Regions []string `json:"regions,omitempty" jsonschema:"仅列出这些地区，填写名称或两位字母代码，例如 香港 或 HK，省略时列出全部"`
}

// region is one that nodes are named after.
type region struct {
	Name   string `json:"name"`
	Code   string `json:"code"`
	Filter string `json:"filter"`
}

type regionList struct {
	Regions []region `json:"regions"`
	Notices string   `json:"notices"`
}

// listRegions tells the filters people have in the panel for regions. Others that
// find the same nodes are only text there.
func (t *tools) listRegions(ctx context.Context, _ auth.MCPKey, in listRegionsArg) (regionList, error) {
	reply, err := t.sources.ListRegions(ctx, &v1.ListRegionsRequest{})
	if err != nil {
		return regionList{}, err
	}
	found := reply.Regions
	if len(in.Regions) > 0 {
		found = nil
	}
	for _, asked := range in.Regions {
		i := slices.IndexFunc(reply.Regions, func(r *v1.Region) bool { return asked == r.Name || strings.EqualFold(asked, r.Code) })
		if i < 0 {
			return regionList{}, fmt.Errorf("地区“%s”不存在，省略 regions 时列出全部", asked)
		}
		found = append(found, reply.Regions[i])
	}
	return regionList{mapSlice(found, func(r *v1.Region) region { return region{r.Name, r.Code, r.Pattern} }), reply.Notices}, nil
}

type refArg struct {
	Ref string `json:"ref" jsonschema:"条目的 ref，由 mio_list_library 返回"`
}

// errNoEntry also is for one that a key may not know of.
func errNoEntry(ref string) error {
	return fmt.Errorf("未找到“%s”，或该密钥无权访问。请使用 mio_list_library 查看可用的 ref", ref)
}

// lookup finds what a ref is of: a source, or a rule set.
func (t *tools) lookup(ctx context.Context, key auth.MCPKey, ref string) (*v1.Source, *v1.RuleSet, error) {
	sources, sets, err := t.known(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	if i := slices.IndexFunc(sources, func(src *v1.Source) bool { return source.Ref(src.Id) == ref }); i >= 0 {
		return sources[i], nil, nil
	}
	if i := slices.IndexFunc(sets, func(set *v1.RuleSet) bool { return ruleset.Ref(set.Id) == ref }); i >= 0 {
		return nil, sets[i], nil
	}
	if geoNames[ref] != "" {
		return nil, nil, fmt.Errorf("“%s”是 GEO 数据库，不支持此操作", ref)
	}
	return nil, nil, errNoEntry(ref)
}

func (t *tools) source(ctx context.Context, key auth.MCPKey, ref string) (*v1.Source, error) {
	src, _, err := t.lookup(ctx, key, ref)
	if err == nil && src == nil {
		return nil, fmt.Errorf("“%s”是规则集，不是节点来源", ref)
	}
	return src, err
}

func (t *tools) ruleSet(ctx context.Context, key auth.MCPKey, ref string) (*v1.RuleSet, error) {
	_, set, err := t.lookup(ctx, key, ref)
	if err == nil && set == nil {
		return nil, fmt.Errorf("“%s”是节点来源，不是规则集", ref)
	}
	return set, err
}

type getEntryArg struct {
	refArg
	Query string `json:"query,omitempty" jsonschema:"仅返回包含该文本的节点、规则或分类"`
	Limit int    `json:"limit,omitempty" jsonschema:"返回的最大数量，默认 100，上限 1000"`
}

const usualItems = 100

type entryContent struct {
	entry
	// Settings are those of a source, Hidden the names of the others that are
	// set.
	Settings sourceSettings `json:"settings,omitzero"`
	Hidden   []string       `json:"hidden_settings,omitempty"`
	Script   string         `json:"script,omitempty"`
	// Interval is that of a rule set.
	Interval int32 `json:"interval,omitempty"`
	// Matches is how many nodes, rules or categories the query finds.
	Matches    *int        `json:"matches,omitempty"`
	Nodes      []entryNode `json:"nodes,omitempty"`
	Rules      []string    `json:"rules,omitempty"`
	Categories []string    `json:"categories,omitempty"`
	Reasons    []skipped   `json:"skip_reasons,omitempty"`
}

type entryNode struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Server string `json:"server,omitempty"`
	Port   int32  `json:"port,omitempty"`
	UDP    bool   `json:"udp"`
	// Original is its name before the source gave it another.
	Original string `json:"original_name,omitempty"`
	// Excluded is the setting of the source that leaves it out, or that it is
	// disabled.
	Excluded string `json:"excluded_by,omitempty"`
	// MihomoOnly says that other clients do not get it from a share.
	MihomoOnly bool `json:"mihomo_only,omitempty"`
	// Settings are those of a node that is written in Mio, Hidden the names of
	// the others it has.
	Settings map[string]any `json:"settings,omitempty"`
	Hidden   []string       `json:"hidden_settings,omitempty"`
}

var exclusions = map[v1.DropReason]string{
	v1.DropReason_DROP_REASON_TYPE:     "exclude-type",
	v1.DropReason_DROP_REASON_EXCLUDE:  "exclude-filter",
	v1.DropReason_DROP_REASON_FILTER:   "filter",
	v1.DropReason_DROP_REASON_DIALER:   "dialer-proxy",
	v1.DropReason_DROP_REASON_DISABLED: node.Disabled,
}

type skipped struct {
	Reason string `json:"reason"`
	Count  int32  `json:"count"`
	// Examples are the first such lines of a rule set. Those of a source may
	// have a password in them.
	Examples []string `json:"examples,omitempty"`
}

func (t *tools) getEntry(ctx context.Context, key auth.MCPKey, in getEntryArg) (entryContent, error) {
	limit, err := limited(in.Limit, usualItems, 1000)
	if err != nil {
		return entryContent{}, err
	}
	if geoNames[in.Ref] != "" {
		return t.geoContent(ctx, in.Ref, in.Query, limit)
	}
	src, set, err := t.lookup(ctx, key, in.Ref)
	switch {
	case err != nil:
		return entryContent{}, err
	case src != nil:
		return t.sourceContent(ctx, key, src, in.Query, limit)
	}
	return t.setContent(ctx, key, set, in.Query, limit)
}

// preview reads what a source has, or would have.
func (t *tools) preview(ctx context.Context, id string, spec *v1.SourceSpec) (*v1.PreviewSourceResponse, error) {
	return settled(ctx, false, func(ctx context.Context) (*v1.PreviewSourceResponse, error) {
		return t.sources.PreviewSource(ctx, &v1.PreviewSourceRequest{Id: id, Spec: spec})
	})
}

// run has the script of a source find what that would have.
func (t *tools) run(ctx context.Context, id string, spec *v1.SourceSpec) (*v1.ScriptRun, error) {
	ran := false
	reply, err := settled(ctx, true, func(ctx context.Context) (*v1.PreviewSourceResponse, error) {
		req := &v1.PreviewSourceRequest{Id: id, Spec: spec, Run: !ran}
		ran = true
		return t.sources.PreviewSource(ctx, req)
	})
	return reply.GetScript(), err
}

// sourceContent tells what is in a source. One without a state is not saved.
func (t *tools) sourceContent(ctx context.Context, key auth.MCPKey, src *v1.Source, query string, limit int) (entryContent, error) {
	reply, err := t.preview(ctx, src.Id, src.Spec)
	if err != nil {
		return entryContent{}, err
	}
	if st := src.State.GetStatus(); st == v1.SourceStatus_SOURCE_STATUS_UNSPECIFIED || st == v1.SourceStatus_SOURCE_STATUS_PENDING {
		if src.State = reply.State; src.Spec.Disabled {
			src.State.Status = v1.SourceStatus_SOURCE_STATUS_DISABLED
		}
	}
	out := entryContent{entry: sourceEntry(src), Matches: new(0)}
	out.Settings, out.Hidden = settingsOf(src.Spec)
	// There may be a password in a script, which is for those who get to see the
	// ones of nodes.
	if t.access.Allows(auth.MCPPublish) {
		out.Script = src.Spec.Script
	} else if src.Spec.Script != "" {
		out.Hidden = append(out.Hidden, "script")
	}
	var own []node.Node
	if src.Spec.Kind == ownNodes {
		read, _ := node.ParseList(src.Spec.Nodes)
		own = read.Nodes
	}
	query = strings.ToLower(strings.TrimSpace(query))
	for _, p := range reply.Nodes {
		n := p.Node
		if !strings.Contains(strings.ToLower(n.Name+"\n"+n.Original), query) {
			continue
		}
		if *out.Matches++; *out.Matches > limit {
			continue
		}
		item := entryNode{Name: n.Name, Type: n.Type, Server: n.Server, Port: n.Port, UDP: n.Udp, Original: n.Original, Excluded: exclusions[p.Dropped], MihomoOnly: p.MihomoOnly}
		if int(p.Index) < len(own) {
			item.Settings, item.Hidden = node.Open(own[p.Index])
		}
		out.Nodes = append(out.Nodes, item)
	}
	for _, sk := range reply.Skipped {
		i := slices.IndexFunc(out.Reasons, func(r skipped) bool { return r.Reason == sk.Reason })
		if i < 0 {
			i = len(out.Reasons)
			out.Reasons = append(out.Reasons, skipped{Reason: sk.Reason})
		}
		out.Reasons[i].Count++
	}
	out.entry, err = t.tell(ctx, key, out.entry)
	return out, err
}

// setContent tells what is in a rule set, as sourceContent does.
func (t *tools) setContent(ctx context.Context, key auth.MCPKey, set *v1.RuleSet, query string, limit int) (entryContent, error) {
	reply, err := settled(ctx, false, func(ctx context.Context) (*v1.PreviewRuleSetResponse, error) {
		return t.sets.PreviewRuleSet(ctx, &v1.PreviewRuleSetRequest{Id: set.Id, Spec: set.Spec, Query: query})
	})
	if err != nil {
		return entryContent{}, err
	}
	if st := set.State.GetStatus(); st == v1.SourceStatus_SOURCE_STATUS_UNSPECIFIED || st == v1.SourceStatus_SOURCE_STATUS_PENDING {
		set.State = reply.State
	}
	out := entryContent{entry: setEntry(set), Interval: set.Spec.IntervalSeconds, Matches: new(int(reply.Matched)),
		Rules: mapSlice(reply.Entries[:min(len(reply.Entries), limit)], (*v1.RuleSetEntry).GetRule),
		Reasons: mapSlice(reply.Skipped, func(sk *v1.SkippedRules) skipped {
			return skipped{sk.Reason, sk.Count, sk.Lines[:min(len(sk.Lines), 3)]}
		})}
	out.entry, err = t.tell(ctx, key, out.entry)
	return out, err
}

// settled asks for something until it is downloaded, or it takes too long. fresh
// is for whoever wants what is downloaded in place of something else.
func settled[T interface{ GetState() *v1.SourceState }](ctx context.Context, fresh bool, ask func(ctx context.Context) (T, error)) (T, error) {
	late := time.After(waiting)
	for {
		reply, err := ask(ctx)
		if st := reply.GetState(); err != nil || st.GetStatus() != v1.SourceStatus_SOURCE_STATUS_PENDING && !(fresh && st.GetRefreshing()) {
			return reply, err
		}
		select {
		case <-late:
			return reply, nil
		case <-ctx.Done():
			return reply, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// creates refuses to add something that no profile uses to a key for a single
// one: that would not see it again.
func (t *tools) creates() error {
	if t.single {
		return errors.New("该密钥仅可访问一份配置。请将新的订阅、节点或规则集直接写入草稿，并将 tidy 设为 true")
	}
	return nil
}

// changes refuses to change an entry that others use, or, unless that is of no
// consequence to devices, one that they get already.
func (t *tools) changes(ctx context.Context, key auth.MCPKey, id, name string, users, shares []string, harmless bool) error {
	if len(shares) > 0 && !harmless && !t.shares() {
		return fmt.Errorf("“%s”的节点已分享给他人，修改将直接影响对方。该密钥无权管理分享，请用户在面板中修改", name)
	}
	list, err := t.visible(ctx, key)
	if err != nil {
		return err
	}
	for _, user := range users {
		i := slices.IndexFunc(list, func(p *v1.ProfileInfo) bool { return p.Name == user })
		if i < 0 {
			return fmt.Errorf("“%s”也被其他配置使用，该密钥仅可访问一份配置，请用户在面板中修改", name)
		}
		if harmless || t.access.Allows(auth.MCPPublish) {
			continue
		}
		reply, err := t.profiles.GetProfile(ctx, &v1.GetProfileRequest{Id: list[i].Id})
		if err != nil {
			return err
		}
		if slices.Contains(profile.Uses([]byte(reply.Profile.PublishedBody)), id) {
			return fmt.Errorf("“%s”正被已发布的配置“%s”使用，修改将直接影响设备。该密钥没有发布权限，请用户在面板中修改", name, user)
		}
	}
	return nil
}

var errUnchanged = errors.New("没有要修改的内容")

type saveSourceArg struct {
	Ref      string         `json:"ref,omitempty" jsonschema:"要修改的来源的 ref，省略时新建"`
	ID       string         `json:"id,omitempty" jsonschema:"来源在 proxy-providers 中的键名，仅支持英文字母、数字和 - _ . @ ! +，新建时可省略。修改后，草稿中的引用同步更新，编辑草稿前请重新读取"`
	Name     string         `json:"name,omitempty" jsonschema:"在面板中显示的名称，可使用中文，新建时必填"`
	Off      *bool          `json:"disabled,omitempty" jsonschema:"true 停用来源，使用该来源的配置暂不包含其节点。false 重新启用"`
	URL      string         `json:"url,omitempty" jsonschema:"订阅链接，仅支持公网地址。更换为其他服务器的链接时，移除原有的请求头"`
	Script   string         `json:"script,omitempty" jsonschema:"获取节点的 JavaScript 脚本，格式见 mio_config_guide，仅可访问公网地址"`
	Settings sourceSettings `json:"settings,omitzero" jsonschema:"来源的设置，对使用该来源的所有配置生效。未填写的保持不变，null 表示移除。interval 和 proxy 仅适用于订阅和脚本，header 仅适用于订阅，variables 和 secrets 仅适用于脚本"`
	Add      []string       `json:"add_nodes,omitempty" jsonschema:"要添加的自建节点，每项为节点链接或 YAML 格式的节点"`
	Change   []nodeEdit     `json:"change_nodes,omitempty" jsonschema:"要修改的节点，无需提供未修改的参数，例如密码。订阅和脚本的节点仅支持停用或重新启用"`
	Remove   []string       `json:"remove_nodes,omitempty" jsonschema:"要删除的自建节点的名称。先删除后添加，因此可同时添加同名节点进行替换"`
	Order    []string       `json:"node_order,omitempty" jsonschema:"置于最前的自建节点的名称，其余节点依次排在其后，顺序不变"`
	previewArg
}

type previewArg struct {
	DryRun bool `json:"dry_run,omitempty" jsonschema:"设为 true 时仅返回修改后的内容，不保存"`
}

type nodeEdit struct {
	Name string         `json:"name" jsonschema:"节点的当前名称，存在 original_name 时填写 original_name"`
	Set  map[string]any `json:"set" jsonschema:"要修改的参数，例如 {name: 新名称, port: 8443}。{disabled: true} 停用节点，{disabled: false} 重新启用。null 表示移除该参数，未填写的保持不变"`
}

// savedEntry is what became of an entry, or everything there would be in it.
type savedEntry struct {
	entryContent
	Saved bool `json:"saved"`
}

type savedSource struct {
	savedEntry
	// Output is what a script writes on its console in a dry run, and Requests
	// are those it sends. Missing are the variables it asks for and does not get.
	Output   string          `json:"script_output,omitempty"`
	Requests []scriptRequest `json:"script_requests,omitempty"`
	Missing  []string        `json:"missing_variables,omitempty"`
}

// scriptRequest leaves out all of the address that may be secret.
type scriptRequest struct {
	Method string `json:"method"`
	Origin string `json:"origin"`
	Status int32  `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

func (t *tools) saveSource(ctx context.Context, key auth.MCPKey, in saveSourceArg) (savedSource, error) {
	var old *v1.Source
	spec := &v1.SourceSpec{Kind: ownNodes}
	if in.URL != "" && in.Script != "" {
		return savedSource{}, errors.New("url 和 script 仅可填写一项")
	}
	if in.Ref != "" {
		var err error
		if old, err = t.source(ctx, key, in.Ref); err != nil {
			return savedSource{}, err
		}
		spec = proto.CloneOf(old.Spec)
	} else {
		if err := t.creates(); err != nil {
			return savedSource{}, err
		}
		if (in.URL == "" && in.Script == "") == (len(in.Add) == 0) {
			return savedSource{}, errors.New("新建来源时，请在 url、script 和 add_nodes 中填写一项")
		}
		if in.URL != "" {
			spec.Kind = subscription
		} else if in.Script != "" {
			spec.Kind = scripted
		}
	}
	if err := in.change(spec); err != nil {
		return savedSource{}, err
	}
	runs := spec.Kind == scripted && !proto.Equal(scriptOf(spec), scriptOf(old.GetSpec()))
	if runs && !t.access.Allows(auth.MCPPublish) && hasSecrets(old.GetSpec()) {
		// It can send them anywhere, and where to may be in a variable. They are for
		// whoever gets to see the passwords in the files of devices.
		return savedSource{}, errors.New("脚本可读取该来源的保密变量。该密钥没有发布权限，无法修改其脚本和变量，请用户在面板中修改")
	}
	var ran *v1.ScriptRun
	if runs && (in.DryRun || len(in.Change) > 0) {
		var err error
		if ran, err = t.run(ctx, old.GetId(), spec); err != nil {
			return savedSource{}, err
		}
	}
	// What a script says of a mistake tells more than that there are no nodes.
	if spec.Kind != ownNodes && len(in.Change) > 0 && ran.GetError() == "" {
		if err := t.switchNodes(ctx, old.GetId(), spec, in.Change); err != nil {
			return savedSource{}, err
		}
	}
	if old != nil {
		if proto.Equal(spec, old.Spec) {
			return savedSource{}, errUnchanged
		}
		if err := t.changes(ctx, key, old.Id, old.Spec.Name, old.Users, old.Shares, in.DryRun || proto.Equal(nodesOf(spec), nodesOf(old.Spec))); err != nil {
			return savedSource{}, err
		}
	}
	if in.DryRun {
		return t.trySource(ctx, key, old, spec, ran, in.Script != "")
	}
	src, err := t.putSource(ctx, old, spec, false)
	if err != nil {
		return savedSource{}, err
	}
	var out savedSource
	if runs {
		reply, err := t.preview(ctx, src.Id, src.Spec)
		if err != nil {
			return savedSource{}, err
		}
		out.Missing = missing(reply.Script, spec)
	}
	if src.State.Refreshing || src.State.Status == v1.SourceStatus_SOURCE_STATUS_PENDING {
		reply, err := t.sources.RefreshSource(ctx, &v1.RefreshSourceRequest{Id: src.Id})
		if err != nil {
			return savedSource{}, err
		}
		src = reply.Source
	}
	out.Saved = true
	out.entry, err = t.tell(ctx, key, sourceEntry(src))
	return out, err
}

// trySource tells what a source would be, after its script ran. known says that
// an agent brought that along: what others do may be secret.
func (t *tools) trySource(ctx context.Context, key auth.MCPKey, old *v1.Source, spec *v1.SourceSpec, ran *v1.ScriptRun, known bool) (savedSource, error) {
	out := savedSource{Missing: missing(ran, spec)}
	if known || t.access.Allows(auth.MCPPublish) {
		out.Output = ran.GetConsole()
		out.Requests = mapSlice(ran.GetRequests(), func(r *v1.ScriptRequest) scriptRequest {
			return scriptRequest{r.Method, logs.Origin(r.Url), r.Status, r.Error}
		})
	}
	src := &v1.Source{Spec: spec}
	if ran.GetError() == "" {
		var err error
		if src, err = t.putSource(ctx, old, spec, true); err != nil {
			return savedSource{}, err
		}
	}
	src = &v1.Source{Id: old.GetId(), Spec: src.Spec, Updated: old.GetUpdated(), Users: old.GetUsers(), Shares: old.GetShares()}
	var err error
	if out.entryContent, err = t.sourceContent(ctx, key, src, "", usualItems); known {
		out.Script = ""
	}
	return out, err
}

// missing are the variables that a script asked for, and that have no value.
func missing(ran *v1.ScriptRun, spec *v1.SourceSpec) (out []string) {
	for _, name := range ran.GetVariables() {
		if spec.Variables[name].GetValue() == "" {
			out = append(out, name)
		}
	}
	return out
}

// scriptOf is a source with nothing but what its script goes by.
func scriptOf(spec *v1.SourceSpec) *v1.SourceSpec {
	out := &v1.SourceSpec{Script: spec.GetScript(), Variables: map[string]*v1.Variable{}}
	for name, v := range spec.GetVariables() {
		out.Variables[name] = &v1.Variable{Value: v.Value}
	}
	return out
}

func hasSecrets(spec *v1.SourceSpec) bool {
	for _, v := range spec.GetVariables() {
		if v.Secret {
			return true
		}
	}
	return false
}

// switchNodes has a source do without some of its nodes, or with them again.
// That is all there is to change about those that are not written by hand.
func (t *tools) switchNodes(ctx context.Context, id string, spec *v1.SourceSpec, edits []nodeEdit) error {
	has, err := t.preview(ctx, id, spec)
	if err != nil {
		return err
	}
	if len(has.Nodes) == 0 {
		return fmt.Errorf("“%s”尚未获取到节点，暂时无法停用其中的节点", spec.Name)
	}
	for _, e := range edits {
		off, ok := e.switches()
		if !ok {
			return fmt.Errorf("“%s”不是自建节点，其中的节点仅支持停用或重新启用，例如 {disabled: true}。如需统一修改名称和参数，请使用 settings 中的 override", spec.Name)
		}
		i := slices.IndexFunc(has.Nodes, func(p *v1.PreviewNode) bool { return originalName(p.Node) == e.Name })
		if i < 0 {
			return fmt.Errorf("节点“%s”不存在", e.Name)
		}
		if by := exclusions[has.Nodes[i].Dropped]; !off && by != "" && by != node.Disabled {
			return fmt.Errorf("节点“%s”已被 %s 排除，请修改 settings 中的该设置", e.Name, by)
		}
		spec.ExcludeFilter = node.Single(spec.ExcludeFilter, e.Name, off)
	}
	return nil
}

// switches tells whether a node is to be switched off, or on again. It is not
// ok when anything else is to change.
func (e nodeEdit) switches() (off, ok bool) {
	to, has := e.Set[node.Disabled]
	off, ok = to.(bool)
	return off, has && len(e.Set) == 1 && (ok || to == nil)
}

// originalName is what a node is called in its source.
func originalName(n *v1.Node) string { return cmp.Or(n.Original, n.Name) }

// change gives a source what an agent wants of it.
func (in saveSourceArg) change(spec *v1.SourceSpec) error {
	name := cmp.Or(spec.Name, in.Name)
	switch own := spec.Kind == ownNodes; {
	case own && (in.URL != "" || in.Script != ""):
		return fmt.Errorf("“%s”是自建节点，不支持 url 和 script", name)
	case own && in.Settings.downloads():
		return fmt.Errorf("“%s”是自建节点，不支持 interval、proxy、header、variables 和 secrets 设置", name)
	case !own && len(in.Add)+len(in.Remove)+len(in.Order) > 0:
		return fmt.Errorf("“%s”不是自建节点，不支持添加、删除或移动其中的节点。可通过 change_nodes 停用节点，或新建自建节点", name)
	case in.URL != "":
		spec.Kind = subscription
	case in.Script != "":
		spec.Kind, spec.Script = scripted, in.Script
	}
	switch {
	case spec.Kind == scripted && in.Settings.Header.set:
		return fmt.Errorf("“%s”是脚本，请在脚本中设置请求头", name)
	case spec.Kind == subscription && (in.Settings.Variables.set || in.Settings.Secrets.set):
		return fmt.Errorf("“%s”是订阅，不支持 variables 和 secrets 设置", name)
	}
	spec.Key, spec.Name = cmp.Or(in.ID, spec.Key), cmp.Or(in.Name, spec.Name)
	if in.Off != nil {
		spec.Disabled = *in.Off
	}
	if in.URL != "" {
		if hostOf(in.URL) != hostOf(spec.Url) {
			// They may have a password for the other one.
			spec.Header = nil
		}
		spec.Url = in.URL
	}
	if err := in.Settings.change(spec); err != nil || spec.Kind != ownNodes {
		return err
	}
	to := node.Changes{Without: in.Remove, Edits: mapSlice(in.Change, func(e nodeEdit) node.Edit { return node.Edit(e) }), Order: in.Order}
	for i, text := range in.Add {
		read, err := node.ParsePasted(text)
		if err == nil && len(read.Skipped) > 0 {
			err = errors.New(read.Skipped[0].Reason)
		}
		if err != nil {
			return fmt.Errorf("add_nodes 的第 %d 项：%w", i+1, err)
		}
		to.With = append(to.With, read.Nodes...)
	}
	if len(to.Without)+len(to.Edits)+len(to.With)+len(to.Order) == 0 {
		return nil
	}
	var err error
	spec.Nodes, err = to.Apply(spec.Nodes)
	return err
}

// nodesOf is a source with nothing but what its nodes depend on.
func nodesOf(spec *v1.SourceSpec) *v1.SourceSpec {
	spec = proto.CloneOf(spec)
	spec.Key, spec.Name, spec.IntervalSeconds, spec.Proxy = "", "", 0, ""
	for _, v := range spec.Variables {
		v.Secret = false
	}
	return spec
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// putSource saves a source. A dry run only tells what it would be.
func (t *tools) putSource(ctx context.Context, old *v1.Source, spec *v1.SourceSpec, dry bool) (*v1.Source, error) {
	if old == nil {
		reply, err := t.sources.CreateSource(ctx, &v1.CreateSourceRequest{Spec: spec, ValidateOnly: dry})
		return reply.GetSource(), err
	}
	reply, err := t.sources.UpdateSource(ctx, &v1.UpdateSourceRequest{Id: old.Id, Rev: old.Rev, Spec: spec, ValidateOnly: dry})
	return reply.GetSource(), err
}

// tell is told for a single entry.
func (t *tools) tell(ctx context.Context, key auth.MCPKey, e entry) (entry, error) {
	list, err := t.told(ctx, key, e)
	return list[0], err
}

type saveSetArg struct {
	Ref      string        `json:"ref,omitempty" jsonschema:"要修改的规则集的 ref，省略时新建"`
	ID       string        `json:"id,omitempty" jsonschema:"规则集在 rule-providers 中的键名，供规则引用，仅支持英文字母、数字和 - _ . @ ! +，新建时可省略。修改后，草稿中的引用同步更新，编辑草稿前请重新读取"`
	Name     string        `json:"name,omitempty" jsonschema:"在面板中显示的名称，可使用中文，新建时必填"`
	Note     given[string] `json:"note,omitzero" jsonschema:"备注，说明规则集的用途，null 表示移除"`
	URL      string        `json:"url,omitempty" jsonschema:"远程规则集的地址，仅支持公网地址。支持 Mihomo、Surge、sing-box 等格式"`
	Interval given[int32]  `json:"interval,omitzero" jsonschema:"远程规则集的更新间隔，单位：秒，默认 86400"`
	Add      []string      `json:"add_rules,omitempty" jsonschema:"要添加到自定义规则集的规则，例如 DOMAIN-SUFFIX,example.com，不含策略。已有规则不会重复添加"`
	Remove   []string      `json:"remove_rules,omitempty" jsonschema:"要从自定义规则集中删除的规则"`
	previewArg
}

func (t *tools) saveRuleSet(ctx context.Context, key auth.MCPKey, in saveSetArg) (savedEntry, error) {
	var old *v1.RuleSet
	spec := &v1.RuleSetSpec{Kind: manualSet}
	if in.Ref != "" {
		var err error
		if old, err = t.ruleSet(ctx, key, in.Ref); err != nil {
			return savedEntry{}, err
		}
		spec = proto.CloneOf(old.Spec)
	} else {
		if err := t.creates(); err != nil {
			return savedEntry{}, err
		}
		if (in.URL == "") == (len(in.Add) == 0) {
			return savedEntry{}, errors.New("新建规则集时，请在 url 和 add_rules 中填写一项")
		}
		if in.URL != "" {
			spec.Kind = remoteSet
		}
	}
	if err := in.change(spec); err != nil {
		return savedEntry{}, err
	}
	if old != nil {
		if proto.Equal(spec, old.Spec) {
			return savedEntry{}, errUnchanged
		}
		if err := t.changes(ctx, key, old.Id, old.Spec.Name, old.Users, nil, in.DryRun || proto.Equal(rulesOf(spec), rulesOf(old.Spec))); err != nil {
			return savedEntry{}, err
		}
	}
	set, err := t.putRuleSet(ctx, old, spec, in.DryRun)
	if err != nil {
		return savedEntry{}, err
	}
	if in.DryRun {
		would, err := t.setContent(ctx, key, &v1.RuleSet{Id: old.GetId(), Spec: set.Spec, Updated: old.GetUpdated(), Users: old.GetUsers()}, "", usualItems)
		return savedEntry{entryContent: would}, err
	}
	if in.URL != "" {
		reply, err := t.sets.RefreshRuleSet(ctx, &v1.RefreshRuleSetRequest{Id: set.Id})
		if err != nil {
			return savedEntry{}, err
		}
		set = reply.RuleSet
	}
	is, err := t.tell(ctx, key, setEntry(set))
	return savedEntry{entryContent{entry: is}, true}, err
}

// change gives a rule set what an agent wants of it.
func (in saveSetArg) change(spec *v1.RuleSetSpec) error {
	name, changesRules := cmp.Or(spec.Name, in.Name), len(in.Add)+len(in.Remove) > 0
	switch {
	case spec.Kind == manualSet && (in.URL != "" || in.Interval.set):
		return fmt.Errorf("“%s”是自定义规则集，没有下载地址，无需更新", name)
	case spec.Kind == remoteSet && changesRules:
		return fmt.Errorf("“%s”是远程规则集，不支持添加或删除其中的规则。可在草稿中将规则置于引用该规则集的规则之前", name)
	}
	spec.Key, spec.Name = cmp.Or(in.ID, spec.Key), cmp.Or(in.Name, spec.Name)
	spec.Note = in.Note.or(spec.Note)
	spec.Url = cmp.Or(in.URL, spec.Url)
	spec.IntervalSeconds = in.Interval.or(spec.IntervalSeconds)
	if !changesRules {
		return nil
	}
	var err error
	spec.Text, err = ruleset.Change(spec.Text, in.Remove, in.Add)
	return err
}

// rulesOf is a rule set with nothing but what its rules depend on.
func rulesOf(spec *v1.RuleSetSpec) *v1.RuleSetSpec {
	spec = proto.CloneOf(spec)
	spec.Key, spec.Name, spec.Note, spec.IntervalSeconds = "", "", "", 0
	return spec
}

// putRuleSet saves a rule set as putSource does a source.
func (t *tools) putRuleSet(ctx context.Context, old *v1.RuleSet, spec *v1.RuleSetSpec, dry bool) (*v1.RuleSet, error) {
	if old == nil {
		reply, err := t.sets.CreateRuleSet(ctx, &v1.CreateRuleSetRequest{Spec: spec, ValidateOnly: dry})
		return reply.GetRuleSet(), err
	}
	reply, err := t.sets.UpdateRuleSet(ctx, &v1.UpdateRuleSetRequest{Id: old.Id, Rev: old.Rev, Spec: spec, ValidateOnly: dry})
	return reply.GetRuleSet(), err
}

func (t *tools) refreshEntry(ctx context.Context, key auth.MCPKey, in refArg) (entry, error) {
	if geoNames[in.Ref] != "" {
		if t.single {
			return entry{}, errors.New("GEO 数据库由所有配置共用，请用户在面板中更新")
		}
		db, err := t.refreshGeo(ctx, in.Ref)
		return db.entry(), err
	}
	src, set, err := t.lookup(ctx, key, in.Ref)
	switch {
	case err != nil:
		return entry{}, err
	case src.GetSpec().GetKind() == ownNodes, set.GetSpec().GetKind() == manualSet:
		return entry{}, errors.New("内容直接保存在 Mio 中，无需更新")
	case src.GetSpec().GetDisabled():
		return entry{}, errors.New("已停用，启用后才会更新")
	case src != nil:
		reply, err := t.sources.RefreshSource(ctx, &v1.RefreshSourceRequest{Id: src.Id})
		if err != nil {
			return entry{}, err
		}
		return t.tell(ctx, key, sourceEntry(reply.Source))
	}
	reply, err := t.sets.RefreshRuleSet(ctx, &v1.RefreshRuleSetRequest{Id: set.Id})
	if err != nil {
		return entry{}, err
	}
	return t.tell(ctx, key, setEntry(reply.RuleSet))
}

// deleted names what is gone.
type deleted struct {
	Name string `json:"deleted"`
}

func (t *tools) deleteEntry(ctx context.Context, key auth.MCPKey, in refArg) (deleted, error) {
	src, set, err := t.lookup(ctx, key, in.Ref)
	if err != nil {
		return deleted{}, err
	}
	if src != nil {
		if len(src.Shares) > 0 && !t.shares() {
			return deleted{}, fmt.Errorf("“%s”的节点已分享给他人，无法删除", src.Spec.Name)
		}
		_, err = t.sources.DeleteSource(ctx, &v1.DeleteSourceRequest{Id: src.Id})
		return deleted{src.Spec.Name}, err
	}
	_, err = t.sets.DeleteRuleSet(ctx, &v1.DeleteRuleSetRequest{Id: set.Id})
	return deleted{set.Spec.Name}, err
}
