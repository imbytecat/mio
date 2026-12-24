// Package ruleset describes the library of rule sets every profile can use:
// rule lists Mio downloads and lists written by hand. A profile's rules
// match on one through a rule-provider whose url is the set's address,
// mio://rulesets/<id>; Mio builds the rules in when compiling, written for
// Mihomo whatever format the list came in, so devices never see the address.
package ruleset

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/rule"
	"github.com/imbytecat/mio/internal/upstream"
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

// Behaviors are what Mihomo matches a set as: domains, IP ranges or rules
// of any type, fastest first.
var Behaviors = []string{"domain", "ipcidr", "classical"}

// Spec is everything about a set but its identity.
type Spec struct {
	Name     string `json:"name"`
	Kind     Kind   `json:"kind"`
	Behavior string `json:"behavior"`
	// Note says what the set is for.
	Note string `json:"note,omitempty"`
	// A remote list, downloaded every Interval seconds (0 means daily).
	URL      string `json:"url,omitempty"`
	Interval int    `json:"interval,omitempty"`
	// Text is a manual list as written, one rule per line. Lines starting
	// with # are comments.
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
		s.Text = cleanText(s.Text)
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

// Validate reports the first problem of a cleaned spec. Whether a manual
// list has rules for its behavior is for whoever reads lists to say.
func (s Spec) Validate() error {
	switch {
	case s.Name == "":
		return errors.New("请填写名称")
	case len([]rune(s.Name)) > 64:
		return errors.New("名称不能超过 64 个字符")
	case strings.Contains(s.Name, ","):
		// Rules name the set between commas.
		return errors.New("名称不能包含英文逗号")
	case !slices.Contains(Behaviors, s.Behavior):
		return errors.New("内容类型只能是域名、IP 段或完整规则")
	}
	switch s.Kind {
	case Remote:
		u, err := url.Parse(s.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("请输入有效的 HTTP 或 HTTPS 地址")
		}
		if s.Interval < 0 {
			return errors.New("更新间隔不能是负数")
		}
	case Manual:
		if s.Text == "" {
			return errors.New("至少写一条规则")
		}
	default:
		return errors.New("规则集只能下载或手写")
	}
	return nil
}

// Lines are the lines of a manual list.
func (s Spec) Lines() []string { return strings.Split(s.Text, "\n") }

// Request is the download of a remote list.
func (s Spec) Request() upstream.Request {
	return upstream.Request{Kind: upstream.KindRule, URL: s.URL, Check: check}
}

// check fails for a download that is no list of rules.
func check(body []byte) error {
	list, err := rule.Parse(body)
	if err != nil || len(list.Rules) > 0 {
		return err
	}
	return errors.New("没有可以识别的规则：" + list.Skipped[0].Reason)
}

// Same reports whether two specs give devices the same rules: the same
// address, or the same lines comments aside, read as the same behavior.
func (s Spec) Same(o Spec) bool {
	if s.Kind != o.Kind || s.Behavior != o.Behavior {
		return false
	}
	if s.Kind == Remote {
		return s.URL == o.URL
	}
	return slices.Equal(rules(s.Text), rules(o.Text))
}

// rules are the lines of a list that are not blank or comments.
func rules(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}
