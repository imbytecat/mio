package node

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// proxyLine is `Name = type, argument, …`, which Surge and Loon share.
type proxyLine struct {
	name, typ string
	args      []string
}

var (
	proxyLineRe = regexp.MustCompile(`^([^=]+?)\s*=\s*([A-Za-z0-9][A-Za-z0-9_-]*)\s*(?:,(.*))?$`)
	schemeRe    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)
)

// headers are the keys of the lines at the top of a subscription where
// Shadowrocket looks for its name and the traffic left.
const headers = "remarks status"

// quanxTypes are the keys that start a Quantumult X server line.
const quanxTypes = "shadowsocks vmess vless trojan http socks5 anytls hysteria2 mieru"

// Types that only one of Surge and Loon has tell the two apart; the rest
// are told by how their settings are written.
const (
	surgeTypes = `ss snell tuic-v5 socks5-tls ssh external tailscale direct reject reject-tinygif reject-drop
		reject-no-drop`
	loonTypes = "shadowsocks shadowsocksr vless"
	bothTypes = "vmess trojan hysteria2 anytls tuic wireguard http https socks5"
)

// names tells whether one of the arguments is a setting with one of the keys.
func names(args []string, keys string) bool {
	return slices.ContainsFunc(args, func(arg string) bool { k, _, _ := keyValue(arg); return oneOf(keys, k) })
}

// classify tells what one line is written in, "" if it is no node. Comments
// and section headers are already removed.
func classify(line string) (Format, proxyLine) {
	if schemeRe.MatchString(line) {
		return Links, proxyLine{}
	}
	left, right, _ := strings.Cut(line, "=")
	first, _, _ := strings.Cut(right, ",")
	if _, _, isAddr := hostPort(first); isAddr && oneOf(quanxTypes, strings.ToLower(strings.TrimSpace(left))) {
		return QuanX, proxyLine{}
	}
	// A name may have a # in it.
	m := proxyLineRe.FindStringSubmatch(left + "=" + uncommented(right))
	if m == nil {
		return "", proxyLine{}
	}
	pl := proxyLine{name: strings.TrimSpace(m[1]), typ: strings.ToLower(m[2])}
	if m[3] != "" {
		pl.args = splitArgs(m[3])
	}
	switch {
	case oneOf(loonTypes, pl.typ):
		return Loon, pl
	case oneOf(surgeTypes, pl.typ):
		return Surge, pl
	case !oneOf(bothTypes, pl.typ):
		return "", pl
	}
	switch pl.typ {
	case "vmess", "trojan", "hysteria2", "anytls", "tuic":
		// Surge names the secret, anywhere among the settings; Loon puts it
		// in place, after the port. For vmess the cipher comes first, which
		// cannot be taken for a setting as a password can.
		if len(pl.args) > 2 && !names(pl.args[2:], "password username uuid token encrypt-method") {
			if _, _, ok := keyValue(pl.args[2]); !ok || pl.typ != "vmess" {
				return Loon, pl
			}
		}
	case "wireguard":
		if names(pl.args, "interface-ip") {
			return Loon, pl
		}
	case "http", "https", "socks5":
		if names(pl.args, "over-tls tls-name") {
			return Loon, pl
		}
	}
	return Surge, pl
}

// linkStart is where the link to a node begins. The address of a website,
// which nodes like to have in their names, is none: it has nobody to log in.
var linkStart = regexp.MustCompile(`(?i)(?:vmess|vless|trojan-go|trojan|ssr|ss|hysteria2?(?:\+realm)?|hy2(?:\+realm)?|tuic|` +
	`anytls|socks5h|socks5|socks|wireguard|wg|mierus|mieru|juicity|snell|naive\+(?:https|quic))://\S|(?i)https?://[^\s/?#@]+@`)

// apart takes a line to pieces that has several links, as is left of a text
// without its line breaks, or something else in front of one.
func apart(line string) []string {
	first := strings.Index(line, "://")
	if first < 0 || schemeRe.MatchString(line) && strings.LastIndex(line, "://") == first {
		return []string{line}
	}
	format, _ := classify(line)
	if format != "" && format != Links {
		return []string{line}
	}
	var starts []int
	if format == Links {
		starts = []int{0}
	}
	for _, at := range linkStart.FindAllStringIndex(line, -1) {
		// Behind any of these it is a part of the link there is already.
		if i := at[0]; i == 0 && format == "" || i > 0 && !strings.ContainsRune("+-.=/?&%@", rune(line[i-1])) {
			starts = append(starts, i)
		}
	}
	if len(starts) == 0 {
		return []string{line}
	}
	var pieces []string
	end := len(line)
	for _, at := range slices.Backward(starts) {
		piece := line[at:end]
		// "wss://" ends like that too, and so may a name in front of a link.
		if at > 0 && isLetter(line[at-1]) && strings.EqualFold(piece[:len("ss://")], "ss://") {
			if _, err := parseLink(splitLink(piece)); err != nil {
				continue
			}
		}
		if end < len(line) {
			piece = strings.TrimRight(piece, " \t,;|，；、")
		}
		pieces, end = append(pieces, piece), at
	}
	slices.Reverse(pieces)
	return pieces
}

func isLetter(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }

func isComment(line string) bool {
	return strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";")
}

// isProxySection tells the sections whose lines are nodes: Surge's and Loon's
// [Proxy], Quantumult X's [server_local].
func isProxySection(section string) bool { return section == "proxy" || section == "server_local" }

func sectionName(line string) (string, bool) {
	if !strings.HasPrefix(line, "[") {
		return "", false
	}
	// "[SS] HK = wireguard, peers=[…]" is a node.
	name, ok := strings.CutSuffix(uncommented(line[1:]), "]")
	return strings.ToLower(strings.TrimSpace(name)), ok && !strings.Contains(name, "]")
}

