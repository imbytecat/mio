package engine

import (
	"errors"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Only rules and their routing structure are portable. Upstream addresses,
// source credentials, personal overrides, DNS and arbitrary Mihomo options stay local.
type routingTemplate struct {
	Version  int       `yaml:"version"`
	Roles    []Role    `yaml:"roles"`
	Pools    []Pool    `yaml:"pools"`
	Groups   []Group   `yaml:"groups"`
	Policies []Policy  `yaml:"policies"`
	Sections []Section `yaml:"sections"`
	Fallback Fallback  `yaml:"fallback"`
	Sets     []RuleSet `yaml:"ruleSets"`
}

func ruleLines(set RuleSet, body string) ([]string, error) {
	if set.URL != "" && body == "" {
		return nil, errors.New("远程规则尚无快照，请先刷新")
	}
	items, err := readPredicates(set, body)
	if err != nil {
		return nil, err
	}
	lines := make([]string, len(items))
	for i, p := range items {
		lines[i] = p.line("")
	}
	return lines, nil
}

// RuleText exposes the effective classical conditions for viewing or converting a list.
func RuleText(set RuleSet, body string) (string, error) {
	lines, err := ruleLines(set, body)
	if err != nil {
		return "", err
	}
	return strings.Join(lines, "\n"), nil
}

func RuleProvider(set RuleSet, body string) ([]byte, error) {
	lines, err := ruleLines(set, body)
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(struct {
		Payload []string `yaml:"payload"`
	}{lines})
}

func Template(d *Document, bodies map[string]string) ([]byte, error) {
	t := routingTemplate{Version: documentVersion, Roles: d.Roles, Pools: d.Pools, Groups: slices.Clone(d.Groups), Policies: d.Policies, Fallback: d.Fallback}
	for i := range t.Groups {
		t.Groups[i].Sources = nil
		t.Groups[i].URL = ""
		t.Groups[i].Icon = ""
	}
	included := map[string]bool{}
	for _, set := range d.RuleSets {
		if set.URL != "" && d.Refresh.LocalRulesOnly {
			continue
		}
		text, err := RuleText(set, bodies[set.Name])
		if err != nil {
			return nil, err
		}
		t.Sets = append(t.Sets, RuleSet{Name: set.Name, Title: set.Title, Rules: text})
		included[set.Name] = true
	}
	for _, sec := range d.Sections {
		routes := make([]Route, 0, len(sec.Routes))
		for _, route := range sec.Routes {
			if route.Rule != "" || included[route.Set] {
				routes = append(routes, route)
			}
		}
		sec.Routes = routes
		t.Sections = append(t.Sections, sec)
	}
	return yaml.Marshal(t)
}

// ApplyTemplate updates a draft. Validate the complete document afterwards so
// existing subscriptions and their roles must still resolve before publication.
func ApplyTemplate(d *Document, data []byte) error {
	var t routingTemplate
	if err := decodeYAML(data, &t); err != nil {
		return err
	}
	if t.Version != documentVersion {
		return errDocumentVersion
	}
	for _, g := range t.Groups {
		if len(g.Sources) > 0 {
			return errors.New("分享模板不能绑定本机节点来源")
		}
	}
	for _, set := range t.Sets {
		if set.URL != "" {
			return errors.New("分享模板只接受本地规则，不能包含上游地址")
		}
	}
	d.Roles, d.Pools, d.Groups, d.Policies = t.Roles, t.Pools, t.Groups, t.Policies
	d.Sections, d.Fallback, d.RuleSets = t.Sections, t.Fallback, t.Sets
	return nil
}
