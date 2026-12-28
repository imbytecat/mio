package logs

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/slogtest"
	"time"
)

func TestRingKeepsTheNewestInOrder(t *testing.T) {
	r := newRecorder(slog.LevelInfo, 3)
	if got := r.since(0); len(got) != 0 {
		t.Fatalf("empty ring: %+v", got)
	}
	at := time.UnixMilli(1_700_000_000_000)
	for i, msg := range []string{"a", "b", "c", "d", "e"} {
		// The same time twice still gets increasing numbers.
		r.add(at.Add(time.Duration(i/2)*time.Millisecond), slog.LevelInfo, msg, nil)
	}
	got := r.since(0)
	if msgs(got) != "c d e" {
		t.Fatalf("kept %q", msgs(got))
	}
	for i := 1; i < len(got); i++ {
		if got[i].Seq <= got[i-1].Seq {
			t.Fatalf("sequence not increasing: %+v", got)
		}
	}
	if newer := r.since(got[0].Seq); msgs(newer) != "d e" {
		t.Errorf("after the first: %q", msgs(newer))
	}
	if newer := r.since(got[2].Seq); len(newer) != 0 {
		t.Errorf("after the last: %q", msgs(newer))
	}
	if got[0].Time != at.Add(time.Millisecond).UnixMilli() || got[0].Level != "info" {
		t.Errorf("entry: %+v", got[0])
	}
	// A restart starts from the clock, after anything it handed out before.
	later := newRecorder(slog.LevelInfo, 3)
	later.add(time.Now(), slog.LevelWarn, "x", nil)
	if e := later.since(got[2].Seq); len(e) != 1 || e[0].Level != "warn" {
		t.Errorf("after a restart: %+v", e)
	}
}

func msgs(entries []Entry) string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Msg)
	}
	return strings.Join(out, " ")
}

func TestRedact(t *testing.T) {
	cases := map[string]string{
		"mio_mcp_" + strings.Repeat("x", 43):                           "***",
		"https://sub.example.com/api/v1/client/subscribe?token=s3cr3t": "https://sub.example.com",
		"下载失败：http://user:pa55@10.0.0.1:8080/link/s3cr3t?x=1，已重试":      "下载失败：http://10.0.0.1:8080，已重试",
		`Get "https://example.com/s3cr3t": EOF`:                        `Get "https://example.com": EOF`,
		"HTTPS://EXAMPLE.COM/s3cr3t#frag":                              "https://EXAMPLE.COM",
		"https://[2001:db8::1]:8443/s3cr3t":                            "https://[2001:db8::1]:8443",
		"ss://YWVzLTEyOC1nY206czNjcjN0@1.1.1.1:8388#HK":                "ss://***",
		"1https://example.com/s3cr3t":                                  "1https://example.com",
		"vmess://eyJpZCI6InMzY3IzdCJ9":                                 "vmess://***",
		"GET /sub/S3CR3TTOKEN/geo/geosite":                             "GET /sub/***/geo/geosite",
		"/sub/S3CR3TTOKEN":                                             "/sub/***",
		"GET /sub//S3CR3TTOKEN/geo":                                    "GET /sub//***/geo",
		"/sub/.././S3CR3TTOKEN?x":                                      "/sub/.././***?x",
		"Authorization: Bearer s3cr3t.token-x":                         "Authorization: Bearer ***",
		"basic czNjcjN0OnBhc3M=":                                       "basic ***",
		"Mio 已启动":                                                      "Mio 已启动",
	}
	for in, want := range cases {
		if got := redact(in); got != want {
			t.Errorf("redact(%q) = %q, want %q", in, got, want)
		}
	}
}

// capture sets up logging into a buffer for the length of a test.
func capture(t *testing.T, level slog.Level, format string) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	if err := Setup(&buf, level, format); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Setup(&bytes.Buffer{}, slog.LevelInfo, "text") })
	return &buf
}

