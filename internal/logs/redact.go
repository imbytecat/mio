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
	link = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"'<>\x{3000}-\x{303F}\x{FF01}-\x{FF0F}\x{FF1A}-\x{FF20}]*`)
	// Per-session identifiers and device-link tokens.
	sessionPath = regexp.MustCompile(`/api/sessions/[^/\s"'<>?#]+`)
	deviceToken = regexp.MustCompile(`/sub/[^/\s"'<>?#]+`)
	credentials = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[a-z0-9._~+/=-]+`)
)

// Redact retains link origins and masks session IDs, device link tokens
// and Authorization values.
func Redact(s string) string {
	if strings.Contains(s, "://") {
		s = link.ReplaceAllStringFunc(s, Origin)
	}
	if strings.Contains(s, "/sub/") {
		s = deviceToken.ReplaceAllString(s, "/sub/"+hidden)
	}
	if strings.Contains(s, "/api/sessions/") {
		s = sessionPath.ReplaceAllString(s, "/api/sessions/"+hidden)
	}
	return credentials.ReplaceAllString(s, "$1 "+hidden)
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
		a.Value = slog.StringValue(Redact(a.Value.String()))
	case slog.KindAny:
		// Errors, headers and anything else print as text.
		a.Value = slog.StringValue(Redact(fmt.Sprint(a.Value.Any())))
	case slog.KindGroup:
		group := a.Value.Group()
		clean := make([]slog.Attr, len(group))
		for i, g := range group {
			clean[i] = redactAttr(g)
		}
		a.Value = slog.GroupValue(clean...)
	}
	return a
}
