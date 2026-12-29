package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/textproto"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/node"
)

// given is a setting that may be left out, which changes nothing. That is not
// the same as null, which takes it away.
type given[T any] struct {
	set   bool
	value T
}

// some is a setting there is something of.
func some[T comparable](value T) given[T] {
	var none T
	return given[T]{value != none, value}
}

func (g given[T]) IsZero() bool { return !g.set }

func (g given[T]) MarshalJSON() ([]byte, error) { return json.Marshal(g.value) }

func (g *given[T]) UnmarshalJSON(data []byte) error {
	g.set = true
	return json.Unmarshal(data, &g.value)
}

// or is the setting, or what it was when it is left out.
func (g given[T]) or(was T) T {
	if g.set {
		return g.value
	}
	return was
}

// settingSchemas describe the settings that can be left out.
var settingSchemas = map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[given[int32]]():               nullable[int32](),
	reflect.TypeFor[given[string]]():              nullable[string](),
	reflect.TypeFor[given[*bool]]():               nullable[bool](),
	reflect.TypeFor[given[[]replacement]]():       nullable[[]replacement](),
	reflect.TypeFor[given[map[string][]string]](): nullable[map[string][]string](),
	reflect.TypeFor[given[map[string]*string]]():  nullable[map[string]*string](),
}

func nullable[T any]() *jsonschema.Schema {
	schema, err := jsonschema.For[*T](nil)
	if err != nil {
		panic(err)
	}
	return schema
}

// sourceSettings are those of a source in the library, by the names that a
// config has for them.
type sourceSettings struct {
	Interval      given[int32]               `json:"interval,omitzero" jsonschema:"订阅的更新间隔，单位：秒，默认 3600"`
	Filter        given[string]              `json:"filter,omitzero" jsonschema:"仅保留名称匹配的节点，使用正则表达式，多个以反引号分隔"`
	ExcludeFilter given[string]              `json:"exclude-filter,omitzero" jsonschema:"排除名称匹配的节点，格式与 filter 相同。仅停用个别节点时，请使用 change_nodes"`
	ExcludeType   given[string]              `json:"exclude-type,omitzero" jsonschema:"排除这些协议的节点，例如 ss|vmess"`
	Flag          given[string]              `json:"flag,omitzero" jsonschema:"add 按节点名称识别地区并添加国旗，remove 移除名称中的国旗"`
	Override      nodeOverride               `json:"override,omitzero" jsonschema:"覆写所有节点的名称和连接参数"`
	Proxy         given[string]              `json:"proxy,omitzero" jsonschema:"Mio 下载订阅时使用的代理，例如 http://proxy.example.com:7890，仅支持公网地址"`
	Header        given[map[string][]string] `json:"header,omitzero" jsonschema:"下载订阅时的请求头，例如 {User-Agent: [clash.meta]}。未填写的请求头保持不变，null 表示移除"`
	Script        given[string]              `json:"script,omitzero" jsonschema:"解析脚本。url 返回网页或接口数据而不是订阅时，使用 JavaScript 从中提取节点，格式见 mio_config_guide"`
	Variables     given[map[string]*string]  `json:"variables,omitzero" jsonschema:"解析脚本通过 env 读取的变量，例如 {region: US}。未填写的变量保持不变，null 表示移除"`
	Secrets       given[map[string]*string]  `json:"secrets,omitzero" jsonschema:"解析脚本通过 env 读取的保密变量，例如 {password: xxx}，保存后不再返回其值。可由用户在面板中填写"`
}

type nodeOverride struct {
	Prefix     given[string]        `json:"additional-prefix,omitzero" jsonschema:"名称前缀"`
	Suffix     given[string]        `json:"additional-suffix,omitzero" jsonschema:"名称后缀"`
	Names      given[[]replacement] `json:"proxy-name,omitzero" jsonschema:"按顺序替换名称中的文本，将覆盖原有的整个列表"`
	UDP        given[*bool]         `json:"udp,omitzero"`
	TFO        given[*bool]         `json:"tfo,omitzero"`
	MPTCP      given[*bool]         `json:"mptcp,omitzero"`
	Unverified given[*bool]         `json:"skip-cert-verify,omitzero"`
	MLKEM      given[*bool]         `json:"support-x25519mlkem768,omitzero" jsonschema:"REALITY 后量子密钥交换，适用情况见 mio_config_guide"`
}

type replacement struct {
	Pattern string `json:"pattern" jsonschema:"正则表达式"`
	Target  string `json:"target" jsonschema:"替换后的文本，可用 $1 引用表达式中的分组"`
}

// switches are the settings that every node of a source gets the same of.
func (o *nodeOverride) switches() map[string]*given[*bool] {
	return map[string]*given[*bool]{"udp": &o.UDP, "tfo": &o.TFO, "mptcp": &o.MPTCP, "skip-cert-verify": &o.Unverified, node.MLKEM: &o.MLKEM}
}

var flags = map[string]v1.FlagMode{
	"":              v1.FlagMode_FLAG_MODE_UNSPECIFIED,
	node.FlagAdd:    v1.FlagMode_FLAG_MODE_ADD,
	node.FlagRemove: v1.FlagMode_FLAG_MODE_REMOVE,
}

