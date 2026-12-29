package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect/v2"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/agent"
	"github.com/imbytecat/mio/internal/auth"
)

// agents answers agents, which use the same services as the panel, each with a
// key of its own.
func (s *Server) agents() http.Handler {
	return agent.Handler(agent.Backend{
		Version: s.updates.Build().Version, MaxRequest: maxRequestBytes, Verify: s.auth.VerifyMCPKey,
		Serve: func(policy connect.ServerInterceptor) *connect.Server {
			server := connect.NewServer(rpcErrors, policy)
			rpc.RegisterProfileServiceHandler(server, s)
			rpc.RegisterConfigServiceHandler(server, s)
			rpc.RegisterSourceServiceHandler(server, s)
			rpc.RegisterRuleSetServiceHandler(server, s)
			rpc.RegisterDeviceServiceHandler(server, s)
			rpc.RegisterGeoServiceHandler(server, s)
			rpc.RegisterSystemServiceHandler(server, s)
			return server
		},
	})
}

var keyAccess = map[auth.MCPAccess]v1.McpAccess{
	auth.MCPInspect: v1.McpAccess_MCP_ACCESS_INSPECT,
	auth.MCPRead:    v1.McpAccess_MCP_ACCESS_READ,
	auth.MCPEdit:    v1.McpAccess_MCP_ACCESS_EDIT,
	auth.MCPPublish: v1.McpAccess_MCP_ACCESS_PUBLISH,
}

func keyMessage(k auth.MCPKey) *v1.McpKey {
	return &v1.McpKey{
		Id: k.ID, Name: k.Name, Prefix: k.Prefix, ProfileId: k.ProfileID, Access: keyAccess[k.Access],
		Created: k.Created, Expires: k.Expires, LastUsed: k.LastUsed, Expired: k.Expires != 0 && k.Expires <= time.Now().Unix(),
	}
}

func issued(ctx context.Context, k auth.MCPKey, secret string) *v1.IssuedMcpKey {
	return &v1.IssuedMcpKey{Key: keyMessage(k), Secret: secret, Url: link(ctx, "/mcp")}
}

// logAgent are the fields of the log that say whose key it is.
func logAgent(k auth.MCPKey) []any { return []any{"agent", k.Name, "agent_id", k.ID} }

func (s *Server) ListMcpKeys(ctx context.Context, _ *v1.ListMcpKeysRequest) (*v1.ListMcpKeysResponse, error) {
	keys, err := s.auth.MCPKeys(ctx)
	if err != nil {
		return nil, err
	}
	return &v1.ListMcpKeysResponse{Keys: mapSlice(keys, keyMessage)}, nil
}

func (s *Server) CreateMcpKey(ctx context.Context, req *v1.CreateMcpKeyRequest) (*v1.CreateMcpKeyResponse, error) {
	name, err := cleanName(req.Name, "Agent 名称")
	if err != nil {
		return nil, err
	}
	access, ok := enumKey(keyAccess, req.Access)
	if !ok {
		return nil, badRequest("请选择访问权限")
	}
	if !req.GetAllProfiles() && req.GetProfileId() == "" {
		return nil, badRequest("请选择可访问的配置")
	}
	if req.LifetimeDays == nil || *req.LifetimeDays < 0 || *req.LifetimeDays > 365 {
		return nil, badRequest("请选择有效期")
	}
	key, secret, err := s.auth.CreateMCPKey(ctx, name, req.GetProfileId(), access, *req.LifetimeDays)
	if err != nil {
		return nil, err
	}
	attrs := logAgent(key)
	if key.ProfileID != "" {
		attrs = append(attrs, s.logProfile(key.ProfileID)...)
	}
	slog.Info("已添加 Agent", attrs...)
	return &v1.CreateMcpKeyResponse{Issued: issued(ctx, key, secret)}, nil
}

func (s *Server) RotateMcpKey(ctx context.Context, req *v1.RotateMcpKeyRequest) (*v1.RotateMcpKeyResponse, error) {
	key, secret, err := s.auth.RotateMCPKey(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	slog.Info("已重新生成 Agent 的密钥", logAgent(key)...)
	return &v1.RotateMcpKeyResponse{Issued: issued(ctx, key, secret)}, nil
}

func (s *Server) RevokeMcpKey(ctx context.Context, req *v1.RevokeMcpKeyRequest) (*v1.RevokeMcpKeyResponse, error) {
	key, err := s.auth.RevokeMCPKey(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	slog.Info("已删除 Agent", logAgent(key)...)
	return &v1.RevokeMcpKeyResponse{}, nil
}
