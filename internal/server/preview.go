package server

import (
	"net/http"

	"github.com/imbytecat/mio/internal/mihomo"
)

// previewNode is one proxy of a provider being edited.
type previewNode struct {
	mihomo.Node
	// Original is the name in the source, when the provider renames it.
	Original string `json:"original,omitempty"`
	// Dropped says why the provider leaves the proxy out, see mihomo.Outcome.
	Dropped string `json:"dropped,omitempty"`
}

type providerPreview struct {
	State SourceState   `json:"state"`
	Nodes []previewNode `json:"nodes"`
}

func (s *Server) previewRoutes(api *http.ServeMux) {
	api.HandleFunc("POST /api/preview/proxies", s.admin(withBody(s.previewProxies)))
}

// previewProxies shows what a proxy-provider being edited gives devices: the
// kept proxies under their final names, then the ones it leaves out. A
// subscription seen for the first time starts downloading.
func (s *Server) previewProxies(_ *http.Request, b struct{ Provider map[string]any }) (any, error) {
	p := mihomo.ProviderFrom("", b.Provider)
	st, outcomes := s.proxyOutcomes(p)
	out := providerPreview{State: st, Nodes: make([]previewNode, 0, len(outcomes))}
	for _, o := range outcomes {
		n := previewNode{Dropped: o.Dropped}
		if o.Proxy != nil {
			n.Node = mihomo.Describe(o.Proxy, "")
		} else {
			n.Node = mihomo.Describe(o.Source, "")
		}
		if n.Name != o.Name {
			n.Original = o.Name
		}
		out.Nodes = append(out.Nodes, n)
	}
	return out, nil
}
