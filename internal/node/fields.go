package node

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// errIgnore marks an entry that is not a proxy (direct, reject, selector…).
// Such entries are structure of the source config, not nodes lost, so they
// are not reported.
var errIgnore = errors.New("not a proxy")

// unsupported reports a setting Mihomo cannot express. Converting a node
// without it would silently change how it behaves, so the node is skipped.
func unsupported(what string) error { return fmt.Errorf("Mihomo 不支持 %s", what) }

// fields reads the settings of one entry and remembers which were used, so
// that a setting nobody mapped is reported instead of dropped.
type fields struct {
	m    map[string]any
	used map[string]bool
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

func (f *fields) str(keys ...string) string {
	v, _ := f.get(keys...)
	return strings.TrimSpace(Str(v))
}

func (f *fields) num(keys ...string) int {
	v, _ := f.get(keys...)
	return Int(v)
}

// flag is the boolean value of a setting and whether it was set at all.
func (f *fields) flag(keys ...string) (value, set bool) {
	v, ok := f.get(keys...)
	if !ok {
		return false, false
	}
	if s, isStr := v.(string); isStr {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "1", "true", "yes", "on":
			return true, true
		}
		return false, true
	}
	return Bool(v), true
}

// on is a flag that counts as false when absent.
func (f *fields) on(keys ...string) bool { v, _ := f.flag(keys...); return v }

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
		for _, s := range strings.Split(x, sep) {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// sub is a nested object, nil when absent.
func (f *fields) sub(key string) *fields {
	f.used[key] = true
	if m, ok := f.m[key].(map[string]any); ok {
		return newFields(m)
	}
	return nil
}

// done fails for the first setting nobody used, except the ones that are
// harmless to leave out; prefix names the object for nested ones.
func (f *fields) done(prefix string, harmless ...string) error {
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

// splitArgs splits on commas outside quotes, brackets, braces and
// parentheses, the way Surge-style lines nest their values.
func splitArgs(s string) []string {
	var out []string
	depth, start := 0, 0
	var quote rune
	for i, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(' || r == '[' || r == '{':
			depth++
		case r == ')' || r == ']' || r == '}':
			depth--
		case r == ',' && depth == 0:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

// unquote strips one pair of surrounding quotes.
func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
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
			return nil, fmt.Errorf("无法理解参数 %q", a)
		}
		m[k] = v
	}
	return newFields(m), nil
}

// hostPort splits `host:port`, with an IPv6 host in brackets or not.
func hostPort(s string) (string, int, bool) {
	s = strings.TrimSpace(s)
	i := strings.LastIndex(s, ":")
	if i <= 0 {
		return "", 0, false
	}
	port, err := strconv.Atoi(strings.TrimSpace(s[i+1:]))
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, false
	}
	host := strings.Trim(strings.TrimSpace(s[:i]), "[]")
	return host, port, host != ""
}

func parsePort(s string) (int, error) {
	port, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || port <= 0 || port > 65535 {
		return 0, fmt.Errorf("端口 %q 不对", s)
	}
	return port, nil
}
