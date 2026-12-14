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

	"github.com/imbytecat/mio/internal/engine"
	"github.com/imbytecat/mio/internal/kernel"
	"github.com/imbytecat/mio/internal/service"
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
		fmt.Fprintln(os.Stderr, "用法：mio [选项] 或 mio reset-password [-data 数据目录]")
		flag.PrintDefaults()
	}
	showVersion := flag.Bool("version", false, "print the Mio version and exit")
	addr := flag.String("listen", "127.0.0.1:8787", "HTTP listen address")
	dir := flag.String("data", defaultDataDir, "private SQLite and Geo data directory")
	binary := flag.String("mihomo", "", "optional Mihomo executable for full checks during preview")
	flag.Parse()
	if *showVersion {
		fmt.Println("Mio", version)
		return
	}
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()
	k, err := kernel.Open(*binary, *dir)
	if err != nil {
		log.Fatal(err)
	}
	s, err := service.Open(*dir, engine.Seed, &http.Client{Timeout: 12 * time.Second}, k)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := http.Server{Handler: s.Handler(web.FS()), ReadHeaderTimeout: 8 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
		}
	}()
	base := panelURL(listener.Addr().(*net.TCPAddr))
	code, err := s.SetupCode()
	if err != nil {
		log.Fatal(err)
	}
	if code != "" {
		fmt.Fprintf(os.Stderr, "首次启动，请在 %.0f 分钟内打开一次性链接设置管理员密码。请勿转发。\n%s#setup=%s\n", service.SetupLifetime.Minutes(), base, code)
	} else {
		log.Printf("Mio 管理面板 %s", base)
	}
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-finished
}
