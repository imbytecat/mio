// Package rule reads the rules of Mihomo and the rule lists of any popular
// proxy client into one form, which says what a connection has to be like. It
// can be compared with one, and written as Mihomo has it.
package rule

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/jsonc"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Rule types. Readers translate other spellings to these; a type with one
// spelling everywhere keeps it, such as GEOIP or USER-AGENT.
const (
	Domain         = "DOMAIN"          // the domain only
	DomainSuffix   = "DOMAIN-SUFFIX"   // the domain and its subdomains
	DomainKeyword  = "DOMAIN-KEYWORD"  // domains containing the text
	DomainWildcard = "DOMAIN-WILDCARD" // "*" is any text, "?" one character
	DomainRegex    = "DOMAIN-REGEX"
	// DomainPattern is the wildcard syntax of Clash domain lists: each "*"
	// label is one label, a leading "+." adds the domain and its
	// subdomains, a leading "." its subdomains only.
	DomainPattern = "DOMAIN-PATTERN"
	IPCIDR        = "IP-CIDR" // destination prefix, IPv4 or IPv6
	SrcIPCIDR     = "SRC-IP-CIDR"
	DstPort       = "DST-PORT"
	SrcPort       = "SRC-PORT"
	Network       = "NETWORK" // tcp or udp
	ProcessName   = "PROCESS-NAME"
	And           = "AND"
	Or            = "OR"
	Not           = "NOT"
	Match         = "MATCH" // everything: the final rule of a config
	// SubRule has the connections that meet a condition go through a list of
	// rules with a name, one of sub-rules.
	SubRule = "SUB-RULE"
	// SrcRuleSet compares a rule set with the source of the connection, which
	// Clash writes as an option.
	SrcRuleSet = "SRC-RULE-SET"
)

// restOfLine are the types whose pattern may contain commas: the rest of the
// line is the pattern, as Mihomo reads it.
var restOfLine = setOf(DomainRegex, "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX")

// Rule is one condition of a rule list. A list has no policies: the rule
// that uses the list decides where matching connections go.
type Rule struct {
	Type string
	// Value is what to look for. Names are written as DNS has them, see
	// ASCII.
	Value string
	// NoResolve: an IP condition does not resolve a domain name to match.
	NoResolve bool
	// Rules are the conditions AND, OR and NOT combine.
	Rules []Rule
	// Line is what the rule was read from.
	Line string
}

// ofAddress are the conditions on the address a connection goes to. For a
// name, it has to be looked up first, unless a rule says no-resolve.
var ofAddress = setOf(IPCIDR, "IP-SUFFIX", "IP-ASN", "GEOIP")

// OfAddress reports whether a rule compares the address a connection goes to.
func (r Rule) OfAddress() bool { return ofAddress[r.Type] }

// Resolves reports whether Mihomo looks up the address of a name for a rule.
func (r Rule) Resolves() bool {
	return r.OfAddress() && !r.NoResolve || slices.ContainsFunc(r.Rules, Rule.Resolves)
}

// String writes a rule as Clash does, in the form its rule sets take. The
// types Clash does not have become the ones that say the same.
func (r Rule) String() string {
	if len(r.Rules) > 0 {
		parts := make([]string, len(r.Rules))
		for i, child := range r.Rules {
			parts[i] = "(" + child.String() + ")"
		}
		return r.Type + ",(" + strings.Join(parts, ",") + ")"
	}
	typ, value := r.Type, r.Value
	if value == "" {
		return typ
	}
	switch {
	case typ == DomainPattern:
		typ, value = DomainRegex, patternRegex(value)
	case typ == IPCIDR && strings.Contains(value, ":"):
		typ = "IP-CIDR6"
	case typ == SrcRuleSet:
		typ, value = "RULE-SET", value+",src"
	}
	if r.NoResolve && (r.OfAddress() || r.Type == "RULE-SET") {
		value += ",no-resolve"
	}
	return typ + "," + value
}

// NotInLine is why no line can have a rule, see InLine.
const NotInLine = "匹配内容不能包含英文逗号、括号或首尾空格"

