package logs

import (
	"fmt"
	"log/slog"
	"regexp"
	"strings"
)

const hidden = "***"

var (
	// A link runs until whitespace, a quote, an angle bracket or the
	// full-width punctuation that ends it in a Chinese sentence.
	link = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s"'<>\x{3000}-\x{303F}\x{FF01}-\x{FF0F}\x{FF1A}-\x{FF20}]*`)
	// Device-link tokens and authorization headers.
	deviceToken = regexp.MustCompile(`(/sub/(?:\.{0,2}/)*)[^/\s"'<>?#]+`)
	mcpSecret   = regexp.MustCompile(`mio_mcp_[A-Za-z0-9_-]{43}`)
	credentials = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[a-z0-9._~+/=-]+`)
)

// Redact retains link origins and masks device tokens, MCP keys and Authorization values.
func Redact(s string) string {
	if strings.Contains(s, "://") {
		s = link.ReplaceAllStringFunc(s, Origin)
	}
	if strings.Contains(s, "/sub/") {
		s = deviceToken.ReplaceAllString(s, "${1}"+hidden)
	}
	if strings.Contains(s, "mio_mcp_") {
		s = mcpSecret.ReplaceAllString(s, hidden)
	}
	return credentials.ReplaceAllString(s, "$1 "+hidden)
}

// maxText bounds what one value takes in the log. The address of a request can
// be a megabyte long.
const maxText = 2000

// clean redacts a text and cuts it short.
func clean(s string) string {
	if s = Redact(s); len(s) > maxText {
		s = strings.ToValidUTF8(s[:maxText], "") + "…"
	}
	return s
}

// Origin is the scheme and host of an http(s) link. Its path, query and
// user info may carry credentials. Other links, such as the share links of
// nodes, carry them anywhere, so only their scheme remains.
func Origin(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return hidden
	}
	scheme = strings.ToLower(scheme)
	if scheme != "http" && scheme != "https" {
		return scheme + "://" + hidden
	}
	host := rest
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	return scheme + "://" + host
}

// secret reports whether an attribute named key holds a credential.
func secret(key string) bool {
	k := strings.ToLower(key)
	switch k {
	case "cookie", "set-cookie", "authorization", "proxy-authorization", "passwd":
		return true
	}
	return strings.HasSuffix(k, "password") || strings.HasSuffix(k, "token") || strings.HasSuffix(k, "secret")
}

func redactAttr(a slog.Attr) slog.Attr {
	if a.Equal(slog.Attr{}) {
		return a
	}
	a.Value = a.Value.Resolve()
	if secret(a.Key) {
		return slog.String(a.Key, hidden)
	}
	switch a.Value.Kind() {
	case slog.KindString:
		a.Value = slog.StringValue(clean(a.Value.String()))
	case slog.KindAny:
		// Errors, headers and anything else print as text.
		a.Value = slog.StringValue(clean(fmt.Sprint(a.Value.Any())))
	case slog.KindGroup:
		group := a.Value.Group()
		attrs := make([]slog.Attr, len(group))
		for i, g := range group {
			attrs[i] = redactAttr(g)
		}
		a.Value = slog.GroupValue(attrs...)
	}
	return a
}
