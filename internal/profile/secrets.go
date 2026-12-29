package profile

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// What tells a secret in a config, whatever the block it is in is called.

var (
	// credentialKey is that of a setting, or a request header, that holds a
	// password, a key or who may log in.
	credentialKey = regexp.MustCompile(`(^|-)(passw(or)?d|passphrase|secret|token|uuid|psk|key|key-id|userkey|auth|auth-str|authorization|authentication|credentials?|cookie|username|users)$`)
	publicKey     = regexp.MustCompile(`(public|padding|hash)-key$`)
	privateKey    = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY`)
	uuid          = regexp.MustCompile(`(?i)^[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$`)

	link = regexp.MustCompile(`(?i)\b[a-z][\w+.-]*://[^\s'"<>,\]}]+`)
	// nodeLink begins those that apps share nodes as, which have the address and
	// the password in them.
	nodeLink = regexp.MustCompile(`(?i)^(ssr?|vmess|vless|trojan|hysteria2?|hy2|tuic|anytls|snell|juicity|mierus?|wireguard|wg|ssh|socks[45]?[ah]?|naive\+\w+)://`)
	// login is the name and the password in front of a host, which may have an
	// "@" in them.
	login = regexp.MustCompile(`(?i)^([a-z][\w+.-]*://)[^/?#\s]+@`)
	// Files on GitHub are often addressed by commit.
	gitHub = regexp.MustCompile(`(?i)(^|\.)(githubusercontent\.com|jsdelivr\.net)$`)
	commit = regexp.MustCompile(`^[\da-f]{40}$`)

	// token is what one is written with, and stretch some of the same kind of
	// letters in it.
	token   = regexp.MustCompile(`^[\w+/=-]+$`)
	stretch = regexp.MustCompile(`\d+|[A-Z]?[a-z]+|[A-Z]+`)
	symbol  = regexp.MustCompile(`[^\dA-Za-z]+`)
	noWord  = regexp.MustCompile(`[^\w-]+`)

	note         = regexp.MustCompile(`(?:^|\s)#.*`)
	notePassword = regexp.MustCompile(`(密码|密钥|口令|令牌)\s*[:：=]\s*\S`)
	noteSetting  = regexp.MustCompile(`([\w-]+)(?:["']:\s*|:\s+|=)["']?[^\s"',{}\[\]=]`)
)

// plainKey is a key as Mihomo reads it in nodes, groups, providers and
// listeners: in any case, with _ or -.
func plainKey(key string) string { return strings.ReplaceAll(strings.ToLower(key), "_", "-") }

// isCredentialKey tells by a plain key whether what is under it is a secret.
func isCredentialKey(key string) bool {
	return credentialKey.MatchString(key) && !publicKey.MatchString(key)
}

// isCredential reports whether a setting is a secret for certain, by its plain
// key or by what it says.
func isCredential(key string, n *yaml.Node) bool {
	isKey := func(n *yaml.Node) bool { return privateKey.MatchString(textOf(n)) }
	switch n.Kind {
	case yaml.SequenceNode:
		return len(n.Content) > 0 && (isCredentialKey(key) || slices.ContainsFunc(n.Content, isKey))
	case yaml.MappingNode:
		// Such as `users: {name: password}`.
		for _, value := range tree.Pairs(n) {
			if isCredentialKey(key) && isCredential(key, value) {
				return true
			}
		}
		return false
	}
	text := textOf(n)
	return text != "" && n.ShortTag() != "!!bool" &&
		(isCredentialKey(key) || nodeLink.MatchString(text) || uuid.MatchString(text) || isKey(n))
}

// textUnder is what a mapping has under a plain key.
func textUnder(m *yaml.Node, key string) string {
	for k, value := range tree.Pairs(m) {
		if plainKey(k.Value) == key {
			return textOf(value)
		}
	}
	return ""
}

// isNode reports whether a mapping describes a node.
func isNode(m *yaml.Node) bool { return textUnder(m, "type") != "" && textUnder(m, "server") != "" }

// isSubscription reports whether a mapping says where nodes come from. That of
// rules has a behavior, and a slot does not say it.
func isSubscription(m *yaml.Node) bool {
	return slices.Contains([]string{"http", "file", "inline"}, textUnder(m, "type")) && textUnder(m, "behavior") == "" &&
		(tree.Lookup(m, "payload") != nil || !slices.Contains([]string{"", source.Slot}, textUnder(m, "url")))
}

// withoutLogin is a link less the name and the password in front of its host.
func withoutLogin(text string) string { return login.ReplaceAllString(text, "$1") }

// looksRandom reports whether a text has a word in it that looks made up by a
// machine, as tokens do.
func looksRandom(text string) bool {
	return token.MatchString(text) && slices.ContainsFunc(strings.Split(text, "/"), isRandom)
}

// isRandom reports whether a word is long, and changes between letters and
// digits more often than names do.
func isRandom(word string) bool {
	if uuid.MatchString(word) {
		return true
	}
	if len(word) < 16 || !strings.ContainsAny(word, "0123456789") {
		return false
	}
	word = symbol.ReplaceAllString(word, "")
	often := 4
	if strings.ToLower(word) != word && strings.ToUpper(word) != word {
		// NamesInCamelCase change more often than others.
		often = 3
	}
	return len(stretch.FindAllString(word, -1))*often >= len(word)
}

// aboutLink says why a link may let others in as its owner; "" when it does not
// look like it.
func aboutLink(link string) string {
	if nodeLink.MatchString(link) {
		return "包含节点链接，分享前请删除"
	}
	address, _, _ := strings.Cut(link, "#")
	address, query, _ := strings.Cut(address, "?")
	if query != "" || withoutLogin(address) != address {
		return "的链接包含参数或账号，请确认其中没有密码或令牌"
	}
	_, address, _ = strings.Cut(address, "://")
	host, path, _ := strings.Cut(address, "/")
	for _, word := range noWord.Split(path, -1) {
		if isRandom(word) && !(gitHub.MatchString(host) && commit.MatchString(word)) {
			return "的链接可能包含令牌，请检查"
		}
	}
	return ""
}

// notesSecret reports whether a line has a secret in its comment.
func notesSecret(line string) bool {
	said := note.FindString(line)
	return notePassword.MatchString(said) || slices.ContainsFunc(noteSetting.FindAllStringSubmatch(said, -1), func(m []string) bool {
		return isCredentialKey(plainKey(m[1]))
	})
}

// aboutServer says why a DNS server may be its owner's alone; "" when it does
// not look like it.
func aboutServer(server string) string {
	address, params, _ := strings.Cut(server, "#")
	if strings.Contains("&"+params, "&ecs=") {
		return "包含 ECS 子网信息，可能泄露大致位置"
	}
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return ""
	}
	personal := func(service string) bool { return strings.HasSuffix(strings.ToLower(u.Hostname()), "."+service) }
	plain := slices.Contains([]string{"", "/", "/dns-query", "/resolve", "/query"}, u.Path)
	if personal("dns.nextdns.io") || personal("d.adguard-dns.com") || personal("cloudflare-gateway.com") ||
		!plain && (u.Scheme == "https" || u.Scheme == "h3") {
		return "可能包含私人 DNS 标识"
	}
	return ""
}
