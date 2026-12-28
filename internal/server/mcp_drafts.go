package server

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/profile"
)

type agentIssue struct {
	Level   string `json:"level"`
	Line    int32  `json:"line,omitempty"`
	Place   string `json:"place,omitempty"`
	Message string `json:"message"`
	// Fix is "tidy" for what tidyArg puts right.
	Fix string `json:"fix,omitempty"`

	code string
}

// placeOf writes a path as "rules[3].rules[0]".
func placeOf(path []*v1.PathSegment) string {
	var b strings.Builder
	for i, part := range path {
		switch part := part.Segment.(type) {
		case *v1.PathSegment_Index:
			fmt.Fprintf(&b, "[%d]", part.Index)
		case *v1.PathSegment_Key:
			if i > 0 {
				b.WriteByte('.')
			}
			b.WriteString(part.Key)
		}
	}
	return b.String()
}

type agentReport struct {
	Revision int64 `json:"revision,omitempty"`
	Version  int32 `json:"version,omitempty"`
	Nodes    int   `json:"nodes"`
	Groups   int   `json:"groups"`
	RuleSets int   `json:"rule_sets"`
	Errors   int   `json:"errors"`
	Warnings int   `json:"warnings"`
	// Issues are the errors, then the warnings, as far as there is room.
	Issues []agentIssue `json:"issues,omitempty"`
	Tidied *agentTidied `json:"tidied,omitempty"`

	// errors are all there are.
	errors []agentIssue
	// unreadable says that there is no config in the text.
	unreadable bool
}

// agentTidied names what moved out of a text before it was saved, and what
// there is no place for.
type agentTidied struct {
	Sources  []string `json:"sources,omitempty"`
	RuleSets []string `json:"rule_sets,omitempty"`
	Removed  []string `json:"removed,omitempty"`
}

// maxIssues is how many issues a report lists.
const maxIssues = 50

// reportOf sums up what was found in a text. Only those who may read it get
// more than numbers, as the rest quotes it.
func reportOf(ins *v1.Inspection, details bool) agentReport {
	out := agentReport{Nodes: len(ins.Nodes), Groups: len(ins.Groups), RuleSets: len(ins.RuleSets)}
	var warnings []agentIssue
	if e := ins.Error; e != nil {
		out.unreadable = true
		out.errors = append(out.errors, agentIssue{Level: "error", Line: e.Line, Message: "YAML 语法错误：" + e.Message})
	}
	for _, d := range ins.Diagnostics {
		issue := agentIssue{Level: "warning", Line: d.Line, Place: placeOf(d.Path), Message: d.Message, code: d.Code}
		if d.Fix == profile.FixAdopt {
			issue.Fix = fixTidy
		}
		if d.Level == v1.Severity_SEVERITY_ERROR {
			issue.Level = "error"
			out.errors = append(out.errors, issue)
		} else {
			warnings = append(warnings, issue)
		}
	}
	out.Errors, out.Warnings = len(out.errors), len(warnings)
	if !details {
		return out
	}
	out.Issues = append(slices.Clone(out.errors), warnings...)
	out.Issues = out.Issues[:min(len(out.Issues), maxIssues)]
	return out
}

// report inspects a text as publishing does.
func (t agentTools) report(ctx context.Context, key auth.MCPKey, text string) (agentReport, error) {
	reply, err := t.config.Inspect(ctx, &v1.InspectRequest{Text: text, Wait: true})
	if err != nil {
		return agentReport{}, err
	}
	return reportOf(reply.Inspection, key.Access.Allows(auth.MCPRead)), nil
}

func (t agentTools) inspect(ctx context.Context, key auth.MCPKey, in selectionArg) (agentReport, error) {
	p, text, err := t.selected(ctx, key, in)
	if err != nil {
		return agentReport{}, err
	}
	report, err := t.report(ctx, key, text)
	if err != nil {
		return agentReport{}, err
	}
	if in.Published {
		report.Version = p.Info.Published.Number
	} else {
		report.Revision = p.Info.DraftRev
	}
	return report, nil
}

