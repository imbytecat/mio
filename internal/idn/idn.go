// Package idn writes the names of hosts as DNS and TLS have them. People write
// them in letters of their own language, and with what an input method makes of
// a dot.
package idn

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

var (
	// browser reads names like the address bar of one.
	browser = idna.New(idna.MapForLookup(), idna.StrictDomainName(false), idna.CheckHyphens(false), idna.CheckJoiners(false))
	// name has nothing in it but what names and patterns for them are made of.
	name = regexp.MustCompile(`^[\w.*?+-]+$`)
)

// ASCII writes a name, or a pattern for names, in the letters of DNS. What is
// neither stays as it is.
func ASCII(s string) string {
	if IsASCII(s) {
		return s
	}
	if out, err := browser.ToASCII(s); err == nil && name.MatchString(out) {
		return out
	}
	return s
}

// IsASCII reports whether a text has no other characters.
func IsASCII(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf })
}

// Narrow gives a text the characters of ASCII for the wide ones that input
// methods for Chinese have in their place.
func Narrow(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case '！' <= r && r <= '～':
			return r - '！' + '!'
		case r == '。':
			return '.'
		case r == '　':
			return ' '
		}
		return r
	}, s)
}
