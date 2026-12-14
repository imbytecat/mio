package engine

import (
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestDocumentContract(t *testing.T) {
	const doc = `version: 2
policies: [{name: default}]
refresh: {nodes: 60, rules: 720}
fallback: {china: DIRECT, other: DIRECT}
sections:
  - name: Local
    routes: [{set: demo, target: DIRECT}]
  - name: Block
    routes: [{set: demo, target: DIRECT}]
ruleSets: [{name: demo, rules: 'DOMAIN,host.example'}]
overrides: [{host: host.example, target: REJECT}]
`
	d, err := ReadDocument([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	r, err := BuildRules(d, nil, 0)
	if err != nil || r.Resolve("host.example").Target != "REJECT" {
		t.Fatal("section names must not determine priority", err)
	}
	for _, invalid := range []string{
		strings.Replace(doc, "version: 2", "version: 1", 1),
		strings.Replace(doc, "refresh:", "# refresh:", 1),
		doc + "audit: {}\n",
		doc + "---\n" + doc,
	} {
		if _, err := ReadDocument([]byte(invalid)); err == nil {
			t.Error("accepted incompatible or incomplete document")
		}
	}
}

func TestDocument(t *testing.T) {
	d, err := ReadDocument(Seed)
	if err != nil {
		t.Fatal(err)
	}
	d.Policies[0].Groups = map[string]Options{"Proxy": {Append: []string{}}}
	data, err := yaml.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	clone, err := ReadDocument(data)
	if err != nil || !reflect.DeepEqual(clone.Policies[0].Groups, d.Policies[0].Groups) {
		t.Fatal("policy inheritance lost", err)
	}
	for _, change := range []func(*Document){
		func(d *Document) { d.Groups[0].Prepend = []string{"Proxy"} },
		func(d *Document) {
			d.Subscriptions = []Subscription{{Name: "bad", Policy: "standard", Sources: []string{"missing"}}}
		},
		func(d *Document) { d.Sections[0].Routes[0].Target = "missing" },
		func(d *Document) { d.RuleSets[0].Rules = "DOMAIN,bad,Proxy" },
		func(d *Document) { d.Mihomo["rules"] = true },
	} {
		doc, err := ReadDocument(Seed)
		if err != nil {
			t.Fatal(err)
		}
		change(doc)
		if Validate(doc) == nil {
			t.Error("invalid edit accepted")
		}
	}
}
