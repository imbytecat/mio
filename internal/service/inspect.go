package service

import (
	"errors"
	"net/http"
	"time"

	"github.com/imbytecat/mio/internal/engine"
)

type inspectedSource struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Count   int    `json:"count"`
	Skipped int    `json:"skipped"`
	Saved   int64  `json:"saved"`
	Failure string `json:"failure"`
}

type nodeInspection struct {
	Nodes   []engine.NodeInfo  `json:"nodes"`
	Sources []inspectedSource  `json:"sources"`
	Groups  []engine.GroupInfo `json:"groups"`
}

func (v *state) source(name string) (engine.Source, error) {
	for _, src := range v.doc.Sources {
		if src.Name == name {
			return src, nil
		}
	}
	return engine.Source{}, missing
}

func (v *state) subscription(name string) (engine.Subscription, error) {
	for _, sub := range v.doc.Subscriptions {
		if sub.Name == name {
			return sub, nil
		}
	}
	return engine.Subscription{}, missing
}

func (s *Service) inspectNodes(r *http.Request) (any, error) {
	v := s.read()
	return v.inspectNodes(r.PathValue("kind"), r.PathValue("name"))
}

func (v *state) inspectNodes(kind, name string) (nodeInspection, error) {
	out := nodeInspection{Sources: []inspectedSource{}, Groups: []engine.GroupInfo{}}
	load := func(src engine.Source) []engine.Node {
		snap := v.snapshots[src.Name]
		info := inspectedSource{Name: src.Name, Title: src.Title, Saved: snap.Saved, Failure: snap.Failure}
		var nodes []engine.Node
		if src.Adapter != "nodes" && snap.Body == "" {
			if info.Failure != "" {
				info.Failure += "。"
			}
			info.Failure += "暂无节点快照，请刷新来源"
		} else {
			var err error
			nodes, info.Skipped, err = engine.Nodes(src, snap.Body)
			info.Count = len(nodes)
			if err != nil {
				info.Failure = err.Error()
			} else if info.Count == 0 {
				info.Failure = "筛选后没有可用节点，请调整关键词"
			}
		}
		out.Sources = append(out.Sources, info)
		return nodes
	}
	switch kind {
	case "providers":
		src, err := v.source(name)
		if err != nil {
			return out, err
		}
		out.Nodes, err = engine.InspectProvider(v.doc, src, load(src))
		return out, err
	case "subscriptions":
		sub, err := v.subscription(name)
		if err != nil {
			return out, err
		}
		out.Nodes, out.Groups, err = engine.InspectSubscription(v.doc, sub, load)
		return out, err
	default:
		return out, missing
	}
}

func (s *Service) inspectConfig(r *http.Request) (any, error) {
	v := s.read()
	sub, err := v.subscription(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	rules, err := v.rules(time.Now().Unix())
	if err != nil {
		return nil, err
	}
	body, err := engine.Compose(v.doc, sub, v.batches(sub.Sources...), rules.Lines())
	if err != nil {
		return nil, err
	}
	return string(body), nil
}

func (s *Service) sourceURL(r *http.Request) (any, error) {
	v := s.read()
	src, err := v.source(r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	address, err := engine.SourceURL(src)
	if err != nil {
		return nil, err
	}
	if address == "" {
		return nil, errors.New("本地节点没有上游地址")
	}
	return address, nil
}
