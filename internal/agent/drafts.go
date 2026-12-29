package agent

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect/v2"
	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/docs"
	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

func (t *tools) guide(context.Context, auth.MCPKey, struct{}) ([]string, error) {
	return []string{docs.Config}, nil
}

type getConfigArg struct {
	textArg
	Search string `json:"search,omitempty" jsonschema:"只返回含有这段文字的行和它们的行号，不区分大小写"`
	Offset int    `json:"offset,omitempty" jsonschema:"从第几行开始，默认从第 1 行"`
	Limit  int    `json:"limit,omitempty" jsonschema:"最多返回多少行，默认 500，最多 2000"`
}

// excerpt says what part of a config comes with it.
type excerpt struct {
	edition
	// Lines is how many the config has, From and To which of them are here.
	Lines int `json:"lines"`
	From  int `json:"from,omitempty"`
	To    int `json:"to,omitempty"`
	// Matches is how many lines a search finds, Shown how many of them are
	// here.
	Matches *int `json:"matches,omitempty"`
	Shown   int  `json:"shown,omitempty"`
	// Sections are the lines on which the parts of the config begin, unless
	// all of it is here.
	Sections map[string]int `json:"sections,omitempty"`
	// Summary says what is in one for others, and Checks what to look at before
	// they get it.
	Summary []string `json:"summary,omitempty"`
	Checks  []string `json:"checks,omitempty"`
}

const (
	usualLines = 500
	maxLines   = 2000
	// maxExcerpt is how many bytes of a config come at a time, as lines can be
	// long. Agents have room for about as much.
	maxExcerpt = 64 << 10
)

func (t *tools) getConfig(ctx context.Context, key auth.MCPKey, in getConfigArg) ([]string, error) {
	of, err := t.edition(ctx, key, in.textArg)
	if err != nil {
		return nil, err
	}
	return in.from(excerpt{edition: of})
}

// getShareable reads a config as it can go to others.
func (t *tools) getShareable(ctx context.Context, key auth.MCPKey, in getConfigArg) ([]string, error) {
	of, err := t.edition(ctx, key, in.textArg)
	if err != nil {
		return nil, err
	}
	reply, err := t.config.Share(ctx, &v1.ShareRequest{Text: of.text})
	if err != nil {
		return nil, err
	}
	of.text = reply.Text
	return in.from(excerpt{edition: of, Summary: reply.Summary, Checks: reply.Checks})
}

// getFile reads the file that devices get for a config, or would get.
func (t *tools) getFile(ctx context.Context, key auth.MCPKey, in getConfigArg) ([]string, error) {
	of, err := t.edition(ctx, key, in.textArg)
	if err != nil {
		return nil, err
	}
	reply, err := t.config.Compile(ctx, &v1.CompileRequest{Text: of.text})
	if err != nil {
		return nil, err
	}
	of.text = reply.Text
	return in.from(excerpt{edition: of})
}

// from is the part of a text that someone wants to read.
func (in getConfigArg) from(head excerpt) ([]string, error) {
	limit, err := limited(in.Limit, usualLines, maxLines)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSuffix(head.text, "\n"), "\n")
	head.Lines = len(lines)
	var out strings.Builder
	if query := strings.ToLower(in.Search); query != "" {
		matches := 0
		for i, line := range lines {
			if !strings.Contains(strings.ToLower(line), query) {
				continue
			}
			if matches++; i+1 >= in.Offset && head.Shown < limit && out.Len() < maxExcerpt {
				head.Shown++
				fmt.Fprintf(&out, "%d: %s\n", i+1, line)
			}
		}
		head.Matches = &matches
		return []string{plain(head), out.String()}, nil
	}
	head.From = max(in.Offset, 1)
	if head.From > len(lines) {
		return nil, fmt.Errorf("配置只有 %d 行", len(lines))
	}
	for _, line := range lines[head.From-1 : min(len(lines), head.From-1+limit)] {
		if out.Len() > 0 && out.Len()+len(line) > maxExcerpt {
			break
		}
		out.WriteString(line + "\n")
		head.To = max(head.To, head.From-1) + 1
	}
	if head.From > 1 || head.To < len(lines) {
		head.Sections = sections(head.text)
	}
	return []string{plain(head), out.String()}, nil
}

