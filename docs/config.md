# 配置格式

配置采用 Mihomo 的 YAML 格式，各项设置与 [Mihomo 文档](https://wiki.metacubex.one/config/)一致，仅有以下三点不同：

1. 节点和规则集保存在节点库和规则库中，配置仅引用它们。每个来源和规则集都有 ID 和名称：ID 是其在配置中的键名，名称仅用于显示。
2. 规则支持分组和备注。规则、节点来源和策略组均可[停用](#停用)。
3. 注释原样保留在配置中，不会写入设备的配置文件。

检查配置时会指出无效的键、值和名称。

已有的配置可直接导入或粘贴。定义在配置中的节点和规则集须移至节点库和规则库后才能发布：导入时自动完成，粘贴后选择“整理”，Agent 保存草稿时将 `tidy` 设为 true。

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
    note: 公司服务固定使用香港节点
    rules:
      - DOMAIN-SUFFIX,example.com,香港
      - rule: DOMAIN-SUFFIX,example.net,香港
        note: 迁移完成前停用
        disabled: true
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
```

## 规则

`rules` 按从上到下的顺序匹配，首个匹配的规则生效。每一项支持以下三种格式：

| 格式 | 用途 |
| --- | --- |
| `类型,内容,策略` | 单条规则，与 Mihomo 相同 |
| `{rule, note, disabled}` | 单条规则，可添加备注或停用 |
| `{name, note, disabled, rules}` | 规则分组，`name` 和 `rules` 必填 |

- `note` 为备注。`disabled: true` 停用规则，用于分组时停用整组。停用的规则保留在配置中，不会发送给设备。
- 分组不影响匹配顺序，不支持嵌套。
- 策略可以是策略组、节点或内置策略：`DIRECT`（直连，`COMPATIBLE` 与其相同）、`REJECT`（拒绝）、`REJECT-DROP`（丢弃）、`PASS`（跳过该规则）。
- `MATCH,策略` 匹配其余所有连接，应置于列表末尾、分组之外。

支持的规则类型：

| 匹配条件 | 类型 |
| --- | --- |
| 域名 | `DOMAIN`、`DOMAIN-SUFFIX`、`DOMAIN-WILDCARD`，支持中文域名。另有 `DOMAIN-KEYWORD`、`DOMAIN-REGEX` |
| 目标 IP | `IP-CIDR`、`IP-CIDR6`、`IP-SUFFIX`、`IP-ASN` |
| 分类 | `GEOSITE`、`GEOIP`，分类名称来自 GEO 数据库，名称不存在时检查会提示相近的名称 |
| 规则集 | `RULE-SET`，内容为 `rule-providers` 中的键名 |
| 端口与协议 | `DST-PORT`、`SRC-PORT`、`IN-PORT`、`NETWORK`、`DSCP` |
| 来源 | `SRC-IP-CIDR`、`SRC-IP-SUFFIX`、`SRC-IP-ASN`、`SRC-GEOIP`、`IN-TYPE`、`IN-USER`、`IN-NAME`。`REMATCH-NAME` 匹配由 `rematch` 节点返回并重新匹配的连接 |
| 进程 | `PROCESS-NAME`、`PROCESS-PATH`（以及各自的 `-REGEX`、`-WILDCARD`）、`UID`。Android 应用使用 `PROCESS-NAME` 匹配包名 |
| 逻辑规则 | `AND`、`OR`、`NOT`，例如 `AND,((NETWORK,udp),(DST-PORT,443)),REJECT` |
| 子规则 | `SUB-RULE`，见[子规则](#子规则) |

目标 IP、`GEOIP` 和 `RULE-SET` 规则的末尾可添加 `no-resolve`，表示不为匹配该规则解析域名。添加 `src` 时匹配连接的来源，例如 `IP-CIDR,192.168.1.0/24,DIRECT,src`。

UDP 连接（例如 QUIC 和游戏）只能经过支持 UDP 的节点。许多协议的节点需要声明 `udp: true`，可在节点来源中统一开启。规则选中的节点不支持 UDP 时，Mihomo 跳过该规则继续匹配，没有其他匹配的规则时直连。如需避免直连，请在 `MATCH` 之前添加 `NETWORK,udp,REJECT`。

### 子规则

`sub-rules` 定义独立的规则列表。`SUB-RULE,(条件),名称` 将符合条件的连接转到指定的列表匹配：

```yaml
rules:
  - SUB-RULE,(NETWORK,udp),UDP
  - MATCH,节点选择

sub-rules:
  UDP:
    - GEOIP,CN,DIRECT
    - rule: DST-PORT,443,REJECT
      note: 阻止浏览器使用 QUIC
```

- 括号内仅支持一个条件，需要多个条件时使用逻辑规则，例如 `SUB-RULE,(AND,((NETWORK,udp),(DST-PORT,443))),UDP`。
- 子规则的格式与 `rules` 相同，同样支持分组、备注和停用，也可转到其他子规则，但不能形成循环。
- 子规则中没有匹配的规则时，返回原位置继续匹配后续规则。
- 在子规则中，策略 `PASS-RULE` 仅跳过当前规则，继续匹配子规则中的下一条；`PASS` 离开子规则，继续匹配 `rules` 中的下一条。
- 监听器的 `rule` 和 `rematch` 节点的 `target-sub-rule` 也可填写子规则的名称，对应的连接使用该子规则代替 `rules`。

## 停用

暂不使用的内容可添加 `disabled: true` 停用，无需删除。停用的内容保留在配置中，不会发送给设备。规则、规则分组、节点来源和策略组均支持，例如 `{name: 香港, type: url-test, use: [main], disabled: true}`。

节点库中的来源和节点也可停用，对使用它们的所有配置生效，Agent 使用 `mio_save_source`。仅在当前配置中停用个别节点时，在来源的 `exclude-filter` 中填写完整的节点名称，见[筛选节点](#筛选节点)。

引用已停用内容的规则、策略组等无需修改，重新启用后自动恢复：

- 策略组跳过已停用的成员。
- 策略已停用的规则不生效，连接继续匹配后续规则。`MATCH` 的策略不能停用，否则其余连接将直连，检查会报错。
- 前置代理已停用的节点不会发送给设备。
- DNS 服务器指定的策略已停用时，按分流规则连接。

## 节点来源

`proxy-providers` 的键名为来源的 ID，供策略组的 `use` 引用，`url` 指向节点库中的来源。名称、下载地址、更新间隔和节点在节点库中管理。

节点依次经过节点库、配置和策略组，每一层处理上一层的结果。节点库中的筛选、停用、重命名和连接参数对使用该来源的所有配置生效，配置获取的是处理后的节点。以下各项为当前配置的覆写，不影响节点库和其他配置：

| 键 | 作用 |
| --- | --- |
| `disabled` | [停用](#停用)该来源 |
| `filter`、`exclude-filter`、`exclude-type` | [筛选节点](#筛选节点) |
| `dialer-proxy` | 前置代理：来源的节点均通过该策略组或节点连接 |
| `override` | 重命名：`additional-prefix`、`additional-suffix`、`proxy-name`（`[{pattern, target}]`）。开关：`udp`、`tfo`、`mptcp`、`skip-cert-verify`、`udp-over-tcp`。其他参数：`ip-version`、`interface-name`、`routing-mark`、`up`、`down`、`name-cert-verify` |

自建节点同样保存在节点库中。定义在 `proxies` 中的节点在整理时移至节点库，每一项可以是完整的节点或节点链接。

`url` 为 `mio://sources/` 时表示尚未选择来源，可使用 `name` 说明其用途。分享的配置均采用此格式，使用者选择自己的来源后才能发布。

节点名称可像策略组一样用作规则的策略和策略组的成员。节点重名时，后续节点自动添加序号，例如 `香港 01 (2)`。

REALITY 节点无法连接时，服务器可能要求后量子密钥交换：Xray 26.9 及更高版本要求启用，低于 Xray 25.5 或 sing-box 1.12 的版本不支持。节点链接使用 VLESS Encryption 或 ML-DSA-65 时自动启用，其他链接和订阅未声明时不启用。启用方式：

- 来源的所有节点：在节点库中编辑该来源，将“连接参数”中的“REALITY 后量子密钥交换”设为“全部开启”。Agent 使用 `mio_save_source` 将 `override` 中的 `support-x25519mlkem768` 设为 true。
- 自建节点：编辑该节点，开启“REALITY 后量子密钥交换”，对应 `reality-opts` 中的 `support-x25519mlkem768`。

启用后仍无法连接时，将客户端指纹（`client-fingerprint`）改为 `chrome`，其他指纹不一定支持。

### 脚本

没有订阅，只有网页或接口时，可编写 JavaScript 脚本获取节点。在面板中添加节点时选择“脚本”，Agent 使用 `mio_save_source` 的 `script`、`variables` 和 `secrets`。例如从网页的表格中提取 SOCKS5 节点：

```js
async function main(env) {
  const response = await fetch('https://example.com/servers')
  const page = await response.text()
  const nodes = []
  for (const [row] of page.matchAll(/<tr[\s\S]*?<\/tr>/g)) {
    const cells = row.match(/<td[\s\S]*?<\/td>/g) ?? []
    // 按表格中各列的顺序填写
    const [name, server, port] = cells.map(text)
    if (!server) continue
    nodes.push({
      name,
      type: 'socks5',
      server,
      port: Number(port),
      username: env.username,
      password: env.password,
    })
  }
  return nodes
}

function text(cell) {
  return cell.replace(/<[^>]*>/g, '').trim()
}
```

- `main` 返回节点列表，每一项为 Mihomo 格式的节点或节点链接。也可返回一段文本，格式与订阅相同。
- 使用标准的 `fetch` 发送请求，可设置方法、请求头和内容，也可发送多次，例如先登录再获取节点。未设置 `User-Agent` 时与下载订阅相同。Cookie 不会自动保存，需要时使用 `response.headers.getSetCookie()` 读取，并通过请求头 `Cookie` 发送。
- `env` 包含变量，用于传入用户名、密码等不宜写在脚本中的文本，名称由脚本决定。脚本读取的变量自动显示在面板中，供用户填写，未填写的为 `undefined`。
- 变量默认保密，面板隐藏其值，Agent 仅可查看其名称。无需保密的变量可在面板中取消勾选“保密”。Agent 使用 `variables` 设置普通变量，使用 `secrets` 设置保密变量。
- 每次运行不能超过 60 秒，其中计算时间不能超过 5 秒，最多发送 100 次请求，下载的内容合计不能超过 32 MB。脚本不能访问文件。
- 调试时可使用 `console.log`，输出的内容显示在面板的“控制台输出”中。各次请求的结果显示在“响应内容”中。
- 更新、筛选和重命名与订阅相同。脚本出错或未返回节点时，继续使用上次获取的节点。
- Agent 编写或修改的脚本仅可访问公网地址。

### 协议的版本要求

较新的协议需要较高版本的 Mihomo。设备上的 Mihomo 不支持某个节点的协议时，会拒绝整份配置，可使用 `exclude-type` 排除这些节点：

| 协议 | Mihomo 最低版本 |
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

`proxy-groups` 中的每一项为一个策略组：

| 键 | 作用 |
| --- | --- |
| `name`、`type` | 名称和类型。类型支持 `select`、`url-test`、`fallback`、`load-balance` |
| `disabled` | [停用](#停用)该策略组 |
| `proxies` | 固定成员：策略组、节点或内置策略 |
| `use`、`include-all` | 引入节点：指定来源或全部来源 |
| `filter`、`exclude-filter`、`exclude-type` | [筛选](#筛选节点)引入的节点 |
| `default-selected` | `select` 的默认成员，省略时为首个成员 |
| `empty-fallback` | 备用策略：没有成员时使用的策略组、节点或内置策略 |
| `url`、`interval`、`timeout`、`expected-status` | 延迟测试的地址、间隔（秒，默认 300）、超时（毫秒，默认 5000）和期望状态码 |
| `tolerance` | `url-test` 的切换容差（毫秒） |
| `lazy`、`max-failed-times` | 空闲时不测试（默认开启）；最大失败次数，达到后立即测试（默认 5） |
| `strategy` | `load-balance` 的负载均衡策略：`consistent-hashing`、`round-robin`、`sticky-sessions` |
| `hash-key` | 哈希依据：设为 `in-user` 时按入站用户分配，不能与 `round-robin` 同时使用 |
| `disable-udp`、`hidden`、`icon` | 禁用 UDP、在客户端中隐藏、图标地址 |

Mio 在生成设备的配置文件时计算每个策略组的成员：

- `proxies` 中的成员在前，保持书写顺序，不受筛选影响。引入的节点在后，按来源的顺序排列。
- 通过某个策略组连接的节点不会成为该组的成员，以避免循环。两个策略组均引入了通过对方连接的节点时，检查会报错，需使用 `exclude-filter` 等方式排除其中一方。
- 没有成员的策略组会被其他策略组跳过，也不会出现在设备上。规则、DNS 服务器或前置代理使用此类策略组时，连接将直连，检查会给出警告。设置 `empty-fallback` 后，改用备用策略。

### 筛选节点

节点来源和策略组使用相同的三个键筛选节点，可同时使用：

- `filter`：仅保留名称匹配的节点。
- `exclude-filter`：排除名称匹配的节点。
- `exclude-type`：排除指定协议的节点，以 `|` 分隔，例如 `ss|vmess`。

名称使用正则表达式匹配，例如 `^香港 01$` 仅匹配该节点。多个表达式以反引号分隔，匹配任意一个即可，节点按 `filter` 中表达式的顺序排列。按地区筛选时，可在面板中直接选择地区，Agent 使用 `mio_list_regions` 获取相同的表达式。

来源的筛选以节点库中的节点名称为准，策略组的筛选以来源覆写后的名称为准。

节点来源排除某个节点时，该来源中通过此节点连接的节点也会被排除。

## 规则集

`rule-providers` 的键名为规则集的 ID，供 `RULE-SET` 引用，`url` 指向规则库中的规则集。名称、内容、下载地址和更新间隔在规则库中管理，配置中仅填写 `type` 和 `url`。规则直接写入设备的配置文件，设备无需另行下载。

新的规则集可先定义在配置中，整理时移至规则库。`name` 和 `note` 为其在规则库中的名称和备注，省略 `name` 时使用键名：

```yaml
rule-providers:
  ads: {type: http, name: 广告, url: https://example.com/ads.yaml, interval: 86400}
  office: {type: inline, name: 公司内网, note: 仅限办公网络访问, payload: [DOMAIN-SUFFIX,corp.example.com]}
```

## ID

节点来源和规则集的 ID 支持英文字母、数字和 `-`、`_`、`.`、`@`、`!`、`+`，须以字母或数字开头。添加时可自行填写，留空时根据名称或地址生成。

在节点库或规则库中修改 ID 后，使用该条目的配置草稿同步更新，发布后对设备生效。名称可随时修改，不影响配置。

## 复用内容

锚点（`&auto`、`*auto`，名称仅支持英文字母、数字、`-` 和 `_`）和合并键（`<<`）可用于任意位置，效果等同于展开后的内容，单独声明的键优先。锚点可定义在以 `x-` 开头的顶层键中，此类键不会写入设备的配置文件：

```yaml
x-auto: &auto {type: url-test, include-all: true, interval: 300}

proxy-groups:
  - {name: 香港, <<: *auto, filter: 香港|HK}
  - {name: 日本, <<: *auto, filter: 日本|JP}
```

用于定义锚点的顶层键也可使用其他名称，但可能与 Mihomo 今后新增的设置重名。

一份配置只能包含一个 YAML 文档，不支持使用 `---` 分隔多个文档。

## 通用设置

| 键 | 内容 |
| --- | --- |
| `mode`、`log-level`、`ipv6`、`find-process-mode` | 运行模式、日志级别、IPv6、进程匹配 |
| `mixed-port`、`port`、`socks-port`、`redir-port`、`tproxy-port` | 本机代理端口，不能重复 |
| `allow-lan`、`bind-address`、`lan-allowed-ips`、`lan-disallowed-ips` | 局域网访问 |
| `authentication`、`skip-auth-prefixes` | 代理认证的用户，格式为 `用户名:密码`，以及免认证的网段 |
| `unified-delay`、`tcp-concurrent`、`interface-name`、`routing-mark`、`keep-alive-idle`、`keep-alive-interval`、`disable-keep-alive` | 出站连接 |
| `external-controller`、`secret`、`external-ui`、`external-ui-name`、`external-ui-url`、`external-controller-cors` | 外部控制器和 Web 面板。`external-controller-cors` 包含 `allow-origins`、`allow-private-network` |
| `external-controller-tls`、`external-controller-unix`、`external-controller-pipe`、`external-controller-routing-mark`、`external-doh-server`、`tls` | 外部控制器的其他监听方式和证书 |
| `profile` | `store-selected`、`store-fake-ip`：重启后保留策略组选择和 Fake IP 映射 |
| `hosts` | 将域名映射到 IP 或其他域名。一个域名匹配多项时，更精确的优先 |
| `tun` | `enable`、`stack`（`system`、`gvisor`、`mixed`、`mips`）、`device`、`mtu`、`auto-route`、`auto-redirect`、`auto-detect-interface`、`strict-route`、`dns-hijack`、`inet6-address`、`route-address`、`route-exclude-address`、`include-interface`、`exclude-interface`、`include-uid`、`exclude-uid`、`include-android-user`、`include-package`、`exclude-package` 等。网卡的 IPv4 地址取自 `dns` 的 `fake-ip-range` |
| `sniffer` | `enable`、`sniff`（`HTTP`、`TLS`、`QUIC`，各有 `ports` 和 `override-destination`）、`override-destination`、`force-dns-mapping`、`parse-pure-ip`、`force-domain`、`skip-domain`、`skip-src-address`、`skip-dst-address` |
| `dns` | 见 [DNS](#dns) |
| `listeners`、`tunnels`、`inbound-tfo`、`inbound-mptcp`、`ss-config`、`vmess-config`、`tuic-server`、`iptables` | 其他入站 |
| `geodata-mode`、`geodata-loader`、`geosite-matcher`、`geo-auto-update`、`geo-update-interval` | 设备读取和更新 GEO 数据库的方式 |
| `global-ua`、`etag-support` | 设备下载文件时的 User-Agent 和 ETag 支持 |
| `ntp`、`experimental`、`clash-for-android` | 时间同步、实验性功能、Android 客户端的设置 |

值为空的设置等同于未设置，使用 Mihomo 的默认值。空列表 `[]` 表示明确为空，例如 `fake-ip-filter: []`。Mio 无法识别的设置会给出警告，并原样写入设备的配置文件。

GEO 数据库由 Mio 下载并提供给设备，下载地址在规则库中设置，配置中无需 `geox-url`。设备缺少配置所需的数据库时，Mihomo 会拒绝整份配置，因此 Mio 尚未下载该数据库时，检查会给出警告：

| 数据库 | 需要该数据库的设置 |
| --- | --- |
| GeoSite | `GEOSITE` 规则，以及各处的 `geosite:` 分类 |
| GeoIP MMDB | `GEOIP` 和 `SRC-GEOIP` 规则（`lan` 除外），以及设置了 `fallback` 的 `dns`，除非 `fallback-filter` 中设置了 `geoip: false`。设置 `geodata-mode: true` 时改用 GeoIP DAT |
| ASN | `IP-ASN` 和 `SRC-IP-ASN` 规则 |

## DNS

`dns` 支持以下键：

- `enable`、`listen`、`ipv6`、`prefer-h3`、`use-hosts`、`use-system-hosts`。
- `enhanced-mode`：`fake-ip`、`redir-host` 或 `normal`。相关的有 `fake-ip-range`、`fake-ip-range6`、`fake-ip-ttl`、`fake-ip-disable-mapping`、`fake-ip-filter` 和 `fake-ip-filter-mode`（`blacklist`、`whitelist`、`rule`）。使用 `rule` 时，过滤列表的每一项为规则，例如 `DOMAIN-SUFFIX,lan,real-ip`。
- `nameserver` 为默认的 DNS 服务器，`default-nameserver` 用于解析 DNS 服务器的域名。
- `nameserver-policy` 为指定域名设置 DNS 服务器。一个域名匹配多项时，更精确的优先，与顺序无关，例如 `www.example.com` 和 `example.com` 均优先于 `+.example.com`。`geosite:` 和 `rule-set:` 按书写顺序匹配：位于其前的域名优先于该分类，该分类优先于位于其后的域名。
- `proxy-server-nameserver` 用于解析节点的域名，`direct-nameserver` 用于解析直连的域名，省略时遵循 `nameserver-policy` 和 `nameserver`。设置后，可通过 `proxy-server-nameserver-policy` 为部分节点的域名指定服务器，通过 `direct-nameserver-follow-policy` 使直连的域名优先遵循 `nameserver-policy`。
- `respect-rules`：连接 DNS 服务器时遵循分流规则，需同时设置 `proxy-server-nameserver`。
- `fallback`、`fallback-filter`（`geoip`、`geoip-code`、`geosite`、`ipcidr`、`domain`）和 `fallback-lazy-query` 用于处理不可信的解析结果。
- `cache-algorithm`（`lru`、`arc`）、`cache-max-size`、`ipv6-timeout`、`listen-routing-mark`。

用于解析节点域名的服务器须可直连，否则在连接节点之前无法使用。负责解析的服务器（包括 `fallback`）均需经过代理时，Mio 在设备的配置文件中改用可直连的服务器：依次从 `nameserver` 和 `default-nameserver` 中选择，均没有时使用系统 DNS。检查会给出警告，并列出改用的服务器。

### DNS 服务器格式

支持的格式有 `223.5.5.5`、`tcp://…`、`tls://dns.example.com`、`https://1.1.1.1/dns-query`、`quic://…`、`system`、`dhcp://网卡名称` 和 `rcode://refused`。

末尾可添加 `#策略`，通过指定的策略组或节点连接，`#RULES` 表示按分流规则连接。指定网卡时使用 `#interface-name=eth0`。Mihomo 支持的 `#eth0` 格式无法与不存在的策略区分，因此检查会报错。

策略之后可使用 `&` 添加参数，例如 `https://1.1.1.1/dns-query#自动选择&h3=true`。支持的参数有 `h3`、`skip-cert-verify`、`name-cert-verify`、`ecs`、`ecs-override`、`disable-reuse`、`disable-ipv4`、`disable-ipv6` 和 `disable-qtype-类型编号`。因此，用于 DNS 服务器的策略组和节点，名称不能包含 `&` 和 `=`。

`ts://节点名称` 表示 Tailscale 节点所在网络的 DNS，`et://节点名称` 对应 EasyTier 节点，适用于在 `nameserver-policy` 中解析仅在该网络内有效的域名，例如 `+.example.ts.net: ts://公司`。节点名称不能包含空格，以及 `/`、`:`、`#` 等在地址中有特殊含义的字符。