// settingsOf are the settings of a source, and the names of those that nobody
// is told: a proxy or a header may have a password in it, and some variables of
// a script are secret. The script itself is for those who get to see the
// passwords of nodes.
func settingsOf(spec *v1.SourceSpec, passwords bool) (out sourceSettings, hidden []string) {
	out = sourceSettings{
		Interval: some(spec.IntervalSeconds), Filter: some(spec.Filter), ExcludeFilter: some(spec.ExcludeFilter), ExcludeType: some(spec.ExcludeType),
		Override: nodeOverride{Prefix: some(spec.Prefix), Suffix: some(spec.Suffix)},
	}
	for name, mode := range flags {
		if mode == spec.Flag {
			out.Flag = some(name)
		}
	}
	if len(spec.Rename) > 0 {
		out.Override.Names = given[[]replacement]{true, mapSlice(spec.Rename, func(r *v1.Rename) replacement { return replacement{r.Pattern, r.Target} })}
	}
	for name, to := range out.Override.switches() {
		if on, ok := spec.Set[name]; ok {
			*to = given[*bool]{true, &on}
		}
	}
	if u, err := url.Parse(spec.Proxy); err == nil && u.User == nil {
		out.Proxy = some(spec.Proxy)
	} else {
		hidden = append(hidden, "proxy")
	}
	for _, name := range slices.Sorted(maps.Keys(spec.Header)) {
		if textproto.CanonicalMIMEHeaderKey(name) == "User-Agent" {
			out.Header = given[map[string][]string]{true, map[string][]string{name: spec.Header[name].Values}}
		} else {
			hidden = append(hidden, "header."+name)
		}
	}
	switch {
	case passwords:
		out.Script = some(spec.Script)
	case spec.Script != "":
		hidden = append(hidden, "script")
	}
	told := map[string]*string{}
	for _, name := range slices.Sorted(maps.Keys(spec.Variables)) {
		if v := spec.Variables[name]; v.Secret {
			hidden = append(hidden, "secrets."+name)
		} else {
			told[name] = &v.Value
		}
	}
	out.Variables = given[map[string]*string]{len(told) > 0, told}
	return out, hidden
}

// downloads reports whether there is any for the download of a source.
func (s sourceSettings) downloads() bool {
	return s.Interval.set || s.Proxy.set || s.Header.set || s.Script.set || s.Variables.set || s.Secrets.set
}

// change gives a source the settings that are not left out.
func (s sourceSettings) change(spec *v1.SourceSpec) error {
	spec.IntervalSeconds = s.Interval.or(spec.IntervalSeconds)
	spec.Filter = s.Filter.or(spec.Filter)
	spec.ExcludeFilter = s.ExcludeFilter.or(spec.ExcludeFilter)
	spec.ExcludeType = s.ExcludeType.or(spec.ExcludeType)
	spec.Prefix = s.Override.Prefix.or(spec.Prefix)
	spec.Suffix = s.Override.Suffix.or(spec.Suffix)
	spec.Proxy = s.Proxy.or(spec.Proxy)
	if s.Flag.set {
		mode, ok := flags[s.Flag.value]
		if !ok {
			return fmt.Errorf("flag 仅支持 add 或 remove，当前为“%s”", s.Flag.value)
		}
		spec.Flag = mode
	}
	if s.Override.Names.set {
		spec.Rename = mapSlice(s.Override.Names.value, func(r replacement) *v1.Rename { return &v1.Rename{Pattern: r.Pattern, Target: r.Target} })
	}
	set := maps.Clone(spec.Set)
	for name, to := range s.Override.switches() {
		switch {
		case to.set && to.value == nil:
			delete(set, name)
		case to.set:
			if set == nil {
				set = map[string]bool{}
			}
			set[name] = *to.value
		}
	}
	spec.Set = set
	if s.Header.set && s.Header.value == nil {
		spec.Header = nil
	}
	for name, values := range s.Header.value {
		header := map[string]*v1.HeaderValues{}
		for was, values := range spec.Header {
			if !strings.EqualFold(was, name) {
				header[was] = values
			}
		}
		if len(values) > 0 {
			header[name] = &v1.HeaderValues{Values: values}
		}
		spec.Header = header
	}
	spec.Script = s.Script.or(spec.Script)
	if spec.Variables == nil {
		spec.Variables = map[string]*v1.Variable{}
	}
	setVariables(spec.Variables, s.Variables, false)
	setVariables(spec.Variables, s.Secrets, true)
	return nil
}

// setVariables changes those of a script that are secret, or those that are not.
// With a value, one of the others becomes one of these.
func setVariables(all map[string]*v1.Variable, to given[map[string]*string], secret bool) {
	if to.set && to.value == nil {
		maps.DeleteFunc(all, func(_ string, v *v1.Variable) bool { return v.Secret == secret })
	}
	for name, value := range to.value {
		if value != nil {
			all[name] = &v1.Variable{Value: *value, Secret: secret}
		} else if all[name].GetSecret() == secret {
			delete(all, name)
		}
	}
}
