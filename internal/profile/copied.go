package profile

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// CopiedRules are rules that were copied together: those of a group, or ones
// outside of any.
type CopiedRules struct {
	Group, Note string
	Disabled    bool
	Rules       []CopiedRule
}

// CopiedRule is one of them.
type CopiedRule struct {
	rule.Copied
	// Builtin is the outbound of Mihomo that another app has its own name for. A
	// group may go by that name too.
	Builtin  string
	Disabled bool
}

// ReadRules reads rules someone copied, from anywhere in a config or a list of
// any app: whole ones, some entries, or lines without anything around them.
func ReadRules(text string) ([]CopiedRules, []rule.Skip) {
	text = strings.Trim(UnixLines(text), "\n")
	c := &copier{lines: strings.Split(text, "\n")}
	if list, payload := c.list(); list != nil {
		for _, item := range list {
			c.entry(item, payload)
		}
		return c.parts, c.skipped
	}
	if !c.json(text) {
		for i, line := range c.lines {
			c.from = i
			c.line(strings.TrimSpace(line))
		}
	}
	return c.parts, c.skipped
}

// json reads the rules of sing-box: those of a route or a rule set, or some of
// them. Lines in quotes are rules of Clash. It reports whether the text is JSON.
func (c *copier) json(text string) bool {
	list, final, ok := rule.Items(text)
	if ok && list == nil {
		c.skip(c.lines[0], "不是完整的 JSON，请连同两端的括号一起复制")
	}
	if final != "" {
		c.skip(`"final": "`+final+`"`, "MATCH 在列表的末尾，请直接修改它的出口")
	}
	for _, item := range list {
		switch item := item.(type) {
		case string:
			c.read(&yaml.Node{Value: item}, false, "", false)
		case map[string]any:
			rules, skipped := rule.FromSingBox(item)
			c.skipped = append(c.skipped, skipped...)
			for _, r := range rules {
				c.add(CopiedRule{Copied: r, Builtin: builtin(r.Outbound)})
			}
		default:
			c.skip(fmt.Sprint(item), "不是一条规则")
		}
	}
	return ok
}

type copier struct {
	lines []string
	// from is the line where the YAML begins that is being read.
	from    int
	parts   []CopiedRules
	skipped []rule.Skip
	// in is the group whose entries are being read, nil outside of any.
	in *CopiedRules
}

func (c *copier) add(r CopiedRule) {
	if c.in != nil {
		c.in.Rules = append(c.in.Rules, r)
		return
	}
	if len(c.parts) == 0 || c.parts[len(c.parts)-1].Group != "" {
		c.parts = append(c.parts, CopiedRules{})
	}
	last := &c.parts[len(c.parts)-1]
	last.Rules = append(last.Rules, r)
}

func (c *copier) skip(line, reason string) {
	c.skipped = append(c.skipped, rule.Skip{Line: strings.TrimSpace(line), Kind: rule.Invalid, Reason: reason})
}

var (
	// entryLine is one with an entry of a list on it, listKey one that a list or
	// a rule with more to say comes behind, and otherKey one with nothing else.
	entryLine = regexp.MustCompile(`^[ \t]*-[ \t]+[^ \t#]`)
	listKey   = regexp.MustCompile(`^[ \t]*(?:rules|payload|rule)[ \t]*:(?:[ \t]|$)`)
	otherKey  = regexp.MustCompile(`^[\w.-]+[ \t]*:$`)
)

// list reads the text as YAML: the entries of the list it is, or has, and
// whether they are those of a rule set; nil when it is something else.
func (c *copier) list() (items []*yaml.Node, payload bool) {
	isYAML := func(line string) bool {
		return entryLine.MatchString(line) || listKey.MatchString(line) || strings.HasPrefix(line, "{")
	}
	if !slices.ContainsFunc(c.lines, isYAML) {
		return nil, false
	}
	// Copied from its dash on, the first line lacks the indent the others have.
	blanks := func(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }
	least := -1
	for _, line := range c.lines[1:] {
		if n := blanks(line); n < len(line) && (least < 0 || n < least) {
			least = n
		}
	}
	first := strings.TrimLeft(c.lines[0], " ")
	inside := len(first) - len(strings.TrimLeft(first, "- "))
	for _, indent := range []int{blanks(c.lines[0]), least, least - inside} {
		if indent < 0 {
			continue
		}
		lines := slices.Concat([]string{strings.Repeat(" ", indent) + first}, c.lines[1:])
		if items, payload := listIn(lines); items != nil {
			return items, payload
		}
	}
	return nil, false
}

