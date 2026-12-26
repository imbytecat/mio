package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/logs"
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

// Mio reads no long requests of anyone who has not signed in.
func TestAnonymousRequestsAreShort(t *testing.T) {
	f := newFixture(t)
	body := `{"unknown":"` + strings.Repeat("x", maxAuthBytes) + `"}`
	for _, procedure := range []string{rpc.SessionServiceGetSessionProcedure, rpc.SessionServiceLogoutProcedure,
		rpc.SessionServiceLoginProcedure, rpc.SessionServiceSetupProcedure} {
		res, err := f.client.Do(f.jsonRequest(procedure, body))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusTooManyRequests {
			t.Errorf("%s: %d", procedure, res.StatusCode)
		}
	}
}

func TestUnexpectedErrorsStayLocal(t *testing.T) {
	cause := errors.New("internal details")
	result := rpcError(cause)
	if result.Code() != connect.CodeInternal || result.Message() == cause.Error() || !errors.Is(result, cause) {
		t.Fatalf("unexpected error handling: %v", result)
	}
}

func TestCrashesAreAnswered(t *testing.T) {
	crash := rpcErrors(func(context.Context, connect.Spec, connect.ServerStream) error { panic("broken") })
	err := crash(t.Context(), connect.Spec{}, nil)
	if connect.CodeOf(err) != connect.CodeInternal || !strings.Contains(err.Error(), logs.ErrCrash.Error()) {
		t.Fatalf("answer: %v", err)
	}
}

// An in-process consumer can select one operation without forwarding an
// administrator's browser session or granting other operations on the service.
func TestScopedInProcessClient(t *testing.T) {
	readOnly := connect.NewServer(rpcErrors, agentPolicy(auth.MCPInspect))
	rpc.RegisterConfigServiceHandler(readOnly, newFixture(t).server)
	client := rpc.NewConfigServiceClient(connect.NewClient(connectinprocess.New(readOnly)))
	got, err := client.Resolve(t.Context(), &v1.ResolveRequest{Destination: "www.example.org", Text: "rules:\n  - DOMAIN-SUFFIX,example.org,REJECT\n  - MATCH,DIRECT\n"})
	if err != nil || got.GetMatch().GetOutbound() != "REJECT" {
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
