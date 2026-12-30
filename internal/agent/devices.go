package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/source"
)

// link is an address that gives a device its config, or someone else nodes.
type link struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Disabled bool   `json:"disabled,omitempty"`
	URL      string `json:"url"`
	// Updated is when it last gave something.
	Updated string `json:"last_updated_at,omitempty"`
	// Client and Error are of the latest request: what asked, and why it got
	// nothing.
	Client string `json:"client,omitempty"`
	Error  string `json:"error,omitempty"`
	// Visits are the recent requests, the latest first, for whoever asks for a
	// single one.
	Visits []visit `json:"visits,omitempty"`
}

type visit struct {
	At     string `json:"at"`
	IP     string `json:"ip"`
	Client string `json:"client,omitempty"`
	// Version is that of the config a device got, Format what others got nodes in,
	// and Database what either got when that was a Geo database.
	Version  int32  `json:"version,omitempty"`
	Format   string `json:"format,omitempty"`
	Database string `json:"geo_database,omitempty"`
	Error    string `json:"error,omitempty"`
}

func linkOf(d *v1.Device) link {
	last := visitOf(d.LastVisit)
	return link{ID: d.Id, Name: d.Name, Disabled: d.Disabled, URL: d.Url, Updated: moment(d.LastUsed), Client: last.Client, Error: last.Error}
}

func visitOf(v *v1.Visit) visit {
	out := visit{At: moment(v.GetAt()), IP: v.GetIp(), Client: strings.TrimSpace(v.GetClient().GetName() + " " + v.GetClient().GetVersion()),
		Version: v.GetVersion(), Error: v.GetError()}
	switch v.GetKind() {
	case v1.VisitKind_VISIT_KIND_NODES:
		out.Format = v.Name
	case v1.VisitKind_VISIT_KIND_GEO:
		out.Database = v.Name
	}
	return out
}

// visits are the recent requests of a device.
func (t *tools) visits(ctx context.Context, id string) ([]visit, error) {
	reply, err := t.devices.ListVisits(ctx, &v1.ListVisitsRequest{DeviceId: id})
	return mapSlice(reply.GetVisits(), visitOf), err
}

// pick finds the one that an agent means by its name or ID. unit is what one is
// counted as, and tool lists them all.
func pick(all []*v1.Device, wanted, unit, what, tool string) (*v1.Device, error) {
	var same []*v1.Device
	for _, d := range all {
		switch wanted {
		case d.Id:
			return d, nil
		case d.Name:
			same = append(same, d)
		}
	}
	switch len(same) {
	case 0:
		return nil, fmt.Errorf("未找到%s“%s”，请使用 %s 查看", what, wanted, tool)
	case 1:
		return same[0], nil
	}
	return nil, fmt.Errorf("有 %d %s%s名为“%s”，请改用 %s 返回的 ID 指定", len(same), unit, what, wanted, tool)
}

// rotated is a device at another address.
func (t *tools) rotated(ctx context.Context, id string) (*v1.Device, error) {
	reply, err := t.devices.RotateDevice(ctx, &v1.RotateDeviceRequest{Id: id})
	return reply.GetDevice(), err
}

type device struct {
	link
	Profile string `json:"profile"`
	// Version is what the latest request got.
	Version int32 `json:"version,omitempty"`
}

type listDevicesArg struct {
	Profile string `json:"profile,omitempty" jsonschema:"仅列出使用该配置的设备，填写配置的名称或 ID"`
	Device  string `json:"device,omitempty" jsonschema:"仅返回该设备及其最近的访问记录，填写设备的名称或 ID"`
}

type deviceList struct {
	Devices []device `json:"devices"`
}

func (t *tools) listDevices(ctx context.Context, key auth.MCPKey, in listDevicesArg) (deviceList, error) {
	all, names, err := t.devicesOf(ctx, key, in.Profile)
	if err != nil {
		return deviceList{}, err
	}
	told := func(d *v1.Device) device { return device{linkOf(d), names[d.ProfileId], d.LastVisit.GetVersion()} }
	if in.Device == "" {
		return deviceList{mapSlice(all, told)}, nil
	}
	d, err := pickDevice(all, in.Device)
	if err != nil {
		return deviceList{}, err
	}
	one := told(d)
	one.Visits, err = t.visits(ctx, d.Id)
	return deviceList{[]device{one}}, err
}

