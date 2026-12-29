package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/source"
)

// What tools answer leaves out the links of subscriptions and the secrets of
// nodes. Handing on whole messages of the panel would have it in there that
// something is added to them one day.

type profileState struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Revision    int64  `json:"revision"`
	Unpublished bool   `json:"unpublished_changes"`
	Published   int32  `json:"published_version,omitempty"`
	Errors      int    `json:"published_errors"`
	Warnings    int    `json:"published_warnings"`
	Devices     int32  `json:"devices"`
	Usage       string `json:"usage_from,omitempty"`
	Updated     string `json:"updated_at"`
}

// Whose traffic and expiry the clients of a profile show, unless it is that of
// a single subscription.
const (
	usageFirst = "auto"
	usageSum   = "sum"
)

func usageOf(choice *v1.UsageChoice) string {
	switch {
	case choice.GetSum():
		return usageSum
	case choice.GetSourceId() != "":
		return source.Ref(choice.GetSourceId())
	}
	return usageFirst
}

type profileList struct {
	Profiles []profileState `json:"profiles"`
}

// visible are the profiles that a key gives access to.
func (t *tools) visible(ctx context.Context, key auth.MCPKey) ([]*v1.ProfileInfo, error) {
	reply, err := t.profiles.ListProfiles(ctx, &v1.ListProfilesRequest{})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(reply.Profiles, func(p *v1.ProfileInfo) bool { return t.single && p.Id != key.ProfileID }), nil
}

func (t *tools) listProfiles(ctx context.Context, key auth.MCPKey, _ struct{}) (profileList, error) {
	out := profileList{Profiles: []profileState{}}
	list, err := t.visible(ctx, key)
	if err != nil {
		return out, err
	}
	found, err := t.profiles.ListProblems(ctx, &v1.ListProblemsRequest{ProfileId: key.ProfileID})
	if err != nil {
		return out, err
	}
	for _, p := range list {
		item := profileState{ID: p.Id, Name: p.Name, Revision: p.DraftRev, Unpublished: p.Dirty, Published: p.Published.GetNumber(),
			Devices: p.Devices, Updated: moment(p.Updated)}
		if t.access.Allows(auth.MCPRead) {
			item.Usage = usageOf(p.Usage)
		}
		for _, of := range found.Profiles {
			if of.ProfileId != p.Id {
				continue
			}
			for _, d := range of.Problems {
				if d.Level == v1.Severity_SEVERITY_ERROR {
					item.Errors++
				} else {
					item.Warnings++
				}
			}
		}
		out.Profiles = append(out.Profiles, item)
	}
	return out, nil
}

type profileArg struct {
	Profile string `json:"profile,omitempty" jsonschema:"配置的名称或 ID，只有一份配置时可以省略"`
}

// find returns the profile an agent means. Every tool that is about one finds
// it here, as this is what keeps a key to its own.
func (t *tools) find(ctx context.Context, key auth.MCPKey, name string) (*v1.ProfileInfo, error) {
	list, err := t.visible(ctx, key)
	if err != nil {
		return nil, err
	}
	names := strings.Join(mapSlice(list, func(p *v1.ProfileInfo) string { return "“" + p.Name + "”" }), "、")
	if name == "" {
		switch {
		case len(list) == 1:
			return list[0], nil
		case len(list) == 0:
			return nil, errors.New("还没有配置")
		}
		return nil, errors.New("有多份配置，请用 profile 指定一份：" + names)
	}
	for _, same := range []func(*v1.ProfileInfo) bool{
		func(p *v1.ProfileInfo) bool { return p.Id == name },
		func(p *v1.ProfileInfo) bool { return p.Name == name },
	} {
		if i := slices.IndexFunc(list, same); i >= 0 {
			return list[i], nil
		}
	}
	return nil, fmt.Errorf("没有配置“%s”，或者这个密钥不能访问它。可以访问的配置有：%s", name, names)
}

func (t *tools) profile(ctx context.Context, key auth.MCPKey, in profileArg) (*v1.Profile, error) {
	p, err := t.find(ctx, key, in.Profile)
	if err != nil {
		return nil, err
	}
	reply, err := t.profiles.GetProfile(ctx, &v1.GetProfileRequest{Id: p.Id})
	return reply.GetProfile(), err
}

type textArg struct {
	profileArg
	Version int32 `json:"version,omitempty" jsonschema:"已发布版本的版本号，省略时使用草稿"`
}

// edition is a text of a profile: its draft, or a version of it.
type edition struct {
	Profile  string `json:"profile"`
	Revision int64  `json:"revision,omitempty"`
	Version  int32  `json:"version,omitempty"`

	info *v1.ProfileInfo
	text string
}

