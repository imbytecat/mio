// Command mio serves the panel, its API and the configs of devices. Beside
// that, "mio backup" writes a backup, and "mio reset-password" sets a new
// administrator password.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/server"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/update"
	"github.com/imbytecat/mio/internal/upstream"
	"github.com/imbytecat/mio/web"
)

var version = "dev"

// commands are what mio does instead of serving, by its first argument.
var commands = map[string]func(args []string) error{
	"backup":         backup,
	"reset-password": resetPassword,
}

// option is a setting that can be given as -name or in the environment as
// MIO_NAME, which is how containers are told.
func option(flags *flag.FlagSet, name, value, usage string) *string {
	env := "MIO_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
	if v := os.Getenv(env); v != "" {
		value = v
	}
	return flags.String(name, value, usage+"（"+env+"）")
}

func dataOption(flags *flag.FlagSet) *string {
	return option(flags, "data", "data", "数据目录")
}

func main() {
	if len(os.Args) > 1 {
		if command, ok := commands[os.Args[1]]; ok {
			if err := command(os.Args[2:]); err != nil {
				log.SetFlags(0)
				log.Fatal(err)
			}
			return
		}
	}
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, `用法：
  mio [选项]            启动 Mio
  mio backup 文件       备份到文件
  mio reset-password    设置新的管理员密码

选项（括号中是对应的环境变量）：
`)
		flag.PrintDefaults()
	}
	listen := option(flag.CommandLine, "listen", "127.0.0.1:8787", "监听地址，0.0.0.0:8787 允许其他设备访问")
	address := option(flag.CommandLine, "url", "", "访问 Mio 的网址，例如 https://mio.example.com，用于生成链接")
	ipHeader := option(flag.CommandLine, "ip-header", "", "CDN 用来说明访问者 IP 的请求头，例如 CF-Connecting-IP")
	dir := dataOption(flag.CommandLine)
	logLevel := option(flag.CommandLine, "log-level", "info", "日志级别：debug、info、warn 或 error")
	logFormat := option(flag.CommandLine, "log-format", "text", "日志格式：text 或 json")
	check := flag.Bool("check", false, "检查能否使用这些选项和现有的数据，然后退出")
	showVersion := flag.Bool("version", false, "显示版本，然后退出")
	flag.Parse()
	if *showVersion {
		fmt.Println("Mio", version)
		return
	}
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	reachedAt, err := server.ParseAddress(*address)
	level, levelErr := logs.ParseLevel(*logLevel)
	if err = errors.Join(err, levelErr); err == nil {
		err = logs.Setup(os.Stderr, level, *logFormat)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := stepDown(*dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// The updater asks a new program for this, with the arguments it will be
	// started with, before it gives up the old one.
	if *check {
		if err := store.Check(*dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		update.Renew()
		fmt.Println("数据库可以使用")
		return
	}
	if debug.SetMemoryLimit(-1) == math.MaxInt64 {
		debug.SetMemoryLimit(memory)
	}
	updates := update.New(version)
	updated, err := run(*listen, *dir, server.Options{Address: reachedAt, IPHeader: *ipHeader}, updates)
	if err == nil {
		slog.Info("Mio 已关闭")
		if updated {
			err = updates.Restart()
		}
	}
	if err != nil {
		slog.Error("Mio 异常退出", "error", err)
		os.Exit(1)
	}
}

// memory is how much Mio tries to get by with. It uses a fraction of that, but
// for a moment when there are huge lists to read. GOMEMLIMIT sets another one.
const memory = 256 << 20

// run serves the panel and the devices until it is told to stop, or an update
// is there to go on with.
func run(listen, dir string, opts server.Options, updates *update.Manager) (updated bool, err error) {
	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return false, err
	}
	defer listener.Close()
	st, err := store.Open(dir)
	if err != nil {
		return false, err
	}
	defer st.Close()
	a := auth.New(st.DB())
	defer a.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// Each download sets its own deadline.
	fetcher := upstream.New(ctx, st, &http.Client{})
	lib := library.New(st, fetcher)
	var keeping sync.WaitGroup
	defer func() {
		// The database is in use until then.
		stop()
		keeping.Wait()
		fetcher.Wait()
	}()
	srv := server.New(ctx, st, lib, a, web.FS(), updates, opts)

	httpServer := http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute,
		ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelError)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
		case <-updates.Ready():
			updated = true
			stop()
		}
		slog.Info("正在关闭 Mio")
		// Docker waits ten seconds before it kills a container.
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdown); err != nil {
			slog.Warn("仍有请求未完成，强制关闭", "error", err)
			httpServer.Close()
		}
	}()

	code, err := a.SetupCode()
	if err != nil {
		return false, err
	}
	at, address := listener.Addr().(*net.TCPAddr), opts.Address
	// Listening everywhere, as in a container, does not tell where that is.
	if address == "" && !at.IP.IsUnspecified() {
		address = "http://" + at.String()
	}
	started := []any{"version", version, "listen", at.String()}
	if address != "" {
		started = append(started, "url", address)
	}
	data, _ := filepath.Abs(dir)
	slog.Info("Mio 已启动", append(started, "data", data, "log_level", logs.LevelName(logs.Level()))...)
	// The code is for whoever reads the terminal, not for the log.
	switch {
	case code == "":
	case address == "":
		fmt.Fprintln(os.Stderr, "第一次使用，请在浏览器中打开 Mio，用这个初始化码设置管理员密码："+code)
	default:
		fmt.Fprintln(os.Stderr, "第一次使用，请打开这个链接设置管理员密码："+address+"/#setup="+code)
	}
	keeping.Go(func() { lib.KeepCurrent(ctx) })
	if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return false, err
	}
	<-done
	return updated, nil
}
