package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
)

type agentIssue struct {
	Level   string `json:"level"`
	Line    int32  `json:"line,omitempty"`
	Message string `json:"message"`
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
}

func inspectReport(ins *v1.Inspection, details bool) agentReport {
	out := agentReport{Nodes: len(ins.Nodes), Groups: len(ins.Groups), RuleSets: len(ins.RuleSets)}
	add := func(level string, line int32, message string) {
		if level == "error" {
			out.Errors++
		} else {
			out.Warnings++
		}
		// Diagnostics may quote a portion of the draft.
		if details && len(out.Issues) < 50 {
			out.Issues = append(out.Issues, agentIssue{level, line, message})
		}
	}
	if ins.Error != "" {
		add("error", 0, ins.Error)
	}
	for _, d := range ins.Diagnostics {
		if d.Level == v1.Severity_SEVERITY_ERROR {
			add("error", d.Line, d.Message)
		} else {
			add("warning", d.Line, d.Message)
		}
	}
	return out
}

func (t agentTools) inspect(ctx context.Context, key auth.MCPKey, in selectionArg) (agentReport, error) {
	p, text, err := t.selected(ctx, key, in)
	if err != nil {
		return agentReport{}, err
	}
	reply, err := t.config.Inspect(ctx, &v1.InspectRequest{Text: text})
	if err != nil {
		return agentReport{}, err
	}
	report := inspectReport(reply.Inspection, key.Access >= auth.MCPRead)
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
type saveArg struct {
	candidateArg
	ExpectedRevision int64 `json:"expected_revision" jsonschema:"读取草稿时返回的 revision，发生冲突时请重新读取"`
}
type publishArg struct {
	profileArg
	ExpectedRevision int64  `json:"expected_revision" jsonschema:"已核对的草稿修订号"`
	Note             string `json:"note,omitempty" jsonschema:"版本说明，不超过 200 个字符"`
}

func (t agentTools) validate(ctx context.Context, key auth.MCPKey, in candidateArg) (agentReport, error) {
	p, err := t.profile(ctx, key, in.ProfileID)
	if err != nil {
		return agentReport{}, err
	}
	if strings.TrimSpace(in.YAML) == "" || len(in.YAML) > maxDraftBytes {
		return agentReport{}, errors.New("请提供不超过 8 MB 的完整配置")
	}
	reply, err := t.config.Inspect(ctx, &v1.InspectRequest{Text: in.YAML})
	if err != nil {
		return agentReport{}, err
	}
	report := inspectReport(reply.Inspection, true)
	report.Revision = p.Info.DraftRev
	return report, nil
}

func (t agentTools) save(ctx context.Context, key auth.MCPKey, in saveArg) (agentReport, error) {
	report, err := t.validate(ctx, key, in.candidateArg)
	if err != nil {
		return agentReport{}, err
	}
	if report.Errors != 0 {
		return agentReport{}, fmt.Errorf("配置有 %d 个错误，未保存。请先调用 mio_validate_draft", report.Errors)
	}
	if report.Revision != in.ExpectedRevision {
		return agentReport{}, errors.New("草稿版本已变化，请重新读取并核对修改")
	}
	saved, err := t.profiles.SaveDraft(ctx, &v1.SaveDraftRequest{Id: in.ProfileID, Text: in.YAML, Rev: in.ExpectedRevision})
	if err != nil {
		return agentReport{}, err
	}
	report = inspectReport(saved.Inspection, true)
	report.Revision = saved.Rev
	return report, nil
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
	if err != nil {
		return versionSummary{}, err
	}
	v := reply.Version
	return versionSummary{Number: v.Number, Created: v.Created, Size: v.Size, Note: v.Note}, nil
}
