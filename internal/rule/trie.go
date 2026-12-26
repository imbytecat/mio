package rule

import (
	"errors"
	"iter"
	"slices"
	"unicode/utf8"
)

// trie is how a binary rule set stores names, with a few bits for each
// character. They go in backwards, so that all of those under one domain share
// its characters. Its nodes are in the order of their depth: node 0 is the
// root, and edge n leads to node n+1.
type trie struct {
	// ends has a bit for each node, which is set where a name ends.
	ends []uint64
	// branches has for each node a 0 for every edge from it, then a 1.
	branches []uint64
	// labels has the byte each edge stands for. Those of one node are in
	// order.
	labels []byte
}

var errTrie = errors.New("not a trie of names")

// names lists the names, in no particular order. A trie comes from anywhere,
// so it is an error when it is none of a set of names. Many long names can
// share most of a small one: whoever reads them has to know when to stop.
func (t trie) names() (iter.Seq[string], error) {
	nodes := len(t.labels) + 1
	if !holds(t.ends, nodes) || !holds(t.branches, nodes+len(t.labels)) {
		return nil, errTrie
	}
	above := make([]int32, nodes) // the node each one is reached from
	edge := 0
	for node := range nodes {
		if node > edge {
			return nil, errTrie // no edge leads here
		}
		first := edge
		for !isSet(t.branches, node+edge) {
			if edge == len(t.labels) || edge > first && t.labels[edge] <= t.labels[edge-1] {
				return nil, errTrie
			}
			edge++
			above[edge] = int32(node)
		}
		if edge == first && !isSet(t.ends, node) {
			return nil, errTrie // a path to nowhere
		}
	}
	return func(yield func(string) bool) {
		var path []byte
		for node := range nodes {
			if !isSet(t.ends, node) {
				continue
			}
			path = path[:0]
			for n := node; n > 0; n = int(above[n]) {
				path = append(path, t.labels[n-1])
			}
			slices.Reverse(path)
			if !yield(backwards(string(path))) {
				return
			}
		}
	}, nil
}

// backwards turns a name around character by character.
func backwards(name string) string {
	out := make([]byte, len(name))
	end := len(name)
	for len(name) > 0 {
		_, size := utf8.DecodeRuneInString(name)
		end -= size
		copy(out[end:], name[:size])
		name = name[size:]
	}
	return string(out)
}

func isSet(bits []uint64, i int) bool { return bits[i/64]&(1<<(i%64)) != 0 }

// holds reports whether bits has room for n of them, and nothing behind.
func holds(bits []uint64, n int) bool {
	return len(bits) == (n+63)/64 && (n%64 == 0 || bits[len(bits)-1]>>(n%64) == 0)
}
