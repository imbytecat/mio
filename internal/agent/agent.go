// Package agent has the tools that agents use Mio with, over MCP. They do what
// people do in the panel, by the same calls, as far as the key of an agent
// allows.
package agent

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/auth"
)

// Backend is what the tools work with.
type Backend struct {
	Version string
	// MaxRequest is how many bytes a request can have.
	MaxRequest int64
	// Verify finds the key that a secret is of.
	Verify func(ctx context.Context, secret string) (auth.MCPKey, error)
	// Serve offers the services of Mio to tools, each call after what policy
	// says to it.
	Serve func(policy connect.ServerInterceptor) *connect.Server
}

// kind is what keys have in common that can do the same.
type kind struct {
	access auth.MCPAccess
	// single is for a key to a single profile.
	single bool
}

func kindOf(key auth.MCPKey) kind { return kind{key.Access, key.ProfileID != ""} }

// Handler answers agents. It has bearer credentials of its own: the session of
// a browser gives no access to it, and no tool has to do with sessions and
// keys.
func Handler(b Backend) http.Handler {
	servers := map[kind]*mcp.Server{}
	for _, access := range auth.MCPAccesses {
		for _, single := range []bool{false, true} {
			servers[kind{access, single}] = newServer(b, kind{access, single})
		}
	}
	return handle(b.Verify, b.MaxRequest, func(k kind) *mcp.Server { return servers[k] })
}

