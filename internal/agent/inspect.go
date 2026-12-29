package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/source"
)

// report is what is in a config, and what is wrong with it. Only a key that
// can read it gets more than numbers, as the rest quotes it.
type report struct {
	edition
	Nodes    int `json:"nodes"`
	Groups   int `json:"groups"`
	Rules    int `json:"rules"`
	RuleSets int `json:"rule_sets"`
	Errors   int `json:"errors"`
	Warnings int `json:"warnings"`
	// Issues are the errors, then the warnings, as far as there is room.
	Issues  []issue        `json:"issues,omitempty"`
	Members []groupMembers `json:"group_members,omitempty"`

	// errors are all there are.
	errors []issue
	// unreadable says that there is no config in the text.
	unreadable bool
	// tidied is what would move to the library.
	tidied *tidied
}

type issue struct {
	Level   string `json:"level"`
	Line    int32  `json:"line,omitempty"`
	Place   string `json:"place,omitempty"`
	Message string `json:"message"`
	// Fix is what to do about it, when Mio knows.
	Fix string `json:"fix,omitempty"`

	code string
	// tidies says that it is over once the library has what the text writes
	// itself.
	tidies bool
}

type groupMembers struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Count int    `json:"count"`
	// First are the first of them.
	First []string `json:"first"`
	// Pending are the sources whose nodes are not known yet.
	Pending []string `json:"pending,omitempty"`
}

const (
	// maxIssues is how many issues a report lists.
	maxIssues = 50
	// maxFirst is how many members of a group it names.
	maxFirst = 5
)

func (t *tools) inspect(ctx context.Context, key auth.MCPKey, in textArg) (report, error) {
	of, err := t.edition(ctx, key, in)
	if err != nil {
		return report{}, err
	}
	return t.report(ctx, of, false)
}

// report inspects a text as publishing does, or what would become of it when
// it is tidied.
func (t *tools) report(ctx context.Context, of edition, tidy bool) (report, error) {
	ask := &v1.InspectRequest{Text: of.text, Wait: true}
	if tidy {
		ask.Adopt = &of.Profile
	}
	reply, err := t.config.Inspect(ctx, ask)
	if err != nil {
		return report{}, err
	}
	ins, out := reply.Inspection, report{edition: of, tidied: tidiedOf(of.text, reply.Adopted)}
	if reply.Adopted != nil {
		of.text = reply.Adopted.Text
	}
	errs, warnings := t.issues(ins)
	out.Nodes, out.Groups, out.RuleSets = len(ins.Nodes), len(ins.Groups), len(ins.RuleSets)
	out.Errors, out.Warnings = len(errs), len(warnings)
	out.errors, out.unreadable = errs, ins.Error != nil
	reads := t.access.Allows(auth.MCPRead)
	if reads {
		out.Issues = slices.Concat(errs, warnings)
		out.Issues = out.Issues[:min(len(out.Issues), maxIssues)]
	}
	c, err := profile.Parse([]byte(of.text))
	if err != nil {
		return out, nil
	}
	for _, r := range c.Rules {
		if !r.Disabled {
			out.Rules++
		}
	}
	if reads {
		for _, g := range c.Groups {
			has := ins.Groups[g.Name]
			if g.Disabled {
				continue
			}
			out.Members = append(out.Members, groupMembers{g.Name, g.Type, len(has.GetMembers()),
				has.GetMembers()[:min(len(has.GetMembers()), maxFirst)], has.GetPending()})
		}
	}
	return out, nil
}

// fixTidy is what to do about nodes and rule sets that a config writes itself.
const fixTidy = "保存草稿时将 tidy 设为 true"

// issues are what is wrong with a config, the errors apart from the warnings.
func (t *tools) issues(ins *v1.Inspection) (errs, warnings []issue) {
	if e := ins.Error; e != nil {
		return []issue{{Level: "error", Line: e.Line, Message: "YAML 语法错误：" + e.Message}}, nil
	}
	for _, d := range ins.Diagnostics {
		i := issue{Level: "warning", Line: d.Line, Place: placeOf(d.Path), Message: d.Message, code: d.Code, tidies: d.Fix == profile.FixAdopt}
		switch {
		case i.tidies && t.access.Allows(auth.MCPEdit):
			i.Fix = fixTidy
		case i.tidies:
			i.Fix = "请用户在面板中选择“整理”"
		case d.Fix == profile.FixUDP:
			i.Fix = "在 proxy-providers 中为" + quoted(withoutUDP(ins.Nodes)) + "添加 override: {udp: true}"
		}
		if d.Level == v1.Severity_SEVERITY_ERROR {
			i.Level = "error"
			errs = append(errs, i)
		} else {
			warnings = append(warnings, i)
		}
	}
	return errs, warnings
}

