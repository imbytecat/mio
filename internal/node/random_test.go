package node

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/kerneltest"
)

// Nodes come from many programs, and their settings together have more values
// than anyone can list. These tests make nodes up, right ones and wrong ones:
// the clients have to take whatever Mio takes.

// words are texts to try for a setting, most of them values of another one.
var words = strings.Fields(`x none auto tcp udp h2 h3 quic ws grpc http tls xhttp mkcp httpupgrade 1 0 -1 30 15-30 100 10Mbps 0.5
	1.2.3.4 10.0.0.2/24 fd00::2/128 ::1 [::1] a.com https://a.com/x a.com:443 [::1]:53 tls://1.1.1.1:853 https://1.1.1.1/dns-query dhcp://en0
	chrome HelloChrome_Auto UUID PBK SID WGKEY PIN abc 0123 true cubic bbr gvisor mips system / a/b 443-444 1,2 native salamander obfs
	shadow-tls restls jls v2ray-plugin websocket tls12 300?100<1,400~100 aes-128-gcm xtls-rprx-vision packet-up on off 65536 中文 %zz a=b ?`)

// maker makes up nodes from the tables of settings.
type maker struct {
	*rand.Rand
	// said are the values other tests and the checks have for a setting, and
	// taken the nodes of a type the tests have that are fine.
	said  map[string][]any
	taken map[string][]map[string]any
}

func newMaker(seed uint64) *maker {
	m := &maker{rand.New(rand.NewPCG(seed, 0)), map[string][]any{}, map[string][]map[string]any{}}
	for i, c := range slices.Concat(acceptedNodes, refusedNodes) {
		var list []map[string]any
		if yaml.Unmarshal([]byte(checkInProxy(c[0])), &list) != nil {
			continue
		}
		m.learn(list[0])
		if typ := strings.ToLower(Str(list[0]["type"])); i < len(acceptedNodes) {
			m.taken[typ] = append(m.taken[typ], list[0])
		}
	}
	for _, c := range checked() {
		for word := range strings.FieldsSeq(c[1]) {
			m.said[c[0]] = append(m.said[c[0]], word)
		}
	}
	return m
}

// checked reads what the checks let settings say from their code: next to a
// list of words stands the name of the setting. Tests need not have them all.
func checked() [][2]string {
	out := [][2]string{{"cipher", ssCiphers}, {"client-fingerprint", browsers}}
	files, _ := filepath.Glob("check*.go")
	for _, file := range files {
		code, err := os.ReadFile(file)
		if err != nil || strings.HasSuffix(file, "_test.go") {
			continue
		}
		for _, pattern := range []string{
			"(?:lower\\(\\w+, |Str\\(\\w+\\[|said\\()\"([a-z-]+)\"[^{}]*?oneOf\\([\"`]([^\"`]+)",
			`\{"([a-z-]+)", (?:"[^"]*", )?"([^"]+ [^"]+)"\}`,
		} {
			for _, found := range regexp.MustCompile(pattern).FindAllStringSubmatch(string(code), -1) {
				out = append(out, [2]string{found[1], found[2]})
			}
		}
	}
	return out
}

func (m *maker) learn(from map[string]any) {
	for _, k := range slices.Sorted(maps.Keys(from)) {
		key := settingKey(k)
		m.said[key] = append(m.said[key], from[k])
		list, _ := from[k].([]any)
		for _, v := range append(list, from[k]) {
			if v, ok := v.(map[string]any); ok {
				m.learn(v)
			}
		}
	}
}

// node makes one up, more often by changing one that is fine.
func (m *maker) node(typ string) map[string]any {
	t := slices.Concat(types[typ].settings, common)
	n := map[string]any{"server": "a.example.com", "port": 443}
	if fine := m.taken[typ]; len(fine) > 0 && m.IntN(8) > 0 {
		maps.Copy(n, fine[m.IntN(len(fine))])
		for range 1 + m.IntN(3) {
			s := t[m.IntN(len(t))]
			n[s.key] = m.value(s.loose[0], s.kind)
		}
	} else {
		maps.Copy(n, m.some(t))
	}
	delete(n, "dialer-proxy")
	if typ == "ssh" {
		delete(n, "private-key")
	}
	n["type"] = typ
	return withoutFiles(n).(map[string]any)
}

// withoutFiles leaves out what can be the path of a file on the device.
func withoutFiles(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, x := range v {
			if !slices.Contains([]string{"certificate", "planet", "state-dir"}, settingKey(k)) {
				out[k] = withoutFiles(x)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = withoutFiles(x)
		}
		return out
	}
	return v
}