// InLine tells whether text, which is what String writes, is read as the same
// rule again. Commas and parentheses tell the parts of a line apart, so one in
// a value may make another rule of it.
func (r Rule) InLine(text string) bool {
	odd := false
	for part := range r.All() {
		odd = odd || strings.ContainsAny(part.Value, ",() ")
	}
	if !odd {
		return true
	}
	typ, value, _, options := Split(text, false)
	back, err := Condition(typ, value, options)
	return err == nil && same(r, back)
}

// same compares two rules, and all the conditions in them, by what is written.
func same(a, b Rule) bool {
	if len(a.Rules) == 0 || len(b.Rules) == 0 {
		return len(a.Rules) == len(b.Rules) && a.String() == b.String()
	}
	return a.Type == b.Type && slices.EqualFunc(a.Rules, b.Rules, same)
}

// mirrored are the conditions on one side of a connection, with those on the
// other.
var mirrored = map[string]string{
	IPCIDR: SrcIPCIDR, SrcIPCIDR: IPCIDR, "IP-SUFFIX": "SRC-IP-SUFFIX", "SRC-IP-SUFFIX": "IP-SUFFIX",
	"IP-ASN": "SRC-IP-ASN", "SRC-IP-ASN": "IP-ASN", "GEOIP": "SRC-GEOIP", "SRC-GEOIP": "GEOIP",
	DstPort: SrcPort, SrcPort: DstPort,
}

// Mirrored is what an entry of a rule set asks for when the set is compared
// with the source: the sides of the connection trade places. A name is still
// the one asked for, and is not looked up.
func (r Rule) Mirrored() Rule {
	r.Type, r.NoResolve = cmp.Or(mirrored[r.Type], r.Type), true
	r.Rules = slices.Clone(r.Rules)
	for i, child := range r.Rules {
		r.Rules[i] = child.Mirrored()
	}
	return r
}

// All goes through a rule and all the conditions in it.
func (r Rule) All() iter.Seq[Rule] {
	return func(yield func(Rule) bool) { r.each(yield) }
}

func (r Rule) each(yield func(Rule) bool) bool {
	return yield(r) && !slices.ContainsFunc(r.Rules, func(child Rule) bool { return !child.each(yield) })
}

// patternRegex spells the wildcards of a DomainPattern as a regular expression,
// as rules have no such wildcards.
func patternRegex(value string) string {
	prefix := ""
	if rest, ok := strings.CutPrefix(value, "+."); ok {
		prefix, value = `(?:.+\.)?`, rest
	} else if rest, ok := strings.CutPrefix(value, "."); ok {
		prefix, value = `.+\.`, rest
	}
	labels := strings.Split(value, ".")
	for i, l := range labels {
		if l == "*" {
			labels[i] = `[^.]+`
		} else {
			labels[i] = regexp.QuoteMeta(l)
		}
	}
	return "^" + prefix + strings.Join(labels, `\.`) + "$"
}

// Why a line is skipped.
const (
	// Invalid lines are not anything Mio can read.
	Invalid = "invalid"
	// Unsupported lines are understood, but there is no such rule here, such
	// as AdBlock exceptions or Surge's USER-AGENT.
	Unsupported = "unsupported"
	// Ignored lines have nothing to match, such as a hosts file's own names.
	Ignored = "ignored"
)

// Skip is a line that yields no rule.
type Skip struct {
	Line   string
	Kind   string
	Reason string
}

// List is a rule list read.
type List struct {
	// Format names what the list was written for.
	Format  string
	Rules   []Rule
	Skipped []Skip
}

// problem is why a line yields no rule.
type problem struct{ kind, reason string }

func invalid(format string, a ...any) *problem {
	return &problem{Invalid, fmt.Sprintf(format, a...)}
}

func unsupported(format string, a ...any) *problem {
	return &problem{Unsupported, fmt.Sprintf(format, a...)}
}

func (l *List) skip(line string, p *problem) {
	l.Skipped = append(l.Skipped, Skip{Line: line, Kind: p.kind, Reason: p.reason})
}

// full reports whether there is more in a list than one can have.
func (l *List) full() bool { return len(l.Rules)+len(l.Skipped) > MaxRules }

// MaxRules is how many rules a list can have, and how many lines. Those people
// use have up to a million.
const MaxRules = 2_000_000

