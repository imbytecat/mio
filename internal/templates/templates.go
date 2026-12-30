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
  - name: 🚀 节点选择
    type: select
    include-all: true

rules:
  - MATCH,🚀 节点选择
`

type Template struct {
	ID          string
	Name        string
	Description string
	Body        string `json:"-"`
}

var All = []Template{
	{"minimal", "简洁", "国内直连，其余使用代理，节点按地区分组。", minimal},
	{"recommended", "精细分流", "AI、流媒体、社交、游戏和金融等服务使用独立的策略组。", recommended},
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
