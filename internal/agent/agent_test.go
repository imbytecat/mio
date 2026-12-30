package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/node"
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
			want = []string{"mio_create_profile", "mio_delete_library_entry", "mio_delete_profile", "mio_reorder"}
		}
		if access.Allows(auth.MCPPublish) {
			want = append(want, "mio_get_system", "mio_install_update", "mio_list_logs", "mio_save_geo_database",
				"mio_list_shares", "mio_save_share", "mio_delete_share")
			slices.Sort(want)
		}
		if !slices.Equal(without, want) {
			t.Errorf("%s: without %v, want %v", access, without, want)
		}
	}
}

// operations are all there are, by what they are called in requests.
func operations() map[string]protoreflect.MethodDescriptor {
	out := map[string]protoreflect.MethodDescriptor{}
	protoregistry.GlobalFiles.RangeFilesByPackage("mio.v1", func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			service := file.Services().Get(i)
			for j := range service.Methods().Len() {
				method := service.Methods().Get(j)
				out["/"+string(service.FullName())+"/"+string(method.Name())] = method
			}
		}
		return true
	})
	return out
}

// What a key may do is decided again below the tools, for every operation there
// is: a new one is nobody's until it is listed.
func TestPolicy(t *testing.T) {
	all := operations()
	for _, procedure := range slices.Concat(slices.Collect(maps.Keys(needs)), common) {
		if all[procedure] == nil || needs[procedure] == "" {
			t.Errorf("%s is no operation", procedure)
		}
	}
	for _, access := range auth.MCPAccesses {
		for _, single := range []bool{false, true} {
			run := policy(kind{access, single})(func(context.Context, connect.Spec, connect.ServerStream) error { return nil })
			for procedure := range all {
				least, listed := needs[procedure]
				err := run(t.Context(), connect.Spec{Procedure: procedure}, nil)
				allowed := listed && access.Allows(least) && !(single && slices.Contains(common, procedure))
				if allowed != (err == nil) || err != nil && connect.CodeOf(err) != connect.CodePermissionDenied {
					t.Errorf("%s with access %v, single %v: %v", procedure, access, single, err)
				}
			}
		}
	}
}