// Parse reads a downloaded rule list, recognizing its format. A list it
// returns has rules, or lines that yield none.
func Parse(body []byte) (*List, error) {
	list, err := parse(bytes.TrimPrefix(body, []byte("\ufeff")))
	switch {
	case err != nil:
		return nil, err
	case len(list.Rules)+len(list.Skipped) == 0:
		return nil, errors.New("内容仅包含注释，没有规则")
	case list.full():
		return nil, tree.ErrTooMuch
	}
	return list, nil
}

func parse(body []byte) (*List, error) {
	trimmed := bytes.TrimSpace(body)
	head := trimmed[:min(len(trimmed), 1024)]
	switch {
	case len(trimmed) == 0:
		return nil, errors.New("内容为空")
	case bytes.HasPrefix(body, zstdMagic):
		return readMRS(body)
	case bytes.HasPrefix(body, []byte("SRS")) && len(body) > 4 && body[3] < 8:
		return nil, errors.New("不支持 sing-box 二进制规则集（.srs），请导入 JSON 源文件")
	case bytes.IndexByte(head, 0) >= 0:
		return nil, errors.New("内容是二进制文件，不是规则列表")
	case trimmed[0] == '<':
		return nil, errors.New("内容是网页，不是规则列表，请检查地址")
	case bytes.Count(body, []byte("\n")) > MaxRules:
		return nil, tree.ErrTooMuch
	case object.Match(jsonc.Body(trimmed)) || structured.Match(body):
		return readStructured(body)
	}
	return readText(strings.ToValidUTF8(string(body), "\ufffd"), false), nil
}

// ParsePayload reads the payload of a rule-provider written into a Clash or
// Mihomo config. Lines in other formats are recognized as well, but domains
// keep their Clash meaning: "example.com" matches no subdomains, and
// ".example.com" nothing else.
func ParsePayload(payload []string) *List {
	return readText(strings.Join(payload, "\n"), true)
}

// document is a payload of Clash, or a source of sing-box.
type document struct {
	Payload []any `yaml:"payload" json:"payload"`
	Rules   []any `yaml:"rules" json:"rules"`
}

// readStructured reads a Clash YAML payload or a sing-box rule-set source.
func readStructured(body []byte) (*List, error) {
	doc, err := readJSON(body)
	if err != nil {
		return nil, err
	}
	var found payload
	if doc == nil {
		var all bool
		if found, all = readEntries(strings.ToValidUTF8(string(body), "\ufffd")); !all {
			if doc, err = readYAML(body); err != nil && found.empty() {
				return nil, err
			}
		}
	}
	if doc != nil {
		if len(doc.Rules) > 0 {
			if _, ok := doc.Rules[0].(map[string]any); ok {
				return readSingBox(doc.Rules), nil
			}
		}
		found = payload{}
		for _, v := range append(doc.Payload, doc.Rules...) {
			found.add(v)
		}
	}
	if found.empty() {
		return nil, errors.New("缺少 payload 规则列表")
	}
	list := readLines(found.lines, true)
	list.Format = "Mihomo"
	list.Skipped = append(list.Skipped, found.odd...)
	return list, nil
}

// payload is what a Clash list has: lines, and entries that are none.
type payload struct {
	lines []string
	odd   []Skip
}

func (p *payload) empty() bool { return len(p.lines)+len(p.odd) == 0 }

func (p *payload) add(entry any) {
	switch entry := entry.(type) {
	case map[string]any, []any, nil:
		p.odd = append(p.odd, Skip{Line: compactJSON(entry), Kind: Invalid, Reason: "不是一行文本"})
	default:
		if line, _ := cutComment(fmt.Sprint(entry)); line != "" && !isComment(line) {
			p.lines = append(p.lines, line)
		}
	}
}

// readJSON gives nothing for what is not JSON. YAML does not have all the
// escapes of that, nor its comments.
func readJSON(body []byte) (*document, error) {
	text := jsonc.Strict(body)
	if text == nil {
		return nil, nil
	}
	if tree.Values(text) > MaxRules {
		return nil, tree.ErrTooMuch
	}
	var doc document
	in := json.NewDecoder(bytes.NewReader(text))
	in.UseNumber()
	if in.Decode(&doc) != nil {
		return nil, nil
	}
	return &doc, nil
}

