package node

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/metacubex/mihomo/common/convert"
)

// lineKind says which language one line of a text is written in.
type lineKind int

const (
	kindNone lineKind = iota
	kindLink
	kindQuanX
	kindSurge
	kindLoon
)

func (k lineKind) format() Format {
	switch k {
	case kindQuanX:
		return QuanX
	case kindSurge:
		return Surge
	case kindLoon:
		return Loon
	}
	return Links
}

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
var quanxTypes = []string{"shadowsocks", "vmess", "vless", "trojan", "http", "socks5", "anytls", "hysteria2", "mieru"}

// Types that only one of Surge and Loon has tell the two apart; the rest
// are told by how their settings are written.
var (
	surgeOnly = []string{"ss", "snell", "tuic-v5", "socks5-tls", "ssh", "external", "tailscale", "direct", "reject",
		"reject-tinygif", "reject-drop", "reject-no-drop"}
	loonOnly = []string{"shadowsocks", "shadowsocksr", "vless"}
	// shared lists the types with the same name in both.
	shared = []string{"vmess", "trojan", "hysteria2", "anytls", "tuic", "wireguard", "http", "https", "socks5"}
)

// secretKeys are the settings Surge names where Loon writes a bare value.
var secretKeys = []string{"password", "username", "uuid", "token", "encrypt-method", "section-name"}

// classify reads one line, comments and section headers already removed.
func classify(line string) (lineKind, proxyLine) {
	if schemeRe.MatchString(line) {
		return kindLink, proxyLine{}
	}
	if left, right, ok := strings.Cut(line, "="); ok {
		first, _, _ := strings.Cut(right, ",")
		if _, _, isAddr := hostPort(first); isAddr && contains(quanxTypes, strings.ToLower(strings.TrimSpace(left))) {
			return kindQuanX, proxyLine{}
		}
	}
	m := proxyLineRe.FindStringSubmatch(line)
	if m == nil {
		return kindNone, proxyLine{}
	}
	pl := proxyLine{name: strings.TrimSpace(m[1]), typ: strings.ToLower(m[2])}
	if m[3] != "" {
		pl.args = splitArgs(m[3])
	}
	switch {
	case contains(loonOnly, pl.typ):
		return kindLoon, pl
	case contains(surgeOnly, pl.typ):
		return kindSurge, pl
	case !contains(shared, pl.typ):
		return kindNone, pl
	}
	switch pl.typ {
	case "vmess", "trojan", "hysteria2", "anytls", "tuic":
		// Surge writes every setting as key=value, Loon puts the secret in place.
		if len(pl.args) > 2 {
			if k, _, ok := keyValue(pl.args[2]); !ok || !contains(secretKeys, k) {
				return kindLoon, pl
			}
		}
	case "wireguard":
		for _, a := range pl.args {
			if k, _, ok := keyValue(a); ok && k == "interface-ip" {
				return kindLoon, pl
			}
		}
	case "http", "https", "socks5":
		for _, a := range pl.args {
			if k, _, ok := keyValue(a); ok && (k == "over-tls" || k == "tls-name") {
				return kindLoon, pl
			}
		}
	}
	return kindSurge, pl
}

func isComment(line string) bool {
	return strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";")
}

// proxySections are the sections whose lines are nodes: Surge's and Loon's
// [Proxy], Quantumult X's [server_local].
func isProxySection(section string) bool {
	return section == "" || section == "proxy" || section == "server_local"
}

func sectionName(line string) (string, bool) {
	if len(line) < 2 || line[0] != '[' || line[len(line)-1] != ']' {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(line[1 : len(line)-1])), true
}

// hasProxySection tells a config of Surge, Loon or Quantumult X from other
// text: it has a section with nodes in it.
func hasProxySection(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		if s, ok := sectionName(strings.TrimSpace(line)); ok && (s == "proxy" || s == "server_local") {
			return true
		}
	}
	return false
}

// wireguardSections collects the settings of Surge's [WireGuard name]
// sections, which its wireguard nodes refer to.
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
	if decoded, err := convert.TryDecodeBase64(text); err == nil && printable(decoded) {
		inner := clean(string(decoded))
		if r, ok := parseStructured(inner); ok {
			return r, true
		}
		if r, ok := parseLinesPlain(inner); ok || len(r.Nodes) > 0 {
			return r, true
		}
	}
	return parseLinesPlain(text)
}

