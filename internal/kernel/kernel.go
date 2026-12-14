// Package kernel checks generated subscriptions with a separate Mihomo process.
package kernel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Kernel struct {
	binary, home, version string
	slot                  chan struct{}
}

var versionPattern = regexp.MustCompile(`(?m)^Mihomo (?:Meta )?(v[0-9]+\.[0-9]+\.[0-9]+)\b`)

// Open enables full checks only for an explicitly configured executable.
func Open(binary, dataDir string) (*Kernel, error) {
	if binary == "" {
		return nil, nil
	}
	path, err := exec.LookPath(binary)
	if err != nil {
		return nil, errors.New("找不到可执行的 Mihomo，请检查内核路径")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output, err := run(ctx, path, nil, "-v")
	match := versionPattern.FindSubmatch(output)
	if err != nil || match == nil {
		return nil, errors.New("无法读取 Mihomo 版本，请检查内核能否启动")
	}
	home, err := filepath.Abs(filepath.Join(dataDir, "kernel"))
	if err != nil || os.MkdirAll(home, 0700) != nil {
		return nil, errors.New("无法创建 Mihomo 数据目录，请检查写入权限")
	}
	return &Kernel{binary: path, home: home, version: string(match[1]), slot: make(chan struct{}, 1)}, nil
}

func (k *Kernel) Version() string {
	if k == nil {
		return ""
	}
	return k.version
}

// Check shares the Geo data directory across checks. Only one process at
// a time may initialize the files in it. Canceled requests also leave the queue.
func (k *Kernel) Check(ctx context.Context, body []byte) error {
	// With empty stdin Mihomo falls back to reading a file from its environment.
	if len(bytes.TrimSpace(body)) == 0 {
		return errors.New("无法校验空配置")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case k.slot <- struct{}{}:
		defer func() { <-k.slot }()
	}
	// The subscription contains credentials. Keep it out of argv and off disk.
	out, err := run(ctx, k.binary, body, "-t", "-d", k.home, "-f", "-")
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() < 0 {
		return errors.New("无法运行 Mihomo 校验，请检查内核是否可用")
	}
	return rejection(out)
}

// Diagnostics can echo any part of the subscription. Only extract positions
// determined by the parser and present them as one-based indices.
var position = regexp.MustCompile(`level=(?:error|fatal) msg="(?:proxy ([0-9]{1,8}):|rules\[([0-9]{1,8})\])`)

func rejection(output []byte) error {
	if match := position.FindSubmatch(output); match != nil {
		if match[1] != nil {
			i, _ := strconv.Atoi(string(match[1]))
			return fmt.Errorf("Mihomo 无法读取第 %d 个节点，请检查协议和必填参数", i+1)
		}
		i, _ := strconv.Atoi(string(match[2]))
		return fmt.Errorf("Mihomo 无法读取第 %d 条规则，请检查匹配条件和目标组", i+1)
	}
	return errors.New("Mihomo 校验失败，请检查配置格式、代理组引用和 Geo 数据")
}

// Drain both pipes even if a broken config causes very verbose output.
type diagnostics []byte

func (d *diagnostics) Write(p []byte) (int, error) {
	n := min(len(p), 32*1024-len(*d))
	*d = append(*d, p[:n]...)
	return len(p), nil
}

func run(ctx context.Context, path string, input []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = time.Second
	// CLASH_CONFIG_STRING takes precedence even over an explicit -f flag.
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if !strings.HasPrefix(key, "CLASH_") && !strings.HasSuffix(key, "_TOKEN") && key != "SAFE_PATHS" && key != "SKIP_SAFE_PATH_CHECK" {
			cmd.Env = append(cmd.Env, item)
		}
	}
	var out diagnostics
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out, err
}
