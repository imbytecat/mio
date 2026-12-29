// Package ruleset describes the library of rule sets every profile can use:
// rule lists Mio downloads and lists written by hand. A profile's rules
// match on one through a rule-provider whose url is the set's address,
// mio://rulesets/<id>. Devices get the rules themselves in their files,
// whatever format the list came in, and never see the address.
package ruleset

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/ident"
	"github.com/imbytecat/mio/internal/rule"
)

// Scheme starts the address of a set.
const Scheme = "mio://rulesets/"

// Ref is the address profiles use for the set with this ID.
func Ref(id string) string { return Scheme + id }

// IDOf reads the set ID out of a rule-provider url; false for other urls.
func IDOf(url string) (string, bool) {
	id, ok := strings.CutPrefix(url, Scheme)
	return id, ok && id != "" && !strings.ContainsAny(id, "/?#")
}

type Kind string

const (
	// Remote lists are downloaded from a URL.
	Remote Kind = "remote"
	// Manual lists are written by hand.
	Manual Kind = "manual"
)

// Spec is everything about a set but its address.
type Spec struct {
	// Key is the ID configs have it under, see internal/ident.
	Key  string `json:"key"`
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
	// Note says what the set is for.
	Note string `json:"note,omitempty"`
	// A remote list, downloaded every Interval seconds (0 means daily).
	URL      string `json:"url,omitempty"`
	Interval int    `json:"interval,omitempty"`
	// Outside says that the URL is from an agent, and leads into no private
	// network.
	Outside bool `json:"outside,omitempty"`
	// Text is a manual list as written, one rule per line. Lines starting
	// with # are comments. A file that has it another way is put into lines.
	Text string `json:"text,omitempty"`
}

// DefaultInterval is how often a remote list is downloaded when its spec
// does not say.
const DefaultInterval = 24 * time.Hour

// MaxAge is how long a download of the list stays current.
func (s Spec) MaxAge() time.Duration {
	if s.Interval > 0 {
		return time.Duration(s.Interval) * time.Second
	}
	return DefaultInterval
}

// Clean trims what people type around values.
func (s *Spec) Clean() {
	s.Key = strings.TrimSpace(s.Key)
	s.Name = strings.TrimSpace(s.Name)
	s.Note = strings.TrimSpace(s.Note)
	s.URL = strings.TrimSpace(s.URL)
	if s.Kind == Manual {
		s.URL, s.Interval = "", 0
		s.Text = cleanText(rule.InLines(s.Text))
	} else {
		s.Text = ""
	}
}

// cleanText drops trailing spaces and the blank lines around a list.
func cleanText(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t\r")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

// Keyed is the spec with an ID, and which one that is. When it has none, it gets
// the wanted one if it can be, or one that is made up.
func (s Spec) Keyed(taken func(string) bool, wanted string) (Spec, string) {
	if s.Key == "" {
		s.Key = ident.New(taken, wanted, s.Name, ident.File(s.URL), "rules")
	}
	return s, s.Key
}

// Validate reports the first problem of a cleaned spec.
func (s Spec) Validate() error {
	switch {
	case s.Name == "":
		return errors.New("请填写名称")
	case len([]rune(s.Name)) > 64:
		return errors.New("名称不能超过 64 个字符")
	}
	if err := ident.Check(s.Key); err != nil {
		return err
	}
	switch s.Kind {
	case Remote:
		if !download.ValidURL(s.URL) {
			return errors.New("请填写 http:// 或 https:// 开头的地址")
		}
		req, _ := s.Download()
		if err := req.Stays(); err != nil {
			return err
		}
		if s.Interval < 0 {
			return errors.New("更新间隔不能是负数")
		}
	case Manual:
		if s.Text == "" {
			return errors.New("至少添加一条规则")
		}
		return s.Local().usable()
	default:
		return errors.New("规则集类型只能是远程或自定义")
	}
	return nil
}

// Local reads a manual list.
func (s Spec) Local() *Set { return ReadLines(strings.Split(s.Text, "\n")) }

// Lines are those of a manual list that are not blank or comments.
func (s Spec) Lines() []string {
	var out []string
	for line := range strings.SplitSeq(s.Text, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

// Download is how a remote list comes; ok is false for one written by hand.
func (s Spec) Download() (req download.Request, ok bool) {
	return download.Request{Kind: download.Rules, URL: s.URL, Outside: s.Outside, Check: s.Check}, s.Kind == Remote
}

// Check fails for a download that is no list of rules.
func (Spec) Check(body []byte) error {
	set, err := Read(body)
	if err != nil {
		return err
	}
	return set.usable()
}

// Same reports whether two specs give devices the same rules: the same
// address, or the same lines comments aside.
func (s Spec) Same(o Spec) bool {
	if s.Kind != o.Kind {
		return false
	}
	if s.Kind == Remote {
		return s.URL == o.URL
	}
	return slices.Equal(s.Lines(), o.Lines())
}

// Change writes a list by hand without some of its rules, and with others at
// its end that it does not have. The rest stays as it is.
func Change(text string, without, with []string) (string, error) {
	gone, has := map[string]bool{}, map[string]bool{}
	for _, line := range without {
		gone[said(line)] = false
	}
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		what := said(line)
		if _, goes := gone[what]; goes {
			gone[what] = true
			continue
		}
		has[what] = true
		out = append(out, line)
	}
	for _, line := range without {
		if !gone[said(line)] {
			return "", fmt.Errorf("规则集中没有“%s”", strings.TrimSpace(line))
		}
	}
	for line := range strings.SplitSeq(rule.InLines(strings.Join(with, "\n")), "\n") {
		if refused := ReadLines([]string{line}).Skipped; len(refused) > 0 {
			return "", fmt.Errorf("无法加入“%s”：%s", strings.TrimSpace(line), refused[0].Reason)
		}
		if what := said(line); !has[what] {
			has[what] = true
			out = append(out, line)
		}
	}
	return cleanText(strings.Join(out, "\n")), nil
}

// said is what a line of a list says: its rule, however that is written there,
// or the line itself.
func said(line string) string {
	if rules := ReadLines([]string{line}).Rules; len(rules) == 1 {
		return rules[0].String()
	}
	return strings.TrimSpace(line)
}
