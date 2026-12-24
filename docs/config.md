# 配置格式

配置是一份 YAML，写法沿用 Clash / Mihomo。会写 Clash 配置就会写 Mio 的配置，只有四点不同：

1. **节点和规则集放在共享库里**，配置中只写引用。
2. **规则可以分组、写备注和停用**，都是明确的字段。
3. **只有某个客户端认识的设置**，写在以这个客户端命名的部分里：`mihomo`、`sing-box`、`dae`。顶层只有各客户端通用的设置。
4. **注释只是注释**。Mio 原样保留注释，不读取其中的内容，也不写进设备下载的文件。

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
- 出口是策略组、节点或内置出口：`DIRECT`（直连）、`REJECT`（拒绝）、`REJECT-DROP`（丢弃）、`PASS`（跳过这条规则）。
- `MATCH,出口` 匹配其余所有连接，写在最后，放在分组外面。

可以直接使用的规则类型：

| 匹配 | 类型 |
| --- | --- |
| 域名 | `DOMAIN`、`DOMAIN-SUFFIX`、`DOMAIN-KEYWORD`、`DOMAIN-WILDCARD`、`DOMAIN-REGEX` |
| 目标 IP | `IP-CIDR`、`IP-CIDR6`、`IP-SUFFIX`、`IP-ASN` |
| 分类 | `GEOSITE`、`GEOIP`，分类名来自 Geo 数据库，写错时检查会给出相近的名称 |
| 规则集 | `RULE-SET`，内容是 `rule-providers` 里的键名 |
| 端口与协议 | `DST-PORT`、`SRC-PORT`、`IN-PORT`、`NETWORK`、`DSCP` |
| 来源 | `SRC-IP-CIDR`、`SRC-IP-SUFFIX`、`SRC-IP-ASN`、`SRC-GEOIP`、`IN-TYPE`、`IN-USER`、`IN-NAME` |
| 应用 | `PROCESS-NAME`、`PROCESS-PATH`（以及各自的 `-REGEX`、`-WILDCARD`）、`UID`。Android 应用用包名写 `PROCESS-NAME` |
| 组合 | `AND`、`OR`、`NOT`，例如 `AND,((NETWORK,udp),(DST-PORT,443)),REJECT` |

目标 IP、`GEOIP` 和 `RULE-SET` 可以在末尾加 `no-resolve`，表示不为了匹配这条规则而解析域名。不支持 `SUB-RULE`。

## 节点来源

`proxy-providers` 的键名供策略组的 `use` 引用，`url` 指向节点库中的来源。来源的下载地址、更新间隔和节点内容在节点库里管理，这里只能写对当前配置生效的调整：

| 键 | 作用 |
| --- | --- |
| `filter`、`exclude-filter`、`exclude-type` | 按名称（正则表达式）保留或排除，按协议排除 |
| `dialer-proxy` | 这些节点通过哪个出口连接 |
| `override` | `additional-prefix`、`additional-suffix`、`proxy-name`（`[{pattern, target}]`），以及 `udp` 等开关 |

配置里不能直接写 `proxies`。把自己的节点加进节点库，再引用它的来源。引用之后，节点名可以像策略组一样用作规则出口和策略组成员。

## 策略组

`proxy-groups` 里的每一项是一个策略组：

| 键 | 作用 |
| --- | --- |
| `name`、`type` | 名称和类型。类型有 `select`、`url-test`、`fallback`、`load-balance` |
| `proxies` | 固定成员：策略组、节点或内置出口 |
| `use`、`include-all` | 加入指定来源的节点，或全部节点 |
| `filter`、`exclude-filter`、`exclude-type` | 筛选加入的节点，不影响 `proxies` |
| `default-selected` | `select` 默认使用的成员，不写时是第一个 |
| `empty-fallback` | 没有成员时使用的节点或内置出口 |
| `url`、`interval`、`tolerance` | 测速地址、间隔（秒）和切换容差（毫秒） |
| `strategy` | `load-balance` 的分配方式：`consistent-hashing`、`round-robin`、`sticky-sessions` |

Mio 在生成设备文件时算出每个策略组的成员，设备拿到的是完整的节点列表。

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
| `hosts` | 域名到 IP 或另一个域名 |
| `tun` | `enable`、`stack`（`system`、`gvisor`、`mixed`）、`device`、`mtu`、`auto-route`、`auto-redirect`、`auto-detect-interface`、`strict-route`、`dns-hijack`、`inet4-address`、`inet6-address`、`route-address`、`route-exclude-address`、`include-interface`、`exclude-interface`、`include-uid`、`exclude-uid`、`include-android-user`、`include-package`、`exclude-package` |
| `sniffer` | `enable`，以及 `sniff` 里的 `HTTP`、`TLS`、`QUIC` |
| `geox-url` | `geoip`、`geosite`、`mmdb`、`asn`：Mio 从哪里下载 Geo 数据库 |
| `dns` | 见下 |

不写内容的设置等于没有写，客户端使用自己的默认值。空列表 `[]` 表示明确没有，例如 `fake-ip-filter: []`。

`dns` 里的键：

- `enable`、`listen`、`ipv6`、`prefer-h3`、`use-hosts`、`use-system-hosts`。
- `enhanced-mode`：`fake-ip`、`redir-host` 或 `normal`。相关的有 `fake-ip-range`、`fake-ip-range6`、`fake-ip-filter` 和 `fake-ip-filter-mode`（`blacklist`、`whitelist`、`rule`）。`rule` 时过滤列表写规则，例如 `DOMAIN-SUFFIX,lan,real-ip`。
- `nameserver` 是主要的服务器，`nameserver-policy` 为指定的域名换用其他服务器。`default-nameserver` 只用来解析服务器自己的域名。
- `proxy-server-nameserver` 解析节点的域名，`direct-nameserver` 解析直连的域名。
- `fallback` 和 `fallback-filter`（`geoip`、`geoip-code`、`geosite`、`ipcidr`、`domain`）处理不可信的结果。
- `respect-rules`：连接 DNS 服务器时遵循分流规则，需要同时填写 `proxy-server-nameserver`。

服务器写作 `223.5.5.5`、`tls://dns.example.com`、`https://1.1.1.1/dns-query`、`quic://…`、`system`。末尾可以加 `#出口`，通过指定的策略组或节点连接，`#RULES` 表示按分流规则连接。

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
    +rules:                      # 加在生成的规则前面
      - {protocol: bittorrent, outbound: 自动选择}

dae:
  global:
    lan_interface: br-lan
```

合并方式：

| 写法 | 结果 |
| --- | --- |
| 一组键值 | 逐个键合并 |
| 带 `name` 或 `tag` 的列表 | 同名的合并，其余的加在最后 |
| 列表位置写成一组键值 | 键名是 `name` 或 `tag`，只修改已有的项 |
| `+键` | 加在 Mio 生成的列表前面 |
| `键+` | 加在 Mio 生成的列表后面 |
| `键!` | 完全替换 |
| 值为空 | 删除这一项 |
| 其他值 | 替换 |

客户端没有对应功能时，Mio 会尽量换成接近的写法，并在「输出格式」页列出差异。差异不影响发布。
