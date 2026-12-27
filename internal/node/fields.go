package node

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// errIgnore marks an entry that is not a proxy (direct, reject, selector…).
// Such entries are structure of the source config, not nodes lost, so they
// are not reported.
var errIgnore = errors.New("not a proxy")

// unsupported reports a setting a node here has no place for. Taking the
// node without it would silently change how it behaves, so it is skipped.
func unsupported(what string) error {
	if what != "" && what[0] < utf8.RuneSelf {
		what = " " + what
	}
	return errors.New("暂不支持" + what)
}

// fields reads the settings of one entry and remembers which were used, so
// that a setting nobody mapped is reported instead of dropped.
type fields struct {
	m    map[string]any
	used map[string]bool
	// err is about a setting that could not be read, for done to report.
	err error
}

func newFields(m map[string]any) *fields { return &fields{m: m, used: map[string]bool{}} }

// get returns the first of keys that is set to something. Every key listed
// counts as used, as aliases of one setting are consumed together.
func (f *fields) get(keys ...string) (any, bool) {
	var found any
	var ok bool
	for _, k := range keys {
		f.used[k] = true
		if v, has := f.m[k]; has && !ok && !isEmpty(v) {
			found, ok = v, true
		}
	}
	return found, ok
}

func isEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	}
	return false
}

// isZero is an empty value or one that switches nothing on, which an
// unused setting may have without changing a node.
func isZero(v any) bool {
	switch x := v.(type) {
	case bool:
		return !x
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "" || s == "false" || s == "0"
	case float64:
		return x == 0
	case map[string]any:
		return len(x) == 0
	}
	return isEmpty(v)
}

func (f *fields) has(keys ...string) bool { _, ok := f.get(keys...); return ok }

func (f *fields) str(keys ...string) string { return strings.TrimSpace(f.secret(keys...)) }

// secret is text where spaces around it count.
func (f *fields) secret(keys ...string) string {
	v, _ := f.get(keys...)
	return Str(v)
}

func (f *fields) num(keys ...string) int {
	v, _ := f.get(keys...)
	return Int(v)
}

// on is a flag that is switched on, off one that is there and is not.
func (f *fields) on(keys ...string) bool  { v, _ := f.get(keys...); return Bool(v) }
func (f *fields) off(keys ...string) bool { v, set := f.get(keys...); return set && !Bool(v) }

// duration reads one the way sing-box writes it, `30s` or `1m30s`, as a number
// of units. A bare number is seconds.
func (f *fields) duration(key string, unit time.Duration) int {
	s := f.str(key)
	if s == "" {
		return 0
	}
	if _, err := strconv.Atoi(s); err == nil {
		s += "s"
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		f.err = invalid("时间", s)
	}
	return int(d / unit)
}

// copy writes settings to a node, by a table like those of the schema: the
// key, its kind unless it is text, and after a > what the node calls it if
// that is not the key with - for _. Kinds are int, bool, s and ms for
// durations, and any for what the schema can read itself. Whatever says
// nothing is left out, so that the schema finds what is missing.
func (f *fields) copy(n Node, table string) {
	for word := range strings.FieldsSeq(table) {
		key, name, renamed := strings.Cut(word, ">")
		key, kind, _ := strings.Cut(key, ":")
		if !renamed {
			name = settingKey(key)
		}
		var v any
		switch kind {
		case "":
			// The schema knows what spaces are for.
			v = f.secret(key)
		case "int":
			v = max(f.num(key), 0)
		case "bool":
			v = f.on(key)
		case "s":
			v = f.duration(key, time.Second)
		case "ms":
			v = f.duration(key, time.Millisecond)
		case "any":
			v, _ = f.get(key)
		}
		if v != nil && v != "" && v != 0 && v != false {
			n[name] = v
		}
	}
}