func (t *tools) edition(ctx context.Context, key auth.MCPKey, in textArg) (edition, error) {
	p, err := t.profile(ctx, key, in.profileArg)
	if err != nil {
		return edition{}, err
	}
	out := edition{Profile: p.Info.Name, info: p.Info}
	switch {
	case in.Version == 0:
		out.Revision, out.text = p.Info.DraftRev, p.Draft
	case p.Info.Published == nil:
		return edition{}, fmt.Errorf("配置“%s”还没有发布", p.Info.Name)
	case in.Version == p.Info.Published.Number:
		out.Version, out.text = in.Version, p.PublishedBody
	default:
		v, err := t.profiles.GetVersion(ctx, &v1.GetVersionRequest{ProfileId: p.Info.Id, Number: in.Version})
		if connect.CodeOf(err) == connect.CodeNotFound {
			return edition{}, fmt.Errorf("配置“%s”没有第 %d 版，最新发布的是第 %d 版", p.Info.Name, in.Version, p.Info.Published.Number)
		} else if err != nil {
			return edition{}, err
		}
		out.Version, out.text = in.Version, v.Body
	}
	return out, nil
}

type version struct {
	Version int32  `json:"version"`
	Created string `json:"published_at"`
	Note    string `json:"note,omitempty"`
}

type versionList struct {
	Profile  string    `json:"profile"`
	Versions []version `json:"versions"`
}

func (t *tools) version(v *v1.VersionInfo) version {
	out := version{Version: v.Number, Created: moment(v.Created)}
	if t.access.Allows(auth.MCPRead) {
		out.Note = v.Note
	}
	return out
}

func (t *tools) listVersions(ctx context.Context, key auth.MCPKey, in profileArg) (versionList, error) {
	p, err := t.find(ctx, key, in.Profile)
	if err != nil {
		return versionList{}, err
	}
	reply, err := t.profiles.ListVersions(ctx, &v1.ListVersionsRequest{ProfileId: p.Id})
	if err != nil {
		return versionList{}, err
	}
	return versionList{p.Name, mapSlice(reply.Versions, t.version)}, nil
}

type createArg struct {
	Name     string   `json:"name" jsonschema:"新配置的名称"`
	Template string   `json:"template,omitempty" jsonschema:"使用的模板。minimal：国内直连，其余使用代理，节点按地区分组。recommended：AI、流媒体、支付和游戏等服务分别选择出口。blank：只有一个策略组和一条 MATCH 规则"`
	Sources  []string `json:"sources,omitempty" jsonschema:"使用模板时加入的节点来源，填 mio_list_library 或 mio_save_source 返回的 ref"`
	YAML     string   `json:"yaml,omitempty" jsonschema:"现成的 Mihomo 配置。写在里面的订阅、节点和规则集会移到节点库和规则库"`
	URL      string   `json:"url,omitempty" jsonschema:"现成的 Mihomo 配置的下载地址，只能是公网地址。只下载一次，内容的处理和 yaml 相同"`
	CopyFrom string   `json:"copy_from,omitempty" jsonschema:"复制另一份配置的草稿，填它的名称或 ID"`
}

func (t *tools) createProfile(ctx context.Context, key auth.MCPKey, in createArg) (report, error) {
	req := &v1.CreateProfileRequest{Name: in.Name}
	inputs := 0
	if in.Template != "" {
		inputs++
		template := &v1.TemplateSelection{Id: in.Template}
		for _, ref := range in.Sources {
			src, err := t.source(ctx, key, ref)
			if err != nil {
				return report{}, err
			}
			template.SourceIds = append(template.SourceIds, src.Id)
		}
		req.Input = &v1.CreateProfileRequest_Template{Template: template}
	} else if len(in.Sources) > 0 {
		return report{}, errors.New("sources 只能和 template 一起使用")
	}
	if in.YAML != "" {
		inputs++
		req.Input = &v1.CreateProfileRequest_Yaml{Yaml: in.YAML}
	}
	if in.URL != "" {
		inputs++
		req.Input = &v1.CreateProfileRequest_Url{Url: in.URL}
	}
	if in.CopyFrom != "" {
		inputs++
		from, err := t.find(ctx, key, in.CopyFrom)
		if err != nil {
			return report{}, err
		}
		req.Input = &v1.CreateProfileRequest_CopyFrom{CopyFrom: from.Id}
	}
	if inputs != 1 {
		return report{}, errors.New("请在 template、yaml、url 和 copy_from 中填写一项")
	}
	reply, err := t.profiles.CreateProfile(ctx, req)
	if err != nil {
		return report{}, err
	}
	p := reply.Profile
	return t.report(ctx, edition{Profile: p.Info.Name, Revision: p.Info.DraftRev, info: p.Info, text: p.Draft}, false)
}

type updateArg struct {
	profileArg
	Name  string `json:"name,omitempty" jsonschema:"新的名称"`
	Usage string `json:"usage_from,omitempty" jsonschema:"客户端显示哪个订阅的流量和到期时间。auto 是首个提供流量信息的订阅，sum 是全部订阅合计，也可以填一个订阅的 ref"`
}

