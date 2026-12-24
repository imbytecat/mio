package node

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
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
	if left, right, ok := strings.Cut(line, "="); ok {
		first, _, _ := strings.Cut(right, ",")
		if _, _, isAddr := hostPort(first); isAddr && oneOf(quanxTypes, strings.ToLower(strings.TrimSpace(left))) {
			return QuanX, proxyLine{}
		}
	}
	m := proxyLineRe.FindStringSubmatch(line)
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

func isComment(line string) bool {
	return strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";")
}

// isProxySection tells the sections whose lines are nodes: Surge's and Loon's
// [Proxy], Quantumult X's [server_local].
func isProxySection(section string) bool { return section == "proxy" || section == "server_local" }

func sectionName(line string) (string, bool) {
	if len(line) < 2 || line[0] != '[' || line[len(line)-1] != ']' {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(line[1 : len(line)-1])), true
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
			out[cur] = append(out[cur], line)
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
	if decoded, ok := decodeText(text); ok {
		inner := clean(decoded)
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
	wg := wireguardSections(lines)
	r := Result{Format: Links, Nodes: []Node{}}
	// found has the formats in the text, first ones first.
	var found []Format
	counts := map[Format]int{}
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
		format, pl := classify(line)
		name := pl.name
		skip := func(reason string) {
			r.Skipped = append(r.Skipped, Skipped{Line: i + 1, Text: line, Name: name, Reason: reason})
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
			nodes, err = one(parseSurge(pl, wg))
		default:
			switch {
			case pl.typ != "":
				skip("无法识别的节点类型 " + pl.typ)
			case section == "":
				skip(notShared)
			default:
				skip(notLine)
			}
			continue
		}
		if _, no := err.(notLink); !no && !slices.Contains(found, format) {
			found = append(found, format)
		}
		if err != nil {
			if err != errIgnore {
				skip(err.Error())
			}
			continue
		}
		for _, n := range nodes {
			name = cmp.Or(Str(n["name"]), name)
			if n, err := usable(n); err != nil {
				skip(err.Error())
			} else {
				r.Nodes = append(r.Nodes, n)
				counts[format]++
			}
		}
	}
	uniqueNames(r.Nodes)
	if len(found) == 0 {
		return r, false
	}
	// A mix is named after what most of it is written in.
	r.Format = slices.MaxFunc(found, func(a, b Format) int { return counts[a] - counts[b] })
	return r, true
}

// one is what a reader of single nodes found, as a list.
func one(n Node, err error) ([]Node, error) { return []Node{n}, err }

// bandwidth turns a rate in Mbit/s into Mihomo's text for it, which has no
// parts of one. None is no text.
func bandwidth(mbps string) string {
	n, err := strconv.ParseFloat(mbps, 64)
	switch {
	case err != nil:
		return mbps
	case n == 0:
		return ""
	}
	return strconv.FormatFloat(max(math.Round(n), 1), 'f', 0, 64) + " Mbps"
}

// lineHysteria2 reads what the lines have for Hysteria 2, besides the password
// and TLS.
func lineHysteria2(n Node, f *fields, password string, t tlsSpec) error {
	if password == "" {
		return missing("password")
	}
	n["password"] = password
	set(n, "down", bandwidth(f.str("download-bandwidth")))
	set(n, "ports", strings.NewReplacer(";", ",", ":", "-").Replace(f.str("port-hopping", "server-ports")))
	f.copy(n, "port-hopping-interval:int>hop-interval hop-interval:int")
	if key := f.str("salamander-password"); key != "" {
		n["obfs"], n["obfs-password"] = "salamander", key
	}
	return t.apply(n)
}
