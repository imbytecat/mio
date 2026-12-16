package server

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
)

func TestPanelProceduresRequireLogin(t *testing.T) {
	f := newFixture(t)
	for spec := range f.server.panelRPC().Specs() {
		switch spec.Procedure {
		case rpc.SessionServiceGetSessionProcedure, rpc.SessionServiceLoginProcedure,
			rpc.SessionServiceSetupProcedure, rpc.SessionServiceLogoutProcedure:
			continue
		case rpc.SystemServiceWatchLogsProcedure:
			// Streaming status is tested by TestLogsNeedLogin.
			continue
		}
		t.Run(spec.Procedure, func(t *testing.T) {
			res, err := f.client.Do(f.jsonRequest(spec.Procedure, "{}"))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusUnauthorized || res.Header.Get("Cache-Control") != "no-store" {
				t.Errorf("anonymous response %d, cache %q", res.StatusCode, res.Header.Get("Cache-Control"))
			}
		})
	}
}

func TestUnexpectedErrorsStayLocal(t *testing.T) {
	cause := errors.New("internal details")
	result := rpcError(cause)
	if result.Code() != connect.CodeInternal || result.Message() == cause.Error() || !errors.Is(result, cause) {
		t.Fatalf("unexpected error handling: %v", result)
	}
}

// An in-process consumer can select one operation without forwarding an
// administrator's browser session or granting other operations on the service.
func TestScopedInProcessClient(t *testing.T) {
	readOnly := connect.NewServer(rpcErrors, func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			if spec.Procedure != rpc.ConfigServiceResolveProcedure {
				return connect.NewError(connect.CodePermissionDenied, "未授权的操作")
			}
			return next(ctx, spec, stream)
		}
	})
	rpc.RegisterConfigServiceHandler(readOnly, &Server{})
	client := rpc.NewConfigServiceClient(connect.NewClient(connectinprocess.New(readOnly)))
	got, err := client.Resolve(t.Context(), &v1.ResolveRequest{Target: "www.example.org", Text: "rules:\n  - DOMAIN-SUFFIX,example.org,REJECT\n  - MATCH,DIRECT\n"})
	if err != nil || got.GetMatch().GetTarget() != "REJECT" {
		t.Fatalf("resolve: %v, %v", got, err)
	}
	if _, err := client.Adopt(t.Context(), &v1.AdoptRequest{}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("ungranted operation: %v", err)
	}
}

func TestTemplateSelectionValidatedBeforeImport(t *testing.T) {
	f := newFixture(t)
	f.login()
	fail(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "empty"}, connect.CodeInvalidArgument)
	fail(f, f.CreateProfile, &v1.CreateProfileRequest{Name: "stale", Input: &v1.CreateProfileRequest_Template{
		Template: &v1.TemplateSelection{Id: "recommended", SourceIds: []string{"missing"}},
	}}, connect.CodeInvalidArgument)
	if got := call(f, f.ListRuleSets, &v1.ListRuleSetsRequest{}); len(got.RuleSets) != 0 {
		t.Fatal("a failed selection populated the shared library")
	}
}
