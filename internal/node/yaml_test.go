package node

import (
	"strings"
	"testing"
)

func TestChange(t *testing.T) {
	const text = `# 自建
- {name: 甲, type: http, server: a.test, port: 80} # 香港
- name: 乙
  type: http
  server: b.test
  port: 80
`
	added := []Node{{"name": "丙", "type": "http", "server": "c.test", "port": 80}}
	for name, tc := range map[string]struct {
		text    string
		without []string
		with    []Node
		want    string
	}{
		"nothing":             {text: text, want: text},
		"the first of a list": {with: added, want: "- { name: 丙, type: http, server: c.test, port: 80 }\n"},
		"without one": {text: text, without: []string{"甲"}, want: `# 自建

- name: 乙
  type: http
  server: b.test
  port: 80
`},
		"in its place": {text: text, without: []string{"乙"}, with: added, want: `# 自建
- {name: 甲, type: http, server: a.test, port: 80} # 香港
- {name: 丙, type: http, server: c.test, port: 80}
`},
	} {
		if got, err := Change(tc.text, tc.without, nil, tc.with); err != nil || got != tc.want {
			t.Errorf("%s: %v\n%s", name, err, got)
		}
	}
	if _, err := Change(text, []string{"甲", "丁"}, nil, nil); err == nil || err.Error() != "没有名为“丁”的节点" {
		t.Errorf("got %v", err)
	}
}

// Whoever changes a setting does not have to know the others.
func TestChangeSettings(t *testing.T) {
	const text = `# 自建
- {name: 甲, type: vless, server: a.test, port: 443, uuid: 2f9b7a1c-6d1e-4b7e-9a53-0c1d2e3f4a5b, tls: true, sni: old.test, reality-opts: {public-key: "jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0", short-id: "0123"}} # 香港
- name: 乙 # 日本
  type: http
  server: b.test
  port: 80
- http://user:secret@c.test:8080#丙 # 分享链接
`
	for name, tc := range map[string]struct {
		node string
		set  map[string]any
		from string
		to   string
	}{
		"a value":          {"乙", map[string]any{"port": 8080.0}, "port: 80\n", "port: 8080\n"},
		"a new setting":    {"乙", map[string]any{"tls": true}, "port: 80\n", "port: 80\n  tls: true\n"},
		"no setting":       {"甲", map[string]any{"sni": nil, "udp": nil}, ", sni: old.test", ""},
		"inside of one":    {"甲", map[string]any{"reality-opts": map[string]any{"short-id": "4567"}}, `short-id: "0123"`, `short-id: "4567"`},
		"another name":     {"乙", map[string]any{"name": "NO"}, "name: 乙", `name: "NO"`},
		"several settings": {"甲", map[string]any{"ws-opts": map[string]any{"path": "/a", "headers": nil}, "alpn": []any{"h2"}}, "}} # 香港", "}, alpn: [h2], ws-opts: {path: /a}} # 香港"},
		"one from a link": {"丙", map[string]any{"port": 443.0, "tls": true}, "http://user:secret@c.test:8080#丙",
			"{name: 丙, type: http, server: c.test, port: 443, password: secret, username: user, tls: true}"},
	} {
		want := strings.Replace(text, tc.from, tc.to, 1)
		if got, err := Change(text, nil, []Edit{{tc.node, tc.set}}, nil); err != nil || got != want {
			t.Errorf("%s: %v\n%s\nwant\n%s", name, err, got, want)
		}
	}
	for want, edit := range map[string]Edit{
		"没有名为“丁”的节点": {"丁", map[string]any{"port": 1}},
		"节点“乙”：缺少端口": {"乙", map[string]any{"port": nil}},
	} {
		if _, err := Change(text, nil, []Edit{edit}, nil); err == nil || err.Error() != want {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
