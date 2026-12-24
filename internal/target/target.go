// Package target writes profiles in the formats clients read.
//
// A profile.Plan says what the user wants, in terms no client owns. A
// target puts that into the words of one client, notes what the client has
// no words for, and lays the profile's section for the client over the
// result. So a client's own abilities can all be used, and neither the plan
// nor another target ever hears of them.
//
// Links ask for a format with ?format=<id>, and get the first without.
package target

import (
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
)

// Target is one output format.
type Target struct {
	// ID is what a link asks for with ?format=, and the name of the
	// profile's section for the format.
	ID string
	// Name is what the panel calls the format.
	Name string
	// Requires says which versions of the client read the file.
	Requires string
	// Install opens a link in a client installed on the computer, with
	// {url} and {name} standing for the link and the profile's name,
	// escaped for a query. Empty when the clients have no such link.
	Install string
	// ContentType and Ext describe the file.
	ContentType string
	Ext         string
	// Settings are the client's own settings the panel has a form for, and
	// GroupSettings those of its groups, by their place in the section.
	Settings      []SettingGroup
	GroupSettings []Setting

	// generate works the common part of a profile out, sections of groups
	// included.
	generate func(p *profile.Plan) (*yaml.Node, []Note, error)
	encode   func(root *yaml.Node) ([]byte, error)
}

// SettingGroup is a part of the form for a client's own settings.
type SettingGroup struct {
	Title    string
	Settings []Setting
}

// Kinds of settings.
const (
	Switch = "switch"
	Choice = "choice"
	Text   = "text"
	Number = "number"
	List   = "list"
)

// Setting is one setting of a client.
type Setting struct {
	// Path is its place in the section.
	Path  []string
	Label string
	Hint  string
	Kind  string
	// Default is what the client does without it: "true" or "false" of a
	// switch, an option's value, or an example for a text.
	Default string
	Options []Option
}

// Option is a value to choose.
type Option struct{ Value, Label string }

// Kinds of notes.
const (
	// Lost settings have no counterpart in the client.
	Lost = "lost"
	// Changed settings work differently in the client.
	Changed = "changed"
)

// Note says where a file falls short of its profile.
type Note struct {
	// Path is the part of the profile it is about.
	Path    []any
	Kind    string
	Message string
}

// Render writes the file of a plan.
func (t *Target) Render(p *profile.Plan) ([]byte, []Note, error) {
	root, notes, err := t.generate(p)
	if err != nil {
		return nil, nil, err
	}
	overlay(root, p.Section(t.ID))
	out, err := t.encode(root)
	if err != nil {
		return nil, nil, err
	}
	return out, notes, nil
}

// All lists the targets, the one links get by default first.
var All = []*Target{Mihomo, SingBox, Dae}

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

// notes collects what a target has to say about a profile, each thing once.
type notes struct {
	// client is what it calls the client.
	client string
	list   []Note
	seen   map[string]bool
}

func (n *notes) add(kind, message string, path ...any) {
	if n.seen[message] {
		return
	}
	if n.seen == nil {
		n.seen = map[string]bool{}
	}
	n.seen[message] = true
	n.list = append(n.list, Note{Path: path, Kind: kind, Message: message})
}

func (n *notes) lost(message string, path ...any)    { n.add(Lost, message, path...) }
func (n *notes) changed(message string, path ...any) { n.add(Changed, message, path...) }
