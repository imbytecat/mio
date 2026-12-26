# 配置格式

配置是一份 YAML，写法沿用 Clash / Mihomo。会写 Clash 配置就会写 Mio 的配置，只有四点不同：

1. **节点和规则集放在共享库里**，配置中只写引用。
2. **规则可以分组、写备注和停用**，都是明确的字段。
3. **只有某个客户端认识的设置**，写在以这个客户端命名的部分里：`mihomo`、`sing-box`、`dae`。顶层只有各客户端通用的设置。
4. **注释只是注释**。Mio 原样保留注释，不读取其中的内容，也不写进设备下载的文件。

现成的 Clash / Mihomo 配置也可以直接导入或粘贴。其中直接写出的节点、规则集和 Mihomo 专属设置在发布前需要放到对应的位置：导入时自动完成，粘贴后在面板中选择「一键整理」，Agent 在保存草稿时将 `tidy` 设为 true。

```yaml
mixed-port: 7890
mode: rule
dns:
  enable: true
  enhanced-mode: fake-ip
  nameserver: [https://dns.alidns.com/dns-query]

proxy-providers:
  机场: {type: http, url: mio://sources/k3x9a7mq2p}

proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
  - {name: 香港, type: url-test, use: [机场], filter: 香港|HK}

rule-providers:
  广告: {type: http, url: mio://rulesets/yq45n5q7cc}

rules:
  - RULE-SET,广告,REJECT
  - name: 工作
    note: 公司的服务固定走香港
    rules:
      - DOMAIN-SUFFIX,example.com,香港
      - rule: DOMAIN-SUFFIX,example.net,香港
        note: 迁移完成前先停用
        disabled: true
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择

mihomo:
  unified-delay: true
```

## 规则

`rules` 从上到下匹配，先匹配到的生效。每一项是下面三种之一：

| 写法 | 用途 |
| --- | --- |
| `类型,内容,出口` | 一条规则，和 Clash 相同 |
| `{rule, note, disabled}` | 一条带备注或已停用的规则 |
| `{name, note, disabled, rules}` | 一组规则。`name` 和 `rules` 必填 |

- `note` 是备注。`disabled: true` 停用规则，写在分组上时停用整组。停用的规则留在配置里，不会发给设备。
- 分组只用来整理，不改变匹配顺序。分组里不能再有分组。
- 出口是策略组、节点或内置出口：`DIRECT`（直连，`COMPATIBLE` 与它相同）、`REJECT`（拒绝）、`REJECT-DROP`（丢弃）、`PASS`（跳过这条规则）。
- `MATCH,出口` 匹配其余所有连接，写在最后，放在分组外面。

可以直接使用的规则类型：

| 匹配 | 类型 |
| --- | --- |
| 域名 | `DOMAIN`、`DOMAIN-SUFFIX`、`DOMAIN-WILDCARD`，中文域名可以直接写。另有 `DOMAIN-KEYWORD`、`DOMAIN-REGEX` |
| 目标 IP | `IP-CIDR`、`IP-CIDR6`、`IP-SUFFIX`、`IP-ASN` |
| 分类 | `GEOSITE`、`GEOIP`，分类名来自 GEO 数据库，写错时检查会给出相近的名称 |
| 规则集 | `RULE-SET`，内容是 `rule-providers` 里的键名 |
| 端口与协议 | `DST-PORT`、`SRC-PORT`、`IN-PORT`、`NETWORK`、`DSCP` |
| 来源 | `SRC-IP-CIDR`、`SRC-IP-SUFFIX`、`SRC-IP-ASN`、`SRC-GEOIP`、`IN-TYPE`、`IN-USER`、`IN-NAME`。`REMATCH-NAME` 是由 Mihomo 的 `rematch` 节点送回来重新匹配的连接 |
| 应用 | `PROCESS-NAME`、`PROCESS-PATH`（以及各自的 `-REGEX`、`-WILDCARD`）、`UID`。Android 应用用包名写 `PROCESS-NAME`。请按程序本来的大小写书写：dae 和 Linux 上的 sing-box 区分大小写 |
| 组合 | `AND`、`OR`、`NOT`，例如 `AND,((NETWORK,udp),(DST-PORT,443)),REJECT` |

目标 IP、`GEOIP` 和 `RULE-SET` 可以在末尾加 `no-resolve`，表示不为了匹配这条规则而解析域名。末尾加 `src` 时匹配连接的来源，例如 `IP-CIDR,192.168.1.0/24,DIRECT,src`。不支持 `SUB-RULE`。

