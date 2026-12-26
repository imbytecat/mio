// Package mihomotest hands what Mio writes to the official Mihomo, and has the
// source of the same version at hand. Mio has no code of Mihomo, so this is how
// tests know that they agree. MIO_TEST_MIHOMO is the path of the program, as
// `mise run test:mihomo` sets it; the tests that need it are skipped without.
package mihomotest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Program is the path of Mihomo. It skips the test when there is none.
func Program(t testing.TB) string {
	t.Helper()
	bin := os.Getenv("MIO_TEST_MIHOMO")
	if bin == "" {
		t.Skip("MIO_TEST_MIHOMO not set")
	}
	return bin
}

// command runs Mihomo. It reads some settings for IPv6 only on a computer that
// has an address for that, unless it is told not to look.
func command(ctx context.Context, t testing.TB, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(ctx, Program(t), args...)
	cmd.Env = append(os.Environ(), "SKIP_SYSTEM_IPV6_CHECK=true")
	return cmd
}

// Accepts has Mihomo read a config, and fails the test with what it says when
// it does not take it.
func Accepts(t testing.TB, what string, config []byte) {
	t.Helper()
	if err := Check(t, t.TempDir(), config); err != nil {
		t.Errorf("%s: %v", what, err)
	}
}

// Check has Mihomo read a config, and returns what it says when it does not
// take it. The directory is where it looks for its files.
func Check(t testing.TB, dir string, config []byte) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	if out, err := command(ctx, t, "-t", "-d", dir, "-f", file(t, config)).CombinedOutput(); err != nil {
		return fmt.Errorf("Mihomo refuses it: %w\n%s", err, bytes.TrimSpace(out))
	}
	return nil
}

// Start has Mihomo work with a config until the test ends. It returns once
// Mihomo is ready.
func Start(t testing.TB, dir string, config []byte, ready func() bool) {
	t.Helper()
	var log bytes.Buffer
	cmd := command(context.Background(), t, "-d", dir, "-f", file(t, config))
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	stop := func() { _ = cmd.Process.Kill(); <-done }
	t.Cleanup(stop)
	for deadline := time.After(30 * time.Second); !ready(); {
		select {
		case <-done:
			t.Fatalf("Mihomo stopped:\n%s", log.Bytes())
		case <-deadline:
			stop()
			t.Fatalf("Mihomo is not ready:\n%s", log.Bytes())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func file(t testing.TB, config []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, config, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// Groups starts Mihomo with a config, which must not listen on anything
// itself, and lists the members it has in every group.
func Groups(t testing.TB, config []byte) map[string][]string {
	t.Helper()
	api := fmt.Sprintf("127.0.0.1:%d", FreePort(t))
	var answer struct {
		Proxies map[string]struct{ All []string }
	}
	config = append(bytes.Clone(config), "\nexternal-controller: "+api+"\n"...)
	Start(t, t.TempDir(), config, func() bool {
		res, err := http.Get("http://" + api + "/proxies")
		if err != nil {
			return false
		}
		defer res.Body.Close()
		if err := json.NewDecoder(res.Body).Decode(&answer); err != nil {
			t.Fatal(err)
		}
		// It answers before it has gone through the config.
		return answer.Proxies["GLOBAL"].All != nil
	})
	out := map[string][]string{}
	for name, p := range answer.Proxies {
		if p.All != nil {
			out[name] = p.All
		}
	}
	return out
}

// Download gets a file from the network, once: it is kept for later tests.
func Download(t testing.TB, address string) []byte {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(cache, "mio-test", url.PathEscape(address))
	if body, err := os.ReadFile(file); err == nil {
		return body
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s: %s", address, res.Status)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return body
}

// FreePort is a port of this machine nothing listens on, neither for TCP nor
// for UDP. It is below those that systems give to connections, so it should
// still be free when Mihomo gets to it, and no other test is given it until
// this one ends. Packages are tested in processes of their own, all at the
// same time, so a directory marks the port as taken.
func FreePort(t testing.TB) int {
	t.Helper()
	for range 100 {
		port := 10000 + rand.IntN(20000)
		taken := filepath.Join(os.TempDir(), fmt.Sprintf("mio-test-port-%d", port))
		if os.Mkdir(taken, 0o700) != nil {
			continue
		}
		t.Cleanup(func() { _ = os.Remove(taken) })
		address := fmt.Sprintf("127.0.0.1:%d", port)
		l, err := net.Listen("tcp", address)
		if err != nil {
			continue
		}
		conn, err := net.ListenPacket("udp", address)
		l.Close()
		if err == nil {
			conn.Close()
			return port
		}
	}
	t.Fatal("no port is free")
	return 0
}
