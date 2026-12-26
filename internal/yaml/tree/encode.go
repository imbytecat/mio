package tree

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// absent is a word that occurs nowhere in a document, word or a longer one.
func absent(doc *yaml.Node, word string) string {
	var has func(n *yaml.Node) bool
	has = func(n *yaml.Node) bool {
		return strings.Contains(n.Value, word) || strings.Contains(n.HeadComment, word) ||
			strings.Contains(n.LineComment, word) || strings.Contains(n.FootComment, word) || slices.ContainsFunc(n.Content, has)
	}
	for has(doc) {
		word += "x"
	}
	return word
}

// Addresses may be written without quotes, also in brackets, where only a
// question mark takes some.
var address = regexp.MustCompile(`^[a-z][a-z0-9+.-]*://[^\s,\[\]{}?#"'\\]*[^\s,\[\]{}?#"'\\:]$`)

// Encode runs the encoder, which is overcautious in two ways. It escapes
// every character beyond the Basic Multilingual Plane, emoji above all, as
// in "\U0001F1ED\U0001F1F0 HK", and it quotes addresses in brackets. Both
// are swapped for words to encode, then swapped back, so they are written
// as they are. It makes an empty text of a missing value in brackets, as in
// {TLS: }, which is spelled out for it. And some texts of several lines it
// writes in a way that not every parser reads, or reads as another text.
func Encode(doc *yaml.Node) ([]byte, error) {
	word := absent(doc, "MioText")
	type original struct {
		n     *yaml.Node
		value string
		style yaml.Style
	}
	var changed []original
	var swaps []string
	standIn := map[string]string{}
	swap := func(text string) string {
		if _, ok := standIn[text]; !ok {
			// Of one length, so none is the start of another.
			standIn[text] = fmt.Sprintf("%s%06d", word, len(standIn))
			swaps = append(swaps, standIn[text], text)
		}
		return standIn[text]
	}
	var walk func(n *yaml.Node, inline bool)
	walk = func(n *yaml.Node, inline bool) {
		if n.Kind == yaml.ScalarNode {
			before := original{n, n.Value, n.Style}
			switch {
			case inline && IsNull(n) && n.Value == "":
				n.Value = "null"
			case inline && n.Style == 0 && address.MatchString(n.Value):
				n.Value = swap(n.Value)
			case strings.ContainsFunc(n.Value, astral):
				// Double quotes may be only there to escape them: the
				// encoder decides again, and can no longer take any such
				// scalar for another type. Without them, a text of
				// several lines would get lines of its own, which a key
				// cannot have.
				if n.Style == yaml.DoubleQuotedStyle && !strings.Contains(n.Value, "\n") {
					n.Style = 0
				}
				var b strings.Builder
				for _, r := range n.Value {
					if astral(r) {
						b.WriteString(swap(string(r)))
					} else {
						b.WriteRune(r)
					}
				}
				n.Value = b.String()
			}
			switch {
			case strings.ContainsAny(n.Value, "\u2028\u2029"), strings.HasPrefix(n.Value, "\t"),
				n.Style&yaml.SingleQuotedStyle != 0 && strings.Contains(n.Value, "\n"):
				// These breaks and tabs only escapes keep apart from those
				// of the file.
				n.Style = n.Style&yaml.TaggedStyle | yaml.DoubleQuotedStyle
			case n.Style&yaml.FoldedStyle != 0:
				// Folded lines get one break too many.
				n.Style = n.Style&yaml.TaggedStyle | yaml.LiteralStyle
			}
			if n.Value != before.value || n.Style != before.style {
				changed = append(changed, before)
			}
		}
		for _, child := range n.Content {
			walk(child, inline || n.Style&yaml.FlowStyle != 0)
		}
	}
	walk(doc, false)
	defer func() {
		for _, o := range changed {
			o.n.Value, o.n.Style = o.value, o.style
		}
	}()

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	if len(swaps) == 0 {
		return buf.Bytes(), nil
	}
	return []byte(strings.NewReplacer(swaps...).Replace(buf.String())), nil
}

// InPieces writes a tree without comments the way Encode does, but gives the
// encoder only about so many values at once: it keeps all it was ever given
// until it is done, which is fifty times what comes of a long list.
func InPieces(root *yaml.Node, limit int) ([]byte, error) {
	var out bytes.Buffer
	var write func(n *yaml.Node, indent string) error
	write = func(n *yaml.Node, indent string) error {
		piece, size := *n, 0
		flush := func() error {
			if len(piece.Content) == 0 && len(n.Content) > 0 {
				return nil
			}
			text, err := Encode(&piece)
			for line := range bytes.Lines(text) {
				if len(line) > 1 {
					out.WriteString(indent)
				}
				out.Write(line)
			}
			piece.Content, size = nil, 0
			return err
		}
		if !cuttable(n) || sizeOf(n, limit) <= limit {
			return flush()
		}
		piece.Content = nil
		step := 1
		if n.Kind == yaml.MappingNode {
			step = 2
		}
		for entry := range slices.Chunk(n.Content, step) {
			value := entry[step-1]
			more := sizeOf(value, limit)
			if size+more > limit {
				if err := flush(); err != nil {
					return err
				}
			}
			if step == 2 && more > limit && cuttable(value) {
				// What is in a long value comes in pieces itself.
				line, err := Encode(&yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{entry[0], Text("x")}})
				if err != nil {
					return err
				}
				key, ok := strings.CutSuffix(string(line), " x\n")
				if ok && !strings.HasPrefix(key, "?") && !strings.Contains(key, "\n") {
					out.WriteString(indent + key + "\n")
					if err := write(value, indent+"  "); err != nil {
						return err
					}
					continue
				}
			}
			piece.Content, size = append(piece.Content, entry...), size+more
		}
		return flush()
	}
	err := write(root, "")
	return out.Bytes(), err
}

// cuttable reports a list or mapping that goes on lines of its own, with
// nothing in front of them that belongs to all.
func cuttable(n *yaml.Node) bool {
	return n.Style&(yaml.FlowStyle|yaml.TaggedStyle) == 0 && n.Anchor == "" &&
		(n.Kind == yaml.MappingNode && n.ShortTag() == "!!map" || n.Kind == yaml.SequenceNode && n.ShortTag() == "!!seq")
}

// sizeOf counts the values in a tree, until there are more than the limit.
func sizeOf(n *yaml.Node, limit int) int {
	size := 1
	for _, child := range n.Content {
		if size += sizeOf(child, limit); size > limit {
			break
		}
	}
	return size
}

// astral reports a character beyond the Basic Multilingual Plane.
func astral(r rune) bool { return r > 0xFFFF }