func handle(find func(ctx context.Context, secret string) (auth.MCPKey, error), maxRequest int64, serverFor func(kind) *mcp.Server) http.Handler {
	transport := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		return serverFor(kindOf(keyOf(mcpauth.TokenInfoFromContext(r.Context()))))
	}, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: maxRequest,
		PropagateRequestCancellation: true, Logger: slog.New(slog.DiscardHandler),
		// Behind a proxy, the host is not Mio's own. Every call needs a key,
		// which a page that gets here by DNS rebinding does not have.
		DisableLocalhostProtection: true,
	})
	verify := mcpauth.RequireBearerToken(func(ctx context.Context, secret string, _ *http.Request) (*mcpauth.TokenInfo, error) {
		key, err := find(ctx, secret)
		if errors.Is(err, auth.ErrMCPKey) {
			return nil, mcpauth.ErrInvalidToken
		}
		if err != nil {
			return nil, err
		}
		info := &mcpauth.TokenInfo{UserID: key.ID, Extra: map[string]any{"key": key}}
		if key.Expires > 0 {
			info.Expiration = time.Unix(key.Expires, 0)
		}
		return info, nil
	}, &mcpauth.RequireBearerTokenOptions{AllowMissingExpiration: true})
	protected := verify(transport)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="Mio MCP"`)
		}
		protected.ServeHTTP(&response{ResponseWriter: w}, r)
	})
}

func keyOf(info *mcpauth.TokenInfo) auth.MCPKey {
	if info == nil {
		return auth.MCPKey{}
	}
	key, _ := info.Extra["key"].(auth.MCPKey)
	return key
}

// response is one that nobody keeps: the SDK sets Cache-Control itself, but
// results can have a private config in them.
type response struct {
	http.ResponseWriter
	wrote bool
}

func (w *response) WriteHeader(status int) {
	if !w.wrote {
		w.Header().Set("Cache-Control", "no-store, no-transform")
		w.wrote = true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *response) Write(data []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (w *response) FlushError() error {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type askedKey struct{}

// Asks reports whether a call is by an agent. Someone else may have talked it
// into that.
func Asks(ctx context.Context) bool { return ctx.Value(askedKey{}) != nil }

// Within is the only profile that whoever makes a call may know of; "" for
// people, and for agents with a key to all profiles.
func Within(ctx context.Context) string {
	key, _ := ctx.Value(askedKey{}).(auth.MCPKey)
	return key.ProfileID
}

// needs is the access a key takes for each call the tools make. It guards the
// calls whatever tools there are. New ones are not granted by themselves: they
// are for a tool, or among the withheld.
var needs = map[string]auth.MCPAccess{
	rpc.ProfileServiceListProfilesProcedure: auth.MCPInspect,
	rpc.ProfileServiceListProblemsProcedure: auth.MCPInspect,
	rpc.ProfileServiceGetProfileProcedure:   auth.MCPInspect,
	rpc.ProfileServiceListVersionsProcedure: auth.MCPInspect,
	rpc.ProfileServiceGetVersionProcedure:   auth.MCPInspect,
	rpc.ConfigServiceInspectProcedure:       auth.MCPInspect,
	rpc.ConfigServiceResolveProcedure:       auth.MCPInspect,

	rpc.ConfigServiceShareProcedure:           auth.MCPRead,
	rpc.SourceServiceListSourcesProcedure:     auth.MCPRead,
	rpc.SourceServicePreviewSourceProcedure:   auth.MCPRead,
	rpc.SourceServiceListRegionsProcedure:     auth.MCPRead,
	rpc.RuleSetServiceListRuleSetsProcedure:   auth.MCPRead,
	rpc.RuleSetServicePreviewRuleSetProcedure: auth.MCPRead,
	rpc.GeoServiceListGeoDatabasesProcedure:   auth.MCPRead,
	rpc.GeoServiceListGeoSiteCodesProcedure:   auth.MCPRead,

	rpc.ProfileServiceCreateProfileProcedure:   auth.MCPEdit,
	rpc.ProfileServiceSaveDraftProcedure:       auth.MCPEdit,
	rpc.ProfileServiceRenameProfileProcedure:   auth.MCPEdit,
	rpc.ProfileServiceSetProfileUsageProcedure: auth.MCPEdit,
	rpc.ProfileServiceReorderProfilesProcedure: auth.MCPEdit,
	rpc.ProfileServiceDeleteProfileProcedure:   auth.MCPEdit,
	rpc.SourceServiceCreateSourceProcedure:     auth.MCPEdit,
	rpc.SourceServiceUpdateSourceProcedure:     auth.MCPEdit,
	rpc.SourceServiceRefreshSourceProcedure:    auth.MCPEdit,
	rpc.SourceServiceReorderSourcesProcedure:   auth.MCPEdit,
	rpc.SourceServiceDeleteSourceProcedure:     auth.MCPEdit,
	rpc.RuleSetServiceCreateRuleSetProcedure:   auth.MCPEdit,
	rpc.RuleSetServiceUpdateRuleSetProcedure:   auth.MCPEdit,
	rpc.RuleSetServiceRefreshRuleSetProcedure:  auth.MCPEdit,
	rpc.RuleSetServiceReorderRuleSetsProcedure: auth.MCPEdit,
	rpc.RuleSetServiceDeleteRuleSetProcedure:   auth.MCPEdit,
	rpc.GeoServiceRefreshGeoDatabaseProcedure:  auth.MCPEdit,

	rpc.ProfileServicePublishProcedure:       auth.MCPPublish,
	rpc.ConfigServiceCompileProcedure:        auth.MCPPublish,
	rpc.DeviceServiceListDevicesProcedure:    auth.MCPPublish,
	rpc.DeviceServiceListVisitsProcedure:     auth.MCPPublish,
	rpc.DeviceServiceCreateDeviceProcedure:   auth.MCPPublish,
	rpc.DeviceServiceUpdateDeviceProcedure:   auth.MCPPublish,
	rpc.DeviceServiceRotateDeviceProcedure:   auth.MCPPublish,
	rpc.DeviceServiceDeleteDeviceProcedure:   auth.MCPPublish,
	rpc.GeoServiceUpdateGeoDatabaseProcedure: auth.MCPPublish,
	rpc.SystemServiceGetSystemInfoProcedure:  auth.MCPPublish,
	rpc.SystemServiceCheckUpdateProcedure:    auth.MCPPublish,
	rpc.SystemServiceInstallUpdateProcedure:  auth.MCPPublish,
	rpc.SystemServiceListLogsProcedure:       auth.MCPPublish,
}

// common are the calls that are about more than a single profile, which takes a
// key for all of them.
var common = []string{
	rpc.ProfileServiceCreateProfileProcedure, rpc.ProfileServiceReorderProfilesProcedure, rpc.ProfileServiceDeleteProfileProcedure,
	rpc.SourceServiceCreateSourceProcedure, rpc.SourceServiceReorderSourcesProcedure, rpc.SourceServiceDeleteSourceProcedure,
	rpc.RuleSetServiceCreateRuleSetProcedure, rpc.RuleSetServiceReorderRuleSetsProcedure, rpc.RuleSetServiceDeleteRuleSetProcedure,
	rpc.GeoServiceRefreshGeoDatabaseProcedure, rpc.GeoServiceUpdateGeoDatabaseProcedure,
	rpc.SystemServiceGetSystemInfoProcedure, rpc.SystemServiceCheckUpdateProcedure, rpc.SystemServiceInstallUpdateProcedure,
	rpc.SystemServiceListLogsProcedure,
}

func policy(k kind) connect.ServerInterceptor {
	return func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			if !k.access.Allows(needs[spec.Procedure]) || k.single && slices.Contains(common, spec.Procedure) {
				return connect.NewError(connect.CodePermissionDenied, "该密钥没有此权限")
			}
			return next(ctx, spec, stream)
		}
	}
}

// tools are what a kind of keys can use.
type tools struct {
	kind
	profiles rpc.ProfileServiceClient
	config   rpc.ConfigServiceClient
	sources  rpc.SourceServiceClient
	sets     rpc.RuleSetServiceClient
	devices  rpc.DeviceServiceClient
	geo      rpc.GeoServiceClient
	system   rpc.SystemServiceClient
}

func newServer(b Backend, k kind) *mcp.Server {
	client := connect.NewClient(connectinprocess.New(b.Serve(policy(k))))
	t := &tools{
		kind:     k,
		profiles: rpc.NewProfileServiceClient(client), config: rpc.NewConfigServiceClient(client),
		sources: rpc.NewSourceServiceClient(client), sets: rpc.NewRuleSetServiceClient(client),
		devices: rpc.NewDeviceServiceClient(client), geo: rpc.NewGeoServiceClient(client), system: rpc.NewSystemServiceClient(client),
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "mio", Title: "Mio", Version: b.Version}, &mcp.ServerOptions{
		Instructions: k.instructions(),
		Logger:       slog.New(slog.DiscardHandler), Capabilities: &mcp.ServerCapabilities{},
		// Which tools there are depends on the key.
		SetCacheable: func(_ context.Context, _ mcp.Request, c *mcp.Cacheable) { c.CacheScope = "private" },
	})
	t.register(server)
	return server
}