// devicesOf are those of a profile, or of all that a key gives access to, and
// names those of the profiles.
func (t *tools) devicesOf(ctx context.Context, key auth.MCPKey, profile string) (all []*v1.Device, names map[string]string, err error) {
	of, err := t.visible(ctx, key)
	if profile != "" && err == nil {
		var p *v1.ProfileInfo
		p, err = t.find(ctx, key, profile)
		of = []*v1.ProfileInfo{p}
	}
	if err != nil {
		return nil, nil, err
	}
	names = map[string]string{}
	for _, p := range of {
		reply, err := t.devices.ListDevices(ctx, &v1.ListDevicesRequest{ProfileId: p.Id})
		if err != nil {
			return nil, nil, err
		}
		all, names[p.Id] = append(all, reply.Devices...), p.Name
	}
	return all, names, nil
}

func pickDevice(all []*v1.Device, wanted string) (*v1.Device, error) {
	return pick(all, wanted, "台", "设备", "mio_list_devices")
}

type saveDeviceArg struct {
	Device  string `json:"device,omitempty" jsonschema:"要修改的设备的名称或 ID，省略时添加新设备"`
	Name    string `json:"name,omitempty" jsonschema:"设备名称，例如“手机”，添加时必填"`
	Profile string `json:"profile,omitempty" jsonschema:"设备使用的配置的名称或 ID。添加设备时，仅有一份配置可省略"`
	Off     *bool  `json:"disabled,omitempty" jsonschema:"true 停用设备，暂时无法获取配置。false 重新启用"`
	NewURL  bool   `json:"new_url,omitempty" jsonschema:"设为 true 时重置配置链接，原链接立即失效，适用于链接泄露的情况"`
}

func (t *tools) saveDevice(ctx context.Context, key auth.MCPKey, in saveDeviceArg) (device, error) {
	var old *v1.Device
	if in.Device == "" {
		if in.Name == "" {
			return device{}, errors.New("请填写设备名称")
		}
	} else {
		all, _, err := t.devicesOf(ctx, key, "")
		if err != nil {
			return device{}, err
		}
		if old, err = pickDevice(all, in.Device); err != nil {
			return device{}, err
		}
		if in.Name == "" && in.Profile == "" && in.Off == nil && !in.NewURL {
			return device{}, errUnchanged
		}
	}
	p, err := t.find(ctx, key, cmp.Or(in.Profile, old.GetProfileId()))
	if err != nil {
		return device{}, err
	}
	name, off := cmp.Or(in.Name, old.GetName()), old.GetDisabled()
	if in.Off != nil {
		off = *in.Off
	}
	d := old
	if old == nil {
		reply, err := t.devices.CreateDevice(ctx, &v1.CreateDeviceRequest{Name: name, ProfileId: p.Id, Disabled: off})
		if err != nil {
			return device{}, t.unpublished(err)
		}
		d = reply.Device
	} else if name != old.Name || p.Id != old.ProfileId || off != old.Disabled {
		reply, err := t.devices.UpdateDevice(ctx, &v1.UpdateDeviceRequest{Id: old.Id, Name: name, ProfileId: p.Id, Disabled: off})
		if err != nil {
			return device{}, t.unpublished(err)
		}
		d = reply.Device
	}
	if old != nil && in.NewURL {
		if d, err = t.rotated(ctx, old.Id); err != nil {
			return device{}, err
		}
	}
	return device{linkOf(d), p.Name, d.LastVisit.GetVersion()}, nil
}

type deviceArg struct {
	Device string `json:"device" jsonschema:"设备的名称或 ID"`
}

func (t *tools) deleteDevice(ctx context.Context, key auth.MCPKey, in deviceArg) (deleted, error) {
	all, _, err := t.devicesOf(ctx, key, "")
	if err != nil {
		return deleted{}, err
	}
	d, err := pickDevice(all, in.Device)
	if err != nil {
		return deleted{}, err
	}
	_, err = t.devices.DeleteDevice(ctx, &v1.DeleteDeviceRequest{Id: d.Id})
	return deleted{d.Name}, err
}

// share is for someone else, who gets nodes of the library.
type share struct {
	link
	Sources []sharedSource `json:"sources"`
}

type sharedSource struct {
	Ref     string   `json:"ref" jsonschema:"节点来源的 ref，由 mio_list_library 返回"`
	Without []string `json:"without,omitempty" jsonschema:"不分享的节点的名称，存在 original_name 时填写 original_name。来源新增的节点默认分享"`
}

// shares reports whether keys have a say in what others get, or know of it.
func (t *tools) shares() bool { return !t.single && t.access.Allows(auth.MCPPublish) }

func shareOf(d *v1.Device) share {
	return share{linkOf(d), mapSlice(d.Sources, func(from *v1.SharedSource) sharedSource { return sharedSource{source.Ref(from.Id), from.Without} })}
}

type listSharesArg struct {
	Share string `json:"share,omitempty" jsonschema:"仅返回该分享及其最近的访问记录，填写分享的名称或 ID"`
}

type shareList struct {
	Shares []share `json:"shares"`
}

