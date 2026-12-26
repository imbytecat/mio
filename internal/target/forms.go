package target

import (
	"cmp"
	"math"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// A client refuses a whole file for one value it cannot read, or takes it and
// never works. So the settings the panel has a form for are read here first,
// the way their client does. The rest of a section is between the user and the
// client.

// form is how a value has to be written.
type form struct {
	// want says so, for messages.
	want string
	fits func(n *yaml.Node) bool
}

// plain are the forms of values that are nothing but a switch, a number or a
// text. Clients do not agree on what may be in quotes.
type plain struct{ toggle, number, text form }

func (p plain) of(kind string) form {
	switch kind {
	case Switch:
		return p.toggle
	case Number:
		return p.number
	}
	return p.text
}

// Mihomo reads the top of its config as YAML, and its groups out of what that
// comes to: there, a number may be in quotes, and "yes" is a text.
var (
	mihomoValues = plain{
		toggle: form{"true 或 false，不加引号", decodes[bool]},
		number: form{"整数，不加引号", decodes[int]},
		text:   said("单个值", anyText),
	}
	mihomoGroupValues = plain{
		toggle: form{"true 或 false，不加引号", func(n *yaml.Node) bool { return isA(n, "!!bool", "!!int") }},
		number: form{"整数", func(n *yaml.Node) bool {
			_, err := strconv.ParseInt(n.Value, 0, 0)
			return isA(n, "!!int", "!!float") || isA(n, "!!str") && err == nil
		}},
		text: form{"文本", func(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && !isA(n, "!!bool") }},
	}

	networkForm = said("IP 网段，例如 192.168.0.0/16", isNetwork)
	portsForm   = said("端口或端口范围，例如 443 或 8000-9000", func(s string) bool {
		from, to, ranged := strings.Cut(s, "-")
		return isPort(from) && (!ranged || isPort(to))
	})
	namesForm  = said("域名、geosite:分类 或 rule-set:规则集", isNames)
	folderForm = said("配置目录里的一个子目录，例如 ui", func(s string) bool { return s == "" || filepath.IsLocal(s) })
	// Status codes are texts, or a number when there is only one.
	statusForm = form{"状态码，例如 204、200/204 或 200-299", func(n *yaml.Node) bool {
		return isA(n, "!!int") && decodes[uint16](n) || isA(n, "!!str") && isStatuses(n.Value)
	}}
)

// sing-box reads JSON, where a number is no text.
var (
	singboxValues = plain{
		toggle: form{"true 或 false，不加引号", func(n *yaml.Node) bool { return isA(n, "!!bool") }},
		number: form{uint32s, func(n *yaml.Node) bool { return isA(n, "!!int") && decodes[uint32](n) }},
		text:   quoted("文本，数字需要加引号", anyText),
	}

	markForm = form{uint32s, func(n *yaml.Node) bool {
		_, err := strconv.ParseUint(n.Value, 0, 32)
		return singboxValues.number.fits(n) || isString(n) && err == nil
	}}
	idleForm    = quoted("带单位的时长，例如 30m", lasts)
	timeoutForm = form{"带单位的时长，例如 5m", func(n *yaml.Node) bool { return singboxValues.number.fits(n) || idleForm.fits(n) }}
	subnetForm  = quoted("IP 地址或网段，例如 1.2.3.0/24", func(s string) bool { return isNetwork(s) || isAddress(s) })
)

const uint32s = "0 到 4294967295 之间的整数"

// dae reads everything as text, and lists as texts between commas.
var (
	daeValues = plain{
		toggle: joint("true 或 false", func(s string) bool { _, ok := daeSwitch(s); return ok }),
		text:   joint("文本", anyText),
	}

	intervalForm = joint("大于 0、带单位的时长，例如 30s", func(s string) bool { d, err := time.ParseDuration(s); return err == nil && d > 0 })
	durationForm = joint("带单位的时长，例如 50ms", func(s string) bool { d, err := time.ParseDuration(s); return err == nil && d >= 0 })
	versionForm  = joint("4 或 6", regexp.MustCompile(`^\d+$`).MatchString)
	policyForm   = joint("选择节点的方式，例如 min_moving_avg", func(s string) bool { return s != "" })
	resolverForm = joint("IP 和端口，例如 223.5.5.5:53", func(s string) bool {
		to, err := netip.ParseAddrPort(s)
		return s == "" || err == nil && to.Port() > 0
	})
	checkURLForm = joint("网址，后面可以用逗号加上它的 IP，例如 http://cp.cloudflare.com,1.1.1.1", located(func(s string) bool {
		u, err := url.Parse(s)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
	}))
	checkDNSForm = joint("地址和端口，后面可以用逗号加上它的 IP，例如 dns.google:53,8.8.8.8", located(func(s string) bool {
		host, port, err := net.SplitHostPort(s)
		return err == nil && host != "" && isPort(port)
	}))
	nameForm = joint("以字母或下划线开头，只包含英文、数字和 - _ . 的名称", daeName.MatchString)
)

// daeSwitch reads a switch as dae does.
func daeSwitch(s string) (on, ok bool) {
	switch strings.ToLower(s) {
	case "true", "t", "1", "yes", "y", "on":
		return true, true
	case "false", "f", "0", "no", "n", "off":
		return false, true
	}
	return false, false
}

// isA reports whether a value is of one of some kinds, by their YAML tags.
func isA(n *yaml.Node, tags ...string) bool {
	return n.Kind == yaml.ScalarNode && slices.Contains(tags, n.ShortTag())
}

// isString reports whether a value is a text in JSON, see writeScalar.
func isString(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && !isA(n, "!!null", "!!bool", "!!int", "!!float")
}

func decodes[T any](n *yaml.Node) bool { return n.Decode(new(T)) == nil }

// said is the form of values whose text is fine, quoted that of those that are
// a text besides, and joint that of those that may be a list as well.
func said(want string, fine func(string) bool) form {
	return form{want, func(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && fine(n.Value) }}
}

func quoted(want string, fine func(string) bool) form {
	return form{want, func(n *yaml.Node) bool { return isString(n) && fine(n.Value) }}
}

func joint(want string, fine func(string) bool) form {
	return form{want, func(n *yaml.Node) bool { text, ok := joinedText(n); return ok && fine(text) }}
}

func anyText(string) bool { return true }

// joinedText is a value as dae's lines have it.
func joinedText(n *yaml.Node) (string, bool) {
	var parts []string
	for _, item := range tree.Items(n) {
		if item.Kind != yaml.ScalarNode {
			return "", false
		}
		parts = append(parts, item.Value)
	}
	return strings.Join(parts, ","), true
}

func isPort(s string) bool {
	n, err := strconv.ParseUint(s, 10, 16)
	return err == nil && n > 0
}

func isNetwork(s string) bool {
	_, err := netip.ParsePrefix(s)
	return err == nil
}

// located reads what is behind the first comma as addresses.
func located(fine func(string) bool) func(string) bool {
	return func(s string) bool {
		first, more, _ := strings.Cut(s, ",")
		if !fine(first) {
			return false
		}
		for ip := range strings.SplitSeq(more, ",") {
			if ip = strings.TrimSpace(ip); ip != "" && !isAddress(ip) {
				return false
			}
		}
		return true
	}
}

// isNames reports whether Mihomo can compare names with a text. That may be
// anything, as programs send names no domain could have, but wildcards have
// their places.
func isNames(s string) bool {
	if kind, list, ok := strings.Cut(s, ":"); ok && (strings.EqualFold(kind, "geosite") || strings.EqualFold(kind, "rule-set")) {
		return list != ""
	}
	labels := strings.Split(s, ".")
	for i, l := range labels {
		if l == "*" || (l == "" || l == "+") && i == 0 && len(labels) > 1 {
			continue
		}
		if l == "" || strings.ContainsAny(l, "+*") {
			return false
		}
	}
	return strings.TrimSpace(s) == s
}

// isStatuses reads ranges of numbers, which Mihomo takes 28 of.
func isStatuses(s string) bool {
	s = strings.TrimSpace(s)
	list := strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == ',' })
	return s == "*" || len(list) <= 28 && !slices.ContainsFunc(list, func(part string) bool { return !statusRange.MatchString(part) })
}

