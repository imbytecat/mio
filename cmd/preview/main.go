// Run the production HTTP handler with a temporary database and no upstream network.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/imbytecat/mio/internal/engine"
	"github.com/imbytecat/mio/internal/service"
	"github.com/imbytecat/mio/test/fixtures"
	"github.com/imbytecat/mio/web"
)

func main() {
	outage := flag.Bool("outage", false, "simulate unavailable upstreams")
	empty := flag.Bool("empty", false, "start with no subscriptions")
	flag.Parse()
	doc, network, err := fixtures.Load()
	if err != nil {
		log.Fatal(err)
	}
	if *empty {
		doc = engine.Seed
	}
	if *outage {
		delete(network, "https://feeds.example/standard")
		delete(network, "https://privatevpn.com/serverlist/")
	}
	dir, err := os.MkdirTemp("", "mio-demo-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	s, err := service.Open(dir, doc, &http.Client{Transport: network}, nil)
	if err != nil {
		log.Print(err)
		return
	}
	defer s.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := s.RefreshAll(ctx); err != nil {
		log.Print(err)
		return
	}
	server := http.Server{Addr: "127.0.0.1:8788", Handler: s.Handler("fixture-admin", web.FS()), ReadHeaderTimeout: 5 * time.Second}
	go func() { <-ctx.Done(); server.Close() }()
	log.Print("Mio demo http://127.0.0.1:8788 · fixture-admin · 只使用虚构数据")
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		log.Print(err)
	}
}
