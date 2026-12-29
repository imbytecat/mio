// Package ident is about the IDs entries of the library have. The name of an
// entry is for people and can be anything. Its ID is what configs call it by:
// a few characters everybody can type, none of which means something in a
// config. The panel suggests the same ones, see web/src/lib/ident.ts.
package ident

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	longest = 64
	// longestMade is how much of a text goes into an ID.
	longestMade = 40
	// marks are what an ID can have besides letters and digits.
	marks = "_.@!+-"
)

var (
	characters = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_.@!+-]*$`)
	others     = regexp.MustCompile(`[^0-9a-z_.@!+]+`)
)

// Check says what keeps a text from being an ID.
func Check(s string) error {
	switch {
	case s == "":
		return errors.New("请填写 ID")
	case !characters.MatchString(s):
		return errors.New("ID 只能使用英文字母、数字和 - _ . @ ! +，并以字母或数字开头")
	case len(s) > longest:
		return fmt.Errorf("ID 不能超过 %d 个字符", longest)
	}
	return nil
}

// New is an ID that is not taken: the wanted one if it can be, or what the
// first of some texts has that is enough for one. The last of them is.
func New(taken func(string) bool, wanted string, texts ...string) string {
	id := wanted
	if Check(wanted) != nil {
		for _, text := range append([]string{wanted}, texts...) {
			if id = made(text); id != "" {
				break
			}
		}
	}
	base := id
	for i := 2; taken(id); i++ {
		number := "-" + strconv.Itoa(i)
		id = base[:min(len(base), longest-len(number))] + number
	}
	return id
}

// made is what a text has for an ID, "" when that says nothing, like the
// number in 机场 2.
func made(text string) string {
	id := strings.Trim(others.ReplaceAllString(strings.ToLower(text), "-"), marks)
	id = strings.TrimRight(id[:min(len(id), longestMade)], marks)
	if len(id) < 2 || len(id) == 2 && !strings.ContainsAny(id, "abcdefghijklmnopqrstuvwxyz") {
		return ""
	}
	return id
}

var (
	secondLevel = []string{"com", "net", "org", "co", "edu", "gov", "ac"}
	prefixes    = []string{"www", "sub", "subs", "api", "rss", "link", "dy", "subscribe", "proxy", "cdn", "s"}
	endings     = regexp.MustCompile(`(?i)\.(list|txt|ya?ml|conf|json|mrs|srs)$`)
)

// Site is what the address of a subscription says of whose it is: example for
// https://sub.example.com/…, "" for one of numbers.
func Site(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	if _, err := netip.ParseAddr(u.Hostname()); err == nil {
		return ""
	}
	labels := strings.FieldsFunc(strings.ToLower(u.Hostname()), func(r rune) bool { return r == '.' })
	if len(labels) > 1 {
		labels = labels[:len(labels)-1]
	}
	for len(labels) > 1 && slices.Contains(secondLevel, labels[len(labels)-1]) {
		labels = labels[:len(labels)-1]
	}
	slices.Reverse(labels)
	i := slices.IndexFunc(labels, func(l string) bool { return !slices.Contains(prefixes, l) })
	if len(labels) == 0 || strings.HasPrefix(labels[max(i, 0)], "xn--") {
		return ""
	}
	return labels[max(i, 0)]
}

// File is what the file at an address is called: Netflix for …/Netflix.list.
func File(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return ""
	}
	return endings.ReplaceAllString(path.Base(u.Path), "")
}
