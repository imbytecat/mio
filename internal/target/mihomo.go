package target

import (
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/profile"
)

const mihomoID = "mihomo"

// Mihomo reads the dialect profiles are written in, so its file is the
// profile with everything worked out, and nothing is lost on the way.
var Mihomo = &Target{
	ID:          mihomoID,
	Name:        "Mihomo",
	Install:     "clash://install-config?url={url}&name={name}",
	ContentType: "text/yaml; charset=utf-8",
	Ext:         ".yaml",
	Settings: []SettingGroup{
		{"连接", []Setting{
			toggle("unified-delay", "统一延迟", "测速时排除握手耗时，便于比较不同协议的延迟", false),
			toggle("tcp-concurrent", "TCP 并发", "并发连接多个 IP，采用首个成功的连接", false),
			choice("find-process-mode", "进程匹配模式", "用于匹配 PROCESS-NAME 等进程规则", "strict",
				Option{"strict", "按需"}, Option{"always", "始终"}, Option{"off", "关闭"}),
			number("keep-alive-interval", "Keep-Alive 间隔", "TCP 保活探测的间隔，单位秒", "系统默认"),
			number("keep-alive-idle", "Keep-Alive 空闲时间", "连接空闲多久后开始保活探测，单位秒", "系统默认"),
			toggle("disable-keep-alive", "关闭 TCP Keep-Alive", "Android 上始终关闭", false),
		}},
		{"局域网访问", []Setting{
			items("lan-allowed-ips", "允许的设备", "只接受这些网段的设备连接，默认不限制", "192.168.0.0/16"),
			items("lan-disallowed-ips", "拒绝的设备", "优先于允许的设备", "192.168.1.100/32"),
			items("skip-auth-prefixes", "免认证的设备", "这些网段不需要用户名和密码", "127.0.0.1/8"),
		}},
		{"外部控制器", []Setting{
			text("external-ui-name", "面板子目录", "面板文件的安装子目录", "不使用"),
		}},
		{"域名嗅探", []Setting{
			items("sniffer.sniff.HTTP.ports", "HTTP 端口", "默认是 80。填写后总会嗅探 HTTP", "8080-8880"),
			items("sniffer.sniff.TLS.ports", "TLS 端口", "默认是 443。填写后总会嗅探 TLS", "8443"),
			items("sniffer.sniff.QUIC.ports", "QUIC 端口", "默认是 443。填写后总会嗅探 QUIC", "8443"),
			toggle("sniffer.override-destination", "改写目标地址", "使用嗅探到的域名替换原始目标 IP", true),
			toggle("sniffer.force-dns-mapping", "嗅探 DNS 映射的连接", "对已有 DNS 映射的连接再次嗅探", true),
			toggle("sniffer.parse-pure-ip", "嗅探纯 IP 连接", "尝试嗅探无域名映射的连接", true),
			items("sniffer.force-domain", "强制嗅探域名", "", "+.v2ex.com"),
			items("sniffer.skip-domain", "跳过嗅探域名", "无需嗅探的域名，例如 Apple 推送服务", "+.push.apple.com"),
		}},
		{"DNS", []Setting{
			toggle("dns.direct-nameserver-follow-policy", "直连 DNS 遵循解析策略", "直连查询优先匹配「域名解析策略」", false),
			choice("dns.cache-algorithm", "缓存算法", "ARC 命中率更高，LRU 优先移除最久未访问的记录", "lru",
				Option{"lru", "LRU"}, Option{"arc", "ARC"}),
		}},
		{"GEO 数据库", []Setting{
			toggle("geodata-mode", "使用 GeoIP DAT 格式", "关闭时使用 MMDB 格式", false),
			choice("geodata-loader", "加载方式", "低内存模式按需读取，标准模式一次读入整个文件", "memconservative",
				Option{"memconservative", "低内存"}, Option{"standard", "标准"}),
			choice("geosite-matcher", "GeoSite 匹配方式", "mph 匹配更快，占用更多内存", "succinct",
				Option{"succinct", "succinct"}, Option{"mph", "mph"}),
			toggle("geo-auto-update", "自动更新", "设备定期从 Mio 下载最新的数据库", false),
			number("geo-update-interval", "更新间隔", "单位小时", "24"),
		}},
	},
	GroupSettings: []Setting{
		number("timeout", "测速超时", "超时视为失败，单位毫秒", "5000"),
		text("expected-status", "期望状态码", "例如 204、200/204 或 200-299，留空接受所有状态码", "*"),
		number("max-failed-times", "连续失败阈值", "连续失败达到指定次数时立即测速", "5"),
		toggle("lazy", "闲置时暂停测速", "测速间隔内没有连接时跳过本次测速", true),
		toggle("disable-udp", "禁用 UDP", "UDP 连接跳过指向此策略组的规则，继续匹配后续规则", false),
		choice("hash-key", "负载均衡依据", "按登录用户分配时，同一用户固定使用同一成员", "",
			Option{"", "目标地址"}, Option{"in-user", "登录用户"}),
		toggle("hidden", "在面板中隐藏", "在客户端隐藏此策略组，不影响规则引用", false),
		text("icon", "图标", "客户端显示的图标地址", "https://…"),
	},
	generate: mihomo,
	encode: func(root *yaml.Node) ([]byte, error) {
		settingsFirst(root)
		return profile.EncodeYAML(root)
	},
}

func mihomo(p *profile.Plan) (*yaml.Node, []Note, error) {
	var n notes
	if ui := p.Settings.UI; ui != "" && !filepath.IsLocal(ui) {
		n.changed("面板目录（external-ui）在 Mihomo 的配置目录之外时，Mihomo 会拒绝加载这份配置，除非在设备上用环境变量 SAFE_PATHS 允许这个目录", "external-ui")
	}
	root := p.Document()
	groups := at(root, "proxy-groups")
	for _, g := range p.Groups {
		overlay(groups.Content[g.Index], g.Section(mihomoID))
	}
	return root, n.list, nil
}

// settingsFirst moves the long lists behind the settings, some of which a
// section may just have added after them.
func settingsFirst(root *yaml.Node) {
	var settings, long []*yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if pair := root.Content[i : i+2]; slices.Contains(profile.EntryKeys, pair[0].Value) {
			long = append(long, pair...)
		} else {
			settings = append(settings, pair...)
		}
	}
	root.Content = append(settings, long...)
}
