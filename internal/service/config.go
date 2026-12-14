package service

import (
	"context"
	"time"

	"github.com/imbytecat/mio/internal/engine"
)

func (v *state) forSubscription(sub engine.Subscription) *state {
	d := v.doc.ForSubscription(sub)
	if d == v.doc {
		return v
	}
	return &state{id: v.id, doc: d, snapshots: v.snapshots}
}

func (v *state) render(sub engine.Subscription) ([]byte, error) {
	selected := v.forSubscription(sub)
	rules, err := selected.rules(time.Now().Unix())
	if err != nil {
		return nil, err
	}
	return engine.Compose(selected.doc, sub, selected.batches(sub.Sources...), rules.Lines())
}

type draftConfigRequest struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// Only return the sensitive YAML on an explicit request by the preview owner.
func (s *Service) draftConfig(ctx context.Context, req draftConfigRequest) (string, error) {
	s.mu.Lock()
	p := s.drafts[req.Key]
	valid := p != nil && p.owner == draftOwner(ctx) && p.base == s.current && time.Now().Before(p.expires)
	s.mu.Unlock()
	if !valid {
		return "", conflict
	}
	v := &state{doc: p.doc, snapshots: p.snapshots}
	sub, err := v.subscription(req.Name)
	if err != nil {
		return "", err
	}
	body, err := v.render(sub)
	if err != nil {
		return "", err
	}
	return string(body), nil
}