// hasProxySection tells a config of Surge, Loon or Quantumult X from other
// text: it has a section with nodes in it.
func hasProxySection(text string) bool {
	for line := range strings.SplitSeq(text, "\n") {
		if s, ok := sectionName(strings.TrimSpace(line)); ok && isProxySection(s) {
			return true
		}
	}
	return false
}

// wireguardSections collects the settings of Surge's [WireGuard name]
// sections, which its wireguard nodes refer to, by the name in lower case.
func wireguardSections(lines []string) map[string][]string {
	out := map[string][]string{}
	var cur string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if s, ok := sectionName(line); ok {
			cur = ""
			if rest, found := strings.CutPrefix(s, "wireguard "); found {
				cur = strings.TrimSpace(rest)
				out[cur] = []string{}
			}
			continue
		}
		if cur != "" && line != "" && !isComment(line) {
			out[cur] = append(out[cur], uncommented(line))
		}
	}
	return out
}

// printable is true for text a person could have written, which a Base64
// decoding of something else is not.
func printable(b []byte) bool {
	if len(b) == 0 || !utf8.Valid(b) {
		return false
	}
	for _, c := range b {
		if c < 0x20 && c != '\n' && c != '\r' && c != '\t' {
			return false
		}
	}
	return true
}

// parseLines reads a text of nodes, one per line, in any mix of share links,
// Surge, Loon and Quantumult X lines, or all of it Base64 encoded. The bool
// says whether anything in it looked like nodes, even if none could be used.
func parseLines(text string) (Result, bool) {
	if decoded, ok := decodeBase64(text); ok {
		inner := clean(string(decoded))
		if r, ok := parseStructured(inner); ok {
			return r, true
		}
		if r, ok := parseLinesPlain(inner); ok {
			return r, true
		}
	}
	return parseLinesPlain(text)
}

func parseLinesPlain(text string) (Result, bool) {
	lines := strings.Split(text, "\n")
	r := lineReader{Result: Result{Format: Links, Nodes: []Node{}}, wireguard: wireguardSections(lines), counts: map[Format]int{}}
	section := ""
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || isComment(line) {
			continue
		}
		if s, ok := sectionName(line); ok {
			section = s
			continue
		}
		if section != "" && !isProxySection(section) {
			continue
		}
		for _, line := range apart(line) {
			r.read(i+1, line, section)
		}
	}
	if len(r.found) == 0 {
		return r.Result, false
	}
	// A mix is named after what most of it is written in.
	r.Format = slices.MaxFunc(r.found, func(a, b Format) int { return r.counts[a] - r.counts[b] })
	return r.Result, true
}

// lineReader reads the nodes of a text one after another.
type lineReader struct {
	Result
	// wireguard are the sections with the settings of Surge's nodes.
	wireguard map[string][]string
	// found has the formats in the text, first ones first, and counts the
	// nodes of each.
	found  []Format
	counts map[Format]int
}

// maxLine is how long a line with a node can be. What a link has inside is
// Base64 or JSON, which take far more memory once they are read.
const maxLine = 1 << 16

// read reads a line, or one of several links on it.
func (r *lineReader) read(at int, line, section string) {
	if len(line) > maxLine {
		r.Skipped = append(r.Skipped, Skipped{Line: at, Reason: tree.ErrTooMuch.Error()})
		return
	}
	format, pl := classify(line)
	name := pl.name
	skip := func(reason string) {
		r.Skipped = append(r.Skipped, Skipped{Line: at, Text: line, Name: name, Reason: reason})
	}
	var nodes []Node
	var err error
	switch format {
	case Links:
		l := splitLink(line)
		name = cmp.Or(linkName(l.name), l.scheme+"://…")
		nodes, err = parseLink(l)
	case QuanX:
		_, name = quanxTag(line)
		nodes, err = one(parseQuanX(line))
	case Loon:
		nodes, err = one(parseLoon(pl))
	case Surge:
		nodes, err = one(parseSurge(pl, r.wireguard))
	default:
		switch {
		case len(pl.args) > 0 && !oneOf(headers, strings.ToLower(name)):
			skip("无法识别的节点类型 " + pl.typ)
		case section == "":
			skip(notShared)
		default:
			skip(notLine)
		}
		return
	}
	if err != errAddress && !slices.Contains(r.found, format) {
		r.found = append(r.found, format)
	}
	switch {
	case err == errIgnore:
		return
	case err != nil:
		if len(nodes) > 0 {
			name = cmp.Or(Str(nodes[0]["name"]), name)
		}
		skip(err.Error())
		return
	}
	for _, n := range nodes {
		name = cmp.Or(Str(n["name"]), name)
		n, err := usable(n)
		if err != nil {
			skip(err.Error())
			continue
		}
		r.Nodes = append(r.Nodes, n)
		r.counts[format]++
	}
}

// one is what a reader of single nodes found, as a list.
func one(n Node, err error) ([]Node, error) { return []Node{n}, err }

// lineHysteria2 reads what the lines have for Hysteria 2, besides the password
// and TLS.
func lineHysteria2(n Node, f *fields, password string, t tlsSpec) error {
	if password == "" {
		return missing("password")
	}
	n["password"] = password
	set(n, "down", f.str("download-bandwidth"))
	set(n, "ports", strings.NewReplacer(";", ",", ":", "-").Replace(f.str("port-hopping", "server-ports")))
	f.copy(n, "port-hopping-interval:int>hop-interval hop-interval:int")
	for _, obfs := range []string{"salamander", "gecko"} {
		if key := f.str(obfs + "-password"); key != "" {
			n["obfs"], n["obfs-password"] = obfs, key
		}
	}
	return t.apply(n)
}
