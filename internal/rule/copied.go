package rule

import (
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

// Copied is a rule from a line someone copied, in the parts a line of a config
// has.
type Copied struct {
	Type, Value string
	Options     []string
	// Outbound is where it sends connections, "" when the line does not say.
	Outbound string
	// Note is the comment behind it.
	Note string
}

// ReadCopied reads a line someone copied: a rule of a config, or a line of a
// list, of any app. What Mihomo takes stays as it is written. In a payload, a
// domain is only itself. Anywhere else those below it are meant as well.
func ReadCopied(text string, payload bool) (list []Copied, skipped []Skip) {
	line, note := cutComment(bare(text))
	line = bare(line)
	// An address may be in brackets, as the headers of some lists are.
	if line == "" || isComment(line) && (line[0] != '[' || !strings.Contains(line, ":")) {
		return nil, nil
	}
	lines := each(line)
	for _, line := range lines {
		rules, left := readCopied(line, payload)
		for _, r := range rules {
			r.Note = note
			list = append(list, r)
		}
		for _, sk := range left {
			if len(lines) == 1 {
				sk.Line = strings.TrimSpace(text)
			}
			skipped = append(skipped, sk)
		}
	}
	return list, skipped
}

// readCopied reads one of the rules on a line.
func readCopied(line string, payload bool) ([]Copied, []Skip) {
	condition, outbound, options := cutOutbound(line)
	r := &reader{plainSuffix: !payload, dotSuffix: !payload}
	switch p := stray(options); {
	case p != nil:
		r.list.skip(line, p)
	case payload || strings.Contains(line, ","):
		r.read(condition)
	default:
		r.readPlain(line)
	}
	var out []Copied
	for _, got := range r.list.Rules {
		c, p := copied(got)
		if p != nil {
			r.list.skip(line, p)
			continue
		}
		typ, value, _, options := Split(condition, false)
		if strings.HasPrefix(typ, Domain) {
			value = narrow(value)
		}
		if as, err := Condition(typ, value, options); err == nil && as.String() == got.String() {
			c = Copied{Type: typ, Value: value, Options: known(options)}
		}
		c.Outbound = outbound
		out = append(out, c)
	}
	return out, r.list.Skipped
}

// copied writes a rule as a config has it, or says why none can.
func copied(r Rule) (c Copied, p *problem) {
	for part := range r.All() {
		switch {
		case part.Type == Match:
			return c, unsupported("默认规则在列表的末尾，请直接修改它的出口")
		case part.Type == SubRule:
			return c, unsupported("SUB-RULE 要和它的子规则一起写，请在 YAML 中添加")
		case Foreign[part.Type] != "":
			return c, unsupported("%s", Foreign[part.Type])
		}
	}
	text := r.String()
	if !r.InLine(text) {
		return c, invalid(NotInLine)
	}
	c.Type, c.Value, _, c.Options = Split(text, false)
	return c, nil
}

// known are the options that mean something.
func known(options []string) []string { return slices.DeleteFunc(options, isIdle) }

func isIdle(option string) bool { return option != "no-resolve" && option != "src" }

// IdleOption finds an option Mihomo does not know, such as a misspelled one; ""
// when there is none.
func IdleOption(options []string) string {
	if i := slices.IndexFunc(options, isIdle); i >= 0 {
		return options[i]
	}
	return ""
}

// Options of all apps behind a rule, besides those with a value. Lists have them
// right behind what to match, where a config has the outbound.
var optionNames = setOf("no-resolve", "src", "extended-matching", "pre-matching", "dns-failed", "force-remote-dns",
	"no-track", "enhanced-mode", "force-cellular", "multi-interface", "multi-interface-balance")

// stray is the problem with something behind a rule that is an option of no app.
func stray(options []string) *problem {
	for _, o := range options {
		if o != "" && !optionNames[strings.ToLower(o)] && !strings.Contains(o, "=") {
			return invalid("无法识别规则末尾的 %s", o)
		}
	}
	return nil
}

// second is the problem with a line of a rule set that names more than one thing
// to match. An outbound there does nothing.
func second(line string) *problem {
	_, outbound, options := cutOutbound(line)
	name := strings.ToLower(outbound)
	if _, isAddress := Prefix(name); isAddress || strings.Contains(name, ".") && IsPattern(name) {
		return invalid("一行只能匹配一项，请把 %s 另写一行", outbound)
	}
	return stray(options)
}

// cutOutbound takes the outbound out of a rule. options are what is behind it.
func cutOutbound(line string) (condition, outbound string, options []string) {
	head, rest, _ := strings.Cut(line, ",")
	typ, rest := canonical(head), strings.TrimSpace(rest)
	switch {
	case !isType(typ):
		return line, "", nil
	case typ == And || typ == Or || typ == Not:
		conditions, behind := cutConditions(rest)
		options = fieldsOf(strings.TrimLeft(behind, " ,"))
		return head + "," + conditions, options[0], options[1:]
	case restOfLine[typ]:
		// There may be commas in the expression, inside of its brackets.
		at := strings.LastIndex(rest, ",")
		if at < 0 || closes(rest[at:]) {
			return line, "", nil
		}
		return head + "," + rest[:at], strings.TrimSpace(rest[at+1:]), nil
	}
	fields := fieldsOf(rest)
	if options = fields[1:]; len(options) > 0 && !optionNames[strings.ToLower(options[0])] {
		outbound, options = options[0], options[1:]
	}
	return strings.Join(slices.Concat([]string{head}, fields[:1], options), ","), outbound, options
}

// fieldsOf are the parts of a line between commas.
func fieldsOf(line string) []string {
	fields := strings.Split(line, ",")
	for i, f := range fields {
		fields[i] = strings.TrimSpace(f)
	}
	return fields
}

// closes reports whether a text closes a bracket that is not opened in it.
func closes(s string) bool {
	depth := 0
	for _, c := range s {
		switch c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth < 0 {
				return true
			}
		}
	}
	return false
}

// readPlain reads a line without a type, outside of any payload. Only what
// cannot be anything else is a domain, an address or a program.
func (r *reader) readPlain(line string) {
	host := line
	if u, err := url.Parse(line); err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
		host = u.Hostname()
	} else if name, port, err := net.SplitHostPort(line); err == nil && name != "" && strings.Trim(port, "0123456789") == "" {
		host = name
	}
	host = strings.TrimPrefix(host, "*.")
	if addr, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		host = addr.String()
	}
	switch {
	case len(host) > 4 && strings.EqualFold(host[len(host)-4:], ".exe"):
		r.add(Rule{Type: ProcessName, Value: host, Line: line})
	case !strings.ContainsAny(host, ".|:"):
		r.list.skip(line, invalid("无法识别"))
	default:
		r.read(host)
	}
}
