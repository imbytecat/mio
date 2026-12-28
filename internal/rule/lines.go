package rule

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/idn"
	"github.com/imbytecat/mio/internal/jsonc"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// InLines writes a list as people do by hand, a rule to a line. Pasted files
// may have it another way: a payload of Clash has its rules in entries, and a
// source of sing-box in objects. Everything else stays as it is.
func InLines(text string) string {
	if strings.Count(text, "\n") > MaxRules {
		return text
	}
	if items, _, _ := Items(text); items != nil {
		var lines []string
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				lines = append(lines, apart(m)...)
			} else {
				lines = append(lines, textOf(item))
			}
		}
		return strings.Join(lines, "\n")
	}
	var lines []string
	same := true
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if listKey.MatchString(line) {
			continue
		}
		for strings.HasPrefix(line, "- ") {
			line, same = unquoted(strings.TrimSpace(line[2:])), false
		}
		if line == "" || isComment(line) {
			lines = append(lines, line)
			continue
		}
		said, comment := cutComment(bare(line))
		found := each(bare(said))
		if len(found) == 1 && strings.HasPrefix(line, found[0]) {
			lines = append(lines, line)
			continue
		}
		same = false
		for _, one := range found {
			if comment != "" {
				one += " # " + comment
			}
			lines = append(lines, one)
		}
	}
	if same {
		return text
	}
	return strings.Join(lines, "\n")
}

// further begins another rule behind the one on a line: a type in capitals,
// maybe with the dash of a list.
var further = regexp.MustCompile(`\s(?:-\s+)?([A-Z][A-Z\d-]+)\s*,`)

// each gives what a line has on it one by one. A text that loses its line
// breaks on the way has rules next to each other, and people write names so.
func each(line string) []string {
	if typ, _, ok := strings.Cut(line, "，"); ok && !strings.Contains(line, ",") && isType(canonical(typ)) {
		line = strings.ReplaceAll(line, "，", ",")
	}
	if !strings.Contains(line, ",") {
		// An outbound could have these characters in its name.
		line = narrow(line)
	}
	if !strings.ContainsAny(line, separators) {
		return []string{line}
	}
	if names := severalNames(line); names != nil {
		return names
	}
	var found []string
	end := len(line)
	for _, at := range slices.Backward(further.FindAllStringSubmatchIndex(line, -1)) {
		// The conditions of a rule are in brackets.
		if before := line[:at[0]]; strings.Count(before, "(") != strings.Count(before, ")") {
			continue
		}
		rest := strings.TrimRight(line[at[2]:end], separators)
		if _, p := readRule(rest, 0); p == nil || p.kind != Invalid {
			found, end = append(found, rest), at[0]
		}
	}
	if found == nil {
		return []string{line}
	}
	slices.Reverse(found)
	if rest := bare(strings.TrimRight(line[:end], separators)); rest != "" {
		return append(each(rest), found...)
	}
	return found
}

// What people put between names, besides spaces.
const (
	marks      = ",;，、；"
	separators = " \t　" + marks
)

// severalNames gives the domains and addresses on a line that has nothing else
// on it; nil when there are fewer than two. A line of a hosts file begins with
// an address, and has only spaces between its names.
func severalNames(line string) []string {
	var names []string
	for name := range strings.FieldsFuncSeq(line, func(r rune) bool { return strings.ContainsRune(separators, r) }) {
		name = narrow(bare(name))
		_, isAddress := Prefix(name)
		lower := strings.ToLower(name)
		if !isAddress && (!strings.Contains(name, ".") || !IsPattern(lower) || strings.HasSuffix(lower, ".exe")) {
			return nil
		}
		names = append(names, name)
	}
	if len(names) < 2 {
		return nil
	}
	if _, err := netip.ParseAddr(names[0]); err == nil && !strings.ContainsAny(line, marks) {
		return nil
	}
	return names
}

// narrow is a line without the wide characters of an input method when these are
// all that is not ASCII on it. Next to other letters they can be punctuation, or
// a part of a name.
func narrow(line string) string {
	if out := idn.Narrow(line); idn.IsASCII(out) {
		return out
	}
	return line
}

// bare is a line without the quotes it has in the list of a program, and without
// blanks around it.
func bare(line string) string {
	line = strings.TrimSpace(line)
	text := strings.TrimSuffix(line, ",")
	for _, quote := range []string{`"`, "'"} {
		if said, ok := strings.CutPrefix(text, quote); ok && strings.Index(said, quote) == len(said)-1 {
			return strings.TrimSpace(strings.TrimSuffix(said, quote))
		}
	}
	return line
}

var (
	// listKey is a line above the entries of a list.
	listKey = regexp.MustCompile(`^(?:payload|rules)\s*:\s*(?:#.*)?$`)
	// inJSON is how JSON, or a piece of it, begins.
	inJSON = regexp.MustCompile(`^(?:\{(?:[^%#{]|$)|\[\s*[{"]|"\w+"\s*:)`)
)

// Items are the rules in JSON: objects of sing-box, or texts of Clash. They may
// be those of a config, a route or a rule set, or some of them without what is
// around. final is the outbound of all other connections. ok tells what looks
// like JSON; it has no items when it is not complete.
func Items(text string) (items []any, final string, ok bool) {
	text = strings.TrimSpace(text)
	if !inJSON.Match(jsonc.Body([]byte(text))) {
		return nil, "", false
	}
	var found any
	for _, whole := range []string{text, "[" + text + "]", "{" + text + "}"} {
		if found = decoded(whole); found != nil {
			break
		}
	}
	if m, ok := found.(map[string]any); ok {
		if route, ok := m["route"].(map[string]any); ok {
			m = route
		}
		final, _ = m["final"].(string)
		for _, key := range []string{"rules", "payload"} {
			// The rules in a logical one are its conditions.
			if list, ok := m[key].([]any); ok && m["type"] == nil {
				return list, final, true
			}
		}
		return []any{m}, final, true
	}
	items, _ = found.([]any)
	return items, "", true
}

// decoded reads JSON, nil when a text is none.
func decoded(text string) any {
	whole := jsonc.Strict([]byte(text))
	if tree.Values(whole) > MaxRules {
		return nil
	}
	in := json.NewDecoder(bytes.NewReader(whole))
	in.UseNumber()
	var v any
	if in.Decode(&v) != nil {
		return nil
	}
	return v
}

// apart writes an object of sing-box as rules of Clash. One that has something
// they cannot say stays an object, for a reader to say why.
func apart(m map[string]any) []string {
	whole := compactJSON(m)
	list := ParsePayload([]string{whole})
	if len(list.Skipped) > 0 {
		return []string{whole}
	}
	lines := make([]string, len(list.Rules))
	for i, r := range list.Rules {
		lines[i] = r.String()
		if back := ParsePayload(lines[i : i+1]).Rules; len(back) != 1 || !same(back[0], r) {
			return []string{whole}
		}
	}
	return lines
}

// unquoted is an entry of YAML without its quotes.
func unquoted(entry string) string {
	said, comment := cutComment(entry)
	if said == "" || said[0] != '\'' && said[0] != '"' {
		return entry
	}
	var value string
	if yaml.Unmarshal([]byte(said), &value) != nil {
		return entry
	}
	if comment != "" {
		value += " # " + comment
	}
	return value
}

func textOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return compactJSON(v)
}
