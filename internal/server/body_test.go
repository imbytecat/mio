package server

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// pipe listens on nothing but one end of a pipe, for time to stand still.
type pipe struct{ conns chan net.Conn }

func (p pipe) Accept() (net.Conn, error) {
	conn, ok := <-p.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return conn, nil
}

func (p pipe) Close() error   { close(p.conns); return nil }
func (p pipe) Addr() net.Addr { return &net.TCPAddr{} }

func TestSlowRequests(t *testing.T) {
	for name, c := range map[string]struct {
		parts, size int
		pause       time.Duration
		answer      string
	}{
		"at once":     {1, 10, 0, "10 bytes"},
		"a trickle":   {40, 1, time.Second, "no answer"},
		"a slow line": {100, 32 << 10, time.Second, "3276800 bytes"},
		"nothing":     {0, 0, 0, "no answer"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// An answer may take as long as it likes.
				srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					n, err := io.Copy(io.Discard, newBody(w, r))
					if err != nil {
						panic(http.ErrAbortHandler)
					}
					select {
					case <-time.After(5 * time.Minute):
						fmt.Fprint(w, n, " bytes")
					case <-r.Context().Done():
						t.Error("the request was given up")
					}
				})}
				listener := pipe{make(chan net.Conn, 1)}
				go srv.Serve(listener)
				defer srv.Close()
				client, conn := net.Pipe()
				listener.conns <- conn
				var sending sync.WaitGroup
				defer func() {
					client.Close()
					sending.Wait()
				}()
				sending.Go(func() {
					length := max(c.parts*c.size, 10)
					if c.answer == "no answer" {
						length++
					}
					fmt.Fprintf(client, "POST / HTTP/1.1\r\nHost: mio\r\nContent-Length: %d\r\n\r\n", length)
					for range c.parts {
						time.Sleep(c.pause)
						if _, err := io.WriteString(client, strings.Repeat("a", c.size)); err != nil {
							return
						}
					}
				})
				start := time.Now()
				got := "no answer"
				if resp, err := http.ReadResponse(bufio.NewReader(client), nil); err == nil {
					body, _ := io.ReadAll(resp.Body)
					got = string(body)
				}
				if took := time.Since(start); got != c.answer || got == "no answer" && took > bodyPatience+5*time.Second {
					t.Errorf("%s after %v, want %s", got, took, c.answer)
				}
			})
		})
	}
}
