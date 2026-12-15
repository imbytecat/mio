// Package rule reads rule lists written for any popular proxy client
// into one form. Renderers turn that form into what a client loads, so a
// new input format needs no change to the renderers and a new client needs
// no change to the readers.
package rule

import (
	"bytes"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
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

// Rule is one condition of a rule list. A list has no policies: the rule
// that uses the list decides where matching connections go.
type Rule struct {
	Type  string
	Value string
	// NoResolve: an IP condition does not resolve a domain name to match.
	NoResolve bool
	// Rules are the conditions AND, OR and NOT combine.
	Rules []Rule
	// Line is what the rule was read from.
	Line string
}

// Why a line is skipped.
const (
	// Invalid lines are not anything Mio can read.
	Invalid = "invalid"
	// Unsupported lines are understood, but cannot be expressed as a rule
	// of the target, such as AdBlock exceptions or Surge's USER-AGENT.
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

func (p *problem) Error() string { return p.reason }

func invalid(format string, a ...any) *problem {
	return &problem{Invalid, fmt.Sprintf(format, a...)}
}

func unsupported(format string, a ...any) *problem {
	return &problem{Unsupported, fmt.Sprintf(format, a...)}
}

func (l *List) skip(line string, p *problem) {
	l.Skipped = append(l.Skipped, Skip{Line: line, Kind: p.kind, Reason: p.reason})
}

// Parse reads a downloaded rule list, recognizing its format.
func Parse(body []byte) (*List, error) {
	body = bytes.TrimPrefix(body, []byte("\ufeff"))
	trimmed := bytes.TrimSpace(body)
	head := trimmed[:min(len(trimmed), 1024)]
	switch {
	case len(trimmed) == 0:
		return nil, errors.New("内容是空的")
	case bytes.HasPrefix(body, zstdMagic):
		return readMRS(body)
	case bytes.HasPrefix(body, []byte("SRS")) && len(body) > 4 && body[3] < 8:
		return nil, errors.New("这是 sing-box 的二进制规则集（.srs），请改用同名的 .json 源文件")
	case bytes.IndexByte(head, 0) >= 0:
		return nil, errors.New("下载到的是二进制文件，不是规则列表")
	case trimmed[0] == '<':
		return nil, errors.New("下载到的是网页而不是规则列表，请检查地址")
	case trimmed[0] == '{' && !nunjucks.Match(trimmed) || structured.Match(body):
		// A JSON object, not a Nunjucks tag of a Surgio snippet.
		return readStructured(body)
	}
	list := readText(string(body), false)
	if len(list.Rules) == 0 && len(list.Skipped) == 0 {
		return nil, errors.New("内容里没有规则，只有注释")
	}
	return list, nil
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
		return nil, errors.New("没有找到 payload 规则列表")
	}
	list := readLines(lines, true)
	list.Format = "Clash YAML"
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
		list.Format = "Surgio 片段"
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

// readPrefix reads an IP prefix or a single address.
func readPrefix(s string) (string, bool) {
	if _, err := netip.ParsePrefix(s); err == nil {
		return s, true
	}
	if a, err := netip.ParseAddr(s); err == nil && a.Zone() == "" {
		return netip.PrefixFrom(a, a.BitLen()).String(), true
	}
	return "", false
}

// check validates a rule's value for its type and writes it one way.
func (r *Rule) check() *problem {
	switch r.Type {
	case Match:
		r.Value = ""
		return nil
	case Domain, DomainSuffix:
		v := strings.ToLower(strings.TrimSuffix(r.Value, "."))
		if r.Type == DomainSuffix {
			v = strings.TrimPrefix(strings.TrimPrefix(v, "+"), ".")
		}
		if !IsDomain(v) {
			return invalid("不是有效的域名")
		}
		r.Value = v
	case DomainWildcard:
		v := strings.ToLower(r.Value)
		if !isWildcard(v) {
			return invalid("不是有效的域名通配符")
		}
		r.Value = v
	case DomainKeyword:
		r.Value = strings.ToLower(r.Value)
	case IPCIDR, SrcIPCIDR:
		p, ok := readPrefix(r.Value)
		if !ok {
			return invalid("不是有效的 IP 段")
		}
		r.Value = p
	case Network:
		r.Value = strings.ToLower(r.Value)
	}
	if r.Value == "" && len(r.Rules) == 0 {
		return invalid("缺少匹配内容")
	}
	return nil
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
		return "v2fly 域名列表"
	}
	switch slices.Index(counts, most) {
	case 0:
		switch {
		case r.qx:
			return "Quantumult X 规则"
		case r.surge:
			return "Surge / Loon 规则"
		}
		return "规则列表"
	case 1:
		if r.dotSuffix {
			return "Surge DOMAIN-SET"
		}
		return "域名列表"
	case 2:
		return "IP 段列表"
	case 3:
		return "hosts 文件"
	case 4:
		return "AdGuard / AdBlock 规则"
	}
	return "v2fly 域名列表"
}