UDP 连接（例如 QUIC 和游戏）只能经过支持 UDP 的节点。很多协议的节点需要写明 `udp: true`，可以在节点来源中统一开启。规则选中的节点没有 UDP 时，各客户端的做法不同：Mihomo 跳过这条规则继续匹配，没有其他规则可用时直接连接；sing-box 拒绝连接，但 AnyTLS、WireGuard 和 Tailscale 节点在 sing-box 中不能关闭 UDP，仍然交给节点；dae 不看这个开关，都交给节点。

## 节点来源

`proxy-providers` 的键名供策略组的 `use` 引用，`url` 指向节点库中的来源。来源的下载地址、更新间隔和节点内容在节点库里管理，这里只能写对当前配置生效的调整：

| 键 | 作用 |
| --- | --- |
| `filter`、`exclude-filter`、`exclude-type` | [筛选节点](#筛选节点) |
| `dialer-proxy` | 这些节点通过哪个出口连接 |
| `override` | `additional-prefix`、`additional-suffix`、`proxy-name`（`[{pattern, target}]`），以及四个开关：`udp`、`tfo`、`mptcp`、`skip-cert-verify` |

自己的节点也放在节点库里，由配置引用。写在 `proxies` 里的节点在整理时会移进节点库，每一项可以是完整的节点，也可以是一个分享链接。引用之后，节点名可以像策略组一样用作规则出口和策略组成员。节点重名时，后面的会加上序号，例如 `香港 01 (2)`。

## 策略组

`proxy-groups` 里的每一项是一个策略组：

| 键 | 作用 |
| --- | --- |
| `name`、`type` | 名称和类型。类型有 `select`、`url-test`、`fallback`、`load-balance` |
| `proxies` | 固定成员：策略组、节点或内置出口 |
| `use`、`include-all` | 加入指定来源的节点，或全部来源的节点 |
| `filter`、`exclude-filter`、`exclude-type` | [筛选](#筛选节点)加入的节点 |
| `default-selected` | `select` 默认使用的成员，不写时是第一个 |
| `empty-fallback` | 备用出口：没有成员时使用的策略组、节点或内置出口 |
| `url`、`interval`、`tolerance` | 测速地址、间隔（秒，默认 300）和切换容差（毫秒） |
| `strategy` | `load-balance` 的分配方式：`consistent-hashing`、`round-robin`、`sticky-sessions` |

Mio 在生成设备文件时算出每个策略组的成员，设备拿到的是完整的列表：

- `proxies` 排在最前面，保持书写的顺序，不受筛选影响。加入的节点排在后面，按来源的先后排列。
- 通过某个策略组连接的节点不会成为它的成员，否则会循环。两个策略组都加入了经过对方连接的节点时，检查会报错，需要用 `exclude-filter` 等方式去掉其中一边。
- 没有成员的策略组不算成员：其他策略组会跳过它，设备上也不会出现。规则、DNS 服务器或前置代理使用这样的策略组时，连接会直连，检查会给出警告。写了 `empty-fallback` 时，由备用出口代替。

### 筛选节点

节点来源和策略组用同样的三个键筛选节点，可以同时使用：

- `filter`：只保留名称匹配的节点。
- `exclude-filter`：排除名称匹配的节点。
- `exclude-type`：排除这些协议的节点，用 `|` 分隔，例如 `ss|vmess`。

名称用正则表达式匹配。多个表达式用反引号分隔，匹配任意一个即可，节点按 `filter` 中表达式的先后排列。

节点来源排除了某个节点时，来源中经过它连接的节点也会排除。

## 规则集

`rule-providers` 的键名供 `RULE-SET` 引用，`url` 指向规则库中的规则集。规则集的内容、来源和更新间隔在规则库里管理，这里只写 `type` 和 `url`。

## 复用相同的内容

锚点（`&auto`、`*auto`，名称只能用英文字母、数字、`-` 和 `_`）和合并键（`<<`）可以用在任何位置，效果等于把内容写出来，自己写的键优先。只用来存放锚点的顶层键可以随意命名，不会写进设备下载的文件：

```yaml
自动: &auto {type: url-test, include-all: true, interval: 300}

proxy-groups:
  - {name: 香港, <<: *auto, filter: 香港|HK}
  - {name: 日本, <<: *auto, filter: 日本|JP}
```

一份配置只能有一个 YAML 文档，不能用 `---` 分成几个。

## 通用设置

| 键 | 内容 |
| --- | --- |
| `mode`、`log-level`、`ipv6`、`interface-name`、`routing-mark` | 运行模式、日志级别和出站网络 |
| `mixed-port`、`port`、`socks-port`、`redir-port`、`tproxy-port` | 本机代理端口，不能重复 |
| `allow-lan`、`bind-address`、`authentication` | 局域网访问，用户写作 `用户名:密码` |
| `external-controller`、`secret`、`external-ui`、`external-ui-url`、`external-controller-cors` | 控制接口与面板。最后一项包含 `allow-origins`、`allow-private-network` |
| `profile` | `store-selected`、`store-fake-ip`：重启后保留的内容 |
| `hosts` | 域名到 IP 或另一个域名。一个域名符合多条时，写得更具体的优先 |
| `tun` | `enable`、`stack`（`system`、`gvisor`、`mixed`、`mips`）、`device`、`mtu`、`auto-route`、`auto-redirect`、`auto-detect-interface`、`strict-route`、`dns-hijack`、`inet4-address`、`inet6-address`、`route-address`、`route-exclude-address`、`include-interface`、`exclude-interface`、`include-uid`、`exclude-uid`、`include-android-user`、`include-package`、`exclude-package` |
| `sniffer` | `enable`，以及 `sniff` 里的 `HTTP`、`TLS`、`QUIC` |
| `dns` | 见下 |

GEO 数据库由 Mio 下载并提供给设备，地址在规则库中设置，配置里不写 `geox-url`。

不写内容的设置等于没有写，客户端使用自己的默认值。空列表 `[]` 表示明确没有，例如 `fake-ip-filter: []`。

`dns` 里的键：

- `enable`、`listen`、`ipv6`、`prefer-h3`、`use-hosts`、`use-system-hosts`。
- `enhanced-mode`：`fake-ip`、`redir-host` 或 `normal`。相关的有 `fake-ip-range`、`fake-ip-range6`、`fake-ip-filter` 和 `fake-ip-filter-mode`（`blacklist`、`whitelist`、`rule`）。`rule` 时过滤列表写规则，例如 `DOMAIN-SUFFIX,lan,real-ip`。
- `nameserver` 是主要的服务器，`default-nameserver` 解析服务器自己的域名。
- `nameserver-policy` 为指定的域名换用其他服务器。一个域名符合多条时，写得更具体的优先，与先后无关，例如 `www.example.com` 和 `example.com` 都优先于 `+.example.com`。`geosite:` 和 `rule-set:` 则按书写的先后匹配：写在它前面的域名都比它优先，也比写在它后面的域名优先。
- `proxy-server-nameserver` 解析节点的域名，`direct-nameserver` 解析直连的域名。不写时和其他域名一样，按 `nameserver-policy` 和 `nameserver` 解析。
- 解析节点的服务器要能直连。原本负责解析的服务器（对 Mihomo 也包括 `fallback`）都要经过代理时，Mio 换用 `nameserver` 或 `default-nameserver` 中能直连的，并在「客户端设置」页说明。
- `fallback` 和 `fallback-filter`（`geoip`、`geoip-code`、`geosite`、`ipcidr`、`domain`）处理不可信的结果。
- `respect-rules`：连接 DNS 服务器时遵循分流规则，需要同时填写 `proxy-server-nameserver`。

服务器写作 `223.5.5.5`、`tls://dns.example.com`、`https://1.1.1.1/dns-query`、`quic://…`、`system`。末尾可以加 `#出口`，通过指定的策略组或节点连接，`#RULES` 表示按分流规则连接。Mihomo 还允许在这里写网卡名称，这样的服务器请写在 `mihomo` 部分。

`ts://节点名` 是 Tailscale 节点所在网络自己的 DNS，`et://节点名` 对应 EasyTier 节点，适合在 `nameserver-policy` 中解析只有那个网络认识的域名，例如 `+.example.ts.net: ts://公司`。节点名不能包含空格，以及 `/`、`:`、`#` 等在地址中有含义的符号。sing-box 只支持 `ts://`，dae 都不支持。

出口后面可以用 `&` 加参数，例如 `https://1.1.1.1/dns-query#自动选择&h3=true`。`h3` 和 `skip-cert-verify` 是通用设置，`ecs`、`disable-ipv6` 等只有 Mihomo 支持。因此，用作 DNS 出口的策略组和节点，名称不能包含 `&` 和 `=`。

## 只属于某个客户端的设置

`mihomo`、`sing-box`、`dae` 三个部分用各客户端自己的写法。生成对应格式时，这部分最后合并进去，因此客户端支持的设置都可以使用，也可以改掉 Mio 生成的内容。其他格式不受影响。

```yaml
proxy-groups:
  - name: 自动选择
    type: url-test
    include-all: true
    mihomo: {lazy: false}        # 策略组里也可以写
    dae: {name: auto}

mihomo:
  tcp-concurrent: true

sing-box:
  inbounds:
    tun-in: {udp_timeout: 10m}   # 按 tag 修改列表中的一项
  route:
    +rules:                      # 加在分流规则前面
      - {network_type: cellular, outbound: 自动选择}

dae:
  global:
    lan_interface: br-lan
  routing:
    +rules:
      - "pname(sshd) -> must_direct"
      - "dport(853) -> 自动选择"
```

dae 自己的配置不是 YAML。块写成一组键值，块里的规则写成 `rules` 列表，每条一行；`node`、`subscription`、`include` 直接写成列表，需要命名的链接写成键值，例如 `node: {home: "socks5://192.168.1.2:1080"}`。这三项总是加在 Mio 生成的内容后面，写作 `node!` 才会替换。

合并方式：

| 写法 | 结果 |
| --- | --- |
| 一组键值 | 逐个键合并 |
| 带 `name` 或 `tag` 的列表 | 同名的合并，其余的加在最后 |
| 列表位置写成一组键值 | 键名是 `name` 或 `tag`，只修改已有的项，不会添加 |
| `+键` | 加在 Mio 生成的列表前面，同名的项合并到原处 |
| `键+` | 加在 Mio 生成的列表后面，同名的项合并到原处 |
| `键!` | 完全替换 |
| 值为空 | 删除这一项 |
| 其他值 | 替换 |

列表只有一项时，可以直接写这一项，例如 `+rules: "DST-PORT,22,DIRECT"`。

sing-box 的路由规则以嗅探、DNS 接管和模式切换开头，`+rules` 加在它们后面、分流规则前面。规则里用原来的名称引用规则集即可，即使它在生成的文件中分成了几个。WireGuard、Tailscale 和 OpenVPN 节点只用来向外连接，从它们的网络连入这台设备的连接会先被拒绝。需要接受时，在 `sing-box` 部分的 `endpoints` 中另外添加一个。Mihomo 的 `rules+` 加在最后的 `MATCH` 前面。

三个部分都用配置里的名称引用策略组和节点。dae 的策略组只能用英文和数字命名，Mio 会把 `group` 的键，以及 `routing` 的规则和 `fallback` 中的名称换成它们在 dae 中的名称；`dae` 部分自己添加的策略组，以及 `direct`、`block` 等 dae 自带的出口，直接使用它们的名称。

dae 的策略组可以有几条 `filter`，每个节点只按第一条匹配它的计算。要让一部分节点优先，用 `+filter` 加在最前面，例如 `dae: {+filter: "name(keyword: 'HK') [add_latency: -500ms]"}`，其他节点仍然留在组里。

`mihomo` 和 `sing-box` 的出口列表中，一项有三种写法：

- 没有写 `type` 时，只修改已有的出口。找不到同名的出口时不会生效，检查会给出警告。
- 写了 `type` 时，添加新的出口。它不能与策略组或内置出口重名，与它重名的节点会在设备上改名。新出口只在这个客户端中存在，分流规则等通用部分不能使用它。
- 值为空时，删除这个出口，例如 `outbounds: {香港 01: null}`。包含它的策略组会去掉这个成员。

Mio 会检查这些部分的结构（哪里是列表，哪里是一组键值，列表中的项是否写了名称），以及「客户端设置」页和策略组中列出的设置，其余内容原样交给客户端。合并后的配置如果引用了不存在的出口、规则集或 DNS 服务器，或者有没有成员、循环引用的策略组，客户端就无法使用，因此不能发布。要修改的项不在生成的配置里时，会在「客户端设置」页列出。

有些设置只对部分策略组起作用，例如 Mihomo 的 `hash-key` 不能用于 `round-robin`，sing-box 的 `idle_timeout` 不能用于 `select`。写在其他策略组里会被忽略，并在「客户端设置」页列出。

客户端没有对应功能时，Mio 会尽量换成接近的写法，并在「客户端设置」页列出差异。差异不影响发布。