// withoutUDP are the sources with nodes that take UDP as soon as it is turned
// on for them.
func withoutUDP(nodes []*v1.Node) (sources []string) {
	for _, n := range nodes {
		if _, off := node.WithoutUDP(node.Node{"type": n.Type}); off && !n.Udp && n.Provider != "" && !slices.Contains(sources, n.Provider) {
			sources = append(sources, n.Provider)
		}
	}
	return sources
}

// quoted writes some names after one another.
func quoted(names []string) string { return "“" + strings.Join(names, "”、“") + "”" }

// placeOf writes a path as "rules[3].rules[0]".
func placeOf(path []*v1.PathSegment) string {
	var b strings.Builder
	for i, part := range path {
		switch part := part.Segment.(type) {
		case *v1.PathSegment_Index:
			fmt.Fprintf(&b, "[%d]", part.Index)
		case *v1.PathSegment_Key:
			if i > 0 {
				b.WriteByte('.')
			}
			b.WriteString(part.Key)
		}
	}
	return b.String()
}

type resolveArg struct {
	textArg
	Destination string `json:"destination" jsonschema:"要测试的域名、网址或 IP"`
	Network     string `json:"network,omitempty" jsonschema:"tcp 或 udp，默认为 tcp"`
}

type decision struct {
	edition
	// Outbound is where the connection goes, unless one of the undecided rules
	// fits on the device.
	Outbound string `json:"outbound"`
	// Path is where that leads, by way of the members groups use by default.
	Path []string `json:"path,omitempty"`
	// Matched is false when it goes there because no rule fits.
	Matched bool   `json:"matched"`
	Line    int32  `json:"line,omitempty"`
	Rule    string `json:"rule,omitempty"`
	// RuleGroup and SubRules are what the rule is in.
	RuleGroup string `json:"rule_group,omitempty"`
	SubRules  string `json:"sub_rules,omitempty"`
	// Entry is what fits in a rule set or a Geo database.
	Entry          string       `json:"matched_entry,omitempty"`
	Undecided      int          `json:"undecided"`
	UndecidedRules []passedRule `json:"undecided_rules,omitempty"`
	SkippedRules   []passedRule `json:"skipped_rules,omitempty"`
	// Host and Addresses are what the rules see because of the config's hosts.
	Host      string   `json:"host,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
	// Mode is that of a config that does not go by rules.
	Mode string `json:"mode,omitempty"`
}

type passedRule struct {
	Line   int32  `json:"line"`
	Rule   string `json:"rule"`
	Reason string `json:"reason"`
}

// maxPassed is how many of the rules that were passed over a decision lists.
const maxPassed = 20

func passed(list []*v1.RuleMatch) []passedRule {
	return mapSlice(list[:min(len(list), maxPassed)], func(r *v1.RuleMatch) passedRule { return passedRule{r.Line, r.Rule, r.Reason} })
}

func (t *tools) resolve(ctx context.Context, key auth.MCPKey, in resolveArg) (decision, error) {
	of, err := t.edition(ctx, key, in.textArg)
	if err != nil {
		return decision{}, err
	}
	reads := t.access.Allows(auth.MCPRead)
	network := v1.Network_NETWORK_TCP
	if in.Network == "udp" {
		network = v1.Network_NETWORK_UDP
	}
	res, err := t.config.Resolve(ctx, &v1.ResolveRequest{Text: of.text, Destination: in.Destination, Network: network})
	if err != nil && !reads {
		// It may quote the config.
		return decision{}, errors.New("无法测试分流，请检查测试地址或配置")
	} else if err != nil {
		return decision{}, err
	}
	switch res.Mode {
	case "direct":
		return decision{edition: of, Outbound: "DIRECT", Mode: res.Mode}, nil
	case "global":
		return decision{edition: of, Outbound: "GLOBAL", Mode: res.Mode}, nil
	}
	out := decision{edition: of, Outbound: "DIRECT", Undecided: len(res.Unknown)}
	if m := res.Match; m != nil {
		out.Outbound, out.Matched, out.Line = m.Outbound, true, m.Line
	}
	if !reads {
		return out, nil
	}
	if m := res.Match; m != nil {
		out.Path, out.Rule, out.RuleGroup, out.SubRules, out.Entry = res.Way, m.Rule, m.Group, m.List, m.Detail
	}
	out.UndecidedRules, out.SkippedRules = passed(res.Unknown), passed(res.Skipped)
	if res.Asked != "" {
		out.Host = res.Host
	}
	if res.Host != "" {
		out.Addresses = res.Addresses
	}
	return out, nil
}

// noGroup says why a config offers no group of a name.
func noGroup(text, name string) error {
	c, err := profile.Parse([]byte(text))
	if err == nil && slices.ContainsFunc(c.Groups, func(g profile.Group) bool { return g.Name == name }) {
		return fmt.Errorf("策略组“%s”已停用", name)
	}
	return fmt.Errorf("策略组“%s”不存在", name)
}

// disabledBy says what has a node of the config switched off, "" for one that is
// not, and for one the library keeps back.
func disabledBy(off *v1.OffNode) string {
	switch {
	case off.InLibrary:
	case off.Dropped == v1.DropReason_DROP_REASON_DIALER:
		return exclusions[off.Dropped]
	case off.Dropped == v1.DropReason_DROP_REASON_DISABLED:
		return "config"
	}
	return ""
}

type listNodesArg struct {
	textArg
	Query  string `json:"query,omitempty" jsonschema:"仅列出名称包含该文本的节点"`
	Source string `json:"source,omitempty" jsonschema:"仅列出该来源的节点，填写 proxy-providers 中的键名"`
	Group  string `json:"group,omitempty" jsonschema:"仅列出该策略组的成员，按组内顺序排列"`
	Offset int    `json:"offset,omitempty" jsonschema:"跳过的数量，默认 0"`
	Limit  int    `json:"limit,omitempty" jsonschema:"返回的最大数量，默认 100，上限 500"`
}

type nodeItem struct {
	Name string `json:"name"`
	Type string `json:"type"`
	UDP  bool   `json:"udp"`
	// Source is the key it has in proxy-providers.
	Source string `json:"source,omitempty"`
}

// disabledNode is one that is switched off, which devices do without.
type disabledNode struct {
	Name   string `json:"name"`
	Source string `json:"source,omitempty"`
	// By is what does that: the config, or that there is nothing the node could
	// connect through.
	By string `json:"disabled_by"`
}

type nodeList struct {
	edition
	Total    int            `json:"total"`
	Nodes    []nodeItem     `json:"nodes"`
	Disabled []disabledNode `json:"disabled,omitempty"`
	// Others are the members of the group that are no nodes.
	Others []string `json:"other_members,omitempty"`
	// Missing says of which sources there are no nodes, and why.
	Missing []string `json:"missing,omitempty"`
}

func (t *tools) listNodes(ctx context.Context, key auth.MCPKey, in listNodesArg) (nodeList, error) {
	of, err := t.edition(ctx, key, in.textArg)
	if err != nil {
		return nodeList{}, err
	}
	limit, err := limited(in.Limit, 100, 500)
	if err != nil {
		return nodeList{}, err
	}
	reply, err := t.config.Inspect(ctx, &v1.InspectRequest{Text: of.text, Wait: true})
	if err != nil {
		return nodeList{}, err
	}
	ins, out := reply.Inspection, nodeList{edition: of, Nodes: []nodeItem{}}
	if e := ins.Error; e != nil {
		return nodeList{}, fmt.Errorf("配置有语法错误，第 %d 行：%s", e.Line, e.Message)
	}
	nodes := ins.Nodes
	if in.Group != "" {
		group := ins.Groups[in.Group]
		if group == nil {
			return nodeList{}, noGroup(of.text, in.Group)
		}
		known := map[string]*v1.Node{}
		for _, n := range nodes {
			known[n.Name] = n
		}
		nodes = nil
		for _, name := range group.Members {
			if n := known[name]; n != nil {
				nodes = append(nodes, n)
			} else {
				out.Others = append(out.Others, name)
			}
		}
	}
	if in.Source != "" && ins.Providers[in.Source] == nil {
		return nodeList{}, fmt.Errorf("proxy-providers 中没有“%s”", in.Source)
	}
	query := strings.ToLower(strings.TrimSpace(in.Query))
	asked := func(n *v1.Node) bool {
		return (in.Source == "" || n.Provider == in.Source) && strings.Contains(strings.ToLower(n.Name), query)
	}
	for _, n := range nodes {
		if !asked(n) {
			continue
		}
		if out.Total++; out.Total > in.Offset && len(out.Nodes) < limit {
			out.Nodes = append(out.Nodes, nodeItem{n.Name, n.Type, n.Udp, n.Provider})
		}
	}
	for _, off := range ins.Off {
		if by := disabledBy(off); by != "" && in.Group == "" && asked(off.Node) && len(out.Disabled) < limit {
			out.Disabled = append(out.Disabled, disabledNode{off.Node.Name, off.Node.Provider, by})
		}
	}
	absent := []string{profile.Unavailable, profile.MissingSource, profile.SwitchedOff}
	for _, d := range ins.Diagnostics {
		if slices.Contains(absent, d.Code) && strings.HasPrefix(placeOf(d.Path), "proxy-providers.") {
			out.Missing = append(out.Missing, d.Message)
		}
	}
	// Whoever switched a source off in the config is not told of it as a problem.
	if c, err := profile.Parse([]byte(of.text)); err == nil {
		sources, _, err := t.known(ctx, key)
		if err != nil {
			return nodeList{}, err
		}
		names := map[string]string{}
		for _, src := range sources {
			names[source.Ref(src.Id)] = src.Spec.Name
		}
		for _, p := range c.Named(names, nil).ProxyProviders {
			if p.Disabled {
				out.Missing = append(out.Missing, "来源“"+p.Name+"”已停用")
			}
		}
	}
	return out, nil
}
