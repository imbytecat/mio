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
	"regexp"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/idn"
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
	// Script gets the content from wherever it is when there is no URL, see
	// package script. Env is what it has to go by.
	Script string
	Env    map[string]string
	// Proxy is the address to download through instead of the one the
	// environment names (HTTPS_PROXY and the like).
	Proxy string
	// Outside keeps the download out of private networks, wherever the address
	// leads, and ProxyOutside does so for the proxy.
	Outside, ProxyOutside bool
	// Off says that nobody needs it for now: the copy there is stays, and the
	// address is left alone.
	Off bool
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

// Draft reports whether it is a script that is in no library: someone is still
// writing it, and it runs when they say so.
func (r Request) Draft() bool { return r.Script != "" && r.For == "" }

// Valid reports whether there is something to download.
func (r Request) Valid() bool { return r.Script != "" || ValidURL(r.URL) }

// Way tells apart what is asked for: the same address may answer other
// headers, or someone who comes from elsewhere, with something else.
func (r Request) Way() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n%s\n", r.Kind, r.URL, r.Proxy)
	if r.Outside {
		fmt.Fprintln(h, "outside")
	}
	if r.ProxyOutside {
		fmt.Fprintln(h, "proxy outside")
	}
	for _, k := range slices.Sorted(maps.Keys(r.Header)) {
		fmt.Fprintf(h, "%s: %q\n", textproto.CanonicalMIMEHeaderKey(k), r.Header[k])
	}
	if r.Script != "" {
		fmt.Fprintf(h, "script %q\n", r.Script)
		for _, k := range slices.Sorted(maps.Keys(r.Env)) {
			fmt.Fprintf(h, "%q %q\n", k, r.Env[k])
		}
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

// Junk is the error for content that is not what an address is for, such as a
// page with an error.
type Junk struct{ Err error }

func (j *Junk) Error() string { return j.Err.Error() }
func (j *Junk) Unwrap() error { return j.Err }

// ScriptError is what is wrong with a script, or went wrong in it.
type ScriptError struct {
	// Line is where, 0 when that is not known.
	Line int
	Text string
}

func (e *ScriptError) Error() string { return e.Text }

// Private reports whether an address is that of the machine itself, or of
// something in its own networks.
func Private(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || carrier.Contains(ip)
}

var (
	// name is what hosts on the internet are called. Of anything else, a proxy
	// may make what it likes.
	name = regexp.MustCompile(`^[\w-]+(\.[\w-]+)+$`)
	// number is a last label that makes a host an address to some, as in 127.1
	// and 0x7f.0.0.1. There are no such names.
	number = regexp.MustCompile(`\.(0x[0-9a-f]*|[0-9]+)$`)
)

// PrivateHost reports whether a host is named by such an address, or by a name
// that only exists in a private network.
func PrivateHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(idn.ASCII(host), "."))
	if ip, err := netip.ParseAddr(host); err == nil {
		return Private(ip)
	}
	return !name.MatchString(host) || number.MatchString(host) ||
		slices.ContainsFunc([]string{".localhost", ".local", ".internal", ".home.arpa"}, func(end string) bool { return strings.HasSuffix(host, end) })
}

// ErrInside refuses an address for a download that has to stay outside.
var ErrInside = errors.New("Agent 仅可添加公网地址，内网地址请在面板中添加")

// Stays refuses a download that has to stay outside and surely leads into a
// private network. Others may turn out to when they run.
func (r Request) Stays() error {
	if r.Outside && r.URL != "" && inside(r.URL) || r.ProxyOutside && inside(r.Proxy) {
		return ErrInside
	}
	return nil
}

func inside(address string) bool {
	u, err := url.Parse(address)
	return err == nil && PrivateHost(u.Hostname())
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
