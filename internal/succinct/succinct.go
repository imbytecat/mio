// Package succinct keeps a set of domain names as a trie that takes a few
// bits for each character, which is how the binary rule sets of Mihomo and
// sing-box store them. Names go in backwards, so that all of those under one
// domain share its characters.
package succinct

import (
	"errors"
	"iter"
	"slices"
	"unicode/utf8"
)

// Set is a trie, its nodes in the order of their depth. Node 0 is the root,
// and edge n leads to node n+1.
type Set struct {
	// Ends has a bit for each node, which is set where a name ends.
	Ends []uint64
	// Branches has for each node a 0 for every edge from it, then a 1.
	Branches []uint64
	// Labels has the byte each edge stands for. Those of one node are in
	// order.
	Labels []byte
}

// New makes a set of names. They may repeat.
func New(names []string) Set {
	list := make([]string, len(names))
	for i, name := range names {
		list[i] = backwards(name)
	}
	slices.Sort(list)
	list = slices.Compact(list)

	var s Set
	// The names below each node of a level, all of which have col bytes in
	// common.
	type span struct{ from, to int }
	level := []span{{0, len(list)}}
	node, bit := 0, 0
	for col := 0; len(level) > 0; col++ {
		var next []span
		for _, below := range level {
			i := below.from
			if i < below.to && len(list[i]) == col {
				set(&s.Ends, node)
				i++
			}
			for i < below.to {
				from, label := i, list[i][col]
				for i < below.to && list[i][col] == label {
					i++
				}
				next = append(next, span{from, i})
				s.Labels = append(s.Labels, label)
				bit++
			}
			set(&s.Branches, bit)
			bit++
			node++
		}
		level = next
	}
	return s
}

var errBroken = errors.New("not a trie of names")

// Names gives back the names, in no particular order. A set may come from
// anywhere: one that New could not have made is an error. Many long names can
// share most of a small set, so whoever reads them has to know when to stop.
func (s Set) Names() (iter.Seq[string], error) {
	nodes := len(s.Labels) + 1
	if !holds(s.Ends, nodes) || !holds(s.Branches, nodes+len(s.Labels)) {
		return nil, errBroken
	}
	above := make([]int32, nodes) // the node each one is reached from
	edge := 0
	for node := range nodes {
		if node > edge {
			return nil, errBroken // no edge leads here
		}
		first := edge
		for !isSet(s.Branches, node+edge) {
			if edge == len(s.Labels) || edge > first && s.Labels[edge] <= s.Labels[edge-1] {
				return nil, errBroken
			}
			edge++
			above[edge] = int32(node)
		}
		if edge == first && !isSet(s.Ends, node) {
			return nil, errBroken // a path to nowhere
		}
	}
	return func(yield func(string) bool) {
		var path []byte
		for node := range nodes {
			if !isSet(s.Ends, node) {
				continue
			}
			path = path[:0]
			for n := node; n > 0; n = int(above[n]) {
				path = append(path, s.Labels[n-1])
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

func set(bits *[]uint64, i int) {
	for i/64 >= len(*bits) {
		*bits = append(*bits, 0)
	}
	(*bits)[i/64] |= 1 << (i % 64)
}

func isSet(bits []uint64, i int) bool { return bits[i/64]&(1<<(i%64)) != 0 }

// holds reports whether bits has room for n of them, and nothing behind.
func holds(bits []uint64, n int) bool {
	return len(bits) == (n+63)/64 && (n%64 == 0 || bits[len(bits)-1]>>(n%64) == 0)
}