var statusRange = regexp.MustCompile(`^\s*\d{1,9}\s*(-\s*\d{1,9}\s*)?$`)

// lasts reports whether a text is a duration for sing-box, see durationOf.
func lasts(s string) bool { return durationOf(s) >= 0 }

var days = regexp.MustCompile(`(\d+(?:\.\d*)?|\.\d+)d`)

// durationOf reads a duration, which sing-box also counts in days; -1 for what
// is none.
func durationOf(s string) time.Duration {
	d, err := time.ParseDuration(days.ReplaceAllStringFunc(s, func(part string) string {
		n, _ := strconv.ParseFloat(strings.TrimSuffix(part, "d"), 64)
		return strconv.FormatFloat(min(n*24, math.MaxInt32), 'f', -1, 64) + "h"
	}))
	if err != nil || d < 0 {
		return -1
	}
	return d
}

// Check finds what the client could not read in the sections of a config, and
// words for it that Mio does not know.
func (t *Target) Check(c *profile.Config) []profile.Diagnostic {
	var out []profile.Diagnostic
	check := func(section *yaml.Node, as shape, settings []Setting, values plain, whose string, base ...any) {
		if section == nil {
			return
		}
		found := as.faults(section, merge, t.Name)
		for _, s := range settings {
			found = append(found, s.faults(section, values, t.Name)...)
		}
		for _, f := range found {
			path := slices.Clone(base)
			for _, key := range f.path {
				path = append(path, key)
			}
			d := profile.Diagnostic{Level: f.level, Path: append(path, f.item...), Line: f.line,
				Message: whose + strings.Join(slices.Concat([]string{t.ID}, f.path), ".") + f.text}
			// Settings beside each other have the way to them in common.
			if !slices.ContainsFunc(out, func(known profile.Diagnostic) bool { return known.Line == d.Line && known.Message == d.Message }) {
				out = append(out, d)
			}
		}
	}
	var settings []Setting
	for _, group := range t.Settings {
		settings = append(settings, group.Settings...)
	}
	check(c.Section(t.ID), t.shape, settings, t.values, "", t.ID)
	for _, g := range c.Groups {
		section := g.Section(t.ID)
		// The others are left out, see notes.section.
		own := slices.DeleteFunc(slices.Clone(t.GroupSettings), func(s Setting) bool { return !s.fits(g.Type, g.Strategy) && !typed(section) })
		check(section, t.groupShape, own, t.groupValues, "策略组「"+g.Name+"」的 ", "proxy-groups", g.Index, t.ID)
	}
	slices.SortStableFunc(out, func(a, b profile.Diagnostic) int { return cmp.Compare(a.Line, b.Line) })
	return out
}

