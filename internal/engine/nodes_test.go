package engine

import (
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

func inlineNodes(text string) Source {
	return Source{Name: "demo", Adapter: "nodes", Role: "dialer", Params: map[string]any{"text": text}}
}

func TestNodeInput(t *testing.T) {
	source := inlineNodes(`
common: &common {type: future, settings: {nested: [1, true]}}
proxies:
  - {<<: *common, name: 8}
  - {<<: *common, name: Eight}
  - {<<: *common, name: Keep}
`)
	source.Label = "Eight"
	source.Include = []string{"8", "Keep", "Eight"}
	source.Exclude = []string{"Eight", "Keep"}
	got, skipped, err := Nodes(source, "ignored")
	want := []Node{{"name": "8 @Eight", "type": "future", "settings": map[string]any{"nested": []any{1, true}}}}
	if err != nil || skipped != 0 || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected merge or filter: %v, skipped %d, err %v", got, skipped, err)
	}
	for _, body := range []string{"proxies: [", "- missing", "- {type: ss}", "- {name: A}", "- {name: [] , type: ss}", "proxies: []", "<html>blocked</html>", "proxies: [{name: fixture-password}]"} {
		_, _, err := Nodes(inlineNodes(body), "")
		if err == nil || strings.Contains(err.Error(), "fixture-password") {
			t.Errorf("invalid input not rejected safely: %v", err)
		}
	}
}

func TestSingleClashNode(t *testing.T) {
	const text = `name: Office
 type: vless
 server: edge.example
 port: 443
 uuid: 00000000-0000-4000-8000-000000000001
 network: ws
 ws-opts: {path: /test, headers: {Host: app.example}}`
	for _, raw := range []string{strings.ReplaceAll(text, "\n ", "\n"), "- " + strings.ReplaceAll(text, "\n ", "\n  "), "proxies:\n  - " + strings.ReplaceAll(text, "\n ", "\n    ")} {
		nodes, skipped, err := Nodes(inlineNodes(raw), "")
		if err != nil || skipped != 0 || len(nodes) != 1 || nodes[0]["port"] != 443 || nodes[0]["ws-opts"].(map[string]any)["path"] != "/test" {
			t.Fatal("lost nested node settings", err)
		}
	}
}

func TestShareLines(t *testing.T) {
	const first = "trojan://fixture-password@first.example:443#First"
	const second = "vless://00000000-0000-4000-8000-000000000001@second.example:443?security=tls&type=ws#Second"
	const text = first + "\n# ignored\nunknown://broken.example/entry\n" + second
	for _, input := range []string{text, base64.StdEncoding.EncodeToString([]byte(text)), base64.RawURLEncoding.EncodeToString([]byte(text))} {
		got, skipped, err := Nodes(inlineNodes(input), "")
		if err != nil || len(got) != 2 || skipped != 1 || got[0]["name"] != "First" || got[1]["name"] != "Second" {
			t.Fatalf("unexpected conversion: count=%d skipped=%d err=%v", len(got), skipped, err)
		}
	}
}

func TestJustMySocksLines(t *testing.T) {
	const address = "https://mirror.example/sub?id=example&service=1001&custom=a%2Bb"
	s := Source{Adapter: "clash", Params: map[string]any{"url": address}}
	const original = "- {name: 'Original name', server: 's4.portablesubmarines.com', type: ss}"
	plain, _, err := Nodes(s, original)
	if err != nil || len(plain) != 1 || plain[0]["name"] != "Original name" {
		t.Fatal("unmodified import", err)
	}
	s.Params["preset"] = "justmysocks"
	if u, err := SourceURL(s); err != nil || u != address {
		t.Fatal("preset rewrote source URL")
	}
	mapped, _, err := Nodes(s, original)
	if err != nil || len(mapped) != 1 || !strings.Contains(mapped[0]["name"].(string), "Japan") {
		t.Fatal("server-based naming", err)
	}
	s.Include = []string{"Japan"}
	s.Label = "JMS"
	const body = "- {name: 's4.portablesubmarines.com:10004', type: ss}\n- {name: 's5.portablesubmarines.com:10005', type: ss}"
	got, skipped, err := Nodes(s, body)
	if err != nil || skipped != 0 || len(got) != 1 || got[0]["name"] != "🇯🇵 Japan SoftBank @JMS" {
		t.Fatalf("default names: %v %v", got, err)
	}
	s.Params["names"] = map[string]string{"s4": "Tokyo"}
	s.Include = nil
	got, _, err = Nodes(s, body)
	if err != nil || len(got) != 2 || got[0]["name"] != "Tokyo @JMS" || got[1]["name"] != "s5.portablesubmarines.com:10005 @JMS" {
		t.Fatalf("custom names: %v %v", got, err)
	}
}

func TestCatalogInputs(t *testing.T) {
	s := Source{Adapter: "privatevpn", Role: "exit", Params: map[string]any{"username": "fixture-user", "password": "fixture-password", "countries": []string{"Germany"}}}
	page := `<table><tr><td>Other</td></tr></table>
<table><tr><th>Hostname</th><th>Country<!-- --> / City</th><th>HTTP Proxy</th><th>Socks5 Proxy</th></tr>
<tr><td>berlin.example</td><td><div>Germany - Berlin</div></td><td>8080</td><td>1080</td></tr>
<tr><td>bad.example</td><td>Germany - Broken</td><td>8080</td><td>-</td></tr>
<tr><td>paris.example</td><td>France - Paris</td><td>8080</td><td>1080</td></tr></table>`
	got, _, err := Nodes(s, page)
	if err != nil || len(got) != 1 || got[0]["name"] != "🇩🇪 Germany・Berlin" || got[0]["port"] != 1080 {
		t.Fatalf("privatevpn: count=%d err=%v", len(got), err)
	}
	s.Adapter = "surfshark"
	json := `[true,{"country":"Germany","countryCode":"DE","location":"Berlin","connectionName":"b.example"},
	{"country":"Germany","countryCode":"DE","location":"Berlin","connectionName":"a.example"}]`
	got, _, err = Nodes(s, json)
	if err != nil || len(got) != 2 || got[0]["name"] != "🇩🇪 Germany・Berlin・a" || got[1]["name"] != "🇩🇪 Germany・Berlin・b" || got[0]["tls"] != true {
		t.Fatalf("surfshark: count=%d err=%v", len(got), err)
	}
	for _, s := range []Source{
		{Adapter: "clash", Params: map[string]any{"url": "example.com"}},
		{Adapter: "clash", Params: map[string]any{"url": "https://fixture.example", "password": "fixture-password"}},
		{Adapter: "nodes"},
		{Adapter: "unknown"},
		{Adapter: "surfshark", Role: "dialer", Params: s.Params},
		{Adapter: "privatevpn", Role: "exit"},
		{Adapter: "clash", Params: map[string]any{"url": "https://feed.example", "preset": "missing"}},
		{Adapter: "clash", Params: map[string]any{"url": "https://feed.example", "preset": "justmysocks", "names": map[string]string{"s1": ""}}},
	} {
		if _, err := SourceURL(s); err == nil {
			t.Errorf("%s accepted invalid params", s.Adapter)
		}
	}
}
