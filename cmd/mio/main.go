package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/server"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/upstream"
	"github.com/imbytecat/mio/web"
)

var version = "dev"

const defaultDataDir = "data"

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
		fmt.Fprintln(os.Stderr, "用法：mio [选项]，或 mio reset-password [-data 数据目录]")
		flag.PrintDefaults()
	}
	showVersion := flag.Bool("version", false, "显示版本后退出")
	addr := flag.String("listen", "127.0.0.1:8787", "监听地址")
	dir := flag.String("data", defaultDataDir, "数据目录（SQLite 数据库）")
	flag.Parse()
	if *showVersion {
		fmt.Println("Mio", version)
		return
	}
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*addr, *dir); err != nil {
		log.Fatal(err)
	}
}

func run(addr, dir string) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	if removed, err := store.RemoveLegacy(dir); err != nil {
		log.Printf("无法删除旧版数据库 mio.db：%v", err)
	} else if removed {
		log.Print("已删除 v2 及更早版本的数据库 mio.db，旧数据不再沿用，请重新设置。")
	}
	st, err := store.Open(dir, true)
	if err != nil {
		return err
	}
	defer st.Close()
	a, err := auth.New(st.DB())
	if err != nil {
		return err
	}
	defer a.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Each download sets its own deadline.
	fetcher := upstream.New(ctx, st, &http.Client{})
	srv := server.New(st, a, fetcher, web.FS())
	go srv.KeepFresh(ctx)

	httpServer := http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if httpServer.Shutdown(shutdown) != nil {
			httpServer.Close()
		}
	}()

	base := panelURL(listener.Addr().(*net.TCPAddr))
	code, err := a.SetupCode()
	if err != nil {
		return err
	}
	if code != "" {
		fmt.Fprintf(os.Stderr, "Mio %s 首次启动：请在 %.0f 分钟内打开下面的链接设置管理员密码（请勿转发）。\n%s#setup=%s\n",
			version, auth.SetupLifetime.Minutes(), base, code)
	} else {
		log.Printf("Mio %s 已启动：%s", version, base)
	}
	if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}
