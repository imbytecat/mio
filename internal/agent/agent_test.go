package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/logs"
)

var update = flag.Bool("update", false, "write the golden files anew")

// connected is an agent that uses a server without a key.
func connected(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	here, there := mcp.NewInMemoryTransports()
	if _, err := server.Connect(t.Context(), there, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(t.Context(), here, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

// listed are the tools for a kind of keys.
func listed(t *testing.T, k kind) []*mcp.Tool {
	t.Helper()
	server := newServer(Backend{Version: "1.0.0", Serve: func(policy connect.ServerInterceptor) *connect.Server { return connect.NewServer(policy) }}, k)
	list, err := connected(t, server).ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return list.Tools
}

// All an agent knows of Mio is what is in testdata/tools.txt.
func TestTools(t *testing.T) {
	var b strings.Builder
	last := map[string]string{}
	for _, access := range auth.MCPAccesses {
		k := kind{access: access}
		fmt.Fprintf(&b, "# %s\n\n%s\n\n", access, k.instructions())
		for _, tool := range listed(t, k) {
			if last[tool.Name] != tool.Description {
				describe(&b, tool)
			}
			last[tool.Name] = tool.Description
		}
		k.single = true
		for _, tool := range listed(t, k) {
			if last[tool.Name] != tool.Description {
				fmt.Fprintf(&b, "## %s, for a single profile\n\n%s\n\n", tool.Name, tool.Description)
			}
		}
	}
	const file = "testdata/tools.txt"
	if *update {
		if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != string(want) {
		t.Errorf("the tools are not those of %s (-update writes it anew):\n%s", file, got)
	}
}

func describe(b *strings.Builder, tool *mcp.Tool) {
	hints := []string{"changes nothing"}
	if a := tool.Annotations; !a.ReadOnlyHint {
		if hints[0] = "adds"; *a.DestructiveHint {
			hints[0] = "overwrites"
		}
		if *a.OpenWorldHint {
			hints = append(hints, "downloads")
		}
	}
	fmt.Fprintf(b, "## %s: %s (%s)\n\n%s\n\n", tool.Name, tool.Title, strings.Join(hints, ", "), tool.Description)
	in, out := schemaIn(tool.InputSchema), schemaIn(tool.OutputSchema)
	in.describe(b, "", "in")
	out.describe(b, "", "out")
	b.WriteString("\n")
}

type schema struct {
	Type        any
	Description string
	Enum        []string
	Required    []string
	Properties  map[string]*schema
	Items       *schema
}

func schemaIn(v any) *schema {
	var s *schema
	text, _ := json.Marshal(v)
	json.Unmarshal(text, &s)
	return cmp.Or(s, &schema{})
}

func (s *schema) describe(b *strings.Builder, indent, way string) {
	for _, name := range slices.Sorted(maps.Keys(s.Properties)) {
		p := s.Properties[name]
		typ, inner := fmt.Sprint(p.Type), p
		if p.Items != nil {
			typ, inner = "list of "+fmt.Sprint(p.Items.Type), p.Items
		}
		if !slices.Contains(s.Required, name) {
			typ += "?"
		}
		fmt.Fprintf(b, "%s%s %s: %s", indent, way, name, typ)
		if len(p.Enum) > 0 {
			fmt.Fprintf(b, " %v", p.Enum)
		}
		if p.Description != "" {
			fmt.Fprintf(b, " // %s", p.Description)
		}
		b.WriteString("\n")
		inner.describe(b, indent+"  ", way)
	}
}

// More access is never fewer tools, and a key for a single profile has none for
// what takes all of them.
func TestToolsForOneProfile(t *testing.T) {
	names := func(k kind) []string {
		return mapSlice(listed(t, k), func(tool *mcp.Tool) string { return tool.Name })
	}
	var last []string
	for _, access := range auth.MCPAccesses {
		all, one := names(kind{access: access}), names(kind{access: access, single: true})
		for _, name := range last {
			if !slices.Contains(all, name) {
				t.Errorf("%s: no %s anymore", access, name)
			}
		}
		last = slices.Clone(all)
		without := slices.DeleteFunc(all, func(name string) bool { return slices.Contains(one, name) })
		var want []string
		if access.Allows(auth.MCPEdit) {
			want = []string{"mio_create_profile", "mio_delete_library_entry", "mio_delete_profile"}
		}
		if !slices.Equal(without, want) {
			t.Errorf("%s: without %v, want %v", access, without, want)
		}
	}
}

// What a key may do is decided again below the tools, for every operation there
// is: a new one is nobody's until it is listed.
func TestPolicy(t *testing.T) {
	var procedures []string
	protoregistry.GlobalFiles.RangeFilesByPackage("mio.v1", func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			service := file.Services().Get(i)
			for j := range service.Methods().Len() {
				procedures = append(procedures, "/"+string(service.FullName())+"/"+string(service.Methods().Get(j).Name()))
			}
		}
		return true
	})
	for procedure := range needs {
		if !slices.Contains(procedures, procedure) {
			t.Errorf("%s is no operation", procedure)
		}
	}
	for _, access := range auth.MCPAccesses {
		run := policy(access)(func(context.Context, connect.Spec, connect.ServerStream) error { return nil })
		for _, procedure := range procedures {
			least, listed := needs[procedure]
			err := run(t.Context(), connect.Spec{Procedure: procedure}, nil)
			if allowed := listed && access.Allows(least); allowed != (err == nil) || err != nil && connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Errorf("%s with access %v: %v", procedure, access, err)
			}
		}
	}
	// Nobody gets to sessions, keys and the system from here.
	for procedure := range needs {
		for _, service := range []string{"Session", "McpKey", "System", "Geo"} {
			if strings.Contains(procedure, "."+service+"Service/") {
				t.Errorf("agents can call %s", procedure)
			}
		}
	}
}

func TestToolsThatCrashAreAnswered(t *testing.T) {
	key := auth.MCPKey{ID: "1", Access: auth.MCPInspect}
	server := mcp.NewServer(&mcp.Implementation{Name: "mio"}, nil)
	add(&tools{kind: kindOf(key)}, server, tool{name: "broken", needs: auth.MCPInspect},
		func(context.Context, auth.MCPKey, struct{}) (struct{}, error) { panic("broken") })
	handler := handle(func(context.Context, string) (auth.MCPKey, error) { return key, nil }, 1<<20, func(kind) *mcp.Server { return server })
	srv := httptest.NewServer(handler)
	defer srv.Close()
	req, _ := http.NewRequest("POST", srv.URL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"broken","arguments":{}}}`))
	for name, value := range map[string]string{"Authorization": "Bearer any", "Accept": "application/json, text/event-stream",
		"Content-Type": "application/json", "MCP-Protocol-Version": "2025-11-25"} {
		req.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var reply struct{ Result mcp.CallToolResult }
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	if got := reply.Result; !got.IsError || len(got.Content) != 1 || got.Content[0].(*mcp.TextContent).Text != logs.ErrCrash.Error() {
		t.Errorf("answer: %+v", got)
	}
}

// A report has room for so much, and errors come first.
func TestIssues(t *testing.T) {
	list := slices.Repeat([]*v1.Diagnostic{{Level: v1.Severity_SEVERITY_WARNING, Line: 1, Message: "w"}}, maxIssues)
	list = append(list, &v1.Diagnostic{Level: v1.Severity_SEVERITY_ERROR, Line: 2, Message: "e", Fix: "adopt"})
	for access, fix := range map[auth.MCPAccess]string{auth.MCPRead: "请用户在面板中选择“整理”", auth.MCPEdit: fixTidy} {
		errs, warnings := (&tools{kind: kind{access: access}}).issues(&v1.Inspection{Diagnostics: list})
		if len(errs) != 1 || len(warnings) != maxIssues || errs[0].Message != "e" || errs[0].Fix != fix {
			t.Errorf("%s: errors %+v, %d warnings", access, errs, len(warnings))
		}
	}
	muted := &v1.Inspection{Diagnostics: []*v1.Diagnostic{{Message: "w", Fix: "udp"}}, Nodes: []*v1.Node{
		{Name: "a", Type: "ss", Provider: "机场"}, {Name: "b", Type: "ss", Provider: "机场"}, {Name: "c", Type: "trojan", Provider: "自建"},
		{Name: "d", Type: "ss", Provider: "好的", Udp: true}, {Name: "e", Type: "http", Provider: "网页"}}}
	_, warnings := (&tools{}).issues(muted)
	if got, want := warnings[0].Fix, "在 proxy-providers 中为“机场”、“自建”加上 override: {udp: true}"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLinesOf(t *testing.T) {
	for want, in := range map[string][2]string{
		"第 1 行":          {"a\nb\n", "a"},
		"第 1、1、3 行":      {"a a\nb\na\n", "a"},
		"第 2、4 行":        {"x\na\nb\na\nb\n", "a\nb\n"},
		"第 1、2、3、4、5 行":  {strings.Repeat("a\n", 5), "a"},
		"第 1、2、3、4、5 行等": {strings.Repeat("a\n", 6), "a"},
	} {
		if got := linesOf(in[0], in[1]); got != want {
			t.Errorf("%q in %q: %s, want %s", in[1], in[0], got, want)
		}
	}
}