// fault is something wrong in a section: what to say of it after its name.
type fault struct {
	level, text string
	line        int
	// path leads there, by the names of settings and entries, and item is the
	// one of a list, when it is about that.
	path []string
	item []any
}

// faults finds what is wrong with a setting in a section.
func (s Setting) faults(section *yaml.Node, values plain, client string) []fault {
	var out []fault
	s.each(section, func(n *yaml.Node, path []string) {
		found := []fault{{level: "error", text: profile.Needs(aBlock.want), line: n.Line}}
		if len(path) == len(s.Path) {
			found = s.wrong(n, values, client)
		}
		for _, f := range found {
			f.path = path
			out = append(out, f)
		}
	})
	return out
}

// wrong finds what is wrong with the value a section has for a setting.
func (s Setting) wrong(n *yaml.Node, values plain, client string) []fault {
	f := s.form
	if f.fits == nil {
		f = values.of(s.Kind)
	}
	switch text, _ := joinedText(n); {
	case tree.IsNull(n):
		return nil
	case s.Kind == List && n.Kind == yaml.MappingNode:
		return []fault{{level: "error", text: profile.Needs(lists), line: n.Line}}
	case s.Kind == List:
		var out []fault
		for i, item := range tree.Items(n) {
			if !f.fits(item) {
				wrong := fault{level: "error", text: profile.Inside(item.Value, f.want), line: item.Line}
				if item != n {
					wrong.item = []any{i}
				}
				out = append(out, wrong)
			}
		}
		return out
	case !f.fits(n):
		return []fault{{level: "error", text: profile.Needs(f.want), line: n.Line}}
	case s.Kind == Choice && !s.knows(text):
		return []fault{{level: "warning", text: " 的值「" + text + "」不是已知的选项，会原样交给 " + client, line: n.Line}}
	}
	return nil
}

// knows reports whether a choice may be a word.
func (s Setting) knows(word string) bool {
	return s.Also[word] != "" || s.words != nil && s.words.MatchString(word) || slices.ContainsFunc(s.Options, func(o Option) bool {
		return o.Value == word || s.AnyCase && strings.EqualFold(o.Value, word)
	})
}

// each goes through the values a section has for a setting, whatever the signs
// on its keys say. Where something on the way has no keys, that comes instead,
// with the ones that lead to it.
func (s Setting) each(section *yaml.Node, fn func(n *yaml.Node, keys []string)) {
	var walk func(n *yaml.Node, depth int)
	walk = func(n *yaml.Node, depth int) {
		switch {
		case n == nil || depth < len(s.Path) && tree.IsNull(n):
		case depth == len(s.Path):
			fn(n, s.Path)
		case n.Kind == yaml.MappingNode:
			for value := range signed(n, s.Path[depth]) {
				walk(value, depth+1)
			}
		case n.Kind == yaml.SequenceNode:
			if key := nameKey(n); key != "" {
				if i := named(n, key, s.Path[depth]); i >= 0 {
					walk(n.Content[i], depth+1)
				}
			}
		default:
			fn(n, s.Path[:depth])
		}
	}
	walk(section, 0)
}
