// Package rule reads rule lists written for any popular proxy client
// into one form. Renderers turn that form into what a client loads, so a
// new input format needs no change to the renderers and a new client needs
// no change to the readers.
package rule

import (
	"bytes"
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
	"golang.org/x/net/idna"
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
	PackageName   = "PACKAGE-NAME" // an Android app
	And           = "AND"
	Or            = "OR"
	Not           = "NOT"
	Match         = "MATCH" // everything: the final rule of a config
)

// RestOfLine are the types whose pattern may contain commas: the rest of the
// line is the pattern, as Mihomo reads it.
var RestOfLine = setOf(DomainRegex, "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX")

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

// String writes a rule as Clash does.
func (r Rule) String() string {
	if len(r.Rules) > 0 {
		parts := make([]string, len(r.Rules))
		for i, child := range r.Rules {
			parts[i] = "(" + child.String() + ")"
		}
		return r.Type + ",(" + strings.Join(parts, ",") + ")"
	}
	if r.Value == "" {
		return r.Type
	}
	return r.Type + "," + r.Value
}

// All goes through a rule and all the conditions in it.
func (r Rule) All() iter.Seq[Rule] {
	return func(yield func(Rule) bool) { r.each(yield) }
}

func (r Rule) each(yield func(Rule) bool) bool {
	return yield(r) && !slices.ContainsFunc(r.Rules, func(child Rule) bool { return !child.each(yield) })
}

// Below is the domain whose subdomains a rule with wildcards stands for, as
// ".example.com" and "*.example.com" do; "" for any other rule.
func (r Rule) Below() string {
	prefix := "."
	switch r.Type {
	case DomainPattern:
	case DomainWildcard:
		prefix = "*."
	default:
		return ""
	}
	if domain, ok := strings.CutPrefix(r.Value, prefix); ok && IsDomain(domain) {
		return domain
	}
	return ""
}

// Regex spells the wildcards of a rule as a regular expression, for clients
// that have no such rules.
func (r Rule) Regex() string {
	if r.Type != DomainPattern {
		text := regexp.QuoteMeta(r.Value)
		return "^" + strings.NewReplacer(`\*`, `.*`, `\?`, `.`).Replace(text) + "$"
	}
	prefix, value := "", r.Value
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

// ASCII writes a domain name as DNS and TLS do, which is what clients
// compare with. Wildcards stay as they are.
func ASCII(name string) string {
	if ascii(name) {
		return name
	}
	if out, err := idna.ToASCII(name); err == nil {
		return out
	}
	return name
}

func ascii(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf })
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

// Parse reads a downloaded rule list, recognizing its format. A list it
// returns has rules, or lines that yield none.
func Parse(body []byte) (*List, error) {
	list, err := parse(bytes.TrimPrefix(body, []byte("\ufeff")))
	if err == nil && len(list.Rules)+len(list.Skipped) == 0 {
		return nil, errors.New("内容仅包含注释，无有效规则")
	}
	return list, err
}

func parse(body []byte) (*List, error) {
	trimmed := bytes.TrimSpace(body)
	head := trimmed[:min(len(trimmed), 1024)]
	switch {
	case len(trimmed) == 0:
		return nil, errors.New("内容是空的")
	case bytes.HasPrefix(body, zstdMagic):
		return readMRS(body)
	case bytes.HasPrefix(body, []byte("SRS")) && len(body) > 4 && body[3] < 8:
		return nil, errors.New("不支持 singbox 二进制规则集（.srs），请导入 JSON 源文件")
	case bytes.IndexByte(head, 0) >= 0:
		return nil, errors.New("下载到的是二进制文件，不是规则列表")
	case trimmed[0] == '<':
		return nil, errors.New("下载到的是网页而不是规则列表，请检查地址")
	case trimmed[0] == '{' && !nunjucks.Match(trimmed) || structured.Match(body):
		// A JSON object, not a Nunjucks tag of a Surgio snippet.
		return readStructured(body)
	}
	return readText(string(body), false), nil
}

