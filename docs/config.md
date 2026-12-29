# 配置格式

配置就是 Mihomo 的 YAML，设置的写法和作用都与 [Mihomo 的文档](https://wiki.metacubex.one/config/)相同，只有三点不同：

1. 节点和规则集放在节点库和规则库中，配置只引用它们。每个来源和规则集都有 ID 和名称：ID 是它在配置里的键名，名称只用来显示。
2. 规则可以分组和写备注。规则、节点来源和策略组都可以[停用](#停用)。
3. 注释原样保留在配置中，不会写进设备的文件。

写错的键、值和名称会在检查时指出。

现成的配置可以直接导入或粘贴。直接写在配置里的节点和规则集，移到节点库和规则库后才能发布：导入时自动完成，粘贴后选择“整理”，Agent 保存草稿时把 `tidy` 设为 true。

```yaml
mixed-port: 7890
mode: rule
unified-delay: true
dns:
  enable: true
  enhanced-mode: fake-ip
  nameserver: [https://dns.alidns.com/dns-query]

proxy-providers:
  main: {type: http, url: mio://sources/k3x9a7mq2p}

proxy-groups:
  - {name: 节点选择, type: select, include-all: true}
  - {name: 香港, type: url-test, use: [main], filter: 香港|HK}

rule-providers:
  ads: {type: http, url: mio://rulesets/yq45n5q7cc}

rules:
  - RULE-SET,ads,REJECT
  - name: 工作
    note: 公司的服务固定使用香港
    rules:
      - DOMAIN-SUFFIX,example.com,香港
      - rule: DOMAIN-SUFFIX,example.net,香港
        note: 迁移完成前先停用
        disabled: true
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
```

## 规则

`rules` 从上到下匹配，先匹配到的生效。每一项是下面三种之一：

| 写法 | 用途 |
| --- | --- |
| `类型,内容,出口` | 一条规则，和 Mihomo 相同 |
| `{rule, note, disabled}` | 一条带备注或已停用的规则 |
| `{name, note, disabled, rules}` | 一组规则。`name` 和 `rules` 必填 |

- `note` 是备注。`disabled: true` 停用规则，写在分组上时停用整组。停用的规则留在配置里，不会发给设备。
- 分组不改变匹配顺序，也不能嵌套。
- 出口是策略组、节点或内置出口：`DIRECT`（直连，`COMPATIBLE` 与它相同）、`REJECT`（拒绝）、`REJECT-DROP`（丢弃）、`PASS`（跳过这条规则）。
- `MATCH,出口` 匹配其余所有连接，写在最后，放在分组外面。

可以使用的规则类型：

| 匹配 | 类型 |
| --- | --- |
| 域名 | `DOMAIN`、`DOMAIN-SUFFIX`、`DOMAIN-WILDCARD`，中文域名可以直接写。另有 `DOMAIN-KEYWORD`、`DOMAIN-REGEX` |
| 目标 IP | `IP-CIDR`、`IP-CIDR6`、`IP-SUFFIX`、`IP-ASN` |
| 分类 | `GEOSITE`、`GEOIP`，分类名来自 GEO 数据库，写错时检查会给出相近的名称 |
| 规则集 | `RULE-SET`，内容是 `rule-providers` 里的键名 |
| 端口与协议 | `DST-PORT`、`SRC-PORT`、`IN-PORT`、`NETWORK`、`DSCP` |
| 来源 | `SRC-IP-CIDR`、`SRC-IP-SUFFIX`、`SRC-IP-ASN`、`SRC-GEOIP`、`IN-TYPE`、`IN-USER`、`IN-NAME`。`REMATCH-NAME` 是由 `rematch` 节点送回来重新匹配的连接 |
| 进程 | `PROCESS-NAME`、`PROCESS-PATH`（以及各自的 `-REGEX`、`-WILDCARD`）、`UID`。Android 应用用包名写 `PROCESS-NAME` |
| 组合 | `AND`、`OR`、`NOT`，例如 `AND,((NETWORK,udp),(DST-PORT,443)),REJECT` |
| 转到子规则 | `SUB-RULE`，见[子规则](#子规则) |

目标 IP、`GEOIP` 和 `RULE-SET` 可以在末尾加 `no-resolve`，表示不为了匹配这条规则而解析域名。末尾加 `src` 时匹配连接的来源，例如 `IP-CIDR,192.168.1.0/24,DIRECT,src`。

UDP 连接（例如 QUIC 和游戏）只能经过支持 UDP 的节点。很多协议的节点需要写明 `udp: true`，可以在节点来源中统一开启。规则选中的节点没有 UDP 时，Mihomo 跳过这条规则继续匹配，没有其他规则可用时直接连接。不希望直连时，在 `MATCH` 前面加一条 `NETWORK,udp,REJECT`。

### 子规则

`sub-rules` 里是另外的规则列表。`SUB-RULE,(条件),名称` 让符合条件的连接去匹配其中一个：

```yaml
rules:
  - SUB-RULE,(NETWORK,udp),UDP
  - MATCH,节点选择

sub-rules:
  UDP:
    - GEOIP,CN,DIRECT
    - rule: DST-PORT,443,REJECT
      note: 让浏览器不用 QUIC
```

- 括号里只能有一个条件。需要几个条件时用组合，例如 `SUB-RULE,(AND,((NETWORK,udp),(DST-PORT,443))),UDP`。
- 子规则的写法和 `rules` 相同，也可以分组、写备注和停用。还可以再转到别的子规则，但不能循环。
- 子规则里没有匹配的规则时，回到原处继续匹配后面的规则。
- 在子规则里，出口 `PASS-RULE` 只跳过这一条，继续匹配子规则中的下一条；`PASS` 离开子规则，继续匹配 `rules` 中的下一条。
- 监听器的 `rule` 和 `rematch` 节点的 `target-sub-rule` 也可以写子规则的名称，这些连接用它代替 `rules`。

## 停用

暂时不用的内容不必删除，写上 `disabled: true` 就会停用：留在配置里，不会发给设备。规则、规则的分组、节点来源和策略组都可以这样写，例如 `{name: 香港, type: url-test, use: [main], disabled: true}`。

节点库中的来源和节点也可以停用，对使用它们的所有配置生效，Agent 使用 `mio_save_source`。只在当前配置中停用几个节点时，把它们的完整名称写在来源的 `exclude-filter` 中，见[筛选节点](#筛选节点)。

引用了停用内容的地方不需要修改，重新启用后恢复原样：

- 策略组跳过已停用的成员。
- 出口已停用的规则不起作用，继续匹配后面的规则。`MATCH` 的出口不能停用，否则其余连接会直连，检查会报错。
- 前置代理已停用的节点不会发给设备。
- DNS 服务器的出口已停用时，按分流规则连接。

## 节点来源

`proxy-providers` 的键名是来源的 ID，供策略组的 `use` 引用，`url` 指向节点库中的来源。名称、下载地址、更新间隔和节点在节点库中管理。在节点库中也可以筛选节点、修改节点名称和连接参数，对使用它的所有配置生效。这里只写对当前配置生效的调整：

| 键 | 作用 |
| --- | --- |
| `disabled` | [停用](#停用)这个来源 |
| `filter`、`exclude-filter`、`exclude-type` | [筛选节点](#筛选节点) |
| `dialer-proxy` | 这些节点通过哪个出口连接 |
| `override` | 改名：`additional-prefix`、`additional-suffix`、`proxy-name`（`[{pattern, target}]`）。开关：`udp`、`tfo`、`mptcp`、`skip-cert-verify`、`udp-over-tcp`。其他参数：`ip-version`、`interface-name`、`routing-mark`、`up`、`down`、`name-cert-verify` |

自建节点也放在节点库中。写在 `proxies` 里的节点在整理时会移到节点库，每一项可以是完整的节点，也可以是一个分享链接。

`url` 写作 `mio://sources/` 时表示还没有选择来源，可以用 `name` 写明它是什么。分享出去的配置都是这样，得到它的人选择自己的来源后才能发布。

节点名可以像策略组一样用作规则出口和策略组成员。节点重名时，后面的会加上序号，例如 `香港 01 (2)`。

REALITY 节点连接不上时，可能是服务器要求后量子密钥交换：Xray 26.9 或更新版本都要求，早于 Xray 25.5 或 sing-box 1.12 的服务器则不支持。订阅没有写明时，在节点库中编辑这个来源，把“连接参数”中的“REALITY 后量子密钥交换”设为“全部开启”，Agent 用 `mio_save_source` 把 `override` 中的 `support-x25519mlkem768` 设为 true。自建节点对应 `reality-opts` 中的 `support-x25519mlkem768`。

较新的协议需要较新的 Mihomo。设备上的 Mihomo 不支持某个节点的类型时，会拒绝整份配置，可以用 `exclude-type` 排除这些节点：

| 类型 | Mihomo 的最低版本 |
| --- | --- |
| `mieru` | 1.19.0 |
| `anytls` | 1.19.3 |
| `sudoku` | 1.19.17 |
| `masque` | 1.19.20 |
| `trusttunnel` | 1.19.21 |
| `openvpn`、`tailscale`、`gost-relay` | 1.19.25 |
| `rematch` | 1.19.28 |
| `shadowquic` | 1.19.29 |
| `zerotier` | 1.19.30 |
| `easytier` | 1.19.31 |
| `naive` | 1.19.36 |

## 策略组

`proxy-groups` 里的每一项是一个策略组：

| 键 | 作用 |
| --- | --- |
| `name`、`type` | 名称和类型。类型有 `select`、`url-test`、`fallback`、`load-balance` |
| `disabled` | [停用](#停用)这个策略组 |
| `proxies` | 固定成员：策略组、节点或内置出口 |
| `use`、`include-all` | 加入指定来源的节点，或全部来源的节点 |
| `filter`、`exclude-filter`、`exclude-type` | [筛选](#筛选节点)加入的节点 |
| `default-selected` | `select` 默认使用的成员，不写时是第一个 |
| `empty-fallback` | 备用出口：没有成员时使用的策略组、节点或内置出口 |
| `url`、`interval`、`timeout`、`expected-status` | 测速地址、间隔（秒，默认 300）、超时（毫秒，默认 5000）和要求的状态码 |
| `tolerance` | `url-test` 的切换容差（毫秒） |
| `lazy`、`max-failed-times` | 没有连接时不测速（默认开启），连续失败多少次后立即测速（默认 5） |
| `strategy` | `load-balance` 的分配方式：`consistent-hashing`、`round-robin`、`sticky-sessions` |
| `hash-key` | 写 `in-user` 时按登录用户分配，不能和 `round-robin` 一起使用 |
| `disable-udp`、`hidden`、`icon` | 禁用 UDP、在客户端中隐藏、图标地址 |

Mio 在生成设备的文件时算出每个策略组的成员：

- `proxies` 排在最前面，保持书写的顺序，不受筛选影响。加入的节点排在后面，按来源的先后排列。
- 通过某个策略组连接的节点不会成为它的成员，否则会循环。两个策略组都加入了经过对方连接的节点时，检查会报错，需要用 `exclude-filter` 等方式去掉其中一边。
- 没有成员的策略组不算成员：其他策略组会跳过它，设备上也不会出现。规则、DNS 服务器或前置代理使用这样的策略组时，连接会直连，检查会给出警告。写了 `empty-fallback` 时，由备用出口代替。

### 筛选节点

节点来源和策略组用同样的三个键筛选节点，可以同时使用：

- `filter`：只保留名称匹配的节点。
- `exclude-filter`：排除名称匹配的节点。
- `exclude-type`：排除这些协议的节点，用 `|` 分隔，例如 `ss|vmess`。

名称用正则表达式匹配，`^香港 01$` 只匹配这一个节点。多个表达式用反引号分隔，匹配任意一个即可，节点按 `filter` 中表达式的先后排列。

节点来源排除了某个节点时，来源中经过它连接的节点也会排除。

## 规则集

`rule-providers` 的键名是规则集的 ID，供 `RULE-SET` 引用，`url` 指向规则库中的规则集。名称、内容、下载地址和更新间隔在规则库中管理，这里只写 `type` 和 `url`。规则直接写进设备的文件，设备不需要另外下载。

新的规则集可以先写在配置里，整理时会移到规则库。`name` 和 `note` 是它在规则库中的名称和备注，不写 `name` 时使用键名：

```yaml
rule-providers:
  ads: {type: http, name: 广告, url: https://example.com/ads.yaml, interval: 86400}
  office: {type: inline, name: 公司内网, note: 只在办公室能访问, payload: [DOMAIN-SUFFIX,corp.example.com]}
```

## ID

节点来源和规则集的 ID 可以使用英文字母、数字和 `-`、`_`、`.`、`@`、`!`、`+`，以字母或数字开头。添加时可以自己填写，不填写时按名称或地址生成。

在节点库或规则库中修改 ID 后，使用它的配置草稿会一起修改，发布后对设备生效。名称可以随时修改，不影响配置。

## 复用相同的内容

锚点（`&auto`、`*auto`，名称只能用英文字母、数字、`-` 和 `_`）和合并键（`<<`）可以用在任何位置，效果等于把内容写出来，自己写的键优先。锚点可以放在以 `x-` 开头的顶层键里，这样的键不会写进设备的文件：

```yaml
x-auto: &auto {type: url-test, include-all: true, interval: 300}

proxy-groups:
  - {name: 香港, <<: *auto, filter: 香港|HK}
  - {name: 日本, <<: *auto, filter: 日本|JP}
```

存放锚点的顶层键也可以用别的名称，但以后可能和 Mihomo 新增的设置重名。

一份配置只能有一个 YAML 文档，不能用 `---` 分成几个。

## 通用设置

| 键 | 内容 |
| --- | --- |
| `mode`、`log-level`、`ipv6`、`find-process-mode` | 运行模式、日志级别、是否使用 IPv6、是否查找连接来自哪个进程 |
| `mixed-port`、`port`、`socks-port`、`redir-port`、`tproxy-port` | 本机代理端口，不能重复 |
| `allow-lan`、`bind-address`、`lan-allowed-ips`、`lan-disallowed-ips` | 局域网访问 |
| `authentication`、`skip-auth-prefixes` | 代理的用户，写作 `用户名:密码`，以及不需要登录的网段 |
| `unified-delay`、`tcp-concurrent`、`interface-name`、`routing-mark`、`keep-alive-idle`、`keep-alive-interval`、`disable-keep-alive` | 向外的连接 |
| `external-controller`、`secret`、`external-ui`、`external-ui-name`、`external-ui-url`、`external-controller-cors` | 外部控制器与面板。最后一项包含 `allow-origins`、`allow-private-network` |
| `external-controller-tls`、`external-controller-unix`、`external-controller-pipe`、`external-controller-routing-mark`、`external-doh-server`、`tls` | 外部控制器的其他监听方式和证书 |
| `profile` | `store-selected`、`store-fake-ip`：重启后保留的内容 |
| `hosts` | 域名到 IP 或另一个域名。一个域名符合多条时，写得更具体的优先 |
| `tun` | `enable`、`stack`（`system`、`gvisor`、`mixed`、`mips`）、`device`、`mtu`、`auto-route`、`auto-redirect`、`auto-detect-interface`、`strict-route`、`dns-hijack`、`inet6-address`、`route-address`、`route-exclude-address`、`include-interface`、`exclude-interface`、`include-uid`、`exclude-uid`、`include-android-user`、`include-package`、`exclude-package` 等。网卡的 IPv4 地址取自 `dns` 的 `fake-ip-range` |
| `sniffer` | `enable`、`sniff`（`HTTP`、`TLS`、`QUIC`，各有 `ports` 和 `override-destination`）、`override-destination`、`force-dns-mapping`、`parse-pure-ip`、`force-domain`、`skip-domain`、`skip-src-address`、`skip-dst-address` |
| `dns` | 见 [DNS](#dns) |
| `listeners`、`tunnels`、`inbound-tfo`、`inbound-mptcp`、`ss-config`、`vmess-config`、`tuic-server`、`iptables` | 其他入站 |
| `geodata-mode`、`geodata-loader`、`geosite-matcher`、`geo-auto-update`、`geo-update-interval` | 设备如何读取和更新 GEO 数据库 |
| `global-ua`、`etag-support` | 设备下载文件时使用的设置 |
| `ntp`、`experimental`、`clash-for-android` | 时间同步、实验功能、Android 客户端的设置 |

不写内容的设置等于没有写，使用 Mihomo 的默认值。空列表 `[]` 表示明确没有，例如 `fake-ip-filter: []`。Mio 不认识的设置会给出警告，并原样写进设备的文件。

GEO 数据库由 Mio 下载并提供给设备，地址在规则库中设置，配置里不写 `geox-url`。设备上没有配置用到的数据库时，Mihomo 会拒绝整份配置，因此 Mio 还没有下载到它时，检查会给出警告：

| 数据库 | 用到它的设置 |
| --- | --- |
| GeoSite | `GEOSITE` 规则，以及各处的 `geosite:` 分类 |
| GeoIP MMDB | `GEOIP` 和 `SRC-GEOIP` 规则（`lan` 除外），以及写了 `fallback` 的 `dns`，除非 `fallback-filter` 中写明 `geoip: false`。写了 `geodata-mode: true` 时改用 GeoIP DAT |
| ASN | `IP-ASN` 和 `SRC-IP-ASN` 规则 |

## DNS

`dns` 里的键：

- `enable`、`listen`、`ipv6`、`prefer-h3`、`use-hosts`、`use-system-hosts`。
- `enhanced-mode`：`fake-ip`、`redir-host` 或 `normal`。相关的有 `fake-ip-range`、`fake-ip-range6`、`fake-ip-ttl`、`fake-ip-disable-mapping`、`fake-ip-filter` 和 `fake-ip-filter-mode`（`blacklist`、`whitelist`、`rule`）。`rule` 时过滤列表写规则，例如 `DOMAIN-SUFFIX,lan,real-ip`。
- `nameserver` 是主要的服务器，`default-nameserver` 解析服务器自己的域名。
- `nameserver-policy` 为指定的域名换用其他服务器。一个域名符合多条时，写得更具体的优先，与先后无关，例如 `www.example.com` 和 `example.com` 都优先于 `+.example.com`。`geosite:` 和 `rule-set:` 则按书写的先后匹配：写在它前面的域名都比它优先，也比写在它后面的域名优先。
- `proxy-server-nameserver` 解析节点的域名，`direct-nameserver` 解析直连的域名。不写时和其他域名一样，按 `nameserver-policy` 和 `nameserver` 解析。写了之后，`proxy-server-nameserver-policy` 可以为部分节点的域名指定服务器，`direct-nameserver-follow-policy` 让直连的域名仍然先看 `nameserver-policy`。
- `respect-rules`：连接 DNS 服务器时遵循分流规则，需要同时填写 `proxy-server-nameserver`。
- `fallback`、`fallback-filter`（`geoip`、`geoip-code`、`geosite`、`ipcidr`、`domain`）和 `fallback-lazy-query` 处理不可信的结果。
- `cache-algorithm`（`lru`、`arc`）、`cache-max-size`、`ipv6-timeout`、`listen-routing-mark`。

解析节点域名的服务器要能直连，否则连接节点之前无法使用。原本负责解析的服务器（包括 `fallback`）都要经过代理时，Mio 在设备的文件中换用能直连的：先看 `nameserver`，再看 `default-nameserver`，都没有时使用系统 DNS。检查会给出警告，并说明换成了哪些。

### DNS 服务器的写法

服务器写作 `223.5.5.5`、`tcp://…`、`tls://dns.example.com`、`https://1.1.1.1/dns-query`、`quic://…`、`system`、`dhcp://网卡名称` 或 `rcode://refused`。

末尾可以加 `#出口`，通过指定的策略组或节点连接，`#RULES` 表示按分流规则连接。指定网卡时写作 `#interface-name=eth0`。Mihomo 自己的写法 `#eth0` 无法与写错的出口区分，因此检查会报错。

出口后面可以用 `&` 加参数，例如 `https://1.1.1.1/dns-query#自动选择&h3=true`。参数有 `h3`、`skip-cert-verify`、`name-cert-verify`、`ecs`、`ecs-override`、`disable-reuse`、`disable-ipv4`、`disable-ipv6` 和 `disable-qtype-类型编号`。因此，用作 DNS 出口的策略组和节点，名称不能包含 `&` 和 `=`。

`ts://节点名` 是 Tailscale 节点所在网络自己的 DNS，`et://节点名` 对应 EasyTier 节点，适合在 `nameserver-policy` 中解析只有那个网络认识的域名，例如 `+.example.ts.net: ts://公司`。节点名不能包含空格，以及 `/`、`:`、`#` 等在地址中有含义的符号。