// Whoever can have something logged cannot fill the memory with it.
func TestLongTextIsCutShort(t *testing.T) {
	buf := capture(t, slog.LevelInfo, "text")
	long := strings.Repeat("长", 1<<20)
	slog.Info(long, "path", long, "error", errors.New(long), slog.Group("g", "x", long))
	entry := Recent(0)[0]
	for _, f := range append(entry.Attrs, Field{"msg", entry.Msg}) {
		if text, cut := strings.CutSuffix(f.Value, "…"); !cut || len(text) > maxText || strings.Trim(text, "长") != "" {
			t.Errorf("%s: %d bytes", f.Key, len(f.Value))
		}
	}
	if len(entry.Attrs) != 3 || buf.Len() > 5*maxText {
		t.Errorf("%d attributes, %d bytes written", len(entry.Attrs), buf.Len())
	}
}

func TestRecordsAreRedactedEverywhere(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			buf := capture(t, slog.LevelDebug, format)
			logger := slog.With("link", "https://sub.example.com/s3cr3t-with")
			logger.WithGroup("req").Info("下载 https://sub.example.com/path?token=s3cr3t-msg",
				"url", "https://u:s3cr3t-userinfo@sub.example.com/x",
				"path", "/sub/S3CR3TDEVICE/geo/geoip",
				"password", "s3cr3t-password",
				"Authorization", "Bearer s3cr3t-bearer",
				"cookie", "mio=s3cr3t-cookie",
				"header", http.Header{"Authorization": {"Bearer s3cr3t-header"}},
				"error", errors.New(`Get "https://sub.example.com/s3cr3t-error": timeout`),
				slog.Group("nested", "token", "s3cr3t-nested"),
				"count", 3,
			)
			log.Printf("std log https://sub.example.com/s3cr3t-std")
			out := buf.String()
			entries := Recent(0)
			data, _ := json.Marshal(entries)
			for _, where := range []string{out, string(data)} {
				if strings.Contains(where, "s3cr3t") || strings.Contains(where, "S3CR3T") {
					t.Fatalf("a secret leaked:\n%s", where)
				}
				for _, want := range []string{"sub.example.com", "/sub/***/geo/geoip", "std log"} {
					if !strings.Contains(where, want) {
						t.Errorf("missing %q in:\n%s", want, where)
					}
				}
			}
			if len(entries) != 2 {
				t.Fatalf("entries: %+v", entries)
			}
			got := map[string]string{}
			for _, f := range entries[0].Attrs {
				got[f.Key] = f.Value
			}
			want := map[string]string{
				"link":              "https://sub.example.com",
				"req.url":           "https://sub.example.com",
				"req.path":          "/sub/***/geo/geoip",
				"req.password":      "***",
				"req.Authorization": "***",
				"req.nested.token":  "***",
				"req.count":         "3",
				"req.error":         `Get "https://sub.example.com": timeout`,
			}
			for k, v := range want {
				if got[k] != v {
					t.Errorf("%s = %q, want %q", k, got[k], v)
				}
			}
			if entries[0].Msg != "下载 https://sub.example.com" || entries[1].Level != "info" {
				t.Errorf("entries: %+v", entries)
			}
		})
	}
}

func TestLevelDecidesWhatIsRecorded(t *testing.T) {
	buf := capture(t, slog.LevelWarn, "text")
	slog.Info("quiet")
	slog.Warn("loud")
	slog.Error("louder")
	if got := msgs(Recent(0)); got != "loud louder" {
		t.Errorf("kept %q", got)
	}
	if strings.Contains(buf.String(), "quiet") || Level() != slog.LevelWarn {
		t.Errorf("output: %s", buf)
	}
	if !strings.Contains(buf.String(), "level=WARN msg=loud") {
		t.Errorf("text output: %s", buf)
	}
}

