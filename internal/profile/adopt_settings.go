package profile

import (
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// Configs from elsewhere are written for Mihomo, with its own settings among
// the common ones. Adopting a config moves them into Mihomo's section, which
// goes to the end when it is new, and those of a group into the section of
// the group.

const mihomoSection = "mihomo"

// moveSettings moves what is no common setting, and returns the names of
// what moved.
func (d *draft) moveSettings() ([]string, error) {
	section := d.at(mihomoSection)
	if !tree.IsNull(section) && tree.Mapping(section) == nil {
		return nil, nil
	}
	var moved []string
	named := func(names []string, in string) {
		for _, name := range names {
			if name = in + name; !slices.Contains(moved, name) {
				moved = append(moved, name)
			}
		}
	}
	held := holders(d.written)
	own := tree.NewMapping()
	for i := 0; i < len(d.now.Content); {
		key, value := d.now.Content[i], d.now.Content[i+1]
		written, err := tree.Plain(value)
		if err != nil {
			return nil, err
		}
		common, others, names := split(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{key, written}}, configSettings)
		if _, holder := held[key.Value]; holder || len(names) == 0 {
			i += 2
			continue
		}
		named(names, "")
		if len(common.Content) == 0 {
			// It goes as a whole, with the comment above it.
			own.Content = append(own.Content, key, value)
			d.now.Content = slices.Delete(d.now.Content, i, i+2)
			continue
		}
		own.Content = append(own.Content, others.Content...)
		d.now.Content[i+1] = common.Content[1]
		i += 2
	}
	if len(own.Content) > 0 {
		if section != nil {
			var err error
			if section, err = tree.Plain(section); err != nil {
				return nil, err
			}
		}
		d.set(mihomoSection, under(section, own), Sections...)
	}
	err := d.changeGroups(func(g *yaml.Node) *yaml.Node {
		common, others, names := split(g, groupSettings)
		if len(names) == 0 {
			return g
		}
		named(names, "策略组的 ")
		tree.Set(common, mihomoSection, under(tree.Lookup(common, mihomoSection), others))
		return common
	})
	return moved, err
}

// split takes a mapping of settings apart into the common ones and the
// others, and names these by their path.
func split(n *yaml.Node, s *setting, path ...any) (common, others *yaml.Node, names []string) {
	if tree.Mapping(n) == nil {
		return n, nil, nil
	}
	left := *n
	left.Content = slices.Clone(n.Content)
	common, others = &left, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: n.Style}
	for i := 0; i < len(common.Content); {
		key, value := common.Content[i], common.Content[i+1]
		in, at := s.at(key.Value), append(slices.Clone(path), key.Value)
		goes := in == nil
		if goes {
			names = append(names, joined(at))
		} else if in.keys != nil {
			inCommon, inOthers, inside := split(value, in, at...)
			names = append(names, inside...)
			switch {
			case len(inside) == 0:
			case len(inCommon.Content) == 0 && !s.named:
				goes = true
			default:
				// Under a name an empty mapping still says something:
				// "sniff: {QUIC: {}}".
				others.Content = append(others.Content, tree.Text(key.Value), inOthers)
				common.Content[i+1] = inCommon
			}
		}
		if goes {
			others.Content = append(others.Content, key, value)
			common.Content = slices.Delete(common.Content, i, i+2)
			continue
		}
		i += 2
	}
	return common, others, names
}

// under puts settings under a section, which wins where both say something.
func under(section, moved *yaml.Node) *yaml.Node {
	if tree.Mapping(section) == nil {
		return moved
	}
	out := *section
	out.Anchor, out.Content = "", slices.Clone(section.Content)
	for key, value := range tree.Pairs(moved) {
		at := tree.Index(&out, key.Value)
		if at < 0 {
			out.Content = append(out.Content, key, value)
		} else if has := tree.Mapping(out.Content[at+1]); has != nil && tree.Mapping(tree.Follow(value)) != nil {
			out.Content[at+1] = under(has, tree.Follow(value))
		}
	}
	return &out
}
