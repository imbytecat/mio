// Command mio serves the panel, its API and the configs of devices. As
// "mio reset-password" it sets a new administrator password.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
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

func panelURL(addr *net.TCPAddr) string {
	if addr.IP.IsUnspecified() {
		return fmt.Sprintf("http://127.0.0.1:%d/", addr.Port)
	}
	return "http://" + addr.String() + "/"
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "reset-password" {
		if err := resetPassword(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, `用法：
  mio [选项]
  mio reset-password    设置新的管理员密码

选项（也可用环境变量 MIO_LISTEN、MIO_DATA、MIO_LOG_LEVEL 和 MIO_LOG_FORMAT）：
`)
		flag.PrintDefaults()
	}
	showVersion := flag.Bool("version", false, "显示版本后退出")
	check := flag.Bool("check", false, "检查此版本能否读取现有的数据库后退出")
	addr := flag.String("listen", envOr("MIO_LISTEN", "127.0.0.1:8787"), "监听地址")
	dir := dataFlag(flag.CommandLine)
	logLevel := flag.String("log-level", envOr("MIO_LOG_LEVEL", "info"), "日志级别：debug、info、warn 或 error")
	logFormat := flag.String("log-format", envOr("MIO_LOG_FORMAT", "text"), "日志格式：text 或 json")
	flag.Parse()
	if *showVersion {
		fmt.Println("Mio", version)
		return
	}
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	level, err := logs.ParseLevel(*logLevel)
	if err == nil {
		err = logs.Setup(os.Stderr, level, *logFormat)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	// The updater asks a new program for this, with the arguments it will be
	// started with, before it gives up the old one.
	if *check {
		if err := store.Check(*dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("数据库可以使用")
		return
	}
	updates := update.New(version)
	updated, err := run(*addr, *dir, updates)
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

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func dataFlag(flags *flag.FlagSet) *string {
	return flags.String("data", envOr("MIO_DATA", "data"), "数据目录")
}

// run serves the panel and the devices until it is told to stop, or an update
// is there to go on with.
func run(addr, dir string, updates *update.Manager) (updated bool, err error) {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return false, err
	}
	defer listener.Close()
	st, err := store.Open(dir, true)
	if err != nil {
		return false, err
	}
	defer st.Close()
	a, err := auth.New(st.DB())
	if err != nil {
		return false, err
	}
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
	srv := server.New(ctx, st, lib, a, web.FS(), updates)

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

	base := panelURL(listener.Addr().(*net.TCPAddr))
	code, err := a.SetupCode()
	if err != nil {
		return false, err
	}
	data, _ := filepath.Abs(dir)
	slog.Info("Mio 已启动", "version", version, "listen", listener.Addr().String(), "panel", base, "data", data,
		"log_level", logs.LevelName(logs.Level()))
	// The setup link is for whoever reads the terminal, not for the log.
	if code != "" {
		fmt.Fprintf(os.Stderr, "Mio %s 首次启动，请在 %.0f 分钟内打开下面的链接设置管理员密码：\n%s#setup=%s\n如果打不开，请用能访问的地址打开 Mio，再粘贴这个链接。请勿转发。\n",
			version, auth.SetupLifetime.Minutes(), base, code)
	}
	keeping.Go(func() { lib.KeepCurrent(ctx) })
	if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return false, err
	}
	<-done
	return updated, nil
}
