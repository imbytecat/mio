package service

import (
	"context"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/engine"
)

type resolveRequest struct {
	Host string `json:"host" jsonschema:"要查询的域名"`
}

type applyRequest struct {
	Key string `json:"key" jsonschema:"已获确认的 preview 返回的 key"`
}

type refreshRequest struct {
	Name string `json:"name,omitempty" jsonschema:"来源或远程规则集 ID"`
}

func (s *Service) resolve(_ context.Context, b resolveRequest) (engine.Resolution, error) {
	host, err := engine.NormalizeHost(b.Host)
	if err != nil {
		return engine.Resolution{}, err
	}
	rules, err := s.read().rules(time.Now().Unix())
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
	}
	_, err := s.refresh(ctx, v, only, true)
	return err == nil, err
}
