// Package target renders profiles in the requested output format. A profile is
// written in Mihomo's dialect; a target turns it, with the nodes and rule
// lists Mio has, into the file one kind of client reads. Links choose one
// with ?format=<id>, and get the first without.
package target

import (
	"strings"

	"github.com/imbytecat/mio/internal/profile"
)

// Target describes a single output format and how it is rendered.
type Target struct {
	// ID is what a link asks for with ?format=.
	ID string `json:"id"`
	// Name is what the panel calls the format.
	Name string `json:"name"`
	// NativeSettings names editor paths that use format-specific semantics.
	// Input readers are independent of the output registry.
	NativeSettings []string `json:"nativeSettings,omitempty"`
	// Install opens a link in a client installed on the computer, with
	// {url} and {name} standing for the link and the profile's name,
	// escaped for a query. Empty when the clients have no such link.
	Install string `json:"install,omitempty"`
	// ContentType and Ext describe the file.
	ContentType string `json:"-"`
	Ext         string `json:"-"`
	// Render produces the file from a freshly parsed profile: for
	// devices, or laid out for people to read.
	Render func(c *profile.Config, src profile.Sources, readable bool) ([]byte, error) `json:"-"`
}

// Mihomo renders device profiles as compact JSON or readable YAML.
var Mihomo = &Target{
	ID:   "mihomo",
	Name: "Mihomo",
	NativeSettings: []string{
		"dns.enhanced-mode", "dns.fake-ip-range", "dns.fake-ip-filter-mode", "dns.fake-ip-filter",
		"dns.nameserver-policy",
		"dns.proxy-server-nameserver", "dns.direct-nameserver-follow-policy",
		"dns.respect-rules", "dns.fallback-filter", "profile", "external-controller",
		"tcp-concurrent", "unified-delay", "find-process-mode", "tun.stack", "sniffer",
		"geox-url", "proxy-groups.empty-fallback", "proxy-groups.hash-key",
	},
	Install:     "clash://install-config?url={url}&name={name}",
	ContentType: "text/yaml; charset=utf-8",
	Ext:         ".yaml",
	Render: func(c *profile.Config, src profile.Sources, readable bool) ([]byte, error) {
		return c.Compile(src, readable)
	},
}

// All lists the targets, the one links get by default first.
var All = []*Target{Mihomo}

// Default is the format used for publication checks and unqualified links.
func Default() *Target { return All[0] }

// Lookup finds the target a link asks for; an empty id is the default.
func Lookup(id string) (*Target, bool) {
	if id == "" {
		return Default(), true
	}
	for _, t := range All {
		if strings.EqualFold(t.ID, id) {
			return t, true
		}
	}
	return nil, false
}

// IDs lists what links can ask for.
func IDs() []string {
	out := make([]string, len(All))
	for i, t := range All {
		out[i] = t.ID
	}
	return out
}