type candidateArg struct {
	profileArg
	YAML string `json:"yaml" jsonschema:"候选配置的完整 YAML 正文"`
}
type revisionArg struct {
	ExpectedRevision int64 `json:"expected_revision" jsonschema:"读取草稿时返回的 revision，发生冲突时请重新读取"`
}
type tidyArg struct {
	Tidy bool `json:"tidy,omitempty" jsonschema:"保存前整理：直接写在正文里的节点（也可以是分享链接）、订阅地址和规则集移到节点库和规则库，并改为引用。整理会改写正文，继续编辑前请重新读取"`
}
type saveArg struct {
	candidateArg
	revisionArg
	tidyArg
}
type editArg struct {
	profileArg
	revisionArg
	tidyArg
	Edits []textEdit `json:"edits,omitempty" jsonschema:"按顺序执行的替换，一次最多 100 处。只整理草稿时可以省略"`
}
type textEdit struct {
	Old string `json:"old_text" jsonschema:"草稿中的原文，需要完全一致，可以包含多行。没有设置 replace_all 时只能出现一次"`
	New string `json:"new_text" jsonschema:"替换成的内容，留空表示删除"`
	All bool   `json:"replace_all,omitempty" jsonschema:"设为 true 时替换草稿中所有相同的原文，适合重命名"`
}
type publishArg struct {
	profileArg
	ExpectedRevision int64  `json:"expected_revision" jsonschema:"已核对的草稿修订号"`
	Note             string `json:"note,omitempty" jsonschema:"版本说明，不超过 200 个字符"`
}

// checkSize refuses a text that is no config, or too long for one.
func checkSize(text string) error {
	if strings.TrimSpace(text) == "" || len(text) > maxDraftBytes {
		return errors.New("请提供不超过 8 MB 的完整配置")
	}
	return nil
}

func (t agentTools) validate(ctx context.Context, key auth.MCPKey, in candidateArg) (agentReport, error) {
	p, err := t.profile(ctx, key, in.ProfileID)
	if err != nil {
		return agentReport{}, err
	}
	if err := checkSize(in.YAML); err != nil {
		return agentReport{}, err
	}
	report, err := t.report(ctx, key, in.YAML)
	report.Revision = p.Info.DraftRev
	return report, err
}

var errRevision = errors.New("草稿已变化，请重新读取后再修改")

// maxEdits is how many replacements an agent can make at once. Each searches
// the whole draft.
const maxEdits = 100

func (t agentTools) edit(ctx context.Context, key auth.MCPKey, in editArg) (agentReport, error) {
	p, err := t.editable(ctx, key, in.profileArg, in.revisionArg)
	if err != nil {
		return agentReport{}, err
	}
	if n := len(in.Edits); n == 0 && !in.Tidy || n > maxEdits {
		return agentReport{}, fmt.Errorf("请提供 1 到 %d 处替换", maxEdits)
	}
	text := p.Draft
	for i, e := range in.Edits {
		n := strings.Count(text, e.Old)
		switch {
		case e.Old == "" || n == 0:
			return agentReport{}, fmt.Errorf("第 %d 处替换在草稿中找不到原文，未保存", i+1)
		case n > 1 && !e.All:
			return agentReport{}, fmt.Errorf("第 %d 处替换的原文出现了 %d 次，请包含更多上下文，或将 replace_all 设为 true 全部替换，未保存", i+1, n)
		case len(text)+n*(len(e.New)-len(e.Old)) > maxDraftBytes:
			return agentReport{}, fmt.Errorf("第 %d 处替换后配置超过 8 MB，未保存", i+1)
		}
		text = strings.ReplaceAll(text, e.Old, e.New)
	}
	return t.replace(ctx, key, p, text, in.Tidy)
}

func (t agentTools) save(ctx context.Context, key auth.MCPKey, in saveArg) (agentReport, error) {
	p, err := t.editable(ctx, key, in.profileArg, in.revisionArg)
	if err != nil {
		return agentReport{}, err
	}
	if err := checkSize(in.YAML); err != nil {
		return agentReport{}, err
	}
	return t.replace(ctx, key, p, in.YAML, in.Tidy)
}

// editable returns a profile whose draft is still the one an agent has seen.
func (t agentTools) editable(ctx context.Context, key auth.MCPKey, in profileArg, seen revisionArg) (*v1.Profile, error) {
	p, err := t.profile(ctx, key, in.ProfileID)
	if err == nil && p.Info.DraftRev != seen.ExpectedRevision {
		return nil, errRevision
	}
	return p, err
}