func readYAML(body []byte) (*document, error) {
	if tree.Values(body) > tree.MaxValues {
		return nil, tree.ErrTooMuch
	}
	var doc document
	if err := yaml.Unmarshal(body, &doc); err != nil {
		msg, _, _ := strings.Cut(err.Error(), "\n")
		return nil, errors.New("YAML 格式有误：" + strings.TrimPrefix(msg, "yaml: "))
	}
	return &doc, nil
}

// readEntries reads a payload as Mihomo does, each line by itself. A list of a
// million names would take hundreds of megabytes as YAML, and its author may
// not know of a mistake such as a "*" in front without quotes. all says that
// YAML has the same lines for the text, and nothing else.
func readEntries(text string) (found payload, all bool) {
	found.lines = make([]string, 0, strings.Count(text, "\n")+1)
	// Other line breaks are only some for YAML.
	all = strings.Count(text, "\r") == strings.Count(text, "\r\n") &&
		!slices.ContainsFunc([]string{"\u0085", "\u2028", "\u2029"}, func(end string) bool { return strings.Contains(text, end) })
	inside, indent := false, -1
	for line := range strings.SplitSeq(text, "\n") {
		said := strings.Trim(line, " \t\r")
		at := len(line) - len(strings.TrimLeft(line, " "))
		switch {
		case said == "" || said[0] == '#':
			// A tab is no blank there.
			all = all && (at == len(line) || line[at] != '\t')
		case at == 0 && structured.MatchString(line):
			_, behind, _ := strings.Cut(said, ":")
			behind = strings.TrimSpace(behind)
			inside, all = true, all && !inside && (behind == "" || behind[0] == '#')
		case !inside || said[0] != '-':
			// It goes on behind anything but another key.
			inside, all = inside && at > 0, false
		default:
			if indent < 0 {
				indent = at
			}
			all = found.addLine(said) && all && at == indent && line[at] == '-'
		}
	}
	return found, all
}

// addLine adds the entry on a line, and tells whether that is what YAML has for
// it. One that is no YAML is the text it has.
func (p *payload) addLine(line string) bool {
	if text, ok := plainEntry(line); ok {
		p.add(text)
		return true
	}
	var list []any
	if yaml.Unmarshal([]byte(line), &list) != nil || len(list) != 1 {
		p.add(strings.TrimSpace(line[1:]))
		return false
	}
	p.add(list[0])
	return len(p.odd) == 0
}

