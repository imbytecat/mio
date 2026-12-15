package server

import (
	"net/http"

	"github.com/imbytecat/mio/internal/mihomo"
	"github.com/imbytecat/mio/internal/node"
)

// previewNode is one proxy of a provider being edited.
type previewNode struct {
	node.Summary
	// Original is the name in the source, when the provider renames it.
	Original string `json:"original,omitempty"`
	// Dropped says why the provider leaves the proxy out, see node.Outcome.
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
	st, outcomes := s.proxyOutcomes(mihomo.ProviderFrom("", b.Provider))
	return providerPreview{State: st, Nodes: previewNodes(outcomes)}, nil
}

// previewNodes lists outcomes as the panel shows them; never nil.
func previewNodes(outcomes []node.Outcome) []previewNode {
	out := make([]previewNode, 0, len(outcomes))
	for _, o := range outcomes {
		n := previewNode{Dropped: o.Dropped}
		if o.Node != nil {
			n.Summary = node.Describe(o.Node, "")
		} else {
			n.Summary = node.Describe(o.Source, "")
		}
		if n.Name != o.Name {
			n.Original = o.Name
		}
		out = append(out, n)
	}
	return out
}
