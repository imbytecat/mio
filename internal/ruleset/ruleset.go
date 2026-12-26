// Package ruleset describes the library of rule sets every profile can use:
// rule lists Mio downloads and lists written by hand. A profile's rules
// match on one through a rule-provider whose url is the set's address,
// mio://rulesets/<id>; Mio builds the rules in when compiling, written for
// the client whatever format the list came in, so devices never see the
// address.
package ruleset

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/download"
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

// Spec is everything about a set but its identity.
type Spec struct {
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
	// Note says what the set is for.
	Note string `json:"note,omitempty"`
	// A remote list, downloaded every Interval seconds (0 means daily).
	URL      string `json:"url,omitempty"`
	Interval int    `json:"interval,omitempty"`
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

// Validate reports the first problem of a cleaned spec.
func (s Spec) Validate() error {
	switch {
	case s.Name == "":
		return errors.New("请填写名称")
	case len([]rune(s.Name)) > 64:
		return errors.New("名称不能超过 64 个字符")
	case strings.Contains(s.Name, ","):
		// Rules name the set between commas.
		return errors.New("名称不能包含英文逗号")
	}
	switch s.Kind {
	case Remote:
		if !download.ValidURL(s.URL) {
			return errors.New("请输入有效的 HTTP 或 HTTPS 地址")
		}
		if s.Interval < 0 {
			return errors.New("更新间隔不能是负数")
		}
	case Manual:
		if s.Text == "" {
			return errors.New("至少写一条规则")
		}
		return s.Local().usable()
	default:
		return errors.New("规则集只能下载或手写")
	}
	return nil
}

// Local reads a manual list.
func (s Spec) Local() *Set { return ReadLines(strings.Split(s.Text, "\n")) }

// Download is how a remote list comes; ok is false for one written by hand.
func (s Spec) Download() (req download.Request, ok bool) {
	return download.Request{Kind: download.Rules, URL: s.URL, Check: s.Check}, s.Kind == Remote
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
	return slices.Equal(lines(s.Text), lines(o.Text))
}

// lines are those of a list that are not blank or comments.
func lines(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}
