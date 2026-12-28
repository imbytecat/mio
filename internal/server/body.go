package server

import (
	"io"
	"net/http"
	"time"
)

// Anyone can open a connection and send next to nothing on it. So a request has
// half a minute to come in, and another second for each part that did. The time
// an answer takes is not limited.
const (
	bodyPatience = 30 * time.Second
	bodyPart     = 16 << 10
)

// body is that of a request which has to keep coming.
type body struct {
	io.ReadCloser
	conn  *http.ResponseController
	until time.Time
}

func newBody(w http.ResponseWriter, r *http.Request) io.ReadCloser {
	if r.Body == nil || r.Body == http.NoBody {
		return r.Body
	}
	b := &body{r.Body, http.NewResponseController(w), time.Now().Add(bodyPatience)}
	b.conn.SetReadDeadline(b.until)
	return b
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		// From here on, net/http reads to know whether the client is still there.
		b.conn.SetReadDeadline(time.Time{})
	} else {
		b.until = b.until.Add(time.Duration(n) * time.Second / bodyPart)
		b.conn.SetReadDeadline(b.until)
	}
	return n, err
}