func (t *tools) listShares(ctx context.Context, _ auth.MCPKey, in listSharesArg) (shareList, error) {
	if in.Share == "" {
		reply, err := t.devices.ListDevices(ctx, &v1.ListDevicesRequest{})
		return shareList{mapSlice(reply.GetDevices(), shareOf)}, err
	}
	d, err := t.pickShare(ctx, in.Share)
	if err != nil {
		return shareList{}, err
	}
	one := shareOf(d)
	one.Visits, err = t.visits(ctx, d.Id)
	return shareList{[]share{one}}, err
}

func (t *tools) pickShare(ctx context.Context, wanted string) (*v1.Device, error) {
	reply, err := t.devices.ListDevices(ctx, &v1.ListDevicesRequest{})
	if err != nil {
		return nil, err
	}
	return pick(reply.Devices, wanted, "个", "分享", "mio_list_shares")
}

type saveShareArg struct {
	Share   string         `json:"share,omitempty" jsonschema:"要修改的分享的名称或 ID，省略时新建"`
	Name    string         `json:"name,omitempty" jsonschema:"分享的名称，也会显示在对方的客户端中，新建时必填"`
	Sources []sharedSource `json:"sources,omitempty" jsonschema:"要分享的节点来源，新建时必填，修改时覆盖原有的整个列表"`
	Off     *bool          `json:"disabled,omitempty" jsonschema:"true 停用分享，对方暂时无法更新。false 重新启用"`
	NewURL  bool           `json:"new_url,omitempty" jsonschema:"设为 true 时重置订阅链接，原链接立即失效，适用于链接泄露的情况"`
}

func (t *tools) saveShare(ctx context.Context, key auth.MCPKey, in saveShareArg) (share, error) {
	sources, err := t.sharedSources(ctx, key, in.Sources)
	if err != nil {
		return share{}, err
	}
	if in.Share == "" {
		if in.Name == "" || len(sources) == 0 {
			return share{}, errors.New("新建分享时，请填写 name 和 sources")
		}
		reply, err := t.devices.CreateDevice(ctx, &v1.CreateDeviceRequest{Name: in.Name, Sources: sources, Disabled: in.Off != nil && *in.Off})
		if err != nil {
			return share{}, err
		}
		return shareOf(reply.Device), nil
	}
	d, err := t.pickShare(ctx, in.Share)
	if err != nil {
		return share{}, err
	}
	if in.Name == "" && len(sources) == 0 && in.Off == nil && !in.NewURL {
		return share{}, errUnchanged
	}
	if in.Name != "" || len(sources) > 0 || in.Off != nil {
		req := &v1.UpdateDeviceRequest{Id: d.Id, Name: cmp.Or(in.Name, d.Name), Sources: sources, Disabled: d.Disabled}
		if len(sources) == 0 {
			req.Sources = d.Sources
		}
		if in.Off != nil {
			req.Disabled = *in.Off
		}
		reply, err := t.devices.UpdateDevice(ctx, req)
		if err != nil {
			return share{}, err
		}
		d = reply.Device
	}
	if in.NewURL {
		if d, err = t.rotated(ctx, d.Id); err != nil {
			return share{}, err
		}
	}
	return shareOf(d), nil
}

// sharedSources finds what an agent wants to share, and refuses to go on when a
// node that is to stay out is not there: it would be shared.
func (t *tools) sharedSources(ctx context.Context, key auth.MCPKey, list []sharedSource) ([]*v1.SharedSource, error) {
	out := make([]*v1.SharedSource, len(list))
	for i, from := range list {
		src, err := t.source(ctx, key, from.Ref)
		if err != nil {
			return nil, err
		}
		if len(from.Without) > 0 {
			has, err := t.preview(ctx, src.Id, src.Spec)
			if err != nil {
				return nil, err
			}
			there := map[string]bool{}
			for _, p := range has.Nodes {
				there[originalName(p.Node)] = true
			}
			for _, name := range from.Without {
				if !there[name] {
					return nil, fmt.Errorf("来源“%s”中没有节点“%s”", src.Spec.Name, name)
				}
			}
		}
		out[i] = &v1.SharedSource{Id: src.Id, Without: from.Without}
	}
	return out, nil
}

type shareArg struct {
	Share string `json:"share" jsonschema:"分享的名称或 ID"`
}

func (t *tools) deleteShare(ctx context.Context, _ auth.MCPKey, in shareArg) (deleted, error) {
	d, err := t.pickShare(ctx, in.Share)
	if err != nil {
		return deleted{}, err
	}
	_, err = t.devices.DeleteDevice(ctx, &v1.DeleteDeviceRequest{Id: d.Id})
	return deleted{d.Name}, err
}
