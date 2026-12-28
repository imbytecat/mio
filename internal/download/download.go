// Package download describes what Mio downloads: subscriptions, rule lists and
// Geo databases. What a config is made of says so in these words, and package
// upstream sees to it.
package download

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"net/textproto"
	"net/url"
	"slices"
)

// Kind is what an address is for.
type Kind string

const (
	Nodes Kind = "proxy"
	Rules Kind = "rule"
	Geo   Kind = "geo"
	// Config is a whole config imported from a link, downloaded once.
	Config Kind = "config"
)

// Request is a download.
type Request struct {
	Kind Kind
	// For says whose download it is. Whoever that is has one copy, and keeps it
	// when it comes to ask elsewhere, until there is something. A download for
	// nobody, "", is known by what it asks for.
	For    string
	URL    string
	Header map[string][]string
	// Proxy is the address to download through instead of the one the
	// environment names (HTTPS_PROXY and the like).
	Proxy string
	// Check fails for content that is not what the address is for, such as a
	// page with an error. The last good copy stays then, as after a failed
	// download.
	Check func(body []byte) error
}

// Key is what the copy of a download is kept under.
func (r Request) Key() string {
	if r.For != "" {
		return string(r.Kind) + " " + r.For
	}
	return r.Way()
}

// Way tells apart what is asked for: the same address may answer other
// headers, or someone who comes from elsewhere, with something else.
func (r Request) Way() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n%s\n", r.Kind, r.URL, r.Proxy)
	for _, k := range slices.Sorted(maps.Keys(r.Header)) {
		fmt.Fprintf(h, "%s: %q\n", textproto.CanonicalMIMEHeaderKey(k), r.Header[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ValidURL reports whether something can be downloaded from an address.
func ValidURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// carrier are the addresses that providers, and networks such as Tailscale, use
// on the inside.
var carrier = netip.MustParsePrefix("100.64.0.0/10")

// Private reports whether an address is that of the machine itself, or of
// something in its own networks.
func Private(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || carrier.Contains(ip)
}

// ParseProxy checks the address of a download proxy.
func ParseProxy(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err == nil && u.Host != "" {
		switch u.Scheme {
		case "http", "https", "socks5", "socks5h":
			return u, nil
		}
	}
	return nil, errors.New("代理地址格式应为 http://主机:端口 或 socks5://主机:端口")
}