// listIn finds the entries in lines of YAML. An entry that goes on in the next
// line is two, one of them without its indent, so every dash has to start one.
func listIn(lines []string) (items []*yaml.Node, payload bool) {
	doc, err := tree.Read([]byte(strings.Join(lines, "\n")))
	if err != nil {
		return nil, false
	}
	root, err := tree.Plain(doc.Content[0])
	if err != nil {
		return nil, false
	}
	starts := map[int]bool{}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		for _, child := range n.Content {
			starts[child.Line] = starts[child.Line] || n.Kind == yaml.SequenceNode
			walk(child)
		}
	}
	walk(root)
	for i, line := range lines {
		if entryLine.MatchString(line) && !starts[i+1] {
			return nil, false
		}
	}
	rules, set := tree.Lookup(root, "rules"), tree.Lookup(root, "payload")
	switch {
	case root.Kind == yaml.SequenceNode && root.Style&yaml.FlowStyle == 0:
		// Domains on their own are only in rule sets.
		return root.Content, true
	case tree.Lookup(root, "rule") != nil || tree.Lookup(root, "name") != nil && rules != nil:
		return []*yaml.Node{root}, false
	case rules != nil && rules.Kind == yaml.SequenceNode && !isForeign(rules):
		return rules.Content, false
	case set != nil && set.Kind == yaml.SequenceNode:
		return set.Content, true
	}
	return nil, false
}

// isForeign tells the rules of sing-box from those of Clash.
func isForeign(rules *yaml.Node) bool {
	return len(rules.Content) > 0 && rules.Content[0].Kind == yaml.MappingNode &&
		tree.Lookup(rules.Content[0], "rule") == nil && tree.Lookup(rules.Content[0], "name") == nil
}

// entry reads an entry of a list.
func (c *copier) entry(item *yaml.Node, payload bool) {
	fields, _ := ruleFields(item, "rule", "name", "note", "disabled", "rules")
	switch {
	case tree.IsNull(item):
	case item.Kind == yaml.ScalarNode:
		c.read(item, payload, "", false)
	case fields["rule"] != nil:
		c.read(fields["rule"], payload, textOf(fields["note"]), isOn(fields["disabled"]))
	case fields["name"] != nil && fields["rules"] != nil && c.in == nil:
		c.in = &CopiedRules{Group: textOf(fields["name"]), Note: textOf(fields["note"]), Disabled: isOn(fields["disabled"])}
		for _, item := range fields["rules"].Content {
			c.entry(item, payload)
		}
		group := *c.in
		if c.in = nil; len(group.Rules) > 0 {
			c.parts = append(c.parts, group)
		}
	case item.Line > 0 && c.from+item.Line <= len(c.lines):
		c.skip(strings.TrimLeft(c.lines[c.from+item.Line-1], "- "), "不是一条规则")
	}
}

// read reads the text of a rule, with what is said about it elsewhere.
func (c *copier) read(text *yaml.Node, payload bool, note string, disabled bool) {
	rules, skipped := rule.ReadCopied(text.Value, payload)
	c.skipped = append(c.skipped, skipped...)
	for _, r := range rules {
		for _, said := range []string{strings.TrimSpace(strings.TrimLeft(text.LineComment, "# ")), note} {
			if said != "" {
				r.Note = said
			}
		}
		c.add(CopiedRule{r, builtin(r.Outbound), disabled})
	}
}

// line reads a line on its own.
func (c *copier) line(line string) {
	if line == "" || otherKey.MatchString(line) {
		return
	}
	if entryLine.MatchString(line) {
		if items, payload := listIn([]string{line}); len(items) == 1 {
			c.entry(items[0], payload)
			return
		}
		if line = strings.TrimLeft(line, "- "); line[0] == '[' {
			c.skip(line, "不是一条规则")
			return
		}
	}
	c.read(&yaml.Node{Value: line}, false, "", false)
}

// Names other apps have for ways to refuse a connection. In sing-box that is
// what an outbound called block does.
var refusing = regexp.MustCompile(`^(?:BLOCK|REJECT-(?:200|IMG|DICT|ARRAY|VIDEO|TINYGIF|NO-DROP))$`)

// builtin is the outbound of Mihomo itself that a name stands for.
func builtin(name string) string {
	upper := strings.ToUpper(name)
	switch {
	case slices.Contains(builtins, upper):
		return upper
	case refusing.MatchString(upper):
		return "REJECT"
	}
	return ""
}
