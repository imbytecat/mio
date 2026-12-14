package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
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

func main() {
	showVersion := flag.Bool("version", false, "print the Mio version and exit")
	addr := flag.String("listen", "127.0.0.1:8787", "HTTP listen address")
	dir := flag.String("data", "data", "private SQLite and Geo data directory")
	binary := flag.String("mihomo", "", "optional Mihomo executable for full checks during preview")
	flag.Parse()
	if *showVersion {
		fmt.Println("Mio", version)
		return
	}
	token := os.Getenv("ACCESS_TOKEN")
	if token == "" {
		log.Fatal("请设置 ACCESS_TOKEN")
	}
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
	server := http.Server{Addr: *addr, Handler: s.Handler(token, web.FS()), ReadHeaderTimeout: 8 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: time.Minute}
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
	log.Printf("Mio listening on %s", *addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-finished
}
