package node

import "fmt"

// Names are the names in use among things that have to tell theirs apart.
// Each has the last number a repetition of it got.
type Names map[string]int

// Take marks a name as in use.
func (used Names) Take(name string) { used[name] = max(used[name], 1) }

// Has reports whether a name is in use.
func (used Names) Has(name string) bool { return used[name] > 0 }

// Own takes a name for one more thing: the name itself, or with a number
// behind it when it is in use, as in "HK (2)".
func (used Names) Own(name string) string {
	own, last := name, used[name]
	for used.Has(own) {
		last++
		own = fmt.Sprintf("%s (%d)", name, last)
	}
	used[name] = last
	used.Take(own)
	return own
}

// uniqueNames numbers the names that repeat, so that every node can be told
// from the others. Those that are there already stay with their nodes.
func uniqueNames(nodes []Node) {
	used, seen := make(Names, len(nodes)), make(map[string]bool, len(nodes))
	for _, n := range nodes {
		used.Take(Str(n["name"]))
	}
	for _, n := range nodes {
		name := Str(n["name"])
		if seen[name] {
			n["name"] = used.Own(name)
		}
		seen[name] = true
	}
}
