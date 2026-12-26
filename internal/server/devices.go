package server

import (
	"context"
	"log/slog"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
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

func deviceMessage(d store.Device) *v1.Device {
	out := &v1.Device{
		Id: d.ID, Name: d.Name, ProfileId: d.Profile, Target: d.Target, Token: d.Token,
		Created: d.Created, LastUsed: d.LastUsed, Uses: d.Uses,
	}
	if d.LastVisit != nil {
		out.LastVisit = visitMessage(*d.LastVisit)
	}
	return out
}

// checkDevice cleans up what someone calls a device, and finds its target.
func checkDevice(name, id string) (string, *target.Target, error) {
	name, err := cleanName(name, "设备名称")
	if err != nil {
		return "", nil, err
	}
	t, ok := target.Lookup(id)
	if !ok {
		return "", nil, badRequest("请选择设备使用的客户端")
	}
	return name, t, nil
}

// logDevice are the fields of the log that say which device, and what it gets.
func (s *Server) logDevice(d *store.Device) []any {
	return append(s.logProfile(d.Profile), "device", d.Name, "device_id", d.ID, "target", d.Target)
}

func (s *Server) ListDevices(_ context.Context, req *v1.ListDevicesRequest) (*v1.ListDevicesResponse, error) {
	list, err := s.store.Devices(req.ProfileId)
	if err != nil {
		return nil, err
	}
	return &v1.ListDevicesResponse{Devices: mapSlice(list, deviceMessage)}, nil
}

func (s *Server) CreateDevice(_ context.Context, req *v1.CreateDeviceRequest) (*v1.CreateDeviceResponse, error) {
	name, t, err := checkDevice(req.Name, req.Target)
	if err != nil {
		return nil, err
	}
	d, err := s.store.CreateDevice(req.ProfileId, name, t.ID)
	if err != nil {
		return nil, err
	}
	slog.Info("已添加设备", s.logDevice(d)...)
	return &v1.CreateDeviceResponse{Device: deviceMessage(*d)}, nil
}

func (s *Server) UpdateDevice(_ context.Context, req *v1.UpdateDeviceRequest) (*v1.UpdateDeviceResponse, error) {
	name, t, err := checkDevice(req.Name, req.Target)
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateDevice(req.Id, req.ProfileId, name, t.ID); err != nil {
		return nil, err
	}
	d, err := s.store.Device(req.Id)
	if err != nil {
		return nil, err
	}
	slog.Info("已修改设备", s.logDevice(d)...)
	return &v1.UpdateDeviceResponse{Device: deviceMessage(*d)}, nil
}

func (s *Server) RotateDevice(_ context.Context, req *v1.RotateDeviceRequest) (*v1.RotateDeviceResponse, error) {
	if err := s.store.RotateDevice(req.Id); err != nil {
		return nil, err
	}
	d, err := s.store.Device(req.Id)
	if err != nil {
		return nil, err
	}
	slog.Info("已重置设备的配置链接，旧链接失效", s.logDevice(d)...)
	return &v1.RotateDeviceResponse{Device: deviceMessage(*d)}, nil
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