// sections are the lines on which the parts of a config begin.
func sections(text string) map[string]int {
	var doc yaml.Node
	if yaml.Unmarshal([]byte(text), &doc) != nil || len(doc.Content) == 0 {
		return nil
	}
	out := map[string]int{}
	for key := range tree.Pairs(doc.Content[0]) {
		out[key.Value] = key.Line
	}
	return out
}

// limited is how many items to give when someone wants some number of them.
func limited(want, usual, most int) (int, error) {
	if want < 0 || want > most {
		return 0, fmt.Errorf("limit 应为 1 到 %d", most)
	}
	if want == 0 {
		return usual, nil
	}
	return want, nil
}

type revisionArg struct {
	Revision int64 `json:"revision" jsonschema:"你看到的草稿的 revision，由 mio_get_config 等返回。草稿后来又被修改时不会执行"`
}

// current refuses to go on from a draft that is not the latest.
func (in revisionArg) current(p *v1.ProfileInfo) error {
	if p.DraftRev != in.Revision {
		return changed(p.DraftRev)
	}
	return nil
}

func changed(now int64) error {
	return fmt.Errorf("草稿已被修改，现在的 revision 是 %d，请重新读取后再继续", now)
}

type draftArg struct {
	Tidy   bool `json:"tidy,omitempty" jsonschema:"设为 true 时，写在草稿里的订阅、节点（也可以是分享链接）和规则集会移到节点库和规则库，草稿改为引用它们，proxies 中的节点归入一个以配置命名的新来源。来源和规则集的键名含有中文等字符时，会改为它们的 ID。正文会因此改变，继续修改前请重新读取"`
	DryRun bool `json:"dry_run,omitempty" jsonschema:"设为 true 时只检查，不保存，草稿、节点库和规则库都不变"`
}

type editArg struct {
	profileArg
	revisionArg
	Edits []textEdit `json:"edits,omitempty" jsonschema:"按顺序进行的替换，一次最多 100 处。只整理草稿时可以省略"`
	draftArg
}

type textEdit struct {
	Old string `json:"old_text" jsonschema:"草稿中的原文，需要完全一致，可以有多行。没有设置 replace_all 时只能出现一次"`
	New string `json:"new_text" jsonschema:"替换成的内容，留空表示删除"`
	All bool   `json:"replace_all,omitempty" jsonschema:"设为 true 时替换所有相同的原文，适合重命名"`
}

type saveArg struct {
	profileArg
	revisionArg
	YAML    string `json:"yaml,omitempty" jsonschema:"完整的 YAML"`
	Version int32  `json:"version,omitempty" jsonschema:"要恢复的版本号，代替 yaml"`
	draftArg
}

// change is what came of changing a draft.
type change struct {
	report
	Saved bool `json:"saved"`
	// Tidied is what moved to the library, and what there was no place for.
	Tidied *tidied `json:"tidied,omitempty"`
}

type tidied struct {
	Sources  []movedEntry `json:"sources,omitempty"`
	RuleSets []movedEntry `json:"rule_sets,omitempty"`
	Removed  []string     `json:"removed,omitempty"`
	// Keys are those that could be no IDs.
	Keys []changedKey `json:"changed_keys,omitempty"`
}

type changedKey struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// movedEntry is what something in a draft became.
type movedEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Ref is missing for what a dry run would add.
	Ref string `json:"ref,omitempty"`
	// New is false for one that the library had before.
	New bool `json:"new"`
}

// tidiedOf says what moved. Nothing did in a text that is still the same.
func tidiedOf(text string, moved *v1.AdoptResponse) *tidied {
	if moved == nil || moved.Text == text {
		return nil
	}
	list := func(m *v1.Moved, ref func(string) string) (out []movedEntry) {
		for _, e := range m.Created {
			added := movedEntry{ID: e.Key, Name: e.Name, New: true}
			if e.Id != "" {
				added.Ref = ref(e.Id)
			}
			out = append(out, added)
		}
		for _, e := range m.Reused {
			out = append(out, movedEntry{ID: e.Key, Name: e.Name, Ref: ref(e.Id)})
		}
		return out
	}
	return &tidied{list(moved.Sources, source.Ref), list(moved.RuleSets, ruleset.Ref), moved.Removed,
		mapSlice(moved.Rekeyed, func(r *v1.AdoptResponse_Rekeyed) changedKey { return changedKey{r.From, r.To} })}
}

