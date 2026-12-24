package target

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"math"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Targets build their files as YAML trees, the form sections are in, so a
// section can go over any of them.

// obj makes a mapping, see put.
func obj(pairs ...any) *yaml.Node {
	return put(&yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}, pairs...)
}

// put adds keys and values in turn to the end of a mapping. A key without a
// value, such as nil, "" or an empty list, is left out; numbers and switches
// always count as values, see when.
func put(m *yaml.Node, pairs ...any) *yaml.Node {
	for i := 0; i+1 < len(pairs); i += 2 {
		if v := tree(pairs[i+1]); v != nil {
			m.Content = append(m.Content, word(pairs[i].(string)), v)
		}
	}
	return m
}

// when is a value that is only there on a condition.
func when(ok bool, value any) any {
	if ok {
		return value
	}
	return nil
}

// A number that says nothing below one, and durations of as many.
func positive(n int) any     { return when(n > 0, n) }
func seconds(n int) any      { return when(n > 0, strconv.Itoa(n)+"s") }
func milliseconds(n int) any { return when(n > 0, strconv.Itoa(n)+"ms") }

func word(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s} }

func integer(n int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(n)}
}

// list is a list of values as a node, nil when it is empty.
func list[T any](items []T, node func(T) *yaml.Node) *yaml.Node {
	if len(items) == 0 {
		return nil
	}
	out := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: make([]*yaml.Node, len(items))}
	for i, item := range items {
		out.Content[i] = node(item)
	}
	return out
}

// tree is a value as a node, nil when there is none.
func tree(value any) *yaml.Node {
	switch v := value.(type) {
	case nil:
		return nil
	case *yaml.Node:
		if v == nil || v.Kind != yaml.ScalarNode && len(v.Content) == 0 {
			return nil
		}
		return v
	case []*yaml.Node:
		return list(v, func(n *yaml.Node) *yaml.Node { return n })
	case []string:
		return list(v, word)
	case []int:
		return list(v, integer)
	case string:
		if v == "" {
			return nil
		}
		return word(v)
	case int:
		return integer(v)
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v)}
	}
	panic(fmt.Sprintf("target: no node for %T", value))
}

// at finds the value of a key; nil without one.
func at(m *yaml.Node, key string) *yaml.Node {
	if m != nil && m.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				return m.Content[i+1]
			}
		}
	}
	return nil
}

// encodeJSON writes a tree as JSON for people and programs to read. A short
// list of plain values takes one line.
func encodeJSON(root *yaml.Node) ([]byte, error) {
	var b bytes.Buffer
	if err := writeJSON(&b, root, 0); err != nil {
		return nil, err
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// lineWidth is how long a list may be to go on one line.
const lineWidth = 100

func writeJSON(b *bytes.Buffer, n *yaml.Node, depth int) error {
	switch n.Kind {
	case yaml.ScalarNode:
		return writeScalar(b, n)
	case yaml.MappingNode, yaml.SequenceNode:
	default:
		return fmt.Errorf("第 %d 行无法写出", n.Line)
	}
	mapping := n.Kind == yaml.MappingNode
	open, closing, step := byte('['), byte(']'), 1
	if mapping {
		open, closing, step = '{', '}', 2
	}
	b.WriteByte(open)
	if len(n.Content) == 0 {
		b.WriteByte(closing)
		return nil
	}
	newline, separator := "\n"+strings.Repeat("  ", depth+1), ","
	if !mapping && short(n) {
		newline, separator = "", ", "
	}
	for i := 0; i+step <= len(n.Content); i += step {
		if i > 0 {
			b.WriteString(separator)
		}
		b.WriteString(newline)
		if mapping {
			k := n.Content[i]
			if k.Kind != yaml.ScalarNode {
				return fmt.Errorf("第 %d 行：键只能是文本", k.Line)
			}
			writeString(b, k.Value)
			b.WriteString(": ")
		}
		if err := writeJSON(b, n.Content[i+step-1], depth+1); err != nil {
			return err
		}
	}
	if newline != "" {
		b.WriteString("\n" + strings.Repeat("  ", depth))
	}
	b.WriteByte(closing)
	return nil
}

func short(n *yaml.Node) bool {
	width := 0
	for _, item := range n.Content {
		if item.Kind != yaml.ScalarNode {
			return false
		}
		if width += len(item.Value) + 4; width > lineWidth {
			return false
		}
	}
	return true
}

// writeScalar writes a value as YAML reads it: everything that is not a
// number, a switch or null is text.
func writeScalar(b *bytes.Buffer, n *yaml.Node) error {
	switch n.ShortTag() {
	case "!!null":
		b.WriteString("null")
		return nil
	case "!!bool", "!!int", "!!float":
	default:
		writeString(b, n.Value)
		return nil
	}
	var v any
	if err := n.Decode(&v); err != nil {
		return fmt.Errorf("第 %d 行的「%s」无法读取", n.Line, n.Value)
	}
	if f, ok := v.(float64); ok {
		if math.IsInf(f, 0) || math.IsNaN(f) {
			return fmt.Errorf("第 %d 行的「%s」不是有限的数", n.Line, n.Value)
		}
		b.WriteString(strconv.FormatFloat(f, 'f', -1, 64))
		return nil
	}
	fmt.Fprint(b, v)
	return nil
}

func writeString(b *bytes.Buffer, s string) {
	quoted, _ := jsontext.AppendQuote(b.AvailableBuffer(), s)
	b.Write(quoted)
}
