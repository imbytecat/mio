// Package kerneltest hands what Mio writes to the official programs of the
// clients. Mio has no code of theirs, so this is how tests know that they
// agree. Set the variables below to the programs, as `mise run test:kernel`
// does; the tests that need one that is not set are skipped.
package kerneltest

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

// Kernel is one of the programs.
type Kernel struct {
	// Name is how messages call it, Env where the path of it comes from.
	Name, Env string
	// ext is what the names of its configs end in.
	ext string
	// check are the arguments for reading a config, and run those for
	// working with it, if a test can have that.
	check, run func(dir, file string) []string
}

var (
	Mihomo = Kernel{Name: "Mihomo", Env: "MIO_TEST_MIHOMO", ext: ".yaml",
		check: func(dir, file string) []string { return []string{"-t", "-d", dir, "-f", file} },
		run:   func(dir, file string) []string { return []string{"-d", dir, "-f", file} }}
	SingBox = Kernel{Name: "sing-box", Env: "MIO_TEST_SINGBOX", ext: ".json",
		check: func(dir, file string) []string { return []string{"check", "-D", dir, "-c", file} },
		run:   func(dir, file string) []string { return []string{"run", "-D", dir, "-c", file} }}
	// Dae takes over the network of the whole machine when it runs.
	Dae = Kernel{Name: "dae", Env: "MIO_TEST_DAE", ext: ".dae",
		check: func(_, file string) []string { return []string{"validate", "-c", file} }}
)

// Program is the path of the kernel. It skips the test when there is none.
func (k Kernel) Program(t testing.TB) string {
	t.Helper()
	bin := os.Getenv(k.Env)
	if bin == "" {
		t.Skip(k.Env + " not set")
	}
	return bin
}

// Accepts has the kernel read a config, and fails the test with what it says
// when it does not take it.
func (k Kernel) Accepts(t testing.TB, what string, config []byte) {
	t.Helper()
	if err := k.Check(t, t.TempDir(), config); err != nil {
		t.Errorf("%s: %v", what, err)
	}
}

// Check has the kernel read a config, and returns what it says when it does
// not take it. The directory is where it looks for its files.
func (k Kernel) Check(t testing.TB, dir string, config []byte) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, k.Program(t), k.check(dir, k.file(t, config))...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s refuses it: %w\n%s", k.Name, err, bytes.TrimSpace(out))
	}
	return nil
}

// Start has the kernel work with a config until the test ends. It returns
// once the kernel is ready.
func (k Kernel) Start(t testing.TB, dir string, config []byte, ready func() bool) {
	t.Helper()
	var log bytes.Buffer
	cmd := exec.Command(k.Program(t), k.run(dir, k.file(t, config))...)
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
			t.Fatalf("%s stopped:\n%s", k.Name, log.Bytes())
		case <-deadline:
			stop()
			t.Fatalf("%s is not ready:\n%s", k.Name, log.Bytes())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// file writes a config that only the user can read, as dae wants it.
func (k Kernel) file(t testing.TB, config []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "config"+k.ext)
	if err := os.WriteFile(file, config, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// Download gets a file from the network, once: it is kept for later tests.
func Download(t testing.TB, address string) []byte {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(cache, "mio-kernel-test", url.PathEscape(address))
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
// still be free when a kernel gets to it, and no other test is given it until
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

// Groups starts Mihomo with a config, which must not listen on anything
// itself, and lists the members it has in every group.
func Groups(t testing.TB, config []byte) map[string][]string {
	t.Helper()
	api := fmt.Sprintf("127.0.0.1:%d", FreePort(t))
	var answer struct {
		Proxies map[string]struct{ All []string }
	}
	config = append(bytes.Clone(config), "\nexternal-controller: "+api+"\n"...)
	Mihomo.Start(t, t.TempDir(), config, func() bool {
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
