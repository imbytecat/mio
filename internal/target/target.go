// Package target renders profiles for the clients devices run. A profile is
// written in Mihomo's dialect; a target turns it, with the nodes and rule
// lists Mio has, into the file one kind of client reads. Links choose one
// with ?format=<id>, and get the first without.
package target

import (
	"strings"

	"github.com/imbytecat/mio/internal/profile"
)

// Target is one kind of client: the file it reads, and how the panel
// presents it.
type Target struct {
	// ID is what a link asks for with ?format=.
	ID string `json:"id"`
	// Name is what the panel calls the format.
	Name string `json:"name"`
	// Clients are apps that read the file, best known first.
	Clients []string `json:"clients"`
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

// Mihomo serves Mihomo and the clients built on it. The file is JSON,
// which they read as the YAML it also is.
var Mihomo = &Target{
	ID:   "mihomo",
	Name: "Mihomo",
	Clients: []string{"Clash Verge Rev", "Mihomo Party", "FlClash", "Clash Meta for Android",
		"ClashX Meta", "Clash Nyanpasu"},
	Install:     "clash://install-config?url={url}&name={name}",
	ContentType: "text/yaml; charset=utf-8",
	Ext:         ".yaml",
	Render: func(c *profile.Config, src profile.Sources, readable bool) ([]byte, error) {
		return c.Compile(src, readable)
	},
}

// All lists the targets, the one links get by default first.
var All = []*Target{Mihomo}

// Lookup finds the target a link asks for; an empty id is the default.
func Lookup(id string) (*Target, bool) {
	if id == "" {
		return All[0], true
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
