// Package fixtures supplies the preview and integration tests with fictional data.
package fixtures

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/engine"
)

//go:embed sources.yaml
var sources []byte

//go:embed network.json
var network []byte

//go:embed *.golden.yaml
var Golden embed.FS

type Network map[string]struct {
	Body    string
	Headers map[string]string
}

func (n Network) RoundTrip(req *http.Request) (*http.Response, error) {
	item, ok := n[req.URL.String()]
	if !ok {
		return nil, errors.New("no fixture for this address")
	}
	res := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(item.Body))}
	for k, v := range item.Headers {
		res.Header.Set(k, v)
	}
	return res, nil
}

func Load() ([]byte, Network, error) {
	d, err := engine.ReadDocument(engine.Seed)
	if err != nil {
		return nil, nil, err
	}
	if err := yaml.Unmarshal(sources, d); err != nil {
		return nil, nil, err
	}
	doc, err := yaml.Marshal(d)
	if err != nil {
		return nil, nil, err
	}
	var net Network
	if err := json.Unmarshal(network, &net); err != nil {
		return nil, nil, err
	}
	return doc, net, nil
}
