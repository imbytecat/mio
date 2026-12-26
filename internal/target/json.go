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