type updated struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Usage string `json:"usage_from"`
}

// updateProfile changes what a profile has besides its draft. Clients show the
// usage of one that is published as soon as it changes.
func (t *tools) updateProfile(ctx context.Context, key auth.MCPKey, in updateArg) (updated, error) {
	p, err := t.find(ctx, key, in.Profile)
	if err != nil {
		return updated{}, err
	}
	out, usage := updated{p.Id, p.Name, usageOf(p.Usage)}, &v1.UsageChoice{}
	switch in.Usage {
	case "", usageFirst:
	case usageSum:
		usage.Choice = &v1.UsageChoice_Sum{Sum: true}
	default:
		src, err := t.source(ctx, key, in.Usage)
		if err != nil {
			return updated{}, err
		}
		if src.Spec.Kind != subscription {
			return updated{}, fmt.Errorf("“%s”是自建节点，没有流量信息", src.Spec.Name)
		}
		usage.Choice = &v1.UsageChoice_SourceId{SourceId: src.Id}
	}
	renames, shows := in.Name != "" && in.Name != p.Name, in.Usage != "" && in.Usage != out.Usage
	switch {
	case !renames && !shows:
		return updated{}, errUnchanged
	case shows && p.Published != nil && !t.access.Allows(auth.MCPPublish):
		return updated{}, fmt.Errorf("“%s”已经发布，修改 usage_from 会直接影响设备。这个密钥不能发布，请用户在面板中修改", p.Name)
	}
	if renames {
		if _, err := t.profiles.RenameProfile(ctx, &v1.RenameProfileRequest{Id: p.Id, Name: in.Name}); err != nil {
			return updated{}, err
		}
		out.Name = strings.TrimSpace(in.Name)
	}
	if shows {
		if _, err := t.profiles.SetProfileUsage(ctx, &v1.SetProfileUsageRequest{Id: p.Id, Usage: usage}); err != nil {
			return updated{}, err
		}
		out.Usage = in.Usage
	}
	return out, nil
}

type deleteProfileArg struct {
	// Profile is never left out: what goes is not to be the only one there is
	// by chance.
	Profile string `json:"profile" jsonschema:"要删除的配置的名称或 ID"`
}

// deleteProfile deletes a profile that no device gets. Its versions go with
// it, so one that was published takes a key that can publish.
func (t *tools) deleteProfile(ctx context.Context, key auth.MCPKey, in deleteProfileArg) (deleted, error) {
	if in.Profile == "" {
		return deleted{}, errors.New("请用 profile 指定要删除的配置")
	}
	p, err := t.find(ctx, key, in.Profile)
	switch {
	case err != nil:
		return deleted{}, err
	case p.Published != nil && !t.access.Allows(auth.MCPPublish):
		return deleted{}, fmt.Errorf("“%s”已经发布过，这个密钥不能发布，请用户在面板中删除", p.Name)
	case p.Devices > 0:
		return deleted{}, fmt.Errorf("有 %d 台设备正在使用“%s”，请先用 mio_save_device 为它们换一份配置，或用 mio_delete_device 删除", p.Devices, p.Name)
	}
	_, err = t.profiles.DeleteProfile(ctx, &v1.DeleteProfileRequest{Id: p.Id})
	return deleted{p.Name}, err
}

type publishArg struct {
	profileArg
	revisionArg
	Note string `json:"note,omitempty" jsonschema:"版本说明，不超过 200 个字"`
}

type published struct {
	Profile string `json:"profile"`
	version
	Devices int32 `json:"devices"`
}

func (t *tools) publish(ctx context.Context, key auth.MCPKey, in publishArg) (published, error) {
	p, err := t.find(ctx, key, in.Profile)
	if err != nil {
		return published{}, err
	}
	if err := in.current(p); err != nil {
		return published{}, err
	}
	if !p.Dirty {
		return published{}, fmt.Errorf("草稿和第 %d 版相同，不需要发布", p.Published.GetNumber())
	}
	reply, err := t.profiles.Publish(ctx, &v1.PublishRequest{Id: p.Id, Rev: in.Revision, Note: in.Note})
	if err != nil {
		return published{}, t.unpublished(err)
	}
	return published{p.Name, t.version(reply.Version), p.Devices}, nil
}

// unpublished says what keeps a draft from being published.
func (t *tools) unpublished(err error) error {
	failure, ok := errors.AsType[*connect.Error](err)
	if !ok || len(failure.Details()) != 1 {
		return err
	}
	detail, _ := connectproto.UnmarshalErrorDetail(failure.Details()[0])
	switch found := detail.(type) {
	case *v1.PublishDiagnostics:
		faults, _ := t.issues(&v1.Inspection{Diagnostics: found.Diagnostics})
		return refusal(faults, "未发布")
	case *v1.DraftConflict:
		return changed(found.Rev)
	}
	return err
}