// replace saves another draft, unless that has errors the one before does not
// have. So an agent can put a broken one right step by step. What the draft
// has out of its place moves there first when asked to.
func (t agentTools) replace(ctx context.Context, key auth.MCPKey, p *v1.Profile, text string, tidy bool) (agentReport, error) {
	report, faults, err := t.faults(ctx, key, p, text)
	if err != nil {
		return agentReport{}, err
	}
	if !tidy || report.unreadable {
		return t.keep(ctx, p, text, report, faults)
	}
	faults = slices.DeleteFunc(faults, func(issue agentIssue) bool { return issue.Fix == fixTidy })
	if len(faults) > 0 {
		return agentReport{}, refusal(faults, "未保存")
	}
	moved, takeBack, err := t.adopt(text, p.Info.Name)
	if err != nil {
		return agentReport{}, err
	}
	// Which nodes a subscription has is only known now.
	report, faults, err = t.faults(ctx, key, p, moved.Text)
	if err == nil {
		report, err = t.keep(ctx, p, moved.Text, report, faults)
	}
	if err != nil {
		takeBack()
		return agentReport{}, err
	}
	if moved.Text != text {
		report.Tidied = &agentTidied{slices.Concat(moved.Sources.Created, moved.Sources.Reused),
			slices.Concat(moved.RuleSets.Created, moved.RuleSets.Reused), moved.Removed}
	}
	return report, nil
}

// keep saves a text as the draft of a profile, unless there are faults in it.
func (t agentTools) keep(ctx context.Context, p *v1.Profile, text string, report agentReport, faults []agentIssue) (agentReport, error) {
	if len(faults) > 0 {
		return agentReport{}, refusal(faults, "未保存")
	}
	saved, err := t.profiles.SaveDraft(ctx, &v1.SaveDraftRequest{Id: p.Info.Id, Text: text, Rev: p.Info.DraftRev})
	if err != nil {
		return agentReport{}, err
	}
	report.Revision = saved.Rev
	return report, nil
}

// faults inspects a text to take the place of a draft, and names the errors
// that keep it from that.
func (t agentTools) faults(ctx context.Context, key auth.MCPKey, p *v1.Profile, text string) (agentReport, []agentIssue, error) {
	report, err := t.report(ctx, key, text)
	if err != nil || report.unreadable || len(report.errors) == 0 {
		return report, report.errors, err
	}
	before, err := t.report(ctx, key, p.Draft)
	return report, added(before.errors, report.errors), err
}

// added are the errors in after that are not in before, wherever in a list
// they are and whatever lines and numbers they give. What Mio cannot download
// now is no fault of the text.
func added(before, after []agentIssue) []agentIssue {
	type fault struct{ place, message string }
	of := func(i agentIssue) fault {
		return fault{listIndex.ReplaceAllString(i.Place, "[]"), counted.ReplaceAllString(i.Message, "")}
	}
	known := map[fault]int{}
	for _, issue := range before {
		known[of(issue)]++
	}
	return slices.DeleteFunc(slices.Clone(after), func(issue agentIssue) bool {
		known[of(issue)]--
		return issue.code == profile.Unavailable || known[of(issue)] >= 0
	})
}

var (
	listIndex = regexp.MustCompile(`\[\d+\]`)
	counted   = regexp.MustCompile(`第 \d+ 行|\d+ 个`)
)

// fixTidy marks what tidying puts right.
const fixTidy = "tidy"

// refusal says what keeps a text from being used, the first errors in full.
func refusal(list []agentIssue, outcome string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "配置有 %d 个错误，%s", len(list), outcome)
	for _, issue := range list[:min(len(list), 10)] {
		b.WriteString("\n- ")
		if issue.Line > 0 {
			fmt.Fprintf(&b, "第 %d 行：", issue.Line)
		}
		b.WriteString(issue.Message)
	}
	if slices.ContainsFunc(list, func(issue agentIssue) bool { return issue.Fix == fixTidy }) {
		b.WriteString("\n直接写在配置里的节点和规则集可以自动移到节点库和规则库：保存或编辑草稿时将 tidy 设为 true")
	}
	return errors.New(b.String())
}

func (t agentTools) publish(ctx context.Context, key auth.MCPKey, in publishArg) (versionSummary, error) {
	p, err := t.profile(ctx, key, in.ProfileID)
	if err != nil {
		return versionSummary{}, err
	}
	if !p.Info.Dirty {
		return versionSummary{}, errors.New("草稿没有未发布的修改")
	}
	reply, err := t.profiles.Publish(ctx, &v1.PublishRequest{Id: in.ProfileID, Rev: in.ExpectedRevision, Note: in.Note})
	if failure, ok := errors.AsType[*connect.Error](err); ok && len(failure.Details()) == 1 {
		detail, _ := connectproto.UnmarshalErrorDetail(failure.Details()[0])
		if found, ok := detail.(*v1.PublishDiagnostics); ok {
			err = refusal(reportOf(&v1.Inspection{Diagnostics: found.Diagnostics}, true).errors, "未发布")
		}
	}
	if err != nil {
		return versionSummary{}, err
	}
	v := reply.Version
	return versionSummary{Number: v.Number, Created: v.Created, Size: v.Size, Note: v.Note}, nil
}
