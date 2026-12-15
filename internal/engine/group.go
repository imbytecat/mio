package engine

import (
	"errors"
	"fmt"
	"net/url"
	"slices"

	"github.com/metacubex/mihomo/common/utils"
)

// GroupOptions is shared by the stored document and the literal proxy-groups output.
// In particular, omitted lazy and explicit false have different Mihomo semantics.
type GroupOptions struct {
	Tolerance      *int   `json:"tolerance,omitempty" yaml:"tolerance,omitempty" jsonschema:"自动测速的切换容差，毫秒"`
	Strategy       string `json:"strategy,omitempty" yaml:"strategy,omitempty" jsonschema:"负载均衡策略，取值见 state.groupTypes"`
	HashKey        string `json:"hash-key,omitempty" yaml:"hash-key,omitempty" jsonschema:"in-user 按入站用户分配，不适用于轮询"`
	URL            string `json:"url,omitempty" yaml:"url,omitempty" jsonschema:"客户端健康检查的 HTTP(S) 地址"`
	Interval       int    `json:"interval,omitempty" yaml:"interval,omitempty" jsonschema:"检查间隔，秒"`
	Timeout        int    `json:"timeout,omitempty" yaml:"timeout,omitempty" jsonschema:"检查超时，毫秒"`
	MaxFailedTimes int    `json:"max-failed-times,omitempty" yaml:"max-failed-times,omitempty"`
	ExpectedStatus string `json:"expected-status,omitempty" yaml:"expected-status,omitempty"`
	Lazy           *bool  `json:"lazy,omitempty" yaml:"lazy,omitempty"`
	DisableUDP     bool   `json:"disable-udp,omitempty" yaml:"disable-udp,omitempty"`
	Hidden         bool   `json:"hidden,omitempty" yaml:"hidden,omitempty"`
	Icon           string `json:"icon,omitempty" yaml:"icon,omitempty"`
}

type GroupStrategy struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Hash        bool   `json:"hash"`
}

type GroupType struct {
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Automatic   bool            `json:"automatic"`
	Ordered     bool            `json:"ordered"`
	Tolerance   bool            `json:"tolerance"`
	Strategies  []GroupStrategy `json:"strategies,omitempty"`
}

// Keep selection behavior in one catalog for validation, the panel, and MCP.
var groupTypes = []GroupType{
	{Name: "select", Title: "手动选择", Description: "在客户端选择一个成员，首次使用默认选第一项。", Ordered: true},
	{Name: "url-test", Title: "自动测速", Description: "根据延迟自动选用节点，容差可以减少频繁切换。", Automatic: true, Tolerance: true},
	{Name: "fallback", Title: "故障转移", Description: "从上到下选择第一个可用成员，主节点排在最前。", Automatic: true, Ordered: true},
	{Name: "load-balance", Title: "负载均衡", Description: "把不同连接分配给多个可用成员。", Automatic: true, Strategies: []GroupStrategy{
		{Name: "consistent-hashing", Title: "一致性哈希", Description: "相同目标尽量使用同一出口。", Hash: true},
		{Name: "round-robin", Title: "轮询", Description: "按顺序轮流使用可用成员。"},
		{Name: "sticky-sessions", Title: "粘性会话", Description: "相同来源和目标在一段时间内保持同一出口。", Hash: true},
	}},
}

// GroupTypes returns read-only descriptors in display order.
func GroupTypes() []GroupType { return groupTypes }

func (g Group) mode() *GroupType {
	for i := range groupTypes {
		if groupTypes[i].Name == g.Type {
			return &groupTypes[i]
		}
	}
	return nil
}

func (g Group) strategy(mode *GroupType) *GroupStrategy {
	for i := range mode.Strategies {
		if g.Strategy == "" || g.Strategy == mode.Strategies[i].Name {
			return &mode.Strategies[i]
		}
	}
	return nil
}

func (g Group) validateOptions() error {
	mode := g.mode()
	if mode == nil {
		return fmt.Errorf("不支持的代理组类型 %q", g.Type)
	}
	if g.Tolerance != nil && (!mode.Tolerance || *g.Tolerance < 0 || *g.Tolerance > 65535) {
		return errors.New("只有自动测速可以设置容差，范围为 0 到 65535 毫秒")
	}
	if g.Strategy != "" || g.HashKey != "" {
		strategy := g.strategy(mode)
		if strategy == nil {
			return errors.New("请选择有效的负载均衡策略")
		}
		if g.HashKey != "" && (!strategy.Hash || g.HashKey != "in-user") {
			return errors.New("只有哈希和粘性会话支持 hash-key: in-user")
		}
	}
	if g.Interval < 0 || g.Timeout < 0 || g.MaxFailedTimes < 0 {
		return errors.New("健康检查间隔、超时和最大失败次数不能为负数")
	}
	if g.URL != "" {
		u, err := url.Parse(g.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return errors.New("健康检查地址须为不含账号密码的 HTTP 或 HTTPS 地址")
		}
	}
	if _, err := utils.NewUnsignedRanges[uint16](g.ExpectedStatus); err != nil {
		return errors.New("期望状态码无效，例如 204 或 200/302/400-503")
	}
	return nil
}

// A dialer supplied by a source refers to its own batch before global names
// are allocated. Never infer that relationship from the final display name.
func renameDialers(nodes []Node, renamed map[string]string) {
	for _, node := range nodes {
		via, _ := node["dialer-proxy"].(string)
		if replacement, ok := renamed[via]; ok && !slices.Contains(Builtins, via) {
			node["dialer-proxy"] = replacement
		}
	}
}

func checkDialers(nodes []namedNode, groups []generatedGroup) error {
	links := map[string]string{}
	for _, n := range nodes {
		if n.via != "" {
			links[n.name] = n.via
		}
	}
	if len(links) == 0 {
		return nil
	}
	byGroup := make(map[string][]string, len(groups))
	for _, g := range groups {
		byGroup[g.Name] = g.Proxies
	}
	available := make(map[string]bool, len(nodes)+len(groups))
	for _, n := range nodes {
		available[n.name] = true
	}
	for from, to := range links {
		if !available[to] && byGroup[to] == nil && !slices.Contains(Builtins, to) {
			return fmt.Errorf("节点「%s」的前置代理「%s」未包含在此订阅中", from, to)
		}
	}
	seen := make(map[string]uint8, len(links)+len(groups))
	var visit func(string) error
	visit = func(name string) error {
		if seen[name] == 1 {
			return fmt.Errorf("前置代理「%s」存在循环，请检查节点和代理组成员", name)
		}
		if seen[name] == 2 {
			return nil
		}
		seen[name] = 1
		if via := links[name]; via != "" {
			if err := visit(via); err != nil {
				return err
			}
		}
		for _, member := range byGroup[name] {
			if links[member] != "" || byGroup[member] != nil {
				if err := visit(member); err != nil {
					return err
				}
			}
		}
		seen[name] = 2
		return nil
	}
	for _, n := range nodes {
		if n.via != "" {
			if err := visit(n.name); err != nil {
				return err
			}
		}
	}
	return nil
}