// list reads a JSON array, or a string separated by sep.
func (f *fields) list(sep string, keys ...string) []string {
	v, ok := f.get(keys...)
	if !ok {
		return nil
	}
	var out []string
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			if s := strings.TrimSpace(Str(item)); s != "" {
				out = append(out, s)
			}
		}
	case string:
		for s := range strings.SplitSeq(x, sep) {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// sub is a nested object, an empty one when absent.
func (f *fields) sub(key string) *fields {
	f.used[key] = true
	m, _ := f.m[key].(map[string]any)
	return newFields(m)
}

// done fails for the first setting nobody used, except the ones that are
// harmless to leave out; prefix names the object for nested ones.
func (f *fields) done(prefix string, harmless ...string) error {
	if f.err != nil {
		return f.err
	}
	var left []string
	for k, v := range f.m {
		if !f.used[k] && !slices.Contains(harmless, k) && !isZero(v) {
			left = append(left, k)
		}
	}
	if len(left) == 0 {
		return nil
	}
	slices.Sort(left)
	return unsupported(prefix + left[0])
}

// closers are the brackets that group values, and what ends each group.
var closers = map[byte]byte{'(': ')', '[': ']', '{': '}'}

// splitArgs splits on commas the way Surge-style lines nest their values: a
// quote or bracket groups what it encloses, but only at the start of a
// value. Later in one, or without an end, it is text, as in a password.
func splitArgs(s string) []string {
	args, closed := splitGroups(s, true)
	if !closed {
		args, _ = splitGroups(s, false)
	}
	return args
}

// splitGroups splits with or without regard to brackets. The bool says
// whether all of them were closed.
func splitGroups(s string, brackets bool) ([]string, bool) {
	var args []string
	var open []byte // what ends the groups around i, innermost last
	start := 0
	fresh := true  // a value can start at i
	keyed := false // the key of the argument is behind i
	text := 0      // parentheses before this index group nothing
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
		case c == ',':
			if len(open) == 0 {
				args = append(args, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
			fresh, keyed = true, false
		case c == '=' && !keyed:
			fresh, keyed = true, true
		case len(open) > 0 && c == open[len(open)-1]:
			open = open[:len(open)-1]
			fresh, keyed = false, true
		case fresh && brackets && closers[c] != 0:
			open = append(open, closers[c])
			keyed = false
		case fresh && (c == '"' || c == '\''):
			i += quoted(s[i:])
			fresh = false
		case c == '(' && i >= text:
			// Browsers' names, in ws-headers, have "(KHTML, like Gecko)". A
			// parenthesis that is still open at the next setting is text.
			switch n := strings.IndexAny(s[i:], ")="); {
			case n < 0:
				text = len(s)
			case s[i+n] == '=':
				text = i + n
			default:
				i += n
			}
			fresh = false
		default:
			fresh = false
		}
	}
	return append(args, strings.TrimSpace(s[start:])), len(open) == 0
}

// quoted is where the quote s starts with has its end, 0 when it has none. A
// backslash in double quotes makes the next character text.
func quoted(s string) int {
	for i := 1; i < len(s) && s[0] == '"'; i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return strings.IndexByte(s[1:], s[0]) + 1
}

// escapes are what Surge writes a backslash in front of in double quotes.
var escapes = strings.NewReplacer(`\\`, `\`, `\"`, `"`)

// unquote strips one pair of surrounding quotes.
func unquote(s string) string {
	s = strings.TrimSpace(s)
	switch {
	case len(s) < 2 || s[len(s)-1] != s[0]:
	case s[0] == '"':
		return escapes.Replace(s[1 : len(s)-1])
	case s[0] == '\'':
		return s[1 : len(s)-1]
	}
	return s
}

// uncommented is a line without the comment at its end, which has a space in
// front of it and is in no quotes.
func uncommented(s string) string {
	fresh := true // a value can start at i
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == ' ' || c == '\t':
			if isComment(s[i+1:]) {
				return strings.TrimRight(s[:i], " \t")
			}
		case c == ',' || c == '=' || closers[c] != 0:
			fresh = true
		case fresh && (c == '"' || c == '\''):
			i += quoted(s[i:])
			fresh = false
		default:
			fresh = false
		}
	}
	return s
}

// keyValue splits `key=value`; the key is lower case and the value unquoted.
func keyValue(s string) (key, value string, ok bool) {
	k, v, found := strings.Cut(s, "=")
	k = strings.ToLower(strings.TrimSpace(k))
	if !found || k == "" || strings.ContainsAny(k, " \t\"'") {
		return "", "", false
	}
	return k, unquote(v), true
}

// kvFields reads key=value arguments into fields. Later duplicates win.
func kvFields(args []string) (*fields, error) {
	m := map[string]any{}
	for _, a := range args {
		if a == "" {
			continue
		}
		k, v, ok := keyValue(a)
		if !ok {
			return nil, fmt.Errorf("无法识别参数“%s”", a)
		}
		m[k] = v
	}
	return newFields(m), nil
}

// hostPort splits `host:port`, with an IPv6 host in brackets or not.
func hostPort(s string) (string, int, bool) {
	host, after, _ := strings.CutLast(s, ":")
	port, err := parsePort(after)
	if host = stripBrackets(host); err != nil || host == "" {
		return "", 0, false
	}
	return host, port, true
}

func parsePort(s string) (int, error) {
	port, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || port <= 0 || port > 65535 {
		return 0, fmt.Errorf("端口“%s”无效", s)
	}
	return port, nil
}
