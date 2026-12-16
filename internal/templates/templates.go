// Package templates holds the starting configs offered when creating a profile.
package templates

import (
	_ "embed"
)

//go:embed minimal.yaml
var minimal string

//go:embed recommended.yaml
var recommended string

const blank = `mixed-port: 7890
mode: rule
log-level: info

proxy-providers: {}

proxy-groups:
  - name: Proxy
    type: select
    include-all: true

rules:
  - MATCH,Proxy
`

type Template struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Body        string `json:"-"`
}

var All = []Template{
	{"minimal", "简洁", "支持自动测速和地区分组。中国大陆流量直连，其余流量使用代理。", minimal},
	{"recommended", "精细分流", "按 AI、流媒体、支付和游戏等服务分流，预设规则集及 DNS 配置。", recommended},
	{"blank", "空白", "仅包含一个策略组和一条 MATCH 规则。", blank},
}

func Find(id string) (Template, bool) {
	for _, t := range All {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}
