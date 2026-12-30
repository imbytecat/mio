package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/script"
)

// scriptsFetch has scripts fetch themselves what they get the nodes from. So far
// Mio downloaded that from the address of a subscription, and gave it to them.
// The nodes there are stay, whether or not Mio reaches the address by the time it
// needs them.
func scriptsFetch(tx *sql.Tx) error {
	type entry struct {
		id         string
		spec, copy []byte
	}
	rows, err := tx.Query(`SELECT s.id, s.spec, u.body FROM sources s LEFT JOIN upstream u ON u.key = 'proxy ' || s.id
		WHERE coalesce(s.spec ->> 'script', '') <> '' ORDER BY s.position`)
	entries, err := all(rows, err, func(row scanner) (e entry, err error) {
		return e, row.Scan(&e.id, &e.spec, &e.copy)
	})
	if err != nil {
		return err
	}
	for _, e := range entries {
		var spec map[string]any
		var was scripted
		if err := json.Unmarshal(e.spec, &spec); err != nil {
			return err
		}
		if err := json.Unmarshal(e.spec, &was); err != nil {
			return err
		}
		now := was.fetching()
		spec["kind"], spec["script"], spec["variables"] = "script", now.Script, now.Variables
		delete(spec, "url")
		delete(spec, "header")
		body, err := json.Marshal(spec)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE sources SET spec = ? WHERE id = ?`, string(body), e.id); err != nil {
			return err
		}
		if e.copy == nil {
			continue
		}
		nodes, err := now.run(e.copy)
		if err != nil {
			slog.Warn("无法从已下载的内容中获取节点，将重新获取", "source_id", e.id, "error", err)
			if _, err := tx.Exec(`DELETE FROM upstream WHERE key = 'proxy ' || ?`, e.id); err != nil {
				return err
			}
			continue
		}
		sum := sha256.Sum256(nodes)
		if _, err := tx.Exec(`UPDATE upstream SET way = '', hash = ?, body = ? WHERE key = 'proxy ' || ?`, hex.EncodeToString(sum[:]), nodes, e.id); err != nil {
			return err
		}
	}
	return nil
}

// scripted is what a source has for its script.
type scripted struct {
	URL       string              `json:"url"`
	Header    map[string][]string `json:"header"`
	Script    string              `json:"script"`
	Variables map[string]variable `json:"variables"`
}

type variable struct {
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}

var (
	plainName = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)
	oddInName = regexp.MustCompile(`\W+`)
	mainName  = regexp.MustCompile(`\bmain\b`)
	// mainHere is where a script defines its main function.
	mainHere = regexp.MustCompile(`(?m)^((?:async[ \t]+)?function[ \t]+|(?:const|let|var)[ \t]+)main\b`)
	// parseName is what is called parse, but not the like of JSON.parse.
	parseName = regexp.MustCompile(`(?:^|[^.\w$])parse\b`)
)

// fetching is a script that does as the one with its address did. Agents were
// told neither the address nor most headers, so those become secret.
func (s scripted) fetching() scripted {
	out := scripted{Variables: maps.Clone(s.Variables)}
	if out.Variables == nil {
		out.Variables = map[string]variable{}
	}
	// taken tells the names of variables that the script has, or would ask for.
	taken := func(name string) bool {
		_, there := out.Variables[name]
		return there || regexp.MustCompile(`(?:\.|\['|\["|[{,]\s*)`+name+`\b`).MatchString(s.Script)
	}
	// keep has a value where the script finds it.
	keep := func(wanted, value string) string {
		name := wanted
		for n := 2; taken(name); n++ {
			name = fmt.Sprintf("%s_%d", wanted, n)
		}
		out.Variables[name] = variable{value, true}
		return "env." + name
	}
	options := ""
	address := keep("url", s.URL)
	for _, name := range slices.Sorted(maps.Keys(s.Header)) {
		value := strings.Join(s.Header[name], map[bool]string{true: "; ", false: ", "}[strings.EqualFold(name, "Cookie")])
		switch {
		case value == "" || strings.EqualFold(name, "Accept-Encoding"):
			continue
		case strings.EqualFold(name, "User-Agent"):
			value = quoted(value)
		default:
			as := strings.ToLower(oddInName.ReplaceAllString(name, "_"))
			if !plainName.MatchString(as) {
				as = "header_" + as
			}
			value = keep(as, value)
		}
		if !plainName.MatchString(name) {
			name = quoted(name)
		}
		options += "      " + name + ": " + value + ",\n"
	}
	if options != "" {
		options = ", {\n    headers: {\n" + options + "    },\n  }"
	}
	body := "{\n  const response = await fetch(" + address + options + ")\n" +
		"  if (!response.ok) throw new Error(`服务器返回 HTTP ${response.status}`)\n" +
		"  return parse(await response.text(), env)\n}"
	if len(mainName.FindAllString(s.Script, 2)) == 1 && mainHere.MatchString(s.Script) && !parseName.MatchString(s.Script) {
		out.Script = "async function main(env) " + body + "\n\n" + mainHere.ReplaceAllString(s.Script, "${1}parse")
	} else {
		out.Script = "var main = ((parse) => async (env) => " + body + ")((() => {\n" + s.Script + "\nreturn main\n})())\n"
	}
	return out
}

// quoted is a text in a script.
func quoted(text string) string {
	if simple := "'" + text + "'"; !strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r == '\'' || r == '\\' }) {
		return simple
	}
	out, _ := json.Marshal(text)
	return string(out)
}

// run has the script find the nodes in what was downloaded for it before.
func (s scripted) run(copy []byte) ([]byte, error) {
	env := map[string]string{}
	for name, v := range s.Variables {
		env[name] = v.Value
	}
	out, err := script.Run(context.Background(), s.Script, env, &http.Client{Transport: always(copy)})
	return out.Body, err
}

// always answers any request with the same.
type always []byte

func (a always) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(a)), ContentLength: int64(len(a)), Request: r}, nil
}
