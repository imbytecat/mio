package server

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/store"
)

var visitKinds = map[string]v1.VisitKind{
	store.VisitConfig: v1.VisitKind_VISIT_KIND_CONFIG,
	store.VisitNodes:  v1.VisitKind_VISIT_KIND_NODES,
	store.VisitGeo:    v1.VisitKind_VISIT_KIND_GEO,
}

func visitMessage(v store.Visit) *v1.Visit {
	return &v1.Visit{
		At: v.At, Ip: v.IP, Client: clientMessage(clientinfo.Parse(v.Agent)), Kind: visitKinds[v.Kind],
		Name: v.Name, Version: int32(v.Version), Error: v.Error,
	}
}

// devicePath is where a device gets its config or the nodes that are shared with
// it. Below are the Geo databases.
func devicePath(token string) string { return "/sub/" + token }

func deviceMessage(ctx context.Context, d store.Device) *v1.Device {
	out := &v1.Device{
		Id: d.ID, Name: d.Name, ProfileId: d.Profile, Url: link(ctx, devicePath(d.Token)),
		Created: d.Created, LastUsed: d.LastUsed, Uses: d.Uses, Disabled: d.Disabled,
		Sources: mapSlice(d.Sources, func(shared store.SharedSource) *v1.SharedSource {
			return &v1.SharedSource{Id: shared.ID, Without: shared.Without}
		}),
	}
	if d.LastVisit != nil {
		out.LastVisit = visitMessage(*d.LastVisit)
	}
	return out
}

// kindOf is what people call a device: one of someone else, who gets nodes in
// place of a config, is a share.
func kindOf(d store.DeviceSpec) string {
	if d.Profile == "" {
		return "分享"
	}
	return "设备"
}

// logDevice are the fields of the log that say which device, and what it gets.
func (s *Server) logDevice(d *store.Device) []any {
	if d.Profile == "" {
		return []any{"share", d.Name, "share_id", d.ID}
	}
	return append(s.logProfile(d.Profile), "device", d.Name, "device_id", d.ID)
}

func (s *Server) ListDevices(ctx context.Context, req *v1.ListDevicesRequest) (*v1.ListDevicesResponse, error) {
	list, err := s.store.Devices(req.ProfileId)
	if err != nil {
		return nil, err
	}
	return &v1.ListDevicesResponse{Devices: mapSlice(list, func(d store.Device) *v1.Device { return deviceMessage(ctx, d) })}, nil
}

// ready sees to it that a profile has something for its devices: one that was
// never published is.
func (s *Server) ready(ctx context.Context, profile string) error {
	p, err := s.store.Profile(profile)
	if err != nil || p.Published != nil {
		return err
	}
	_, err = s.publish(ctx, p, "")
	return err
}

// deviceSpec is what a request says of a device, once there is something for it.
func (s *Server) deviceSpec(ctx context.Context, req interface {
	GetName() string
	GetProfileId() string
	GetSources() []*v1.SharedSource
	GetDisabled() bool
}) (store.DeviceSpec, error) {
	spec := store.DeviceSpec{Profile: req.GetProfileId(), Disabled: req.GetDisabled()}
	var err error
	if spec.Name, err = cleanName(req.GetName(), kindOf(spec)+"名称"); err != nil {
		return spec, err
	}
	if spec.Profile != "" {
		if len(req.GetSources()) > 0 {
			return spec, badRequest("请选择配置或节点来源，不能同时选择")
		}
		return spec, s.ready(ctx, spec.Profile)
	}
	for _, shared := range req.GetSources() {
		if _, err := s.library.Sources.Get(shared.Id); errors.Is(err, store.ErrNotFound) {
			return spec, badRequest("所选节点来源不在节点库中，可能已被删除")
		} else if err != nil {
			return spec, err
		}
		if slices.ContainsFunc(spec.Sources, func(other store.SharedSource) bool { return other.ID == shared.Id }) {
			return spec, badRequest("节点来源重复")
		}
		spec.Sources = append(spec.Sources, store.SharedSource{ID: shared.Id, Without: slices.Compact(slices.Sorted(slices.Values(shared.Without)))})
	}
	if len(spec.Sources) == 0 {
		return spec, badRequest("请选择要分享的节点")
	}
	return spec, nil
}

func (s *Server) CreateDevice(ctx context.Context, req *v1.CreateDeviceRequest) (*v1.CreateDeviceResponse, error) {
	spec, err := s.deviceSpec(ctx, req)
	if err != nil {
		return nil, err
	}
	d, err := s.store.CreateDevice(spec)
	if err != nil {
		return nil, err
	}
	slog.Info("已添加"+kindOf(d.DeviceSpec), s.logDevice(d)...)
	return &v1.CreateDeviceResponse{Device: deviceMessage(ctx, *d)}, nil
}

func (s *Server) UpdateDevice(ctx context.Context, req *v1.UpdateDeviceRequest) (*v1.UpdateDeviceResponse, error) {
	was, err := s.store.Device(req.Id)
	if err != nil {
		return nil, err
	}
	if (req.ProfileId == "") != (was.Profile == "") {
		return nil, badRequest("设备和分享不能互相转换")
	}
	spec, err := s.deviceSpec(ctx, req)
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateDevice(was.ID, spec); err != nil {
		return nil, err
	}
	d, err := s.store.Device(was.ID)
	if err != nil {
		return nil, err
	}
	did := "已修改"
	if d.Disabled != was.Disabled {
		did = map[bool]string{true: "已停用", false: "已启用"}[d.Disabled]
	}
	slog.Info(did+kindOf(d.DeviceSpec), s.logDevice(d)...)
	return &v1.UpdateDeviceResponse{Device: deviceMessage(ctx, *d)}, nil
}

func (s *Server) RotateDevice(ctx context.Context, req *v1.RotateDeviceRequest) (*v1.RotateDeviceResponse, error) {
	if err := s.store.RotateDevice(req.Id); err != nil {
		return nil, err
	}
	d, err := s.store.Device(req.Id)
	if err != nil {
		return nil, err
	}
	slog.Info("已重置"+kindOf(d.DeviceSpec)+"的链接，旧链接失效", s.logDevice(d)...)
	return &v1.RotateDeviceResponse{Device: deviceMessage(ctx, *d)}, nil
}

func (s *Server) DeleteDevice(_ context.Context, req *v1.DeleteDeviceRequest) (*v1.DeleteDeviceResponse, error) {
	d, err := s.store.Device(req.Id)
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteDevice(d.ID); err != nil {
		return nil, err
	}
	slog.Info("已删除"+kindOf(d.DeviceSpec), s.logDevice(d)...)
	return &v1.DeleteDeviceResponse{}, nil
}

func (s *Server) ListVisits(_ context.Context, req *v1.ListVisitsRequest) (*v1.ListVisitsResponse, error) {
	list, err := s.store.Visits(req.DeviceId)
	if err != nil {
		return nil, err
	}
	return &v1.ListVisitsResponse{Visits: mapSlice(list, visitMessage)}, nil
}