const (
	maxDraft = 8 << 20
	// maxEdits is how many replacements an agent can make at once. Each searches
	// the whole draft.
	maxEdits = 100
)

func (t *tools) editDraft(ctx context.Context, key auth.MCPKey, in editArg) (change, error) {
	p, err := t.draft(ctx, key, in.profileArg, in.revisionArg)
	if err != nil {
		return change{}, err
	}
	if n := len(in.Edits); n == 0 && !in.Tidy || n > maxEdits {
		return change{}, fmt.Errorf("请提供 1 到 %d 处替换", maxEdits)
	}
	text := p.Draft
	for i, e := range in.Edits {
		n := strings.Count(text, e.Old)
		switch {
		case e.Old == "" || n == 0:
			return change{}, fmt.Errorf("第 %d 处替换在草稿中找不到原文，未保存", i+1)
		case n > 1 && !e.All:
			return change{}, fmt.Errorf("第 %d 处替换的原文出现了 %d 次（%s），请包含更多上下文，或将 replace_all 设为 true 全部替换，未保存", i+1, n, linesOf(text, e.Old))
		case len(text)+n*(len(e.New)-len(e.Old)) > maxDraft:
			return change{}, fmt.Errorf("第 %d 处替换后配置超过 8 MB，未保存", i+1)
		}
		text = strings.ReplaceAll(text, e.Old, e.New)
	}
	return t.replace(ctx, p, text, in.draftArg)
}

// linesOf says where in a text something is, the first few times.
func linesOf(text, part string) string {
	const most = 5
	var lines []string
	line, rest := 1, text
	for len(lines) <= most {
		i := strings.Index(rest, part)
		if i < 0 {
			break
		}
		line += strings.Count(rest[:i], "\n")
		lines = append(lines, strconv.Itoa(line))
		line += strings.Count(part, "\n")
		rest = rest[i+len(part):]
	}
	if len(lines) > most {
		return "第 " + strings.Join(lines[:most], "、") + " 行等"
	}
	return "第 " + strings.Join(lines, "、") + " 行"
}

func (t *tools) saveDraft(ctx context.Context, key auth.MCPKey, in saveArg) (change, error) {
	p, err := t.draft(ctx, key, in.profileArg, in.revisionArg)
	if err != nil {
		return change{}, err
	}
	switch {
	case (in.YAML == "") == (in.Version == 0):
		return change{}, errors.New("请在 yaml 和 version 中填写一项")
	case len(in.YAML) > maxDraft:
		return change{}, errors.New("配置不能超过 8 MB")
	case in.YAML != "":
		return t.replace(ctx, p, in.YAML, in.draftArg)
	}
	// Going back is up to the user, whatever has become of its sources since.
	old, err := t.edition(ctx, key, textArg{in.profileArg, in.Version})
	if err != nil {
		return change{}, err
	}
	if in.DryRun {
		return t.try(ctx, p, old.text, in.Tidy)
	}
	found, err := t.look(ctx, p, old.text, in.Tidy)
	if err != nil {
		return change{}, err
	}
	return t.keep(ctx, p, old.text, found, in.Tidy)
}

// draft returns a profile whose draft is still the one that an agent has seen.
func (t *tools) draft(ctx context.Context, key auth.MCPKey, in profileArg, seen revisionArg) (*v1.Profile, error) {
	p, err := t.profile(ctx, key, in)
	if err != nil {
		return nil, err
	}
	return p, seen.current(p.Info)
}

// look inspects a text that is to become the draft of a profile.
func (t *tools) look(ctx context.Context, p *v1.Profile, text string, tidy bool) (report, error) {
	found, err := t.report(ctx, edition{Profile: p.Info.Name, Revision: p.Info.DraftRev, text: text}, tidy)
	found.Members = nil
	return found, err
}

