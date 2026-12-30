package store

import (
	"database/sql"
	"regexp"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/idn"
)

// spellSuffixes has domains say themselves that they match their subdomains. In
// a list written by hand, "example.com" does not. So far it did in a list with
// a line as V2Fly has them, such as "keyword:ads", whatever else was in there.
func spellSuffixes(tx *sql.Tx) error {
	type entry struct{ id, text string }
	rows, err := tx.Query(`SELECT id, spec ->> 'text' FROM rulesets WHERE spec ->> 'kind' = 'manual' AND spec ->> 'text' IS NOT NULL`)
	entries, err := all(rows, err, func(row scanner) (e entry, err error) { return e, row.Scan(&e.id, &e.text) })
	if err != nil {
		return err
	}
	for _, e := range entries {
		text := suffixesSpelled(e.text)
		if text == e.text {
			continue
		}
		if _, err := tx.Exec(`UPDATE rulesets SET spec = json_set(spec, '$.text', ?) WHERE id = ?`, text, e.id); err != nil {
			return err
		}
	}
	return nil
}

func suffixesSpelled(text string) string {
	lines := strings.Split(text, "\n")
	if !slices.ContainsFunc(lines, isV2Fly) {
		return text
	}
	for i, line := range lines {
		if name, ok := onlyDomain(line); ok {
			lines[i] = strings.Replace(line, name, "+."+name, 1)
		}
	}
	return strings.Join(lines, "\n")
}

// isV2Fly reports whether a line is one as only V2Fly has them.
func isV2Fly(line string) bool {
	kind, _, ok := strings.Cut(strings.TrimSpace(line), ":")
	return ok && slices.Contains([]string{"full", "domain", "keyword", "regexp", "include"}, strings.ToLower(kind))
}

var domainName = regexp.MustCompile(`^[\w\-\pL\pN\p{Mn}]+(?:\.[\w\-\pL\pN\p{Mn}]+)*$`)

// onlyDomain is the domain on a line that has nothing else, but for attributes
// such as "@cn" and a comment.
func onlyDomain(line string) (name string, ok bool) {
	words := strings.Fields(line)
	if i := slices.IndexFunc(words, func(w string) bool { return strings.HasPrefix(w, "#") || strings.HasPrefix(w, "//") }); i >= 0 {
		words = words[:i]
	}
	if len(words) == 0 || slices.ContainsFunc(words[1:], func(w string) bool { return !strings.HasPrefix(w, "@") }) {
		return "", false
	}
	name = words[0]
	if up := strings.ToUpper(name); len(words) == 1 && (up == "MATCH" || up == "FINAL") {
		return "", false
	}
	// No top-level domain is a number, but an address ends with one.
	written := strings.TrimSuffix(idn.ASCII(strings.ToLower(name)), ".")
	last := written[strings.LastIndexByte(written, '.')+1:]
	return name, domainName.MatchString(written) && strings.Trim(last, "0123456789") != ""
}
