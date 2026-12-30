package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/protobuf/proto"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/update"
)

func (s *Server) panelRPC() *connect.Server {
	server := connect.NewServer(rpcErrors, s.authorize)
	rpc.RegisterSessionServiceHandler(server, s)
	rpc.RegisterMcpKeyServiceHandler(server, s)
	rpc.RegisterSystemServiceHandler(server, s)
	rpc.RegisterProfileServiceHandler(server, s)
	rpc.RegisterDeviceServiceHandler(server, s)
	rpc.RegisterSourceServiceHandler(server, s)
	rpc.RegisterRuleSetServiceHandler(server, s)
	rpc.RegisterConfigServiceHandler(server, s)
	rpc.RegisterGeoServiceHandler(server, s)
	return server
}

func (s *Server) mountRPC(mux *http.ServeMux) {
	connecthttp.Mount(mux, s.panelRPC(), connecthttp.WithRequireConnectProtocolHeader(),
		connecthttp.WithReadMaxBytes(maxRequestBytes),
		connecthttp.WithConditionalOptions(func(spec connect.Spec) []connecthttp.Option {
			switch spec.Procedure {
			// What anyone can send, and what is never long.
			case rpc.SessionServiceGetSessionProcedure, rpc.SessionServiceSetupProcedure,
				rpc.SessionServiceLoginProcedure, rpc.SessionServiceLogoutProcedure,
				rpc.SessionServiceChangePasswordProcedure, rpc.SystemServiceInstallUpdateProcedure,
				rpc.McpKeyServiceListMcpKeysProcedure, rpc.McpKeyServiceCreateMcpKeyProcedure,
				rpc.McpKeyServiceRotateMcpKeyProcedure, rpc.McpKeyServiceRevokeMcpKeyProcedure:
				return []connecthttp.Option{connecthttp.WithReadMaxBytes(maxAuthBytes)}
			}
			return nil
		}))
}

// Every new RPC, including streaming RPCs, requires a live session by default.
func (s *Server) authorize(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		switch spec.Procedure {
		case rpc.SessionServiceGetSessionProcedure, rpc.SessionServiceSetupProcedure,
			rpc.SessionServiceLoginProcedure, rpc.SessionServiceLogoutProcedure:
		default:
			ok, err := s.auth.Authorized(ctx)
			if err != nil {
				return err
			}
			if !ok {
				return auth.ErrSession
			}
		}
		return next(ctx, spec, stream)
	}
}

func rpcErrors(next connect.ServerFunc) connect.ServerFunc {
	answer := func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) (err error) {
		defer logs.Caught(&err)
		return next(ctx, spec, stream)
	}
	return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
		err := answer(ctx, spec, stream)
		if err == nil {
			return nil
		}
		out := rpcError(err)
		if out.Code() == connect.CodeInternal || out.Code() == connect.CodeUnavailable {
			slog.Error("请求处理失败", "procedure", spec.Procedure, "code", out.Code().String(), "error", err)
		}
		return out
	}
}

func rpcError(err error) *connect.Error {
	var ce *connect.Error
	var code connect.Code
	switch {
	case errors.As(err, &ce):
		return ce
	case errors.As(err, new(library.Invalid)):
		return invalid(err)
	case errors.Is(err, context.Canceled):
		code = connect.CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		code = connect.CodeDeadlineExceeded
	case errors.Is(err, store.ErrNotFound), errors.Is(err, auth.ErrNotFound), errors.Is(err, auth.ErrMCPKeyNotFound), errors.Is(err, auth.ErrMCPProfile):
		code = connect.CodeNotFound
	case errors.As(err, new(store.NameTaken)), errors.Is(err, auth.ErrSetupDone):
		code = connect.CodeAlreadyExists
	case errors.Is(err, store.ErrConflict), errors.Is(err, update.ErrChanged), errors.Is(err, update.ErrBusy):
		code = connect.CodeAborted
	case errors.Is(err, auth.ErrSession), errors.Is(err, auth.ErrPassword), errors.Is(err, auth.ErrSetupCode):
		code = connect.CodeUnauthenticated
	case errors.Is(err, auth.ErrThrottled):
		code = connect.CodeResourceExhausted
	case errors.Is(err, auth.ErrInvalidPassword), errors.Is(err, auth.ErrSamePassword):
		code = connect.CodeInvalidArgument
	case errors.Is(err, auth.ErrCurrentOnly), errors.Is(err, auth.ErrSetupRequired),
		errors.Is(err, store.ErrGone), errors.As(err, new(store.InUse)):
		code = connect.CodeFailedPrecondition
	case errors.Is(err, update.ErrDisabled), errors.Is(err, auth.ErrCurrentPassword):
		code = connect.CodePermissionDenied
	case errors.Is(err, update.ErrCheck), errors.Is(err, update.ErrPackage):
		code = connect.CodeUnavailable
	case errors.Is(err, store.ErrStorage), errors.Is(err, update.ErrInstall), errors.Is(err, update.ErrVerify), errors.Is(err, update.ErrData),
		errors.Is(err, update.ErrRollback), errors.Is(err, logs.ErrCrash):
		code = connect.CodeInternal
	default:
		// Unclassified causes are for the server log only.
		return connect.NewError(connect.CodeInternal, "处理失败，详情见日志").WithCause(err)
	}
	return connect.NewError(code, err.Error()).WithCause(err)
}

func badRequest(msg string) error { return connect.NewError(connect.CodeInvalidArgument, msg) }

// invalid refuses a spec for what is wrong with it, and says of a filter, a node
// or a script which one it is and where: the panel shows it there.
func invalid(err error) *connect.Error {
	if bad := (*source.NodeError)(nil); errors.As(err, &bad) {
		return withDetail(connect.CodeInvalidArgument, err.Error(), &v1.InvalidNode{Name: bad.Name, Key: bad.Key, Reason: bad.Reason})
	}
	if rule := (*node.RuleError)(nil); errors.As(err, &rule) {
		return withDetail(connect.CodeInvalidArgument, rule.Err.Error(), &v1.InvalidRule{Key: rule.Key})
	}
	if none := (*source.NoneLeft)(nil); errors.As(err, &none) {
		return withDetail(connect.CodeInvalidArgument, err.Error(), &v1.InvalidRule{Key: none.Key})
	}
	if bad := (*download.ScriptError)(nil); errors.As(err, &bad) {
		return withDetail(connect.CodeInvalidArgument, err.Error(), &v1.InvalidScript{Line: int32(bad.Line)})
	}
	return connect.NewError(connect.CodeInvalidArgument, err.Error())
}

func withDetail(code connect.Code, message string, data proto.Message) *connect.Error {
	detail, err := connectproto.NewErrorDetail(data)
	if err != nil {
		return connect.NewError(connect.CodeInternal, "无法编码错误详情").WithCause(err)
	}
	return connect.NewError(code, message).WithDetail(detail)
}

func mapSlice[T, U any](list []T, convert func(T) U) []U {
	out := make([]U, len(list))
	for i, item := range list {
		out[i] = convert(item)
	}
	return out
}

func mapValues[T, U any](values map[string]T, convert func(T) U) map[string]U {
	out := make(map[string]U, len(values))
	for key, item := range values {
		out[key] = convert(item)
	}
	return out
}

// These small tables also define which incoming enum values are supported.
func enumKey[K comparable, V comparable](table map[K]V, value V) (K, bool) {
	for key, v := range table {
		if v == value {
			return key, true
		}
	}
	var zero K
	return zero, false
}