// Agents can do whatever people can in the panel: some tool makes every call
// there is, with everything that can be in it, unless it says here why not.
func TestAgentsCanDoWhatPeopleCan(t *testing.T) {
	without := map[string]string{
		"SessionService": "who gets into the panel is up to people",
		"McpKeyService":  "and so is what agents may do",

		"ProfileService/ListTemplates":   "mio_create_profile says which there are",
		"ConfigService/Adopt":            "a draft is tidied as it is saved",
		"ConfigService/ConvertNodes":     "sources and drafts take the links themselves",
		"ConfigService/ConvertRules":     "agents write the rules of Mihomo",
		"SourceService/GetSourceContent": "a script that agents try writes it on its console",
		"SystemService/WatchLogs":        "a tool has one answer, see ListLogs",

		"InspectRequest.preview_provider": "for the preview while someone edits a provider",
		"ListLogsRequest.after":           "for whoever has the ones before",
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	// called are the operations the tools use, and given the fields of messages
	// that they fill in. of has the messages the variables of a function are.
	called, given, of := map[string]bool{}, map[string]bool{}, map[string]string{}
	messageOf := func(typ ast.Expr) string {
		if message, ok := typ.(*ast.SelectorExpr); ok && fmt.Sprint(message.X) == "v1" {
			return message.Sel.Name
		}
		return ""
	}
	for _, name := range slices.DeleteFunc(files, func(name string) bool { return strings.HasSuffix(name, "_test.go") }) {
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				clear(of)
				for _, in := range n.Type.Params.List {
					if to, ok := in.Type.(*ast.StarExpr); ok {
						for _, name := range in.Names {
							of[name.Name] = messageOf(to.X)
						}
					}
				}
			case *ast.CallExpr:
				if f, ok := n.Fun.(*ast.SelectorExpr); ok {
					called[f.Sel.Name] = true
				}
			case *ast.AssignStmt:
				for i, to := range n.Lhs {
					value := n.Rhs[min(i, len(n.Rhs)-1)]
					switch to := to.(type) {
					case *ast.Ident:
						if made, ok := value.(*ast.UnaryExpr); ok {
							if made, ok := made.X.(*ast.CompositeLit); ok {
								of[to.Name] = messageOf(made.Type)
							}
						}
					case *ast.SelectorExpr:
						// It fills in nothing by setting it to "".
						if _, fixed := value.(*ast.BasicLit); !fixed {
							given[of[fmt.Sprint(to.X)]+"."+to.Sel.Name] = true
						}
					}
				}
			case *ast.CompositeLit:
				for _, e := range n.Elts {
					if field, ok := e.(*ast.KeyValueExpr); ok {
						given[messageOf(n.Type)+"."+fmt.Sprint(field.Key)] = true
					}
				}
			}
			return true
		})
	}
	excused := map[string]bool{}
	reason := func(name string) bool {
		_, ok := without[name]
		excused[name] = excused[name] || ok
		return ok
	}
	seen := map[protoreflect.FullName]bool{}
	var filled func(message protoreflect.MessageDescriptor)
	filled = func(message protoreflect.MessageDescriptor) {
		if seen[message.FullName()] {
			return
		}
		seen[message.FullName()] = true
		for i := range message.Fields().Len() {
			field, name := message.Fields().Get(i), ""
			for part := range strings.SplitSeq(string(field.Name()), "_") {
				name += strings.ToUpper(part[:1]) + part[1:]
			}
			in := string(message.Name())
			if of := field.ContainingOneof(); of != nil && !of.IsSynthetic() {
				in += "_" + name
			}
			if !reason(string(message.Name())+"."+string(field.Name())) && !given[in+"."+name] && !message.IsMapEntry() {
				t.Errorf("no tool fills in %s of %s", field.Name(), message.Name())
			}
			if field.Message() != nil {
				filled(field.Message())
			}
		}
	}
	for procedure, method := range operations() {
		service := string(method.Parent().Name())
		if reason(service) || reason(service+"/"+string(method.Name())) {
			if needs[procedure] != "" {
				t.Errorf("%s is not for agents, but they can call it", procedure)
			}
			continue
		}
		if needs[procedure] == "" || !called[string(method.Name())] {
			t.Errorf("no tool calls %s", procedure)
		}
		filled(method.Input())
	}
	for name := range without {
		if !excused[name] {
			t.Errorf("there is no %s", name)
		}
	}
}

