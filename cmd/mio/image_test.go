package main

import (
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/imbytecat/mio/gen/mio/v1/miov1connect"
)

// The container image starts with whatever directory people give it, goes on
// as its owner, and does its commands beside that. This needs Docker, and the
// image that MIO_TEST_IMAGE names: mise run test:image.
func TestImage(t *testing.T) {
	image := os.Getenv("MIO_TEST_IMAGE")
	if image == "" {
		t.Skip("MIO_TEST_IMAGE is not set")
	}
	for name, c := range map[string]struct {
		// owner is whose the data directory is. A volume of its own has none.
		owner string
		args  []string
		runs  string
	}{
		"volume":                 {runs: "65532 65532"},
		"directory of root":      {owner: "uid=0,gid=0", runs: "65532 65532"},
		"directory of a user":    {owner: "uid=1234,gid=5678", runs: "1234 5678"},
		"started by that user":   {owner: "uid=1234,gid=5678", args: []string{"--user=1234:5678"}, runs: "1234 5678"},
		"volume, read-only root": {args: []string{"--read-only"}, runs: "65532 65532"},
		"new one in a volume":    {args: []string{"--env=MIO_DATA=/data/mio"}, runs: "65532 65532"},
		"new one of a user":      {owner: "uid=1234,gid=5678", args: []string{"--env=MIO_DATA=/data/mio"}, runs: "1234 5678"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			docker := func(stdin string, args ...string) string {
				t.Helper()
				cmd := exec.Command("docker", args...)
				cmd.Stdin = strings.NewReader(stdin)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
				}
				return strings.TrimSpace(string(out))
			}
			create, mount := []string{"volume", "create"}, "type=volume,dst=/data,src="
			if c.owner != "" {
				// What a directory of the host looks like from inside.
				create = append(create, "--opt=type=tmpfs", "--opt=device=tmpfs", "--opt=o=mode=0755,"+c.owner)
				mount = "volume-nocopy," + mount
			}
			volume := docker("", create...)
			defer docker("", "volume", "rm", volume)
			id := docker("", append(append([]string{"run", "--detach", "--publish=127.0.0.1::8787", "--mount=" + mount + volume}, c.args...), image)...)
			defer docker("", "rm", "--force", id)

			var log string
			for deadline := time.Now().Add(30 * time.Second); !strings.Contains(log, "初始化码"); time.Sleep(100 * time.Millisecond) {
				if log = docker("", "logs", id); time.Now().After(deadline) {
					t.Fatalf("not started:\n%s", log)
				}
			}
			_, process, _ := strings.Cut(docker("", "top", id, "-eo", "pid,uid,gid"), "\n")
			if user := strings.Join(strings.Fields(process)[1:], " "); user != c.runs {
				t.Errorf("runs as %s, want %s", user, c.runs)
			}
			if file := docker("", "exec", id, "/mio", "backup", "-"); !strings.HasPrefix(file, "SQLite format 3\x00") {
				t.Errorf("no backup: %.100q", file)
			}
			docker("correct horse\n", "exec", "--interactive", id, "/mio", "reset-password")
			// It writes down who signed in.
			at := docker("", "port", id, "8787")
			req, _ := http.NewRequest(http.MethodPost, "http://"+at+"/api"+miov1connect.SessionServiceLoginProcedure, strings.NewReader(`{"password":"correct horse"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Connect-Protocol-Version", "1")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("signing in: %s\n%s", resp.Status, docker("", "logs", id))
			}
		})
	}
}