// ParsePayload reads the payload of a rule-provider written into a Clash or
// Mihomo config. Lines in other formats are recognized as well, but
// ".example.com" keeps its Clash meaning: the subdomains only.
func ParsePayload(payload []string) *List {
	return readText(strings.Join(payload, "\n"), true)
}

// readStructured reads a Clash YAML payload or a sing-box rule-set source.
func readStructured(body []byte) (*List, error) {
	var doc struct {
		Payload []any `yaml:"payload"`
		Rules   []any `yaml:"rules"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil {
		msg, _, _ := strings.Cut(err.Error(), "\n")
		return nil, errors.New("YAML 格式有误：" + strings.TrimPrefix(msg, "yaml: "))
	}
	if len(doc.Rules) > 0 {
		if _, ok := doc.Rules[0].(map[string]any); ok {
			return readSingBox(doc.Rules), nil
		}
	}
	var lines []string
	var odd []Skip
	for _, v := range append(doc.Payload, doc.Rules...) {
		switch v.(type) {
		case map[string]any, []any, nil:
			odd = append(odd, Skip{Line: compactJSON(v), Kind: Invalid, Reason: "不是一行文本"})
			continue
		}
		if line := trimComment(fmt.Sprint(v)); line != "" && !isComment(line) {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 && len(odd) == 0 {
		return nil, errors.New("未找到 payload 规则列表")
	}
	list := readLines(lines, true)
	list.Format = "Mihomo"
	list.Skipped = append(list.Skipped, odd...)
	return list, nil
}

// readText reads a list with one rule per line.
func readText(text string, mihomo bool) *List {
	text, surgio := stripSurgio(text)
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || isComment(line) {
			continue
		}
		if line = trimComment(line); line != "" {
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
// headers such as "[Adblock Plus 2.0]".
func isComment(line string) bool {
	switch line[0] {
	case '#', ';', '!', '[':
		return true
	}
	return strings.HasPrefix(line, "//")
}

// trimComment drops comments some lists append to a line.
func trimComment(line string) string {
	line = strings.TrimSpace(line)
	if i := strings.Index(line, " #"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	if i := strings.Index(line, " //"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	return line
}

// readLines reads lines without comments. Mihomo's own lists keep their
// meaning of ".example.com", the subdomains only; Surge's DOMAIN-SET, where
// it also matches example.com, never writes "+.example.com", which tells
// the two apart.
func readLines(lines []string, mihomo bool) *List {
	r := &reader{}
	plus, dot := false, false
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "+."):
			plus = true
		case strings.HasPrefix(l, "."):
			dot = true
		}
		if kind, _, ok := strings.Cut(l, ":"); ok && !r.plainSuffix {
			switch strings.ToLower(kind) {
			case "full", "domain", "keyword", "regexp", "include":
				r.plainSuffix = true
			}
		}
	}
	r.dotSuffix = !mihomo && dot && !plus
	for _, line := range lines {
		r.read(line)
	}
	r.list.Format = r.format()
	return &r.list
}

// IsDomain reports whether s is a lower-case domain name without wildcards.
func IsDomain(s string) bool {
	label := 0
	for _, c := range s {
		switch {
		case c == '.':
			if label == 0 {
				return false
			}
			label = 0
			continue
		case 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '-', c == '_':
		case c >= 0x80 && (unicode.IsLetter(c) || unicode.IsNumber(c) || unicode.Is(unicode.Mn, c)):
		default:
			return false
		}
		label++
	}
	return label > 0
}

// isPattern reports whether s is a Clash domain pattern with "*" labels.
func isPattern(s string) bool {
	if !strings.Contains(s, "*") {
		return false
	}
	if rest, ok := strings.CutPrefix(s, "+."); ok {
		s = rest
	} else {
		s = strings.TrimPrefix(s, ".")
	}
	for l := range strings.SplitSeq(s, ".") {
		if l != "*" && !IsDomain(l) {
			return false
		}
	}
	return true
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