// A source has every setting people can give it, and tells what it has, but for
// what may have a password in it.
func TestSourceSettings(t *testing.T) {
	read := func(text string) sourceSettings {
		t.Helper()
		// What agents say comes in by way of the decoder of the SDK.
		var got sourceSettings
		server := mcp.NewServer(&mcp.Implementation{Name: "mio"}, nil)
		mcp.AddTool(server, &mcp.Tool{Name: "read", InputSchema: inputOf[saveSourceArg]()},
			func(_ context.Context, _ *mcp.CallToolRequest, in saveSourceArg) (*mcp.CallToolResult, any, error) {
				got = in.Settings
				return nil, nil, nil
			})
		reply, err := connected(t, server).CallTool(t.Context(), &mcp.CallToolParams{Name: "read", Arguments: json.RawMessage(`{"settings": ` + text + `}`)})
		if err != nil || reply.IsError {
			t.Fatalf("%s: %+v, %v", text, reply, err)
		}
		return got
	}
	const everything = `{"interval":7200,"filter":"香港","exclude-filter":"测试","exclude-type":"ss","flag":"add",` +
		`"override":{"additional-prefix":"A ","additional-suffix":" B","proxy-name":[{"pattern":"a","target":"b"}],"udp":true,"tfo":false,"mptcp":true,` +
		`"skip-cert-verify":false,"support-x25519mlkem768":true},"proxy":"http://proxy.example.com:7890","header":{"User-Agent":["clash.meta"]},"variables":{"region":"US"}}`
	spec := &v1.SourceSpec{Name: "机场", Url: "https://airport.example/sub"}
	was := proto.CloneOf(spec)
	if err := read(everything).change(spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Set) != len(node.Settable)+1 {
		t.Errorf("there is no setting for some of %v", node.Settable)
	}
	settings, hidden := settingsOf(spec)
	if got := plain(settings); got != everything || hidden != nil {
		t.Errorf("tells %s, and %v is hidden", got, hidden)
	}

	// Null takes one away, and what is not there stays.
	full := proto.CloneOf(spec)
	if err := read(`{}`).change(spec); err != nil || !proto.Equal(spec, full) {
		t.Errorf("nothing changed %v, %v", spec, err)
	}
	if err := read(`{"interval":null,"override":{"udp":null,"additional-suffix":null}}`).change(spec); err != nil || spec.IntervalSeconds != 0 || spec.Suffix != "" ||
		spec.Prefix != "A " || len(spec.Set) != len(full.Set)-1 {
		t.Errorf("left %v, %v", spec, err)
	}
	if err := read(`{"interval":null,"filter":null,"exclude-filter":null,"exclude-type":null,"flag":null,"proxy":null,"header":null,"variables":null,"secrets":null,"override":{"additional-prefix":null,` +
		`"additional-suffix":null,"proxy-name":null,"udp":null,"tfo":null,"mptcp":null,"skip-cert-verify":null,"support-x25519mlkem768":null}}`).change(full); err != nil ||
		!proto.Equal(full, was) {
		t.Errorf("left %v, %v", full, err)
	}
	if err := read(`{"flag":"all"}`).change(spec); err == nil || err.Error() != "flag 仅支持 add 或 remove，当前为“all”" {
		t.Errorf("flag: %v", err)
	}

	// The others are changed by name, however that is written.
	spec = &v1.SourceSpec{Proxy: "http://me:secret@proxy.example.com:7890", Header: map[string]*v1.HeaderValues{
		"Authorization": {Values: []string{"secret"}}, "User-Agent": {Values: []string{"clash"}}}}
	settings, hidden = settingsOf(spec)
	if got := plain(settings); got != `{"header":{"User-Agent":["clash"]}}` || !slices.Equal(hidden, []string{"proxy", "header.Authorization"}) {
		t.Errorf("tells %s, and %v is hidden", got, hidden)
	}
	// So are the variables of a script, and some of them are secret.
	spec = &v1.SourceSpec{Kind: scripted, Script: "function main() {}", Variables: map[string]*v1.Variable{
		"user": {Value: "me"}, "region": {Value: "US"}, "password": {Value: "secret", Secret: true}, "token": {Value: "1", Secret: true}}}
	if settings, hidden = settingsOf(spec); plain(settings) != `{"variables":{"region":"US","user":"me"}}` || !slices.Equal(hidden, []string{"secrets.password", "secrets.token"}) {
		t.Errorf("tells %s, and %v is hidden", plain(settings), hidden)
	}
	for _, c := range []struct{ change, want string }{
		{`{"variables":{"user":null,"port":"80"},"secrets":{"token":"2"}}`, "password=secret! port=80 region=US token=2!"},
		// A secret is not told by calling it something else.
		{`{"variables":{"password":null},"secrets":{"region":null}}`, "password=secret! port=80 region=US token=2!"},
		{`{"variables":{"token":"3","region":null},"secrets":{"token":null,"region":"EU"}}`, "password=secret! port=80 region=EU! token=3"},
		{`{"variables":null}`, "password=secret! region=EU!"},
		{`{"variables":{"user":"me"},"secrets":null}`, "user=me"},
	} {
		if err := read(c.change).change(spec); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, name := range slices.Sorted(maps.Keys(spec.Variables)) {
			mark := ""
			if spec.Variables[name].Secret {
				mark = "!"
			}
			got = append(got, name+"="+spec.Variables[name].Value+mark)
		}
		if got := strings.Join(got, " "); got != c.want || spec.Script == "" {
			t.Errorf("%s: %s, want %s", c.change, got, c.want)
		}
	}
	spec = &v1.SourceSpec{Header: map[string]*v1.HeaderValues{"Authorization": {Values: []string{"secret"}}, "User-Agent": {Values: []string{"clash"}}}}
	if err := read(`{"header":{"authorization":null,"X-Token":["1"]}}`).change(spec); err != nil || len(spec.Header) != 2 ||
		spec.Header["X-Token"].GetValues()[0] != "1" || spec.Header["User-Agent"] == nil {
		t.Errorf("headers: %v, %v", spec.Header, err)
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
	if got, want := warnings[0].Fix, "在 proxy-providers 中为“机场”、“自建”添加 override: {udp: true}"; got != want {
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