// plainEntry reads an entry that has nothing special in it, as almost all do,
// a hundred times as fast as YAML.
func plainEntry(line string) (text string, ok bool) {
	text, ok = strings.CutPrefix(line, "- ")
	text = strings.TrimLeft(text, " ")
	if !ok || text == "" || strings.ContainsFunc(text, func(c rune) bool { return c < ' ' || c > '~' }) {
		return "", false
	}
	switch c := text[0]; {
	case c == '\'' || c == '"':
		said, behind, closed := strings.Cut(text[1:], text[:1])
		comment := strings.TrimLeft(behind, " ")
		return said, closed && !strings.Contains(said, `\`) && (comment == "" || behind[0] == ' ' && comment[0] == '#')
	case c == '+' || c == '.' || '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'z':
		text, _, _ = strings.Cut(text, " #")
		text = strings.TrimRight(text, " ")
		// Some words, and what begins with a digit, are something else than text.
		word := c >= 'A' && !slices.Contains([]string{"null", "true", "false"}, strings.ToLower(text))
		return text, (word || strings.ContainsAny(text, ".,")) && !strings.Contains(text, ": ") && !strings.HasSuffix(text, ":")
	}
	return "", false
}

// readText reads a list with one rule per line.
func readText(text string, mihomo bool) *List {
	text, surgio := stripSurgio(text)
	lines := make([]string, 0, strings.Count(text, "\n")+1)
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || isComment(line) {
			continue
		}
		if line, _ = cutComment(line); line != "" {
			lines = append(lines, line)
		}
	}
	list := readLines(lines, mihomo)
	if surgio && len(lines) > 0 {
		list.Format = "Surgio"
	}
	return list
}

// isComment recognizes the comment styles of the supported formats, and
// headers such as "[Adblock Plus 2.0]". An address may be in brackets as well.
func isComment(line string) bool {
	switch line[0] {
	case '#', ';', '!':
		return true
	case '[':
		inside, _, _ := strings.Cut(line[1:], "]")
		_, err := netip.ParseAddr(inside)
		return err != nil
	}
	return strings.HasPrefix(line, "//")
}

// cutComment takes the comment off that some lists append to a line, behind a
// space.
func cutComment(line string) (said, comment string) {
	space := false
	for i, c := range line {
		if space && (c == '#' || strings.HasPrefix(line[i:], "//")) {
			return strings.TrimSpace(line[:i]), strings.TrimSpace(strings.TrimLeft(line[i:], "#/ "))
		}
		space = unicode.IsSpace(c)
	}
	return strings.TrimSpace(line), ""
}

// readLines reads lines without comments. In a list of Mihomo and in one that
// was written here, each says what it matches by itself. Others have to be told
// apart first, see learn.
func readLines(lines []string, mihomo bool) *List {
	r := &reader{own: mihomo}
	if !mihomo {
		r.learn(lines)
	}
	r.list.Rules = make([]Rule, 0, min(len(lines), MaxRules))
	for _, line := range lines {
		if r.list.full() {
			break
		}
		r.read(line)
	}
	r.list.Format = r.format()
	return &r.list
}

// learn finds out what a domain matches in a list of another app. Surge's
// DOMAIN-SET, where ".example.com" also matches example.com, never writes
// "+.example.com", and v2fly's lists have lines such as "full:example.com".
func (r *reader) learn(lines []string) {
	plus, dot := false, false
	for _, l := range lines {
		plus, dot = plus || strings.HasPrefix(l, "+."), dot || strings.HasPrefix(l, ".")
		kind, _, ok := strings.Cut(l, ":")
		if !ok || r.plainSuffix {
			continue
		}
		switch strings.ToLower(kind) {
		case "full", "domain", "keyword", "regexp", "include":
			r.plainSuffix = true
		}
	}
	r.dotSuffix = dot && !plus
}

// IsDomain reports whether s is a lower-case domain name without wildcards. No
// top-level domain is a number, so an address is not one.
func IsDomain(s string) bool {
	last := ""
	for label := range strings.SplitSeq(s, ".") {
		if label == "" || strings.ContainsFunc(label, notInNames) {
			return false
		}
		last = label
	}
	return strings.Trim(last, "0123456789") != ""
}

// notInNames tells the characters that no label of a lower-case name has.
func notInNames(c rune) bool {
	switch {
	case 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '-', c == '_':
		return false
	}
	return c < utf8.RuneSelf || !unicode.IsLetter(c) && !unicode.IsNumber(c) && !unicode.Is(unicode.Mn, c)
}

// IsPattern reports whether s is a lower-case name as Clash's domain lists have
// them, see DomainPattern.
func IsPattern(s string) bool {
	rest, ok := strings.CutPrefix(s, "+.")
	if !ok {
		rest = strings.TrimPrefix(s, ".")
	}
	labels := strings.Split(rest, ".")
	for i, l := range labels {
		if l == "*" {
			labels[i] = "a"
		}
	}
	return IsDomain(strings.Join(labels, "."))
}

// isWildcard reports whether s is a domain with "*" and "?" wildcards.
func isWildcard(s string) bool {
	return s != "" && IsDomain(strings.NewReplacer("*", "a", "?", "a").Replace(s))
}

// Prefix reads an IP prefix or a single address, which it writes as one.
func Prefix(s string) (string, bool) {
	if _, err := netip.ParsePrefix(s); err == nil {
		return s, true
	}
	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" {
		return netip.PrefixFrom(a, a.BitLen()).String(), true
	}
	return "", false
}

// format names what a text list was written for by its most common syntax.
func (r *reader) format() string {
	counts := []int{r.rules, r.domains, r.ips, r.hosts, r.adblock, r.v2fly}
	most := slices.Max(counts)
	switch {
	case most == 0:
		if len(r.list.Skipped) == 0 {
			return ""
		}
		return "无法识别的格式"
	case r.plainSuffix:
		return "V2Fly"
	}
	switch slices.Index(counts, most) {
	case 0:
		switch {
		case r.qx:
			return "Quantumult X"
		case r.surge:
			return "Surge"
		}
		return "规则列表"
	case 1:
		if r.dotSuffix {
			return "Surge"
		}
		return "域名列表"
	case 2:
		return "IP 段列表"
	case 3:
		return "hosts 文件"
	case 4:
		return "AdBlock"
	}
	return "V2Fly"
}
