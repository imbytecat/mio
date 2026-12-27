package server

import (
	"context"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/clientinfo"
)

func (s *Server) GetSession(ctx context.Context, _ *v1.GetSessionRequest) (*v1.GetSessionResponse, error) {
	status, err := s.auth.Status(ctx)
	if err != nil {
		return nil, err
	}
	return &v1.GetSessionResponse{SetupRequired: status.SetupRequired, Authenticated: status.Authenticated, ResetCommand: s.resetCommand()}, nil
}

// resetCommand is written for a container the way compose.yaml names it.
func (s *Server) resetCommand() string {
	if s.updates.Build().Deployment == "docker" {
		return "docker compose exec mio /mio reset-password"
	}
	return "mio reset-password"
}

func (s *Server) Setup(ctx context.Context, req *v1.SetupRequest) (*v1.SetupResponse, error) {
	return &v1.SetupResponse{}, s.auth.Setup(ctx, req.Code, req.Password)
}

func (s *Server) Login(ctx context.Context, req *v1.LoginRequest) (*v1.LoginResponse, error) {
	return &v1.LoginResponse{}, s.auth.Login(ctx, req.Password)
}

func (s *Server) Logout(ctx context.Context, _ *v1.LogoutRequest) (*v1.LogoutResponse, error) {
	return &v1.LogoutResponse{}, s.auth.Logout(ctx)
}

func (s *Server) ChangePassword(ctx context.Context, req *v1.ChangePasswordRequest) (*v1.ChangePasswordResponse, error) {
	return &v1.ChangePasswordResponse{}, s.auth.ChangePassword(ctx, req.Current, req.Next)
}

func (s *Server) ListSessions(ctx context.Context, _ *v1.ListSessionsRequest) (*v1.ListSessionsResponse, error) {
	list, err := s.auth.Sessions(ctx)
	if err != nil {
		return nil, err
	}
	return &v1.ListSessionsResponse{Sessions: mapSlice(list, func(session auth.Session) *v1.BrowserSession {
		return &v1.BrowserSession{
			Id: session.ID, Client: clientMessage(session.Client), Current: session.Current,
			Created: session.Created, LastActive: session.LastActive,
		}
	})}, nil
}

func (s *Server) RevokeSession(ctx context.Context, req *v1.RevokeSessionRequest) (*v1.RevokeSessionResponse, error) {
	return &v1.RevokeSessionResponse{}, s.auth.Revoke(ctx, req.Id)
}

func (s *Server) RevokeOtherSessions(ctx context.Context, _ *v1.RevokeOtherSessionsRequest) (*v1.RevokeOtherSessionsResponse, error) {
	return &v1.RevokeOtherSessionsResponse{}, s.auth.RevokeOthers(ctx)
}

var deviceTypes = map[string]v1.DeviceType{
	"desktop": v1.DeviceType_DEVICE_TYPE_DESKTOP,
	"mobile":  v1.DeviceType_DEVICE_TYPE_MOBILE,
	"tablet":  v1.DeviceType_DEVICE_TYPE_TABLET,
	"bot":     v1.DeviceType_DEVICE_TYPE_BOT,
}

func clientMessage(info clientinfo.Info) *v1.ClientInfo {
	return &v1.ClientInfo{Name: info.Name, Version: info.Version, Os: info.OS, Type: deviceTypes[info.Type]}
}
