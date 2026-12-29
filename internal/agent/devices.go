package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
)

type device struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Profile string `json:"profile"`
	// URL is where it gets its config.
	URL string `json:"url"`
	// Updated is when it last got a config.
	Updated string `json:"last_updated_at,omitempty"`
	// Client, Version and Error are of its latest request: what asked, which
	// version it got, or why it got none.
	Client  string `json:"client,omitempty"`
	Version int32  `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
	// Visits are its recent requests, the latest first, for whoever asks for a
	// single device.
	Visits []visit `json:"visits,omitempty"`
}

type visit struct {
	At     string `json:"at"`
	IP     string `json:"ip"`
	Client string `json:"client,omitempty"`
	// Version is that of the config it got, Database what it got when that was
	// a Geo database.
	Version  int32  `json:"version,omitempty"`
	Database string `json:"geo_database,omitempty"`
	Error    string `json:"error,omitempty"`
}

func deviceOf(d *v1.Device, profile string) device {
	last := visitOf(d.LastVisit)
	return device{ID: d.Id, Name: d.Name, Profile: profile, URL: d.Url, Updated: moment(d.LastUsed), Client: last.Client, Version: last.Version, Error: last.Error}
}

func visitOf(v *v1.Visit) visit {
	client := strings.TrimSpace(v.GetClient().GetName() + " " + v.GetClient().GetVersion())
	return visit{moment(v.GetAt()), v.GetIp(), client, v.GetVersion(), v.GetName(), v.GetError()}
}

type listDevicesArg struct {
	Profile string `json:"profile,omitempty" jsonschema:"只列出使用这份配置的设备，填配置的名称或 ID"`
	Device  string `json:"device,omitempty" jsonschema:"只返回这台设备，以及它最近的访问记录，填设备的名称或 ID"`
}

type deviceList struct {
	Devices []device `json:"devices"`
}

func (t *tools) listDevices(ctx context.Context, key auth.MCPKey, in listDevicesArg) (deviceList, error) {
	if in.Device != "" {
		d, err := t.device(ctx, key, in)
		if err != nil {
			return deviceList{}, err
		}
		reply, err := t.devices.ListVisits(ctx, &v1.ListVisitsRequest{DeviceId: d.ID})
		d.Visits = mapSlice(reply.GetVisits(), visitOf)
		return deviceList{[]device{d}}, err
	}
	of, err := t.visible(ctx, key)
	if in.Profile != "" && err == nil {
		var p *v1.ProfileInfo
		p, err = t.find(ctx, key, in.Profile)
		of = []*v1.ProfileInfo{p}
	}
	if err != nil {
		return deviceList{}, err
	}
	out := deviceList{Devices: []device{}}
	for _, p := range of {
		reply, err := t.devices.ListDevices(ctx, &v1.ListDevicesRequest{ProfileId: p.Id})
		if err != nil {
			return deviceList{}, err
		}
		for _, d := range reply.Devices {
			out.Devices = append(out.Devices, deviceOf(d, p.Name))
		}
	}
	return out, nil
}

// device finds the one that an agent means, among those of a profile, or of all
// that its key gives access to.
func (t *tools) device(ctx context.Context, key auth.MCPKey, in listDevicesArg) (device, error) {
	name := in.Device
	all, err := t.listDevices(ctx, key, listDevicesArg{Profile: in.Profile})
	if err != nil {
		return device{}, err
	}
	var same []device
	for _, d := range all.Devices {
		switch name {
		case d.ID:
			return d, nil
		case d.Name:
			same = append(same, d)
		}
	}
	switch len(same) {
	case 0:
		return device{}, fmt.Errorf("没有找到设备“%s”，请用 mio_list_devices 查看", name)
	case 1:
		return same[0], nil
	}
	return device{}, fmt.Errorf("有 %d 台设备叫“%s”，请改用 ID 指定其中一台，由 mio_list_devices 返回", len(same), name)
}

type saveDeviceArg struct {
	Device  string `json:"device,omitempty" jsonschema:"要修改的设备的名称或 ID，省略时添加新设备"`
	Name    string `json:"name,omitempty" jsonschema:"设备名称，例如“手机”，添加时必填"`
	Profile string `json:"profile,omitempty" jsonschema:"设备使用的配置的名称或 ID。添加设备时，只有一份配置就可以省略"`
	NewURL  bool   `json:"new_url,omitempty" jsonschema:"设为 true 时更换配置链接，旧链接立即失效，适合链接泄露时使用"`
}

func (t *tools) saveDevice(ctx context.Context, key auth.MCPKey, in saveDeviceArg) (device, error) {
	if in.Device == "" {
		return t.addDevice(ctx, key, in)
	}
	old, err := t.device(ctx, key, listDevicesArg{Device: in.Device})
	if err != nil {
		return device{}, err
	}
	if in.Name == "" && in.Profile == "" && !in.NewURL {
		return device{}, errUnchanged
	}
	out := old
	if in.Name != "" || in.Profile != "" {
		req := &v1.UpdateDeviceRequest{Id: old.ID, Name: old.Name}
		if in.Name != "" {
			req.Name = in.Name
		}
		if in.Profile == "" {
			in.Profile = old.Profile
		}
		p, err := t.find(ctx, key, in.Profile)
		if err != nil {
			return device{}, err
		}
		req.ProfileId = p.Id
		reply, err := t.devices.UpdateDevice(ctx, req)
		if err != nil {
			return device{}, t.unpublished(err)
		}
		out = deviceOf(reply.Device, p.Name)
	}
	if in.NewURL {
		reply, err := t.devices.RotateDevice(ctx, &v1.RotateDeviceRequest{Id: old.ID})
		if err != nil {
			return device{}, err
		}
		out = deviceOf(reply.Device, out.Profile)
	}
	return out, nil
}

func (t *tools) addDevice(ctx context.Context, key auth.MCPKey, in saveDeviceArg) (device, error) {
	if in.Name == "" {
		return device{}, errors.New("请填写设备名称")
	}
	p, err := t.find(ctx, key, in.Profile)
	if err != nil {
		return device{}, err
	}
	reply, err := t.devices.CreateDevice(ctx, &v1.CreateDeviceRequest{Name: in.Name, ProfileId: p.Id})
	if err != nil {
		return device{}, t.unpublished(err)
	}
	return deviceOf(reply.Device, p.Name), nil
}

type deviceArg struct {
	Device string `json:"device" jsonschema:"设备的名称或 ID"`
}

func (t *tools) deleteDevice(ctx context.Context, key auth.MCPKey, in deviceArg) (deleted, error) {
	d, err := t.device(ctx, key, listDevicesArg{Device: in.Device})
	if err != nil {
		return deleted{}, err
	}
	_, err = t.devices.DeleteDevice(ctx, &v1.DeleteDeviceRequest{Id: d.ID})
	return deleted{d.Name}, err
}