// replace saves another draft, unless that has errors the one before does not
// have. So an agent can put a broken one right step by step. What the draft
// has out of its place moves there when asked to.
func (t *tools) replace(ctx context.Context, p *v1.Profile, text string, how draftArg) (change, error) {
	if how.DryRun {
		return t.try(ctx, p, text, how.Tidy)
	}
	found, faults, err := t.faults(ctx, p, text, false)
	if err == nil && how.Tidy && !found.unreadable {
		// Whatever else is wrong comes first: an agent knows the lines of its
		// own text.
		if faults = slices.DeleteFunc(faults, func(i issue) bool { return i.tidies }); len(faults) == 0 {
			// Which nodes a subscription has is only known now.
			found, faults, err = t.faults(ctx, p, text, true)
			found.unplace(faults)
		}
	}
	if err != nil {
		return change{}, err
	}
	if len(faults) > 0 {
		return change{}, refusal(faults, "未保存")
	}
	return t.keep(ctx, p, text, found, how.Tidy)
}

// try tells what would become of a text.
func (t *tools) try(ctx context.Context, p *v1.Profile, text string, tidy bool) (change, error) {
	found, err := t.look(ctx, p, text, tidy)
	found.unplace(found.Issues)
	return change{report: found, Tidied: found.tidied}, err
}

// unplace leaves out the lines of issues when they are those of a tidied text,
// which nobody gets to see before it is saved.
func (r *report) unplace(list []issue) {
	for i := range list {
		if r.tidied != nil {
			list[i].Line = 0
		}
	}
}

// keep saves a text as the draft of a profile.
func (t *tools) keep(ctx context.Context, p *v1.Profile, text string, found report, tidy bool) (change, error) {
	saved, err := t.profiles.SaveDraft(ctx, &v1.SaveDraftRequest{Id: p.Info.Id, Text: text, Rev: p.Info.DraftRev, Adopt: tidy})
	if connect.CodeOf(err) == connect.CodeAborted {
		if now, err := t.profiles.GetProfile(ctx, &v1.GetProfileRequest{Id: p.Info.Id}); err == nil {
			return change{}, changed(now.Profile.Info.DraftRev)
		}
	}
	if err != nil {
		return change{}, err
	}
	found.Revision = saved.Rev
	return change{report: found, Saved: true, Tidied: tidiedOf(text, saved.Adopted)}, nil
}

// faults inspects a text to take the place of a draft, and names the errors
// that keep it from that.
func (t *tools) faults(ctx context.Context, p *v1.Profile, text string, tidy bool) (report, []issue, error) {
	found, err := t.look(ctx, p, text, tidy)
	if err != nil || found.unreadable || len(found.errors) == 0 {
		return found, found.errors, err
	}
	before, err := t.look(ctx, p, p.Draft, false)
	return found, added(before.errors, found.errors), err
}

// added are the errors in after that are not in before, wherever in a list
// they are and whatever lines and numbers they give. What Mio cannot download
// now, or is switched off, is no fault of the text.
func added(before, after []issue) []issue {
	type fault struct{ place, message string }
	of := func(i issue) fault {
		return fault{listIndex.ReplaceAllString(i.Place, "[]"), counted.ReplaceAllString(i.Message, "")}
	}
	known := map[fault]int{}
	for _, i := range before {
		known[of(i)]++
	}
	return slices.DeleteFunc(slices.Clone(after), func(i issue) bool {
		known[of(i)]--
		return i.code == profile.Unavailable || i.code == profile.SwitchedOff || known[of(i)] >= 0
	})
}

var (
	listIndex = regexp.MustCompile(`\[\d+\]`)
	counted   = regexp.MustCompile(`第 \d+ 行|\d+ 个`)
)

// refusal says what keeps a text from being used, the first errors in full.
func refusal(list []issue, outcome string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "配置有 %d 个错误，%s", len(list), outcome)
	for _, i := range list[:min(len(list), 10)] {
		b.WriteString("\n- ")
		if i.Line > 0 {
			fmt.Fprintf(&b, "第 %d 行：", i.Line)
		}
		b.WriteString(i.Message)
	}
	if slices.ContainsFunc(list, func(i issue) bool { return i.tidies }) {
		b.WriteString("\n写在配置里的节点和规则集可以自动移到节点库和规则库：" + fixTidy)
	}
	return errors.New(b.String())
}