// some has the settings of a table that need to be there and a few others.
func (m *maker) some(t table) map[string]any {
	out := map[string]any{}
	for _, s := range t {
		if s.required || m.IntN(len(t)) < 3 {
			out[s.key] = m.value(s.loose[0], s.kind)
		}
	}
	return out
}

// value makes one up for a setting of a kind.
func (m *maker) value(key, kind string) any {
	if said := m.said[key]; len(said) > 0 && m.IntN(3) > 0 {
		return said[m.IntN(len(said))]
	}
	if of, ok := strings.CutPrefix(kind, "[]"); ok || kind == "list" {
		if !ok {
			of = ""
		}
		out := []any{}
		for range m.IntN(3) {
			out = append(out, m.value("", of))
		}
		return out
	}
	if of, ok := strings.CutPrefix(kind, "{}"); ok {
		return map[string]any{words[m.IntN(len(words))]: m.value("", of)}
	}
	if of, ok := strings.CutPrefix(kind, "headers"); ok {
		out := map[string]any{}
		for range m.IntN(3) {
			out[[]string{"Host", "host", "X-A", "User-Agent"}[m.IntN(4)]] = m.value("", of)
		}
		return out
	}
	numbers := []any{-1, 0, 1, 2, 3, 5, 53, 443, 1200, 1280, 1400, 9000, 65535, 65536, 1 << 31, "12", "0x10", 1.5}
	switch kind {
	case "", "secret", "name", "host":
		return checkInText(words[m.IntN(len(words))])
	case "int", "port":
		return numbers[m.IntN(len(numbers))]
	case "float":
		return []any{0, 0.3, 1, "0.5", -0.1, 1.5, "x"}[m.IntN(7)]
	case "lines":
		return []any{"X-A: 1\r\nx-b: 2", "x", map[string]any{"x-a": 1}, []any{"X-A: 1"}}[m.IntN(4)]
	case "bool":
		return m.IntN(3) > 0
	case "bytes":
		return []any{[]any{1, 2, 3}, "AQID", "1/2/3", []any{1, 2}}[m.IntN(4)]
	case "object":
		if plugins := slices.DeleteFunc(slices.Sorted(maps.Keys(blocks)), func(name string) bool { return !strings.HasSuffix(name, " plugin") }); m.IntN(3) > 0 {
			return m.some(blocks[plugins[m.IntN(len(plugins))]])
		}
		return map[string]any{}
	}
	block, ok := blocks[kind]
	if !ok {
		panic("no values for settings that are " + kind)
	}
	return m.some(block)
}

// RandomNodes are those of the nodes made up, so many of each type, that Mio
// takes.
func RandomNodes(t *testing.T, seed uint64, each int) []Node {
	m := newMaker(seed)
	var out []Node
	for _, typ := range slices.Sorted(maps.Keys(types)) {
		for i := range each {
			n := m.node(typ)
			n["name"] = fmt.Sprintf("%s-%d", typ, i)
			text, err := json.Marshal([]any{n})
			if err != nil {
				t.Fatal(err)
			}
			r, err := ParseList(string(text))
			if err != nil {
				t.Fatalf("%s: %v", text, err)
			}
			out = append(out, r.Nodes...)
		}
	}
	return out
}

// Nodes are read again and again, from a config into the library and from
// there. What was checked once is taken as it is the next time.
func TestRandomNodesReadTwice(t *testing.T) {
	for _, n := range RandomNodes(t, 2, 300) {
		again, err := usable(n)
		if err != nil {
			t.Errorf("%s is refused: %v", inJSON(n), err)
		} else if before, after := inJSON(n), inJSON(again); before != after {
			t.Errorf("%s\nbecomes %s", before, after)
		}
	}
}

func TestRandomNodesInMihomo(t *testing.T) {
	kerneltest.Mihomo.Program(t)
	nodes := RandomNodes(t, 1, 300)
	config, err := yaml.Marshal(map[string]any{"proxies": nodes, "rules": []string{"MATCH,DIRECT"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := kerneltest.Mihomo.Check(t, t.TempDir(), config); err != nil {
		t.Errorf("%d nodes: %v", len(nodes), err)
		if at := regexp.MustCompile(`proxy (\d+):`).FindStringSubmatch(err.Error()); at != nil {
			i, _ := strconv.Atoi(at[1])
			text, _ := json.Marshal(nodes[i])
			t.Errorf("it is %s", text)
		}
	}
}
