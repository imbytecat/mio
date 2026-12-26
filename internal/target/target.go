// Package target writes profiles in the formats clients read.
//
// A profile.Plan says what the user wants, in terms no client owns. A
// target puts that into the words of one client, notes what the client has
// no words for, and lays the profile's section for the client over the
// result. So a client's own abilities can all be used, and neither the plan
// nor another target ever hears of them.
//
// Each device has the format its client reads, by the ID of the target.
package target

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Target is one output format.
type Target struct {
	// ID is the name of the format, and of a profile's section for it.
	ID string
	// Name is what the panel calls the format.
	Name string
	// Clients says what reads the file, by the names people know.
	Clients string
	// Requires says which versions of the client read the file.
	Requires string
	// How the address of a config gets into a client: Link opens one that is
	// installed on the computer, Code is what one scans, and Command, run as
	// root on the device, fetches the config and has the client load it.
	// Each is empty when the clients have no such way. {address} stands for
	// the address, {url} and {name} for it and the profile's name, escaped
	// for a query.
	Link, Code, Command string
	// ContentType and Ext describe the file.
	ContentType string
	Ext         string
	// Settings are the client's own settings the panel has a form for, and
	// GroupSettings those of its groups, by their place in the section.
	Settings      []SettingGroup
	GroupSettings []Setting

	// values and groupValues are how the client reads these, and shape and
	// groupShape how its config and a group in it are put together.
	values, groupValues plain
	shape, groupShape   shape

	// generate works a profile out, the sections of the format laid over the
	// rest, and says where that falls short. encode writes the result.
	generate func(t *Target, p *profile.Plan) (*yaml.Node, *notes, error)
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
	// Also are other words the client has for some of the options. AnyCase says
	// that it takes all of them in any case.
	Also    map[string]string
	AnyCase bool
	// Groups are the types of groups that have it, or the strategies of
	// those that balance load. None is every group.
	Groups []string

	// form is how the value is written, when its kind does not say it all, and
	// words are those a client knows that stand for none of the options.
	form  form
	words *regexp.Regexp
}

// fits reports whether groups of a type have the setting.
func (s Setting) fits(typ, strategy string) bool {
	return len(s.Groups) == 0 || slices.Contains(s.Groups, typ) ||
		typ == "load-balance" && slices.Contains(s.Groups, cmp.Or(strings.ToLower(strategy), "consistent-hashing"))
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
	root, notes, err := t.generate(t, p)
	if err != nil {
		return nil, nil, err
	}
	out, err := t.encode(root)
	if err != nil {
		return nil, nil, err
	}
	return out, notes.said(), nil
}

// All lists the targets, the one that says the most about a profile first.
var All = []*Target{Mihomo, SingBox, Dae}

// Lookup finds a target by its ID.
func Lookup(id string) (*Target, bool) {
	for _, t := range All {
		if t.ID == id {
			return t, true
		}
	}
	return nil, false
}

// notes collects what a target has to say about a profile, each thing once.
type notes struct {
	target *Target
	list   []Note
	// groups are those of the profile that a message is about.
	groups map[string][]string
}

func (n *notes) add(kind, message string, path ...any) {
	if !slices.ContainsFunc(n.list, func(known Note) bool { return known.Message == message }) {
		n.list = append(n.list, Note{Path: path, Kind: kind, Message: message})
	}
}

// ofGroup notes something about a group, once for all that it is true of.
func (n *notes) ofGroup(name, kind, message string, path ...any) {
	n.add(kind, message, path...)
	if n.groups == nil {
		n.groups = map[string][]string{}
	}
	if !slices.Contains(n.groups[message], name) {
		n.groups[message] = append(n.groups[message], name)
	}
}

// said are the notes as they are to be read.
func (n *notes) said() []Note {
	out := slices.Clone(n.list)
	for i, note := range out {
		if names := n.groups[note.Message]; len(names) > 0 {
			out[i].Message += "。涉及 " + counted(names, "个策略组")
		}
	}
	return out
}

func (n *notes) lost(message string, path ...any)    { n.add(Lost, message, path...) }
func (n *notes) changed(message string, path ...any) { n.add(Changed, message, path...) }

// section is what a group has for the client alone, with more that is said
// elsewhere. Settings only groups of other types have stay out of it: a client
// may refuse the whole file for one. Of what type the section makes the group
// itself, it knows best.
func (n *notes) section(g profile.PlannedGroup, more ...*yaml.Node) *yaml.Node {
	section := n.target.groupShape.own(g.Section(n.target.ID))
	if len(more) > 0 {
		if section == nil {
			section = obj()
		}
		section.Content = append(section.Content, more...)
	}
	if section == nil || typed(section) {
		return section
	}
	for _, s := range n.target.GroupSettings {
		key := s.Path[0]
		if i := tree.Index(section, key); i >= 0 && !tree.IsNull(section.Content[i+1]) && !s.fits(g.Type, g.Strategy) {
			section.Content = slices.Delete(section.Content, i, i+2)
			n.ofGroup(g.Name, Lost, "「"+s.Label+"」对这些策略组不起作用，已忽略", "proxy-groups", g.Index, n.target.ID, key)
		}
	}
	return section
}
