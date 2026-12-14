package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/imbytecat/mio/internal/engine"
)

type snapshot struct {
	Key, Body, Usage, Failure string
	Saved, Failed             int64
	Count                     int
}

type remote struct {
	address, key string
	minutes      int
	source       *engine.Source
	rule         *engine.RuleSet
}

func remotes(d *engine.Document) map[string]remote {
	out := map[string]remote{}
	for i, src := range d.Sources {
		addr, _ := engine.SourceURL(src)
		if addr != "" {
			out[src.Name] = remote{address: addr, key: fingerprint(addr, src.Adapter), minutes: d.Refresh.Nodes, source: &d.Sources[i]}
		}
	}
	if d.Refresh.LocalRulesOnly {
		return out
	}
	for i, set := range d.RuleSets {
		if set.URL != "" {
			out[set.Name] = remote{address: set.URL, key: fingerprint(set.URL, set.Format), minutes: d.Refresh.Rules, rule: &d.RuleSets[i]}
		}
	}
	return out
}
func fingerprint(address, format string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(format+"\x00"+address)))
}

func (r remote) check(body string) (int, error) {
	if r.rule != nil {
		return engine.RuleCount(*r.rule, body)
	}
	nodes, _, err := engine.Nodes(*r.source, body)
	if err == nil && len(nodes) == 0 {
		err = errors.New("筛选后没有可用节点，请调整关键词")
	}
	return len(nodes), err
}

func (s *Service) fetch(ctx context.Context, r remote) (snapshot, error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return snapshot{}, ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", r.address, nil)
	if err != nil {
		return snapshot{}, errors.New("无法读取来源地址")
	}
	req.Header.Set("User-Agent", "mihomo/1.19.35")
	res, err := s.client.Do(req)
	if err != nil {
		return snapshot{}, errors.New("上游连接失败，请检查网络和地址")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return snapshot{}, fmt.Errorf("上游返回 HTTP %d", res.StatusCode)
	}
	const limit = 16 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return snapshot{}, errors.New("下载中断或内容超过 16 MiB")
	}
	var body string
	if r.rule != nil {
		body, err = engine.DecodeRuleBody(r.rule.Format, data)
		if err != nil {
			return snapshot{}, err
		}
	} else {
		body = string(data)
	}
	count, err := r.check(body)
	if err != nil {
		return snapshot{}, err
	}
	return snapshot{Key: r.key, Body: body, Usage: res.Header.Get("Subscription-Userinfo"), Count: count, Saved: time.Now().Unix()}, nil
}

// Shared downloads outlive the first caller. Each wait can still be canceled.
func (s *Service) refresh(ctx context.Context, v *state, only []string, force bool) (*state, error) {
	if len(only) == 0 && only != nil {
		return v, nil
	}
	var snaps map[string]snapshot
	var wg sync.WaitGroup
	var mu sync.Mutex
	var writeErr error
	for name, r := range remotes(v.doc) {
		if only != nil && !slices.Contains(only, name) {
			continue
		}
		previous := v.snapshots[name]
		now := time.Now().Unix()
		if !force && (previous.Saved+int64(r.minutes)*60 > now || previous.Failed+60 > now) {
			continue
		}
		if snaps == nil {
			snaps = maps.Clone(v.snapshots)
		}
		wg.Go(func() {
			ch := s.flights.DoChan(fmt.Sprintf("%d/%s", v.id, name), func() (any, error) {
				fresh, err := s.fetch(context.Background(), r)
				if err != nil {
					fresh = previous
					fresh.Key = r.key
					fresh.Failure = err.Error()
					fresh.Failed = time.Now().Unix()
				}
				return fresh, s.publish(v, name, fresh)
			})
			select {
			case result := <-ch:
				mu.Lock()
				defer mu.Unlock()
				if result.Err != nil {
					writeErr = result.Err
				}
				if snap, ok := result.Val.(snapshot); ok {
					snaps[name] = snap
				}
			case <-ctx.Done():
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if writeErr == nil {
		return s.read(), nil
	}
	return &state{id: v.id, doc: v.doc, snapshots: snaps}, writeErr
}

func (v *state) rules(now int64) (*engine.Rules, error) {
	// A new immutable state invalidates the index. A timed exception also
	// changes the ordered rule list even without a configuration write.
	v.indexMu.Lock()
	defer v.indexMu.Unlock()
	if v.index != nil && (v.expires == 0 || now < v.expires) {
		return v.index, nil
	}
	index, err := engine.BuildRules(v.doc, v.ruleBodies(), now)
	if err != nil {
		return nil, err
	}
	v.index = index
	v.expires = 0
	for _, o := range v.doc.Overrides {
		if o.ExpiresAt > now && (v.expires == 0 || o.ExpiresAt < v.expires) {
			v.expires = o.ExpiresAt
		}
	}
	return index, nil
}
func (v *state) batches(only ...string) map[string][]engine.Node {
	out := map[string][]engine.Node{}
	for _, src := range v.doc.Sources {
		if len(only) > 0 && !slices.Contains(only, src.Name) {
			continue
		}
		body := v.snapshots[src.Name].Body
		if src.Adapter != "nodes" && body == "" {
			continue
		}
		nodes, _, err := engine.Nodes(src, body)
		if err == nil {
			out[src.Name] = nodes
		}
	}
	return out
}

// RefreshAll warms the disk cache with validated upstreams.
func (s *Service) RefreshAll(ctx context.Context) error {
	_, err := s.refresh(ctx, s.read(), nil, true)
	return err
}
