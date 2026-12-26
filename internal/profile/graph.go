package profile

import "slices"

// links are the names each name leads on to: outbounds to those they hand
// connections to, host names to those they stand for.
type links map[string][]string

// reach has a name and every name it leads to, by way of others or not.
func (l links) reach(from string) map[string]bool {
	seen := map[string]bool{from: true}
	for queue := []string{from}; len(queue) > 0; queue = queue[1:] {
		for _, next := range l[queue[0]] {
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return seen
}

// Loops are the ways on which outbounds lead back to themselves, by what each
// one of names leads to.
func Loops(next map[string][]string, names []string) [][]string { return links(next).loops(names) }

// loops are the ways on which names lead back to themselves. Names that all
// lead to each other are one knot, which shows as one way: a shortest one from
// the first of names in it, ending where it starts.
func (l links) loops(names []string) [][]string {
	// Tarjan's algorithm: a name stays on the stack until everything it leads
	// to has been seen. If none of that leads to a name before it, what is on
	// top of it is its knot.
	order, low, knot := map[string]int{}, map[string]int{}, map[string]int{}
	var stack []string
	var visit func(name string)
	visit = func(name string) {
		at := len(order) + 1
		order[name], low[name] = at, at
		stack = append(stack, name)
		for _, next := range l[name] {
			if order[next] == 0 {
				visit(next)
				low[name] = min(low[name], low[next])
			} else if knot[next] == 0 {
				low[name] = min(low[name], order[next])
			}
		}
		if low[name] != at {
			return
		}
		for {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if knot[top] = at; top == name {
				return
			}
		}
	}
	var out [][]string
	shown := map[int]bool{}
	for _, name := range names {
		if order[name] == 0 {
			visit(name)
		}
		in := knot[name]
		if shown[in] {
			continue
		}
		if way := l.back(name, func(next string) bool { return knot[next] == in }); way != nil {
			shown[in] = true
			out = append(out, way)
		}
	}
	return out
}

// back is a shortest way from a name to itself by way of certain others; nil
// without one.
func (l links) back(from string, by func(name string) bool) []string {
	before := map[string]string{}
	for queue := []string{from}; len(queue) > 0; queue = queue[1:] {
		for _, next := range l[queue[0]] {
			if next == from {
				way := []string{from}
				for at := queue[0]; at != from; at = before[at] {
					way = append(way, at)
				}
				way = append(way, from)
				slices.Reverse(way)
				return way
			}
			if _, seen := before[next]; !seen && by(next) {
				before[next] = queue[0]
				queue = append(queue, next)
			}
		}
	}
	return nil
}