func parseLinesPlain(text string) (Result, bool) {
	lines := strings.Split(text, "\n")
	wg := wireguardSections(lines)
	var r Result
	counts := map[Format]int{}
	var order []Format
	recognized := false
	section := ""
	seen := func(f Format) {
		if !slices.Contains(order, f) {
			order = append(order, f)
		}
	}
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || isComment(line) {
			continue
		}
		if s, ok := sectionName(line); ok {
			section = s
			continue
		}
		if !isProxySection(section) {
			continue
		}
		skip := func(reason string) {
			r.Skipped = append(r.Skipped, Skipped{Line: i + 1, Text: line, Reason: reason})
		}
		kind, pl := classify(line)
		switch kind {
		case kindLink:
			converted, err := convert.ConvertsV2Ray([]byte(line))
			if err != nil || len(converted) == 0 {
				skip("无法解析此分享链接")
				continue
			}
			for _, n := range converted {
				// The converter leaves ports as strings; nodes should read like
				// hand-written ones.
				if port, ok := n["port"].(string); ok {
					if v, err := strconv.Atoi(port); err == nil {
						n["port"] = v
					}
				}
				r.Nodes = append(r.Nodes, n)
				counts[Links]++
			}
			seen(Links)
			recognized = recognized || len(converted) > 0
			continue
		case kindNone:
			switch {
			case pl.typ != "":
				skip("无法识别的节点类型 " + pl.typ)
			case section == "":
				skip("不是分享链接")
			default:
				skip("无法识别")
			}
			continue
		}
		var n Node
		var err error
		switch kind {
		case kindQuanX:
			n, err = parseQuanX(line)
		case kindLoon:
			n, err = parseLoon(pl)
		default:
			n, err = parseSurge(pl, wg)
		}
		f := kind.format()
		recognized = true
		seen(f)
		switch {
		case err == errIgnore:
		case err != nil:
			skip(err.Error())
		default:
			r.Nodes = append(r.Nodes, n)
			counts[f]++
		}
	}
	uniqueNames(r.Nodes)
	// A mix is named after what most of it is written in.
	r.Format = Links
	best := -1
	for _, f := range order {
		if counts[f] > best {
			r.Format, best = f, counts[f]
		}
	}
	return r, recognized
}

// bandwidth turns a rate in Mbit/s into Mihomo's text for it.
func bandwidth(mbps string) string {
	if _, err := strconv.ParseFloat(mbps, 64); err == nil {
		return mbps + " Mbps"
	}
	return mbps
}

// lineHysteria2 shares node construction across line formats. Loon passes
// its positional password; the other readers obtain it from named fields.
func lineHysteria2(kind lineKind, name, server string, port int, password string, f *fields) (Node, error) {
	if password == "" {
		return nil, fmt.Errorf("缺少密码")
	}
	n := baseNode("hysteria2", name, server, port)
	n["password"] = password
	if down := f.str("download-bandwidth"); down != "" {
		n["down"] = bandwidth(down)
	}
	portsKey, intervalKey := "port-hopping", "port-hopping-interval"
	if kind == kindLoon {
		portsKey, intervalKey = "server-ports", "hop-interval"
	}
	if ports := f.str(portsKey); ports != "" {
		switch kind {
		case kindSurge:
			ports = strings.ReplaceAll(ports, ";", ",")
		case kindLoon:
			ports = strings.ReplaceAll(ports, ":", "-")
		}
		n["ports"] = ports
		if v := f.num(intervalKey); v > 0 {
			n["hop-interval"] = v
		}
	}
	if key := f.str("salamander-password"); key != "" {
		n["obfs"], n["obfs-password"] = "salamander", key
	}
	var t tlsSpec
	var err error
	switch kind {
	case kindQuanX:
		t, err = quanxTLS(f, true, "")
	case kindLoon:
		t, err = loonTLS(f, true)
	default:
		t, err = lineTLS(f, true)
	}
	if err != nil {
		return nil, err
	}
	if t.alpn == nil {
		t.alpn = []string{"h3"}
	}
	return n, finish(n, t, transport{})
}
