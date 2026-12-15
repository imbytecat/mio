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

proxies: []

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
	{"minimal", "简洁", "节点选择、自动测速和常用地区分组，国内直连，其余走代理。适合从零开始。", minimal},
	{"recommended", "精细分流", "按服务分组（AI、流媒体、支付、游戏等），附带维护好的规则集合和 DNS 设置，面向中国大陆网络。", recommended},
	{"blank", "空白", "只有一个策略组和一条 MATCH 规则。", blank},
}

func Find(id string) (Template, bool) {
	for _, t := range All {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}
