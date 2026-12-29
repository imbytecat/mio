package server

import (
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
)

// Entries of the library have an ID apart from their name. Whoever adds one
// need not think of any.
func TestIDs(t *testing.T) {
	f := newFixture(t)
	f.login()
	const node = "- {name: a, type: direct}"
	for _, c := range []struct {
		spec *v1.SourceSpec
		want string
	}{
		{&v1.SourceSpec{Name: "机场", Kind: subscription, Url: "https://sub.airport.example/link?token=secret"}, "airport"},
		{&v1.SourceSpec{Name: "机场 2", Kind: subscription, Url: "https://airport.example/other"}, "airport-2"},
		{&v1.SourceSpec{Name: "My Nodes", Kind: nodes, Nodes: node}, "my-nodes"},
		{&v1.SourceSpec{Name: "家里", Kind: nodes, Nodes: node}, "nodes"},
		{&v1.SourceSpec{Key: " Home_1 ", Name: "公司", Kind: nodes, Nodes: node}, "Home_1"},
	} {
		// A trial has the ID it would get.
		tried := call(f, f.CreateSource, &v1.CreateSourceRequest{Spec: c.spec, ValidateOnly: true}).Source
		if got := f.source(c.spec); got.Spec.Key != c.want || tried.Spec.Key != c.want || tried.Id != "" {
			t.Errorf("%s: got %q, tried %v, want %q", c.spec.Name, got.Spec.Key, tried, c.want)
		}
	}
	for _, c := range []struct {
		key  string
		code connect.Code
		want string
	}{
		{"nodes", connect.CodeAlreadyExists, "节点库中已有相同的 ID"},
		{"家里", connect.CodeInvalidArgument, "ID 只能使用英文字母、数字和 - _ . @ ! +，并以字母或数字开头"},
		{strings.Repeat("a", 65), connect.CodeInvalidArgument, "ID 不能超过 64 个字符"},
	} {
		for _, dry := range []bool{true, false} {
			req := &v1.CreateSourceRequest{Spec: &v1.SourceSpec{Key: c.key, Name: "新的", Kind: nodes, Nodes: node}, ValidateOnly: dry}
			if err := fail(f, f.CreateSource, req, c.code); err.Message() != c.want {
				t.Errorf("%s: %v", c.key, err)
			}
		}
	}
	// Rule sets have IDs of their own, and names with commas.
	set := f.ruleSet(&v1.RuleSetSpec{Key: "nodes", Name: "广告, 跟踪", Kind: manualSet, Text: "DOMAIN,ads.test"})
	if set.Spec.Key != "nodes" || set.Spec.Name != "广告, 跟踪" {
		t.Errorf("rule set: %v", set)
	}

	// Whoever changes something else leaves the ID out, or as it is.
	renamed := proto.CloneOf(set.Spec)
	renamed.Key, renamed.Name = "", "广告"
	if got := call(f, f.UpdateRuleSet, &v1.UpdateRuleSetRequest{Id: set.Id, Rev: set.Rev, Spec: renamed}).RuleSet; got.Spec.Key != "nodes" || got.Spec.Name != "广告" {
		t.Errorf("renamed: %v", got)
	}
}

