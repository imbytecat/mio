package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
)

type agentIssue struct {
	Level   string `json:"level"`
	Line    int32  `json:"line,omitempty"`
	Place   string `json:"place,omitempty"`
	Message string `json:"message"`
}

// agentDifference is something a client does not do as the profile says.
type agentDifference struct {
	Kind    string `json:"kind"`
	Place   string `json:"place,omitempty"`
	Message string `json:"message"`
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
	Revision int64        `json:"revision,omitempty"`
	Version  int32        `json:"version,omitempty"`
	Nodes    int          `json:"nodes"`
	Groups   int          `json:"groups"`
	RuleSets int          `json:"rule_sets"`
	Errors   int          `json:"errors"`
	Warnings int          `json:"warnings"`
	Issues   []agentIssue `json:"issues,omitempty"`
	// Differences are given for the format asked about.
	Differences []agentDifference `json:"differences,omitempty"`
}

func inspectReport(ins *v1.Inspection, details bool) agentReport {
	out := agentReport{Nodes: len(ins.Nodes), Groups: len(ins.Groups), RuleSets: len(ins.RuleSets)}
	add := func(level string, d *v1.Diagnostic) {
		if level == "error" {
			out.Errors++
		} else {
			out.Warnings++
		}
		// Diagnostics may quote a portion of the draft.
		if details && len(out.Issues) < 50 {
			out.Issues = append(out.Issues, agentIssue{level, d.Line, placeOf(d.Path), d.Message})
		}
	}
	if e := ins.Error; e != nil {
		add("error", &v1.Diagnostic{Line: e.Line, Message: "YAML 语法错误：" + e.Message})
	}
	for _, d := range ins.Diagnostics {
		if d.Level == v1.Severity_SEVERITY_ERROR {
			add("error", d)
		} else {
			add("warning", d)
		}
	}
	return out
}

type formatArg struct {
	Format string `json:"format,omitempty" jsonschema:"输出格式 ID，例如 sing-box。填写后同时列出这种格式做不到或做法不同的地方"`
}

// report inspects a text, and compiles it for a format if there is one.
func (t agentTools) report(ctx context.Context, key auth.MCPKey, text string, in formatArg) (agentReport, error) {
	if in.Format != "" && key.Access < auth.MCPRead {
		return agentReport{}, errors.New("比较输出格式需要读取配置的权限")
	}
	reply, err := t.config.Inspect(ctx, &v1.InspectRequest{Text: text})
	if err != nil {
		return agentReport{}, err
	}
	report := inspectReport(reply.Inspection, key.Access >= auth.MCPRead)
	if in.Format == "" || reply.Inspection.Error != nil {
		return report, nil
	}
	compiled, err := t.config.Compile(ctx, &v1.CompileRequest{Text: text, Format: in.Format})
	if err != nil {
		return agentReport{}, err
	}
	for _, n := range compiled.Notes {
		kind, _ := enumKey(noteKinds, n.Kind)
		report.Differences = append(report.Differences, agentDifference{kind, placeOf(n.Path), n.Message})
	}
	return report, nil
}

type inspectArg struct {
	selectionArg
	formatArg
}

func (t agentTools) inspect(ctx context.Context, key auth.MCPKey, in inspectArg) (agentReport, error) {
	p, text, err := t.selected(ctx, key, in.selectionArg)
	if err != nil {
		return agentReport{}, err
	}
	report, err := t.report(ctx, key, text, in.formatArg)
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
type validateArg struct {
	candidateArg
	formatArg
}
type revisionArg struct {
	ExpectedRevision int64 `json:"expected_revision" jsonschema:"读取草稿时返回的 revision，发生冲突时请重新读取"`
}
type saveArg struct {
	candidateArg
	revisionArg
}
type editArg struct {
	profileArg
	revisionArg
	Edits []textEdit `json:"edits" jsonschema:"按顺序执行的替换"`
}
type textEdit struct {
	Old string `json:"old_text" jsonschema:"草稿中的原文，需要完全一致并且只出现一次，可以包含多行"`
	New string `json:"new_text" jsonschema:"替换成的内容，留空表示删除"`
}
type publishArg struct {
	profileArg
	ExpectedRevision int64  `json:"expected_revision" jsonschema:"已核对的草稿修订号"`
	Note             string `json:"note,omitempty" jsonschema:"版本说明，不超过 200 个字符"`
}

func (t agentTools) validate(ctx context.Context, key auth.MCPKey, in validateArg) (agentReport, error) {
	p, err := t.profile(ctx, key, in.ProfileID)
	if err != nil {
		return agentReport{}, err
	}
	if strings.TrimSpace(in.YAML) == "" || len(in.YAML) > maxDraftBytes {
		return agentReport{}, errors.New("请提供不超过 8 MB 的完整配置")
	}
	report, err := t.report(ctx, key, in.YAML, in.formatArg)
	report.Revision = p.Info.DraftRev
	return report, err
}

var errRevision = errors.New("草稿版本已变化，请重新读取并核对修改")

func (t agentTools) edit(ctx context.Context, key auth.MCPKey, in editArg) (agentReport, error) {
	p, err := t.profile(ctx, key, in.ProfileID)
	if err != nil {
		return agentReport{}, err
	}
	if p.Info.DraftRev != in.ExpectedRevision {
		return agentReport{}, errRevision
	}
	if len(in.Edits) == 0 {
		return agentReport{}, errors.New("请提供至少一处替换")
	}
	text := p.Draft
	for i, e := range in.Edits {
		switch n := strings.Count(text, e.Old); {
		case e.Old == "" || n == 0:
			return agentReport{}, fmt.Errorf("第 %d 处替换在草稿中找不到原文，未保存", i+1)
		case n > 1:
			return agentReport{}, fmt.Errorf("第 %d 处替换的原文出现了 %d 次，请包含更多上下文，未保存", i+1, n)
		}
		text = strings.Replace(text, e.Old, e.New, 1)
	}
	return t.save(ctx, key, saveArg{candidateArg{in.profileArg, text}, in.revisionArg})
}

func (t agentTools) save(ctx context.Context, key auth.MCPKey, in saveArg) (agentReport, error) {
	report, err := t.validate(ctx, key, validateArg{candidateArg: in.candidateArg})
	if err != nil {
		return agentReport{}, err
	}
	if report.Errors != 0 {
		return agentReport{}, report.refusal("未保存")
	}
	if report.Revision != in.ExpectedRevision {
		return agentReport{}, errRevision
	}
	saved, err := t.profiles.SaveDraft(ctx, &v1.SaveDraftRequest{Id: in.ProfileID, Text: in.YAML, Rev: in.ExpectedRevision})
	if err != nil {
		return agentReport{}, err
	}
	report = inspectReport(saved.Inspection, true)
	report.Revision = saved.Rev
	return report, nil
}

// refusal says what keeps a text from being used, the first errors in full.
func (r agentReport) refusal(outcome string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "配置有 %d 个错误，%s", r.Errors, outcome)
	shown := 0
	for _, issue := range r.Issues {
		if issue.Level != "error" || shown == 10 {
			continue
		}
		shown++
		b.WriteString("\n- ")
		if issue.Line > 0 {
			fmt.Fprintf(&b, "第 %d 行：", issue.Line)
		}
		b.WriteString(issue.Message)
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
			err = inspectReport(&v1.Inspection{Diagnostics: found.Diagnostics}, true).refusal("未发布")
		}
	}
	if err != nil {
		return versionSummary{}, err
	}
	v := reply.Version
	return versionSummary{Number: v.Number, Created: v.Created, Size: v.Size, Note: v.Note}, nil
}
