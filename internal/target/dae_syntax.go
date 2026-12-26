package target

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// dae's configs are blocks of settings and lines of rules. As a tree, which
// sections of profiles are written as, a block is a mapping, and its lines
// are the list "rules".

// Keys whose values are not plain text.
const (
	daeRules    = "rules"    // lines of their own
	daeFilter   = "filter"   // one line each
	daePolicy   = "policy"   // functions or names
	daeFallback = "fallback" // the name of an outbound
)

// daeLists are the lists that take a block instead of a line.
var daeLists = []string{"node", "subscription", "include"}

var (
	// lineBlock is the shape of such a block, and ruleBlock that of one with
	// rules. Lines that have names can also be a mapping, as in dae itself.
	lineBlock = shape{form: aList.form, each: &shape{form: form{"文本，或名称和文本", func(n *yaml.Node) bool { return n.Kind != yaml.SequenceNode }}}, adds: true}
	ruleBlock = aBlock.with(parts{daeRules: aList.of(aLine), daeFallback: aLine})
)

// encodeDae writes a tree in dae's syntax.
func encodeDae(root *yaml.Node) ([]byte, error) {
	var w daeWriter
	for i := 0; i+1 < len(root.Content); i += 2 {
		if i > 0 {
			w.WriteByte('\n')
		}
		if err := w.entry(root.Content[i], root.Content[i+1], 0); err != nil {
			return nil, err
		}
	}
	return w.Bytes(), nil
}

type daeWriter struct{ bytes.Buffer }

// line writes a line, or several that belong together.
func (w *daeWriter) line(depth int, text string) {
	indent := strings.Repeat("    ", depth)
	for part := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
		w.WriteString(strings.TrimRight(indent+part, " ") + "\n")
	}
}

// entry writes a key with its value.
func (w *daeWriter) entry(key, value *yaml.Node, depth int) error {
	name := key.Value
	if name == daeRules && value.Kind == yaml.SequenceNode {
		return w.items(value, depth, func(text string) (string, error) { return text, nil })
	}
	if !daeName.MatchString(name) {
		return fmt.Errorf("dae 不接受「%s」这个名称：只能用英文、数字和 - _ .，并以字母或下划线开头", name)
	}
	switch {
	case value.Kind == yaml.MappingNode, value.Kind == yaml.SequenceNode && slices.Contains(daeLists, name):
		w.line(depth, name+" {")
		if value.Kind == yaml.SequenceNode {
			if err := w.items(value, depth+1, daeQuoted); err != nil {
				return err
			}
		}
		for i := 0; value.Kind == yaml.MappingNode && i+1 < len(value.Content); i += 2 {
			if err := w.entry(value.Content[i], value.Content[i+1], depth+1); err != nil {
				return err
			}
		}
		w.line(depth, "}")
		return nil
	case name == daeFilter, name == daePolicy, name == daeFallback:
		for _, item := range tree.Items(value) {
			w.line(depth, name+": "+item.Value)
		}
		return nil
	}
	var parts []string
	for _, item := range tree.Items(value) {
		if item.Kind != yaml.ScalarNode {
			return fmt.Errorf("dae 的 %s 只能是文本或文本列表", name)
		}
		parts = append(parts, item.Value)
	}
	text, err := daeQuoted(strings.Join(parts, ","))
	if err != nil {
		return err
	}
	w.line(depth, name+": "+text)
	return nil
}

// items writes a list whose items take a line each. An item with a key is
// written with it.
func (w *daeWriter) items(list *yaml.Node, depth int, write func(string) (string, error)) error {
	for _, item := range list.Content {
		if item.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(item.Content); i += 2 {
				if err := w.entry(item.Content[i], item.Content[i+1], depth); err != nil {
					return err
				}
			}
			continue
		}
		text, err := write(item.Value)
		if err != nil {
			return err
		}
		w.line(depth, text)
	}
	return nil
}

var (
	// daeName is what dae takes for a key or the name of a group.
	daeName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	// daeBare is a value that needs no quotes.
	daeBare = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_./-]*$`)
)

// daeQuoted writes a value. Quoted text has no escapes in dae, but a
// backslash at the end takes the quote for a part of the text.
func daeQuoted(s string) (string, error) {
	switch {
	case strings.ContainsRune(s, '\n'):
		return "", fmt.Errorf("dae 的值不能换行：%s", s)
	case (len(s)-len(strings.TrimRight(s, `\`)))%2 == 1:
		return "", fmt.Errorf("dae 的值不能以反斜杠结尾：%s", s)
	case daeBare.MatchString(s):
		return s, nil
	case !strings.Contains(s, "'"):
		return "'" + s + "'", nil
	case !strings.Contains(s, `"`):
		return `"` + s + `"`, nil
	}
	return "", fmt.Errorf("dae 的值不能同时包含单引号和双引号：%s", s)
}

// quotable makes a name one that dae can write.
func quotable(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name))
	if strings.Contains(name, "'") {
		name = strings.ReplaceAll(name, `"`, "”")
	}
	if rest, ok := strings.CutSuffix(name, `\`); ok {
		name = rest + "＼"
	}
	return name
}

// slug turns a name into one dae takes, that is not taken yet. Names
// without a letter dae knows are numbered.
func slug(name, fallback string, taken map[string]bool) string {
	var b strings.Builder
	for _, r := range name {
		if isLatin(r) || r >= '0' && r <= '9' || r == '-' || r == '.' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
			b.WriteByte('_')
		}
	}
	base := strings.Trim(b.String(), "_-.")
	switch {
	case base == "":
		base = fallback
	case !daeName.MatchString(base), strings.HasPrefix(base, "must_"):
		base = fallback + "_" + base
	}
	out := base
	for i := 2; taken[out] || slices.Contains(daeReserved, out); i++ {
		out = fmt.Sprintf("%s_%d", base, i)
	}
	taken[out] = true
	return out
}

func isLatin(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }

// daeReserved are the names dae has a meaning for, apart from those that
// start with "must_".
var daeReserved = []string{"direct", "block", "accept", "reject", "asis"}

// term is a function of a rule: what of a connection to look at, and the
// values of which one has to match.
type term struct {
	fn     string
	not    bool
	params []param
}

type param struct{ key, value string }

// daeWidth is how long a line may be before its values take lines of their
// own.
const daeWidth = 120

// call writes a function, whose values are known to be quotable.
func (t term) call() string {
	var parts []string
	width := 0
	for _, p := range t.params {
		text, err := daeQuoted(p.value)
		if err != nil {
			continue
		}
		if p.key != "" {
			text = p.key + ": " + text
		}
		parts = append(parts, text)
		width += len(text) + 2
	}
	head := t.fn + "("
	if t.not {
		head = "!" + head
	}
	if width < daeWidth {
		return head + strings.Join(parts, ", ") + ")"
	}
	var b strings.Builder
	b.WriteString(head)
	width = daeWidth
	for i, text := range parts {
		if i > 0 {
			b.WriteByte(',')
		}
		if width += len(text) + 2; width > daeWidth {
			b.WriteString("\n    ")
			width = 4 + len(text)
		} else {
			b.WriteByte(' ')
		}
		b.WriteString(text)
	}
	b.WriteString("\n)")
	return b.String()
}

// line is a rule: what has to match, and where the connections go then.
func line(terms []term, outbound string) string {
	calls := make([]string, len(terms))
	for i, t := range terms {
		calls[i] = t.call()
	}
	return strings.Join(calls, " && ") + " -> " + outbound
}
