// Package comment works on the comments of YAML trees: lines of text above,
// behind and below what they are about, with the blank ones among them. Package
// page says which of these a node has.
package comment

import (
	"strings"

	"go.yaml.in/yaml/v3"
)

// Drop drops every comment of a tree.
func Drop(n *yaml.Node) {
	n.HeadComment, n.LineComment, n.FootComment = "", "", ""
	for _, child := range n.Content {
		Drop(child)
	}
}

// IsBlank reports a line with nothing in it.
func IsBlank(line string) bool { return strings.Trim(line, " \t\n") == "" }

// IsParted reports whether a blank line parts lines from what is above them.
func IsParted(lines string) bool {
	first, _, ok := strings.Cut(lines, "\n")
	return ok && IsBlank(first)
}

// Apart takes the lines above an entry in two: those that stand on their own,
// down to the last blank one, and the comment right above it.
func Apart(lines string) (alone, own string) {
	at, end := 0, 0
	for l := range strings.Lines(lines) {
		if end += len(l); IsBlank(l) {
			at = end
		}
	}
	return lines[:at], lines[at:]
}

// WithoutGap are lines less the blank ones above them.
func WithoutGap(lines string) string {
	for IsParted(lines) {
		_, lines, _ = strings.Cut(lines, "\n")
	}
	return lines
}

// WithoutEnd are lines less the blank ones below them.
func WithoutEnd(lines string) string {
	end := strings.TrimRight(lines, " \t\n")
	if end == "" {
		return ""
	}
	_, blank, _ := strings.Cut(lines[len(end):], "\n")
	return strings.TrimSuffix(lines, blank)
}

// Stacked are lines above others. Blank ones that meet are one.
func Stacked(above, lines string) string {
	if alone, own := Apart(above); alone != "" && own == "" {
		lines = WithoutGap(lines)
	}
	return above + lines
}

// Aligned are lines as far to the left as they go together.
func Aligned(lines string) string {
	least := -1
	for l := range strings.Lines(lines) {
		if at := strings.IndexByte(l, '#'); at >= 0 && (least < 0 || at < least) {
			least = at
		}
	}
	if least <= 0 {
		return lines
	}
	var b strings.Builder
	for l := range strings.Lines(lines) {
		if !IsBlank(l) {
			l = l[least:]
		}
		b.WriteString(l)
	}
	return b.String()
}

// Of are all the comments of a node, a line each.
func Of(n *yaml.Node) string {
	return Only(n.HeadComment) + Lines(n.LineComment) + In(n)
}

// In are those of what is in it.
func In(n *yaml.Node) string {
	var b strings.Builder
	for _, child := range n.Content {
		b.WriteString(Of(child))
	}
	return b.String() + Only(n.FootComment)
}

// Only are lines without the blank ones, and without indents.
func Only(lines string) string {
	var b strings.Builder
	for l := range strings.Lines(lines) {
		if !IsBlank(l) {
			b.WriteString(strings.TrimLeft(l, " \t"))
		}
	}
	return b.String()
}

// Lines makes lines of comments that stood behind something.
func Lines(comments ...string) string {
	var b strings.Builder
	for _, c := range comments {
		if c != "" {
			b.WriteString(c + "\n")
		}
	}
	return b.String()
}
