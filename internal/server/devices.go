package server

import (
	"context"
	"log/slog"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/store"
)

var visitKinds = map[string]v1.VisitKind{
	store.VisitConfig: v1.VisitKind_VISIT_KIND_CONFIG,
	store.VisitGeo:    v1.VisitKind_VISIT_KIND_GEO,
}

func visitMessage(v store.Visit) *v1.Visit {
	return &v1.Visit{
		At: v.At, Ip: v.IP, Client: clientMessage(clientinfo.Parse(v.Agent)), Kind: visitKinds[v.Kind],
		Name: v.Name, Version: int32(v.Version), Error: v.Error,
	}
}

// devicePath is where a device gets its config. Below are the Geo databases.
func devicePath(token string) string { return "/sub/" + token }

func deviceMessage(ctx context.Context, d store.Device) *v1.Device {
	out := &v1.Device{
		Id: d.ID, Name: d.Name, ProfileId: d.Profile, Url: link(ctx, devicePath(d.Token)),
		Created: d.Created, LastUsed: d.LastUsed, Uses: d.Uses,
	}
	if d.LastVisit != nil {
		out.LastVisit = visitMessage(*d.LastVisit)
	}
	return out
}

// logDevice are the fields of the log that say which device, and what it gets.
func (s *Server) logDevice(d *store.Device) []any {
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

func (s *Server) CreateDevice(ctx context.Context, req *v1.CreateDeviceRequest) (*v1.CreateDeviceResponse, error) {
	name, err := cleanName(req.Name, "设备名称")
	if err != nil {
		return nil, err
	}
	if err := s.ready(ctx, req.ProfileId); err != nil {
		return nil, err
	}
	d, err := s.store.CreateDevice(req.ProfileId, name)
	if err != nil {
		return nil, err
	}
	slog.Info("已添加设备", s.logDevice(d)...)
	return &v1.CreateDeviceResponse{Device: deviceMessage(ctx, *d)}, nil
}

func (s *Server) UpdateDevice(ctx context.Context, req *v1.UpdateDeviceRequest) (*v1.UpdateDeviceResponse, error) {
	name, err := cleanName(req.Name, "设备名称")
	if err != nil {
		return nil, err
	}
	d, err := s.store.Device(req.Id)
	if err != nil {
		return nil, err
	}
	if err := s.ready(ctx, req.ProfileId); err != nil {
		return nil, err
	}
	if err := s.store.UpdateDevice(d.ID, req.ProfileId, name); err != nil {
		return nil, err
	}
	if d, err = s.store.Device(d.ID); err != nil {
		return nil, err
	}
	slog.Info("已修改设备", s.logDevice(d)...)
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
	slog.Info("已重置设备的配置链接，旧链接失效", s.logDevice(d)...)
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
	slog.Info("已删除设备", s.logDevice(d)...)
	return &v1.DeleteDeviceResponse{}, nil
}

func (s *Server) ListVisits(_ context.Context, req *v1.ListVisitsRequest) (*v1.ListVisitsResponse, error) {
	list, err := s.store.Visits(req.DeviceId)
	if err != nil {
		return nil, err
	}
	return &v1.ListVisitsResponse{Visits: mapSlice(list, visitMessage)}, nil
}
