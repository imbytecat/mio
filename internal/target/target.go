// Package target renders profiles for the clients devices run. A profile is
// written in Mihomo's dialect; a target turns it, with the nodes and rule
// lists Mio has, into the file one kind of client reads. Links choose one
// with ?format=<id>.
package target

import (
	"strings"

	"github.com/imbytecat/mio/internal/profile"
)

// Target is one kind of client.
type Target interface {
	// ID is what a link asks for with ?format=.
	ID() string
	// ContentType and Ext describe the file Render produces.
	ContentType() string
	Ext() string
	// Render produces the file from a freshly parsed profile. Header says
	// where the file comes from, for formats that have comments.
	Render(c *profile.Config, src profile.Sources, header string) ([]byte, error)
}

type mihomo struct{}

func (mihomo) ID() string          { return "mihomo" }
func (mihomo) ContentType() string { return "text/yaml; charset=utf-8" }
func (mihomo) Ext() string         { return ".yaml" }

// Render builds the content of subscriptions and rule lists into the
// profile, which is a Mihomo config already.
func (mihomo) Render(c *profile.Config, src profile.Sources, header string) ([]byte, error) {
	return c.Compile(src, header)
}

// Mihomo serves Mihomo and the clients built on it, such as Clash Verge
// Rev, Mihomo Party and FlClash. Links get it unless they ask otherwise.
var Mihomo Target = mihomo{}

var all = []Target{Mihomo}

// Lookup finds the target a link asks for; an empty id means Mihomo.
func Lookup(id string) (Target, bool) {
	if id == "" {
		return Mihomo, true
	}
	for _, t := range all {
		if strings.EqualFold(t.ID(), id) {
			return t, true
		}
	}
	return nil, false
}

// IDs lists what links can ask for.
func IDs() []string {
	out := make([]string, len(all))
	for i, t := range all {
		out[i] = t.ID()
	}
	return out
}
