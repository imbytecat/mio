package engine

import "slices"

// An omitted selection follows future additions. An explicit empty selection
// means only required dependencies. Preserve this distinction on SQLite writes.
type Selection []string

func (s Selection) MarshalYAML() (any, error) {
	if s == nil {
		return nil, nil
	}
	return []string(s), nil
}

func optionsFor(g Group, p Policy) Options {
	o := p.Groups[g.Name]
	if o.Prepend == nil {
		o.Prepend = g.Prepend
	}
	if o.Append == nil {
		o.Append = g.Append
	}
	return o
}

// ForSubscription scopes routing before a download or offline replay. Groups
// are selected after allocating node names, when dialer references are known.
func (d *Document) ForSubscription(s Subscription) *Document {
	if s.Sections == nil {
		return d
	}
	out := *d
	out.Sections = make([]Section, 0, len(s.Sections))
	for _, section := range d.Sections {
		if slices.Contains(s.Sections, section.Name) {
			out.Sections = append(out.Sections, section)
		}
	}
	return &out
}

func (d *Document) selectedGroups(s Subscription, policy Policy, nodes []namedNode) *Document {
	if s.Groups == nil {
		return d
	}
	out := *d
	groups := make(map[string]Group, len(d.Groups))
	for _, g := range d.Groups {
		groups[g.Name] = g
	}
	include := map[string]bool{}
	var require func(string)
	require = func(name string) {
		g, ok := groups[name]
		if !ok || include[name] {
			return
		}
		include[name] = true
		opts := optionsFor(g, policy)
		for _, v := range opts.Prepend {
			require(v)
		}
		for _, v := range opts.Append {
			require(v)
		}
	}
	for _, name := range s.Groups {
		require(name)
	}
	for _, section := range out.Sections {
		for _, r := range section.Routes {
			require(r.Target)
		}
	}
	for _, o := range d.Overrides {
		require(o.Target)
	}
	require(d.Fallback.China)
	require(d.Fallback.Other)
	for _, node := range nodes {
		require(node.via)
	}
	out.Groups = make([]Group, 0, len(include))
	for _, g := range d.Groups {
		if include[g.Name] {
			out.Groups = append(out.Groups, g)
		}
	}
	return &out
}
