// Package engine builds device configurations and replays the same ordered rules offline.
package engine

import (
	"bytes"
	_ "embed"
	"errors"
	"io"

	"go.yaml.in/yaml/v3"
)

// Seed is the factory document used only when initializing an empty store.
//
//go:embed seed.yaml
var Seed []byte

const documentVersion = 2

var errDocumentVersion = errors.New("只支持 version: 2 的配置文档")

func decodeYAML(data []byte, dst any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("请检查 YAML 的缩进、字段名称和类型，只能导入一份配置")
	}
	return nil
}

func ReadDocument(data []byte) (*Document, error) {
	var d Document
	if err := decodeYAML(data, &d); err != nil {
		if d.Version != 0 && d.Version != documentVersion {
			return nil, errDocumentVersion
		}
		return nil, err
	}
	if err := Validate(&d); err != nil {
		return nil, err
	}
	return &d, nil
}

type Document struct {
	Version       int            `json:"version" yaml:"version"`
	Sources       []Source       `json:"sources" yaml:"sources"`
	Subscriptions []Subscription `json:"subscriptions" yaml:"subscriptions"`
	Roles         []Role         `json:"roles" yaml:"roles"`
	Pools         []Pool         `json:"pools" yaml:"pools"`
	Groups        []Group        `json:"groups" yaml:"groups"`
	Policies      []Policy       `json:"policies" yaml:"policies"`
	Sections      []Section      `json:"sections" yaml:"sections"`
	Fallback      Fallback       `json:"fallback" yaml:"fallback"`
	RuleSets      []RuleSet      `json:"ruleSets" yaml:"ruleSets"`
	Overrides     []Override     `json:"overrides" yaml:"overrides"`
	Expectations  []Expectation  `json:"expectations" yaml:"expectations"`
	Mihomo        map[string]any `json:"mihomo" yaml:"mihomo"`
	Tailnet       string         `json:"tailnet" yaml:"tailnet"`
	Refresh       Refresh        `json:"refresh" yaml:"refresh"`
}

type Role struct {
	Name  string `json:"name" yaml:"name"`
	Title string `json:"title" yaml:"title"`
	Note  string `json:"note" yaml:"note"`
	Via   string `json:"via" yaml:"via"`
}

type Pool struct {
	Name     string   `json:"name" yaml:"name"`
	Note     string   `json:"note" yaml:"note"`
	Roles    []string `json:"roles" yaml:"roles"`
	Except   []string `json:"except" yaml:"except"`
	Country  string   `json:"country" yaml:"country"`
	Keywords []string `json:"keywords" yaml:"keywords"`
}

type Group struct {
	Name         string `json:"name" yaml:"name"`
	Type         string `json:"type" yaml:"type" jsonschema:"代理组类型，取值和适用参数见 state.groupTypes"`
	GroupOptions `yaml:",inline"`
	Pool         string   `json:"pool" yaml:"pool"`
	Sources      []string `json:"sources,omitempty" yaml:"sources,omitempty"`
	Prepend      []string `json:"prepend" yaml:"prepend"`
	Append       []string `json:"append" yaml:"append"`
	Note         string   `json:"note" yaml:"note"`
}

type Policy struct {
	Name   string             `json:"name" yaml:"name"`
	Title  string             `json:"title" yaml:"title"`
	Note   string             `json:"note" yaml:"note"`
	Groups map[string]Options `json:"groups,omitempty" yaml:"groups"`
}

// A nil list inherits the group default. An explicit empty list clears it.
type Options struct {
	Prepend []string `json:"prepend" yaml:"prepend"`
	Append  []string `json:"append" yaml:"append"`
}

type Section struct {
	BeforeOverrides bool    `json:"beforeOverrides" yaml:"beforeOverrides"`
	Name            string  `json:"name" yaml:"name"`
	Title           string  `json:"title" yaml:"title"`
	Note            string  `json:"note" yaml:"note"`
	Routes          []Route `json:"routes" yaml:"routes"`
}

type Route struct {
	Set    string `json:"set,omitempty" yaml:"set,omitempty"`
	Rule   string `json:"rule,omitempty" yaml:"rule,omitempty"`
	Target string `json:"target" yaml:"target"`
}

type Fallback struct {
	China string `json:"china" yaml:"china"`
	Other string `json:"other" yaml:"other"`
}

type RuleSet struct {
	Name   string `json:"name" yaml:"name"`
	Title  string `json:"title" yaml:"title"`
	Note   string `json:"note" yaml:"note"`
	Rules  string `json:"rules" yaml:"rules"`
	URL    string `json:"url" yaml:"url"`
	Format string `json:"format" yaml:"format"`
}

type Expectation struct {
	Host     string  `json:"host" yaml:"host"`
	Target   *string `json:"target" yaml:"target"`
	Upstream bool    `json:"upstream" yaml:"upstream"`
}

type Override struct {
	Host              string `json:"host" yaml:"host"`
	Target            string `json:"target" yaml:"target"`
	IncludeSubdomains bool   `json:"includeSubdomains" yaml:"includeSubdomains"`
	ExpiresAt         int64  `json:"expiresAt" yaml:"expiresAt"`
}

type Refresh struct {
	LocalRulesOnly bool `json:"localRulesOnly" yaml:"localRulesOnly"`
	Nodes          int  `json:"nodes" yaml:"nodes"`
	Rules          int  `json:"rules" yaml:"rules"`
}

// An omitted list inherits the group default. An explicit [] clears it.
func (o Options) MarshalYAML() (any, error) {
	v := map[string][]string{}
	if o.Prepend != nil {
		v["prepend"] = o.Prepend
	}
	if o.Append != nil {
		v["append"] = o.Append
	}
	return v, nil
}
