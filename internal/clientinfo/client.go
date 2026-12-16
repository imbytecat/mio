// Package clientinfo converts an untrusted User-Agent into display metadata.
// It is deliberately independent of authentication and session identity.
package clientinfo

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/mileusna/useragent"
)

const (
	SessionLimit = 512
	VisitLimit   = 200
)

// Clean bounds the input before storage or parsing, without splitting UTF-8.
// Control and directional formatting characters have no place in a product name.
func Clean(raw string, limit int) string {
	if limit <= 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(min(len(raw), limit))
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			r = ' '
		}
		n := b.Len()
		b.WriteRune(r)
		if b.Len() > limit {
			return strings.TrimSpace(b.String()[:n])
		}
	}
	return strings.TrimSpace(b.String())
}

type Info struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	OS      string `json:"os,omitempty"`
	Type    string `json:"type"`
}

var (
	product = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9.+_-]{0,39}( [a-zA-Z][a-zA-Z0-9.+_-]{0,19})?$`)
	version = regexp.MustCompile(`^[vV]?([0-9]{1,6}(?:[.][0-9]{1,8}){0,4})(?:[-+][a-zA-Z0-9.-]+)?$`)
)

// Parse also handles standalone subscription clients which identify
// themselves with a product/version pair instead of a browser UA.
func Parse(raw string) Info {
	ua := Clean(raw, SessionLimit)
	info := Info{Type: "unknown"}
	if ua == "" {
		return info
	}
	parsed := useragent.Parse(ua)
	info.OS = parsed.OS
	switch {
	case parsed.Bot:
		info.Type = "bot"
	case parsed.Tablet:
		info.Type = "tablet"
	case parsed.Mobile:
		info.Type = "mobile"
	case parsed.Desktop:
		info.Type = "desktop"
	}
	// The parser may fall back to returning the entire input in Name.
	// Only accept recognized products, never that fallback.
	if parsed.Name == ua || !product.MatchString(parsed.Name) {
		return info
	}
	if m := version.FindStringSubmatch(parsed.Version); m != nil {
		info.Version = strings.TrimSuffix(m[1], ".0.0.0")
	}
	if info.Version != "" || knownBrowser(parsed.Name) {
		info.Name = parsed.Name
	} else if info.Type == "bot" {
		info.Name = "Bot"
	}
	return info
}

func knownBrowser(name string) bool {
	switch name {
	case useragent.Chrome, useragent.HeadlessChrome, useragent.Firefox,
		useragent.Safari, useragent.Edge, useragent.Opera, useragent.OperaMini,
		useragent.OperaTouch, useragent.InternetExplorer, useragent.SamsungBrowser,
		useragent.Vivaldi:
		return true
	}
	return false
}

// Label is intentionally concise for the session list and event logs.
func (i Info) Label(fallback string) string {
	name := i.Name
	if name == "" {
		name = fallback
	}
	if i.OS != "" {
		return name + " · " + i.OS
	}
	return name
}

// Legacy accepts the short display label used by older sessions. Its
// missing version and device details cannot be reconstructed.
func Legacy(label string) Info {
	name, os, _ := strings.Cut(label, " · ")
	info := Info{Type: "unknown"}
	if knownBrowser(name) {
		info.Name = name
	}
	switch os {
	case useragent.Windows, useragent.MacOS, useragent.Linux, useragent.FreeBSD, useragent.ChromeOS:
		info.Type = "desktop"
	case useragent.Android, useragent.IOS, useragent.Harmony, useragent.WindowsPhone, useragent.BlackBerry:
		info.Type = "mobile"
	default:
		return info
	}
	info.OS = os
	return info
}