func TestSetupRejectsUnknownFormats(t *testing.T) {
	if err := Setup(&bytes.Buffer{}, slog.LevelInfo, "xml"); err == nil {
		t.Error("xml accepted")
	}
	for in, want := range map[string]slog.Level{"debug": slog.LevelDebug, "INFO": slog.LevelInfo, "warn": slog.LevelWarn, "error": slog.LevelError} {
		if got, err := ParseLevel(in); err != nil || got != want {
			t.Errorf("ParseLevel(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := ParseLevel("verbose"); err == nil {
		t.Error("verbose accepted")
	}
	for level, want := range map[slog.Level]string{slog.LevelDebug: "debug", slog.LevelInfo + 2: "info", slog.LevelWarn: "warn", slog.LevelError + 4: "error"} {
		if got := LevelName(level); got != want {
			t.Errorf("LevelName(%v) = %q", level, got)
		}
	}
}

// The handler keeps the semantics of slog's own handlers.
func TestHandlerConformance(t *testing.T) {
	var buf bytes.Buffer
	h := &handler{out: slog.NewJSONHandler(&buf, nil), rec: newRecorder(slog.LevelInfo, keep)}
	results := func() []map[string]any {
		var out []map[string]any
		s := bufio.NewScanner(bytes.NewReader(buf.Bytes()))
		for s.Scan() {
			var m map[string]any
			if err := json.Unmarshal(s.Bytes(), &m); err != nil {
				t.Fatal(err)
			}
			out = append(out, m)
		}
		return out
	}
	if err := slogtest.TestHandler(h, results); err != nil {
		t.Fatal(err)
	}
}

func TestClientIP(t *testing.T) {
	cases := []struct {
		remote, forwarded, want string
	}{
		{"198.51.100.7:5000", "", "198.51.100.7"},
		// A client on the internet cannot choose what is logged.
		{"198.51.100.7:5000", "203.0.113.9", "198.51.100.7"},
		{"127.0.0.1:5000", "", "127.0.0.1"},
		{"127.0.0.1:5000", "203.0.113.9", "203.0.113.9"},
		{"172.17.0.1:5000", "1.2.3.4, 203.0.113.9, 10.0.0.2", "203.0.113.9"},
		{"[::1]:5000", "192.168.1.20", "192.168.1.20"},
		{"10.0.0.2:5000", "203.0.113.9:4711", "203.0.113.9"},
		{"10.0.0.2:5000", "garbage, 203.0.113.9", "203.0.113.9"},
		{"10.0.0.2:5000", "203.0.113.9, garbage", "10.0.0.2"},
		{"[::ffff:10.0.0.2]:5000", "", "10.0.0.2"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		// Proxies pass this one on as the client made it up.
		r.Header.Set("X-Real-IP", "1.2.3.4")
		if got := ClientIP(From(r, "")); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
		// Unless whoever runs Mio says that it can be trusted.
		if got := ClientIP(From(r, "x-real-ip")); got != "1.2.3.4" {
			t.Errorf("%+v: got %s from the header", c, got)
		}
		if got := ClientIP(From(r, "CF-Connecting-IP")); got != c.want {
			t.Errorf("%+v: got %s without the header", c, got)
		}
	}
}

func TestWatchNotifiesAllReadersAndResumes(t *testing.T) {
	old := current.Swap(newRecorder(slog.LevelInfo, 3))
	t.Cleanup(func() { current.Store(old) })
	initial, first := Watch(0)
	_, second := Watch(0)
	if len(initial) != 0 {
		t.Fatal("unexpected history")
	}
	r := current.Load()
	r.add(time.Now(), slog.LevelInfo, "one", nil)
	for _, ch := range []<-chan struct{}{first, second} {
		select {
		case <-ch:
		default:
			t.Fatal("subscriber missed event")
		}
	}
	rows, next := Watch(0)
	if msgs(rows) != "one" {
		t.Fatal("missing first entry")
	}
	select {
	case <-next:
		t.Fatal("notification was not rearmed")
	default:
	}
	for _, msg := range []string{"two", "three", "four", "five"} {
		r.add(time.Now(), slog.LevelInfo, msg, nil)
	}
	if got, _ := Watch(rows[0].Seq); msgs(got) != "three four five" {
		t.Fatal("incorrect history after resume")
	}
}
