package service

import (
	"context"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/engine"
)

type resolveRequest struct {
	Host         string `json:"host" jsonschema:"要查询的域名"`
	Subscription string `json:"subscription,omitempty" jsonschema:"指定配置订阅的 ID，省略时按所有规则推演"`
}

type applyRequest struct {
	Key string `json:"key" jsonschema:"已获确认的 preview 返回的 key"`
}

type refreshRequest struct {
	Name string `json:"name,omitempty" jsonschema:"来源或远程规则集 ID"`
	Kind string `json:"kind,omitempty" jsonschema:"批量刷新 providers 或 rules，省略时刷新全部"`
}

func (s *Service) resolve(_ context.Context, b resolveRequest) (engine.Resolution, error) {
	host, err := engine.NormalizeHost(b.Host)
	if err != nil {
		return engine.Resolution{}, err
	}
	v := s.read()
	if b.Subscription != "" {
		sub, e := v.subscription(b.Subscription)
		if e != nil {
			return engine.Resolution{}, e
		}
		v = v.forSubscription(sub)
	}
	rules, err := v.rules(time.Now().Unix())
	if err != nil {
		return engine.Resolution{}, err
	}
	return rules.Resolve(host), nil
}

func (s *Service) apply(ctx context.Context, b applyRequest) (int64, error) {
	return s.commit(ctx, b.Key)
}

func (s *Service) configuration() (string, error) {
	raw, err := yaml.Marshal(s.read().doc)
	if err != nil {
		return "", storageError
	}
	return string(raw), nil
}

func (s *Service) forceRefresh(ctx context.Context, b refreshRequest) (bool, error) {
	v := s.read()
	var only []string
	if b.Name != "" {
		if _, ok := remotes(v.doc)[b.Name]; !ok {
			return false, missing
		}
		only = []string{b.Name}
	} else if b.Kind != "" {
		if b.Kind != "providers" && b.Kind != "rules" {
			return false, missing
		}
		only = []string{}
		for name, r := range remotes(v.doc) {
			if (r.source != nil) == (b.Kind == "providers") {
				only = append(only, name)
			}
		}
	}
	_, err := s.refresh(ctx, v, only, true)
	return err == nil, err
}