// An entry with another ID has that in every draft. Devices get the same as
// before.
func TestAnotherID(t *testing.T) {
	f := newFixture(t)
	f.login()
	src := f.source(&v1.SourceSpec{Key: "home", Name: "家里", Kind: nodes, Nodes: "- {name: a, type: direct}"})
	set := f.ruleSet(&v1.RuleSetSpec{Key: "ads", Name: "广告", Kind: manualSet, Text: "DOMAIN,ads.test"})
	text := strings.NewReplacer("%1", source.Ref(src.Id), "%2", ruleset.Ref(set.Id)).Replace(`dns:
  enable: true
  nameserver: [1.1.1.1]
  nameserver-policy: {"rule-set:ads": rcode://refused}
proxy-providers:
  home: {type: http, url: %1} # 家里的节点
proxy-groups:
  - {name: P, type: select, use: [home]}
rule-providers:
  ads: {type: http, url: %2}
rules:
  - RULE-SET,ads,REJECT # 广告
  - AND,((RULE-SET,ads),(NETWORK,udp)),REJECT
  - MATCH,P
`)
	imported := f.importProfile("用它的", text)
	p := imported.Info
	f.publish(p.Id, p.DraftRev)
	device := f.path(f.device(p.Id, "手机"))
	_, served := f.get(device)
	// One calls it by another name, one is broken, and one has nothing to do
	// with it.
	other := f.importProfile("叫法不同", strings.ReplaceAll(strings.ReplaceAll(text, "home", "mine"), "ads", "block")).Info
	broken := f.template("坏的", "blank").Info
	f.draft(broken.Id, broken.DraftRev, "proxy-providers: {home: {type: http, url: "+source.Ref(src.Id)+"}")
	blank := f.template("无关", "blank").Info
	was := map[string]*v1.Profile{}
	for _, id := range []string{other.Id, broken.Id, blank.Id} {
		was[id] = f.profile(id)
	}

	another := proto.CloneOf(src.Spec)
	another.Key = "family"
	if tried := call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: another, ValidateOnly: true}).Source; tried.Spec.Key != "family" || f.profile(p.Id).Info.DraftRev != p.DraftRev {
		t.Errorf("a trial: %v", tried)
	}
	src = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: another}).Source
	block := proto.CloneOf(set.Spec)
	block.Key = "Block.List"
	set = call(f, f.UpdateRuleSet, &v1.UpdateRuleSetRequest{Id: set.Id, Rev: set.Rev, Spec: block}).RuleSet
	if src.Spec.Key != "family" || set.Spec.Key != "Block.List" {
		t.Errorf("saved %v, %v", src, set)
	}

	now := f.profile(p.Id)
	want := strings.NewReplacer("home", "family", "[home]", "[family]", ":ads", ":Block.List", "  ads:", "  Block.List:", "SET,ads", "SET,Block.List").Replace(imported.Draft)
	if now.Draft != want || now.Info.DraftRev != p.DraftRev+2 {
		t.Errorf("revision %d after %d, draft:\n%s\nwant:\n%s", now.Info.DraftRev, p.DraftRev, now.Draft, want)
	}
	if ins := f.inspect(now.Draft); len(ins.Diagnostics) != 0 {
		t.Errorf("inspection: %v", ins.Diagnostics)
	}
	if _, body := f.get(device); body != served {
		t.Errorf("the device gets\n%s\nand not\n%s", body, served)
	}
	for id, before := range was {
		if after := f.profile(id); after.Draft != before.Draft || after.Info.DraftRev != before.Info.DraftRev {
			t.Errorf("“%s” has another draft, revision %d after %d:\n%s", after.Info.Name, after.Info.DraftRev, before.Info.DraftRev, after.Draft)
		}
	}
	// Once it is published, they have it as well.
	f.publish(p.Id, now.Info.DraftRev)
	if _, body := f.get(device); !strings.Contains(body, "\n  Block.List:\n") || strings.Contains(body, "RULE-SET,ads,") {
		t.Errorf("published:\n%s", body)
	}

	// Where a config calls something else that already, it gets a number.
	taken := f.importProfile("另有所指", "proxy-providers:\n  family: {type: http, url: "+source.Ref(src.Id)+"}\n  second: {type: http, url: "+source.Ref(src.Id)+", filter: a}\n"+
		"proxy-groups:\n  - {name: third, type: select, use: [family, second]}\nrules:\n  - MATCH,third\n")
	for _, key := range []string{"second", "third"} {
		another.Key = key
		src = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: another}).Source
		draft := f.profile(taken.Info.Id)
		if want := strings.ReplaceAll(taken.Draft, "family", key+"-2"); draft.Draft != want {
			t.Errorf("got\n%s\nwant\n%s", draft.Draft, want)
		}
		another.Key = "family"
		src = call(f, f.UpdateSource, &v1.UpdateSourceRequest{Id: src.Id, Rev: src.Rev, Spec: another}).Source
		f.draft(taken.Info.Id, f.profile(taken.Info.Id).Info.DraftRev, taken.Draft)
	}
}

// Agents see the IDs of entries, and give them others.
func TestAgentIDs(t *testing.T) {
	f := newFixture(t)
	f.login()
	c := f.agentFor(drafting, "")
	add := args{"name": "家里", "add_nodes": []string{"{name: a, type: direct}"}, "dry_run": true}
	if would := answer[saidEntry](c, "mio_save_source", add); would.ID != "nodes" || would.Saved {
		t.Errorf("tried: %+v", would)
	}
	delete(add, "dry_run")
	src := answer[saidEntry](c, "mio_save_source", add)
	set := answer[saidEntry](c, "mio_save_rule_set", args{"id": "ads", "name": "广告", "add_rules": []string{"DOMAIN,ads.test"}})
	if src.ID != "nodes" || set.ID != "ads" {
		t.Errorf("added %+v, %+v", src, set)
	}
	text := "proxy-providers:\n  nodes: {type: http, url: " + src.Ref + "}\nproxy-groups:\n  - {name: P, type: select, use: [nodes]}\n" +
		"rule-providers:\n  ads: {type: http, url: " + set.Ref + "}\nrules:\n  - RULE-SET,ads,REJECT\n  - MATCH,P\n"
	p := f.importProfile("Work", text).Info
	f.publish(p.Id, p.DraftRev)
	// Devices go on with what was published, so this key may do that.
	for _, dry := range []bool{true, false} {
		if got := answer[saidEntry](c, "mio_save_source", args{"ref": src.Ref, "id": "home", "dry_run": dry}); got.ID != "home" || got.Name != "家里" || got.Saved == dry {
			t.Errorf("another ID: %+v", got)
		}
		if got := answer[saidEntry](c, "mio_save_rule_set", args{"ref": set.Ref, "id": "block", "dry_run": dry}); got.ID != "block" || got.Saved == dry {
			t.Errorf("another ID: %+v", got)
		}
	}
	list := answer[saidLibrary](c, "mio_list_library", nil)
	if list.Sources[0].ID != "home" || list.RuleSets[0].ID != "block" {
		t.Errorf("library: %+v", list)
	}
	head, draft := c.config(nil)
	if want := strings.NewReplacer("nodes", "home", "ads", "block").Replace(text); draft != want || head.Revision != p.DraftRev+2 {
		t.Errorf("revision %d, draft:\n%s", head.Revision, draft)
	}

	// Tidying a draft gives it those of the library.
	old := strings.NewReplacer("nodes", "家里", "ads", "广告").Replace(text)
	r := answer[saidReport](c, "mio_save_draft", args{"revision": head.Revision, "yaml": old, "tidy": true})
	if r.Tidied == nil || !slices.Equal(r.Tidied.Keys, []saidKey{{"家里", "home"}, {"广告", "block"}}) || len(r.Tidied.Sources)+len(r.Tidied.RuleSets) != 0 {
		t.Errorf("tidied: %+v", r.Tidied)
	}
	if _, now := c.config(nil); now != draft {
		t.Errorf("tidied:\n%s", now)
	}
}
