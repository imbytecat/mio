// Package node reads proxy nodes. Whatever a subscription or a paste is written
// in, its nodes become what Mihomo has in `proxies`, checked and written the
// one way Mio does. Filters and renames work on that, and devices get it.
package node

import (
	"fmt"
	"strconv"
	"strings"
)

// Node is one entry of `proxies`.
type Node = map[string]any

// Summary is what the panel shows about a node.
type Summary struct {
	Name   string
	Type   string
	Server string
	Port   int
	Dialer string
	// UDP says that connections over it can go through the node, as far as Mio
	// knows its type.
	UDP bool
}

// Describe summarizes a node.
func Describe(n Node) Summary {
	typ := Str(n["type"])
	return Summary{Name: Str(n["name"]), Type: typ, Server: Str(n["server"]), Port: Int(n["port"]),
		Dialer: Str(n["dialer-proxy"]), UDP: types[typ].title != "" && takesUDP(n)}
}

// Str, Int and Bool convert loosely, as Mihomo does: a port in quotes is as
// good as a number.
func Str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int, int64, uint64, bool:
		return fmt.Sprint(x)
	case float64:
		// Never with an exponent, which Mihomo does not read.
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func Int(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case uint64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	}
	return 0
}

func Bool(v any) bool { b, _ := truth(v); return b }
