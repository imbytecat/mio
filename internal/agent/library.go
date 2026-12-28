package agent

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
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
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Note   string `json:"note,omitempty"`
	Status string `json:"status"`
	// Error is why the last download failed.
	Error string `json:"error,omitempty"`
	// Count is how many nodes or rules there are, Skipped how many lines are
	// none, or none that can be used.
	Count   int32  `json:"count"`
	Skipped int32  `json:"skipped,omitempty"`
	Updated string `json:"updated_at"`
	// What a subscription says of itself.
	Used    int64  `json:"used_bytes,omitempty"`
	Total   int64  `json:"total_bytes,omitempty"`
	Expires string `json:"expires_at,omitempty"`
	// Users are the profiles that use it.
	Users []string `json:"used_by"`
}

func entryOf(ref, name, kind string, changed int64, st *v1.SourceState, users []string) entry {
	out := entry{Ref: ref, Name: name, Kind: kind, Error: st.Error, Count: st.Count, Skipped: st.Skipped, Updated: moment(changed), Users: users,
		Status: strings.ToLower(strings.TrimPrefix(st.Status.String(), "SOURCE_STATUS_"))}
	if st.Status != v1.SourceStatus_SOURCE_STATUS_LOCAL {
		out.Updated = moment(st.Fetched)
	}
	if u := st.Usage; u != nil {
		out.Used, out.Total, out.Expires = u.Upload+u.Download, u.Total, moment(u.Expire)
	}
	return out
}

func sourceEntry(src *v1.Source) entry {
	kind := source.Nodes
	if src.Spec.Kind == v1.SourceKind_SOURCE_KIND_SUBSCRIPTION {
		kind = source.Subscription
	}
	return entryOf(source.Ref(src.Id), src.Spec.Name, string(kind), src.Updated, src.State, src.Users)
}

