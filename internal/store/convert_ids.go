package store

import (
	"database/sql"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/ident"
)

// addIDs gives the entries of the library an ID apart from their name. That is
// what a config calls an entry already, if it can be one, or it is made of the
// name or the address. The configs stay as they are.
func addIDs(tx *sql.Tx) error {
	called, err := calledInConfigs(tx)
	if err != nil {
		return err
	}
	for _, shelf := range []struct {
		table, address string
		says           func(url string) string
		usual          map[string]string
	}{
		{"sources", "mio://sources/", ident.Site, map[string]string{"subscription": "sub", "nodes": "nodes"}},
		{"rulesets", "mio://rulesets/", ident.File, map[string]string{"remote": "rules", "manual": "rules"}},
	} {
		type entry struct{ id, kind, name, url, key string }
		rows, err := tx.Query(`SELECT id, spec ->> 'kind', spec ->> 'name', coalesce(spec ->> 'url', '')
			FROM ` + shelf.table + ` ORDER BY position, created, rowid`)
		entries, err := all(rows, err, func(row scanner) (e *entry, err error) {
			e = new(entry)
			return e, row.Scan(&e.id, &e.kind, &e.name, &e.url)
		})
		if err != nil {
			return err
		}
		used := map[string]bool{}
		taken := func(key string) bool { return used[key] }
		for _, e := range entries {
			for _, key := range called[shelf.address+e.id] {
				if !used[key] {
					e.key, used[key] = key, true
					break
				}
			}
		}
		for _, e := range entries {
			if e.key == "" {
				e.key = ident.New(taken, "", e.name, shelf.says(e.url), shelf.usual[e.kind])
				used[e.key] = true
			}
			if _, err := tx.Exec(`UPDATE `+shelf.table+` SET spec = json_set(spec, '$.key', ?) WHERE id = ?`, e.key, e.id); err != nil {
				return err
			}
		}
	}
	return statements(`
CREATE UNIQUE INDEX sources_key ON sources(spec ->> 'key');
CREATE UNIQUE INDEX rulesets_key ON rulesets(spec ->> 'key');
`)(tx)
}

// calledInConfigs are the keys that configs have the entries of the library
// under and that can be IDs, by the address: those of drafts, and then those of
// what devices get.
func calledInConfigs(tx *sql.Tx) (map[string][]string, error) {
	rows, err := tx.Query(`
SELECT text FROM (
  SELECT draft AS text, 0 AS served, position, created, rowid AS row FROM profiles
  UNION ALL
  SELECT v.body, 1, p.position, p.created, p.rowid FROM profiles p JOIN versions v ON v.profile = p.id AND v.number = p.published
) ORDER BY served, position, created, row`)
	configs, err := all(rows, err, scanText)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, text := range configs {
		var config struct {
			Sources  yaml.Node `yaml:"proxy-providers"`
			RuleSets yaml.Node `yaml:"rule-providers"`
		}
		// One that cannot be read says nothing.
		_ = yaml.Unmarshal([]byte(text), &config)
		for _, section := range []*yaml.Node{&config.Sources, &config.RuleSets} {
			if section.Kind == yaml.AliasNode {
				section = section.Alias
			}
			if section.Kind != yaml.MappingNode {
				continue
			}
			for i := 0; i < len(section.Content); i += 2 {
				var provider struct{ URL string }
				key := section.Content[i].Value
				if section.Content[i+1].Decode(&provider) == nil && ident.Check(key) == nil {
					out[provider.URL] = append(out[provider.URL], key)
				}
			}
		}
	}
	return out, nil
}
