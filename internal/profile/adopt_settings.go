package profile

import (
	"slices"

	"go.yaml.in/yaml/v3"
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
	if !isNull(section) && mapping(section) == nil {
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
	kept, own := &yaml.Node{}, blockMapping()
	for key, value := range pairs(d.now) {
		written, err := plain(value)
		if err != nil {
			return nil, err
		}
		entry := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{key, written}}
		common, others, names := split(entry, configSettings)
		if _, holder := held[key.Value]; holder || len(names) == 0 {
			kept.Content = append(kept.Content, key, value)
			continue
		}
		named(names, "")
		if len(common.Content) == 0 {
			// Goes as a whole, with the comment above it.
			moving := *key
			moving.FootComment = ""
			own.Content = append(own.Content, &moving, value)
			continue
		}
		kept.Content = append(kept.Content, common.Content...)
		own.Content = append(own.Content, others.Content...)
	}
	if len(own.Content) > 0 {
		if section != nil {
			var err error
			if section, err = plain(section); err != nil {
				return nil, err
			}
		}
		d.now.Content = kept.Content
		d.set(mihomoSection, under(section, own), Sections...)
	}
	err := d.changeGroups(func(g *yaml.Node) *yaml.Node {
		common, others, names := split(g, groupSettings)
		if len(names) == 0 {
			return g
		}
		named(names, "策略组的 ")
		setKey(common, mihomoSection, under(lookup(common, mihomoSection), others))
		return common
	})
	return moved, err
}

// split takes a mapping of settings apart into the common ones and the
// others, and names these by their path.
func split(n *yaml.Node, s *setting, path ...any) (common, others *yaml.Node, names []string) {
	first := *n
	first.Content = nil
	common, others = &first, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Style: n.Style}
	for key, value := range pairs(n) {
		in, at := s.at(key.Value), append(slices.Clone(path), key.Value)
		if in == nil {
			others.Content = append(others.Content, key, value)
			names = append(names, joined(at))
			continue
		}
		if in.keys != nil {
			inCommon, inOthers, inside := split(value, in, at...)
			names = append(names, inside...)
			switch {
			case len(inside) == 0:
			case len(inCommon.Content) == 0 && !s.named:
				others.Content = append(others.Content, key, value)
				continue
			default:
				// Under a name an empty mapping still says something:
				// "sniff: {QUIC: {}}".
				others.Content = append(others.Content, scalar(key.Value), inOthers)
				value = inCommon
			}
		}
		common.Content = append(common.Content, key, value)
	}
	return common, others, names
}

// under puts settings under a section, which wins where both say something.
func under(section, moved *yaml.Node) *yaml.Node {
	if mapping(section) == nil {
		return moved
	}
	out := *section
	out.Anchor, out.Content = "", slices.Clone(section.Content)
	for key, value := range pairs(moved) {
		at := keyIndex(&out, key.Value)
		if at < 0 {
			out.Content = append(out.Content, key, value)
		} else if has := mapping(out.Content[at+1]); has != nil && mapping(follow(value)) != nil {
			out.Content[at+1] = under(has, follow(value))
		}
	}
	return &out
}