func setEntry(set *v1.RuleSet) entry {
	kind := ruleset.Manual
	if set.Spec.Kind == v1.RuleSetKind_RULE_SET_KIND_REMOTE {
		kind = ruleset.Remote
	}
	out := entryOf(ruleset.Ref(set.Id), set.Spec.Name, string(kind), set.Updated, set.State, set.Users)
	out.Note = set.Spec.Note
	return out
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

// told is an entry without the names of profiles that a key cannot access.
func (t *tools) told(ctx context.Context, key auth.MCPKey, list ...entry) ([]entry, error) {
	profiles, err := t.visible(ctx, key)
	for i := range list {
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
	Sources  []entry `json:"sources"`
	RuleSets []entry `json:"rule_sets"`
}

func (t *tools) listLibrary(ctx context.Context, key auth.MCPKey, _ struct{}) (library, error) {
	sources, sets, err := t.known(ctx, key)
	if err != nil {
		return library{}, err
	}
	out := library{mapSlice(sources, sourceEntry), mapSlice(sets, setEntry)}
	if out.Sources, err = t.told(ctx, key, out.Sources...); err != nil {
		return library{}, err
	}
	out.RuleSets, err = t.told(ctx, key, out.RuleSets...)
	return out, err
}

type refArg struct {
	Ref string `json:"ref" jsonschema:"条目的 ref，由 mio_list_library 返回"`
}

// errNoEntry also is for one that a key may not know of.
func errNoEntry(ref string) error {
	return fmt.Errorf("没有找到“%s”，或者这个密钥不能访问它。请用 mio_list_library 查看可以使用的 ref", ref)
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
	Query string `json:"query,omitempty" jsonschema:"只返回含有这段文字的节点或规则"`
	Limit int    `json:"limit,omitempty" jsonschema:"最多返回多少个，默认 100，最多 1000"`
}

type entryContent struct {
	entry
	// Matches is how many nodes or rules the query finds.
	Matches int         `json:"matches"`
	Nodes   []entryNode `json:"nodes,omitempty"`
	Rules   []string    `json:"rules,omitempty"`
	Reasons []skipped   `json:"skip_reasons,omitempty"`
}

type entryNode struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Server string `json:"server,omitempty"`
	Port   int32  `json:"port,omitempty"`
	UDP    bool   `json:"udp"`
	// Original is its name before the source gave it another.
	Original string `json:"original_name,omitempty"`
	// Excluded is the setting of the source that leaves it out.
	Excluded string `json:"excluded_by,omitempty"`
}

var exclusions = map[v1.DropReason]string{
	v1.DropReason_DROP_REASON_TYPE:    "exclude-type",
	v1.DropReason_DROP_REASON_EXCLUDE: "exclude-filter",
	v1.DropReason_DROP_REASON_FILTER:  "filter",
	v1.DropReason_DROP_REASON_DIALER:  "dialer-proxy",
}

type skipped struct {
	Reason string `json:"reason"`
	Count  int32  `json:"count"`
	// Examples are the first such lines of a rule set. Those of a source may
	// have a password in them.
	Examples []string `json:"examples,omitempty"`
}

func (t *tools) getEntry(ctx context.Context, key auth.MCPKey, in getEntryArg) (entryContent, error) {
	limit, err := limited(in.Limit, 100, 1000)
	if err != nil {
		return entryContent{}, err
	}
	src, set, err := t.lookup(ctx, key, in.Ref)
	if err != nil {
		return entryContent{}, err
	}
	var out entryContent
	if src != nil {
		out.entry = sourceEntry(src)
		reply, err := t.sources.PreviewSource(ctx, &v1.PreviewSourceRequest{Id: src.Id, Spec: src.Spec})
		if err != nil {
			return entryContent{}, err
		}
		query := strings.ToLower(strings.TrimSpace(in.Query))
		for _, p := range reply.Nodes {
			if n := p.Node; strings.Contains(strings.ToLower(n.Name+"\n"+n.Original), query) {
				if out.Matches++; out.Matches <= limit {
					out.Nodes = append(out.Nodes, entryNode{n.Name, n.Type, n.Server, n.Port, n.Udp, n.Original, exclusions[p.Dropped]})
				}
			}
		}
		for _, sk := range reply.Skipped {
			i := slices.IndexFunc(out.Reasons, func(r skipped) bool { return r.Reason == sk.Reason })
			if i < 0 {
				i = len(out.Reasons)
				out.Reasons = append(out.Reasons, skipped{Reason: sk.Reason})
			}
			out.Reasons[i].Count++
		}
	} else {
		out.entry = setEntry(set)
		reply, err := t.sets.PreviewRuleSet(ctx, &v1.PreviewRuleSetRequest{Id: set.Id, Spec: set.Spec, Query: in.Query})
		if err != nil {
			return entryContent{}, err
		}
		out.Matches = int(reply.Matched)
		out.Rules = mapSlice(reply.Entries[:min(len(reply.Entries), limit)], (*v1.RuleSetEntry).GetRule)
		out.Reasons = mapSlice(reply.Skipped, func(sk *v1.SkippedRules) skipped {
			return skipped{sk.Reason, sk.Count, sk.Lines[:min(len(sk.Lines), 3)]}
		})
	}
	list, err := t.told(ctx, key, out.entry)
	out.entry = list[0]
	return out, err
}

// creates refuses to add something that no profile uses to a key for a single
// one: that would not see it again.
func (t *tools) creates() error {
	if t.single {
		return errors.New("这个密钥只能访问一份配置。请把新的订阅、节点或规则集直接写在草稿里，并将 tidy 设为 true")
	}
	return nil
}

// changes refuses to change an entry that others use, or devices already get.
func (t *tools) changes(ctx context.Context, key auth.MCPKey, id, name string, users []string) error {
	list, err := t.visible(ctx, key)
	if err != nil {
		return err
	}
	for _, user := range users {
		i := slices.IndexFunc(list, func(p *v1.ProfileInfo) bool { return p.Name == user })
		if i < 0 {
			return fmt.Errorf("其他配置也在使用“%s”，这个密钥只能访问一份配置，请用户在面板中修改", name)
		}
		if t.access.Allows(auth.MCPPublish) {
			continue
		}
		reply, err := t.profiles.GetProfile(ctx, &v1.GetProfileRequest{Id: list[i].Id})
		if err != nil {
			return err
		}
		if slices.Contains(profile.Uses([]byte(reply.Profile.PublishedBody)), id) {
			return fmt.Errorf("“%s”正在用于已发布的配置“%s”，修改会直接影响设备。这个密钥不能发布，请用户在面板中修改", name, user)
		}
	}
	return nil
}

var errUnchanged = errors.New("没有要修改的内容")

type saveSourceArg struct {
	Ref    string     `json:"ref,omitempty" jsonschema:"要修改的来源的 ref，省略时新建"`
	Name   string     `json:"name,omitempty" jsonschema:"名称，新建时必填"`
	URL    string     `json:"url,omitempty" jsonschema:"订阅链接，只能是公网地址"`
	Add    []string   `json:"add_nodes,omitempty" jsonschema:"要加入的自建节点，每一项是分享链接或 YAML 格式的节点"`
	Change []nodeEdit `json:"change_nodes,omitempty" jsonschema:"要修改的自建节点，不需要知道没有修改的参数，例如密码"`
	Remove []string   `json:"remove_nodes,omitempty" jsonschema:"要删除的自建节点的名称。先删除再加入，因此可以同时加入同名的节点来替换它"`
}

type nodeEdit struct {
	Name string         `json:"name" jsonschema:"节点现在的名称"`
	Set  map[string]any `json:"set" jsonschema:"要修改的参数，例如 {port: 8443}。null 表示去掉这个参数，没有写的保持不变"`
}

func (t *tools) saveSource(ctx context.Context, key auth.MCPKey, in saveSourceArg) (entry, error) {
	const subscription, nodes = v1.SourceKind_SOURCE_KIND_SUBSCRIPTION, v1.SourceKind_SOURCE_KIND_NODES
	var old *v1.Source
	spec := &v1.SourceSpec{Kind: nodes}
	if in.Ref == "" {
		if err := t.creates(); err != nil {
			return entry{}, err
		}
		if (in.URL == "") == (len(in.Add) == 0) {
			return entry{}, errors.New("新建来源时，请在 url 和 add_nodes 中填写一项")
		}
		if in.URL != "" {
			// What is left out is news from the service.
			spec.Kind, spec.ExcludeFilter = subscription, node.Notices
		}
	} else {
		var err error
		if old, err = t.source(ctx, key, in.Ref); err != nil {
			return entry{}, err
		}
		spec = old.Spec
		changesNodes := len(in.Add)+len(in.Change)+len(in.Remove) > 0
		switch {
		case in.Name == "" && in.URL == "" && !changesNodes:
			return entry{}, errUnchanged
		case in.URL != "" && spec.Kind != subscription:
			return entry{}, fmt.Errorf("“%s”是自建节点，没有订阅链接", spec.Name)
		case changesNodes && spec.Kind != nodes:
			return entry{}, fmt.Errorf("“%s”是订阅，不能修改其中的节点。可以用 exclude-filter 排除节点，或者新建自建节点", spec.Name)
		}
		if err := t.changes(ctx, key, old.Id, spec.Name, old.Users); err != nil {
			return entry{}, err
		}
	}
	if in.Name != "" {
		spec.Name = in.Name
	}
	if in.URL != "" {
		if hostOf(in.URL) != hostOf(spec.Url) {
			// They may have a password for the other one.
			spec.Header = nil
		}
		spec.Url = in.URL
	}
	if spec.Kind == nodes {
		var add []node.Node
		for i, text := range in.Add {
			read, err := node.ParsePasted(text)
			if err == nil && len(read.Skipped) > 0 {
				err = errors.New(read.Skipped[0].Reason)
			}
			if err != nil {
				return entry{}, fmt.Errorf("add_nodes 的第 %d 项：%w", i+1, err)
			}
			add = append(add, read.Nodes...)
		}
		edits := mapSlice(in.Change, func(e nodeEdit) node.Edit { return node.Edit(e) })
		var err error
		if spec.Nodes, err = node.Change(spec.Nodes, in.Remove, edits, add); err != nil {
			return entry{}, err
		}
	}
	src, err := t.putSource(ctx, old, spec, in.URL != "")
	if err != nil {
		return entry{}, err
	}
	return t.tell(ctx, key, sourceEntry(src))
}

func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// putSource saves a source, and waits for what comes from a new link.
func (t *tools) putSource(ctx context.Context, old *v1.Source, spec *v1.SourceSpec, moved bool) (*v1.Source, error) {
	var src *v1.Source
	if old == nil {
		reply, err := t.sources.CreateSource(ctx, &v1.CreateSourceRequest{Spec: spec})
		if err != nil {
			return nil, err
		}
		src = reply.Source
	} else {
		reply, err := t.sources.UpdateSource(ctx, &v1.UpdateSourceRequest{Id: old.Id, Rev: old.Rev, Spec: spec})
		if err != nil {
			return nil, err
		}
		src = reply.Source
	}
	if !moved {
		return src, nil
	}
	reply, err := t.sources.RefreshSource(ctx, &v1.RefreshSourceRequest{Id: src.Id})
	return reply.GetSource(), err
}

// tell is told for a single entry.
func (t *tools) tell(ctx context.Context, key auth.MCPKey, e entry) (entry, error) {
	list, err := t.told(ctx, key, e)
	return list[0], err
}

type saveSetArg struct {
	Ref    string   `json:"ref,omitempty" jsonschema:"要修改的规则集的 ref，省略时新建"`
	Name   string   `json:"name,omitempty" jsonschema:"名称，新建时必填，不能包含英文逗号"`
	Note   string   `json:"note,omitempty" jsonschema:"备注，说明规则集的用途"`
	URL    string   `json:"url,omitempty" jsonschema:"远程规则集的地址，只能是公网地址。可以是 Mihomo、Surge、sing-box 等格式"`
	Add    []string `json:"add_rules,omitempty" jsonschema:"要加入自定义规则集的规则，例如 DOMAIN-SUFFIX,example.com，不写出口。已有的规则不会重复加入"`
	Remove []string `json:"remove_rules,omitempty" jsonschema:"要从自定义规则集中删除的规则"`
}

func (t *tools) saveRuleSet(ctx context.Context, key auth.MCPKey, in saveSetArg) (entry, error) {
	const remote, manual = v1.RuleSetKind_RULE_SET_KIND_REMOTE, v1.RuleSetKind_RULE_SET_KIND_MANUAL
	var old *v1.RuleSet
	spec := &v1.RuleSetSpec{Kind: manual}
	if in.Ref == "" {
		if err := t.creates(); err != nil {
			return entry{}, err
		}
		if (in.URL == "") == (len(in.Add) == 0) {
			return entry{}, errors.New("新建规则集时，请在 url 和 add_rules 中填写一项")
		}
		if in.URL != "" {
			spec.Kind = remote
		}
	} else {
		var err error
		if old, err = t.ruleSet(ctx, key, in.Ref); err != nil {
			return entry{}, err
		}
		spec = old.Spec
		changesRules := len(in.Add)+len(in.Remove) > 0
		switch {
		case in.Name == "" && in.Note == "" && in.URL == "" && !changesRules:
			return entry{}, errUnchanged
		case in.URL != "" && spec.Kind != remote:
			return entry{}, fmt.Errorf("“%s”是自定义规则集，没有下载地址", spec.Name)
		case changesRules && spec.Kind != manual:
			return entry{}, fmt.Errorf("“%s”是远程规则集，不能添加或删除其中的规则。可以在草稿中把规则写在引用它的规则前面", spec.Name)
		}
		if err := t.changes(ctx, key, old.Id, spec.Name, old.Users); err != nil {
			return entry{}, err
		}
	}
	if in.Name != "" {
		spec.Name = in.Name
	}
	if in.Note != "" {
		spec.Note = in.Note
	}
	if in.URL != "" {
		spec.Url = in.URL
	}
	if spec.Kind == manual {
		var err error
		if spec.Text, err = ruleset.Change(spec.Text, in.Remove, in.Add); err != nil {
			return entry{}, err
		}
	}
	set, err := t.putRuleSet(ctx, old, spec, in.URL != "")
	if err != nil {
		return entry{}, err
	}
	return t.tell(ctx, key, setEntry(set))
}

// putRuleSet saves a rule set as putSource does a source.
func (t *tools) putRuleSet(ctx context.Context, old *v1.RuleSet, spec *v1.RuleSetSpec, moved bool) (*v1.RuleSet, error) {
	var set *v1.RuleSet
	if old == nil {
		reply, err := t.sets.CreateRuleSet(ctx, &v1.CreateRuleSetRequest{Spec: spec})
		if err != nil {
			return nil, err
		}
		set = reply.RuleSet
	} else {
		reply, err := t.sets.UpdateRuleSet(ctx, &v1.UpdateRuleSetRequest{Id: old.Id, Rev: old.Rev, Spec: spec})
		if err != nil {
			return nil, err
		}
		set = reply.RuleSet
	}
	if !moved {
		return set, nil
	}
	reply, err := t.sets.RefreshRuleSet(ctx, &v1.RefreshRuleSetRequest{Id: set.Id})
	return reply.GetRuleSet(), err
}

func (t *tools) refreshEntry(ctx context.Context, key auth.MCPKey, in refArg) (entry, error) {
	src, set, err := t.lookup(ctx, key, in.Ref)
	switch {
	case err != nil:
		return entry{}, err
	case src.GetSpec().GetKind() == v1.SourceKind_SOURCE_KIND_NODES, set.GetSpec().GetKind() == v1.RuleSetKind_RULE_SET_KIND_MANUAL:
		return entry{}, errors.New("它直接写在 Mio 中，不需要更新")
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
		_, err = t.sources.DeleteSource(ctx, &v1.DeleteSourceRequest{Id: src.Id})
		return deleted{src.Spec.Name}, err
	}
	_, err = t.sets.DeleteRuleSet(ctx, &v1.DeleteRuleSetRequest{Id: set.Id})
	return deleted{set.Spec.Name}, err
}
