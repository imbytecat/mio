# Mio 部署与维护

## 从 GitHub Releases 安装

在 [Releases](https://github.com/imbytecat/mio/releases) 选择版本。Linux 和 macOS 分别下载 `linux` 和 `darwin` 的 tar.gz，Windows 下载 zip。x86-64 选 `amd64`，Apple Silicon 和其他 64 位 ARM 设备选 `arm64`。同时下载 `checksums.txt`。在 Linux 上可将两份文件放到同一目录，运行 `sha256sum --ignore-missing -c checksums.txt`。

解压后用 `./mio --version` 检查版本，Windows 用 `mio.exe --version`。程序已包含面板和默认配置。运行 `./mio` 即可启动，无需预设管理员凭据。默认数据目录是当前工作目录下的 `data`。用 `-data` 指定固定目录，避免更换工作目录时创建空实例。

## Docker Compose

在仓库目录运行 `docker compose up -d`，再用 `docker compose logs mio` 查看最新启动链接。镜像使用 mise 构建，进程以 UID/GID 65532 运行，数据写入命名卷 `mio-data` 的 `/data`。容器没有 shell，管理命令直接执行 `/mio`。

- 默认映射 `127.0.0.1:8787`。反向代理与服务在同一台主机时，将 HTTPS 站点根路径转发到这里。面板、下载地址和机器人接口共用该站点。请保留 `Host` 和 `Authorization`，传递可信的 `X-Forwarded-Proto`，禁用含查询参数的访问日志。
- 更新前执行 `docker compose stop` 并备份命名卷。更新源代码后再执行 `docker compose up -d --build`。`docker compose down` 保留数据，添加 `-v` 会删除卷。容器不附带可选的 Mihomo 可执行文件。

## 首次设置和登录

第一次启动时，终端或容器日志会显示一条 15 分钟内有效的链接。打开它，输入两次管理员密码并保存，即可进入面板。密码需要 12 到 128 个字符，建议用密码管理器生成并保存。每个实例只有一个管理员，无需用户名或注册。

- 设置码位于链接的 `#setup=` 之后。浏览器读取后清除地址片段，提交密码时才会发送设置码。未完成设置前请保护启动日志和链接。链接过期后重启服务，使用最新一条链接。初始化成功后重启不会再显示链接。
- 在远程主机部署时，请从自己的 HTTPS 站点打开面板，在首次设置页粘贴链接或设置码。日志里的 `127.0.0.1` 指向运行 Mio 的主机。
- 之后只需输入密码。面板会话存入 SQLite，有效期 12 小时，服务重启后仍可使用。在「设置 → 登录与安全」可查看和退出其他设备。修改密码需要当前密码，成功后所有面板会话失效。
- 从 v1.0.0 升级时，先备份并继续使用原数据目录，更新 Compose 文件并重新构建。现有实例首次升级也需要按上述流程设置密码。旧环境变量和管理员 Bearer 凭据不再使用，原来的订阅、历史、快照、分享链接和机器人密钥保留。

### 忘记密码

在有权访问数据目录的主机终端执行下面对应的命令。按提示输入两次新密码，输入时不会回显。可在服务运行中操作。

```sh
# 二进制部署，路径与启动时保持一致
./mio reset-password -data ./data

# Docker Compose
docker compose exec mio /mio reset-password -data /data
```

自动化时可通过标准输入传入一行密码。请勿把密码写在命令行参数中。重置只更新管理员密码并结束面板登录。分享链接和机器人密钥需单独删除。

## 构建和启动

生产运行一个 Go 进程，使用本地持久化目录。SQLite 驱动使用 `modernc.org/sqlite`。开发、预览和发布脚本都设置 `CGO_ENABLED=0`，无需安装 C 编译器。pnpm 管理前端依赖，Node.js 运行 Vite 和面板检查工具。构建不需要管理员密码或订阅凭据。

```sh
mise trust
mise install
mise run deps
mise run validate
```

发布物为 `dist/mio`，包含默认配置与静态资源。限制数据目录只允许服务账号访问。

```sh
./dist/mio -listen 127.0.0.1:8787 -data ./data
```

在 <http://127.0.0.1:8787> 登录。远程访问时在前面设置 HTTPS 反向代理，保留原始 Host，传递 X-Forwarded-Proto，关闭带查询参数的访问日志。设备链接使用打开面板时的站点根地址，发给其他设备时请从它们能访问的域名打开面板。每个目录仅运行一个实例。

默认执行结构检查。可传入 `-mihomo /path/to/mihomo`，预览时通过独立进程逐份执行 `mihomo -t`。配置走标准输入。内核首次初始化可能下载 Geo 数据，缓存在数据目录的 kernel 子目录。没有可用节点的订阅无法做完整校验。面板会标示实际检查范围。程序不启动代理服务。

## 日常操作

代理来源提供节点，代理组组合节点和固定选项，分流规则决定命中后的出口。在「配置订阅」完成最后组合。`subscription.sections` 省略时跟随全部分组，空列表只保留个人规则和兜底。`subscription.groups` 省略时包含全部代理组，空列表只生成规则、嵌套成员和前置代理依赖的组。节点范围始终由所选来源限制。模板不携带本机的来源绑定，导入后可重新指定。

Mio 将选择的节点展开为 `proxies`，代理组通过 `proxy-groups` 的 `proxies` 引用成员。支持 [Mihomo 代理组](https://wiki.metacubex.one/config/proxy-groups/) 的 `select`、`url-test`、`fallback`、`load-balance`。自动测速可设容差，故障转移按可用性和成员顺序选择，负载均衡可选一致性哈希、轮询或粘性会话。只有两种哈希策略支持按 `in-user` 分配。健康检查由客户端运行。

在「代理 → 自定义节点」把节点或组拖到前置代理位置。`dialer-proxy` 作用于该节点的拨号连接，节点的角色指定了 `via` 时由角色统一决定。查看完整订阅的节点时可切换模拟入口，客户端实时选择和延迟可能不同。请勿把落地节点加入它自己的入口组。独立代理集合只包含节点，使用它的客户端要提供对应的前置组。

「代理 → 添加来源」粘贴完整地址，点「拉取节点」。试读成功后核对名称、协议、服务器、端口和跳过行数，再保存。保存使用本次快照。订阅按来源顺序合并，第一份来源提供用量头。`name` 是自动分配的稳定 ID，`title` 可重名，改名不影响引用或分享。

JustMySocks 使用 `adapter: clash` 和完整的 `params.url`。选择 `params.preset: justmysocks` 时按线路编号重命名，`params.names` 可覆盖默认对照表。粘贴的地址和查询参数保持原样。

**从旧版升级前**，如果保存过 `adapter: justmysocks`，先备份数据目录。用旧版「设置 → 编辑配置」把这些来源改为 `adapter: clash`，将 `params` 替换为仅含完整 `url` 的映射，保留来源 ID，预览并保存。新版启动后在「代理」里选择 JustMySocks 预设并重新拉取。含旧式来源的历史文档无法直接恢复，请另存原始配置和自定义线路名。

在「代理」主动刷新。远程节点默认每 60 分钟、规则每 720 分钟允许重新获取，超过间隔后由下一次相关设备请求触发。打开面板和查询域名只读取已有数据。网络请求超时为 12 秒，单份上游限制为 16 MiB。更新失败继续使用该来源的上次有效快照，无快照则跳过。所有节点不可用时返回 503。

在「分流」或快捷搜索框粘贴网址，只提交域名。个人规则默认精确匹配，勾选后才包含子域名。分流层按文档顺序匹配，标有 `beforeOverrides: true` 的层排在个人规则之前。缺少上游规则、IP、进程或端口时，离线推演可能与设备实际结果不同。预览只比较已登记域名。临时规则到期后服务端停止下发它，替换同域名的旧个人规则时可借助历史恢复旧值。

服务端保存立即生效。设备要更新订阅才能收到修改。版本号随配置保存递增，快照刷新和临时规则到期不单独产生版本。设备的拉取记录只说明服务端已发送配置。无法由此确认客户端采用了该配置。

「分流 → 规则集合」管理本地条件和远程列表。支持 classical、domain、ipcidr 的 YAML 或文本，以及 domain、ipcidr 的 MRS。远程规则默认停用。启用后点「刷新」或编辑时点「拉取并预览」获取内容。停用会清除规则快照，保留定义。远程规则可切换为本地内容，确认后停止同步。

「分流 → 路由规则」直接指定匹配条件或引用规则集合。上下箭头或拖动手柄即可换序，拖到分段标题插入段首，拖到「新建分段」自动分段。排序立即保存，可撤销。整段移动到个人规则分界线另一侧时，段内规则一起改变优先级。删除引用保留规则集合，删除集合则一并移除引用和分享链接。最终订阅按此顺序展开为 `rules`。分段只用于 Mio 内排序和选取，不会生成 `sub-rules`。「编辑兜底」可调整最后的 `GEOIP,CN` 和 `MATCH`。

「分流 → 分流模板」只替换角色、节点池、代理组、策略、分段、规则集合和兜底。启用的远程规则须有快照，导出时转为本地条件。模板省略来源绑定、健康检查地址和图标。导入会保留本机节点、订阅、DNS、个人规则和检查域名，引用不匹配时拒绝保存。接收者在导入时取得一份副本，之后需要重新导入才会同步。希望单条规则集持续更新时，分享 `rules` 链接并将它作为 `clash-classical` 远程来源。请检查自己填写的规则、名称和备注，避免分享私有信息。

## 配置格式与备份

- 「设置」导出、编辑和导入 `version: 2` 的整份配置 YAML，格式见[出厂文档](../internal/engine/seed.yaml)。必须指定 `refresh.nodes` 和 `refresh.rules`。只有显式标记 `beforeOverrides: true` 的分流层优先于个人规则，分流层名称不影响顺序。文件含节点凭据，导入后先看预览，确认替换范围，再按需刷新。
- 历史保留最近 20 个版本。删除资源会一并删除它的链接和快照。恢复配置会创建新版本，不会找回已删除的链接。每条链接持有独立 token，泄露时新建链接并删除旧链接即可。
- 完整备份时先停止服务，复制整个数据目录，包括 SQLite 主文件和可能存在的 WAL。恢复时在空目录还原副本，使用相同的 `-data` 路径启动。数据库备份含管理员密码哈希、会话、节点与设备令牌。还原后密码、未过期会话和链接会一起回退。请保护备份，必要时重置密码并检查分享和机器人授权。
- 启动、导入和历史恢复只接受当前格式。程序不会自动迁移或覆盖不支持的配置。文档格式版本与面板显示的保存版本号相互独立。

## HTTP 接口

管理请求使用面板登录后的 HttpOnly Cookie。只在 HTTPS 或本机使用。设备使用独立的分享链接，自动化使用带权限的 MCP 密钥。管理员密码仅用于面板登录与改密。

| 请求                                      | 用途                                                  |
| ----------------------------------------- | ----------------------------------------------------- |
| GET /api/session                          | 查询 setupRequired 和 authenticated                    |
| POST /api/setup                           | 首次提交 code 和 password，成功后自动登录              |
| POST /api/session                         | 提交 password 登录                                     |
| DELETE /api/session                       | 退出当前会话                                           |
| POST /api/password                        | 提交 currentPassword 和 newPassword，退出全部会话     |
| GET /api/sessions                         | 查看当前有效的面板登录                                 |
| DELETE /api/sessions/{id}                 | 退出指定的其他设备                                     |
| GET /api/state                            | 来源状态、分流顺序、策略、版本、设备与检查结果        |
| GET /api/source/{name}、GET /api/document | 显式读取来源参数或整份配置，含凭据                    |
| GET /api/source/{name}/url | 显式读取完整上游地址 |
| GET /api/nodes/{kind}/{name} | 按 providers 或 subscriptions 查看快照中的节点 |
| GET /api/subscription/{name}/config | 当前快照生成的 Mihomo YAML，含凭据 |
| GET /api/rules/{name} | 单个规则集、远程地址与当前匹配条件 |
| POST /api/resolve                         | 传入 host，返回首条命中与不确定项                     |
| POST /api/preview                         | 传入当前版本 base 和改动，返回预览与短期 key          |
| POST /api/preview/config | 同一登录会话传入预览 key 和订阅 name 以查看待生成 YAML，含凭据 |
| POST /api/apply                           | 传入 key 保存，返回版本号。草稿过期或数据变化返回 409 |
| POST /api/refresh                         | 传入 name 更新单个来源，空对象更新全部                |
| GET、POST /api/links                      | 查看或创建链接，创建时指定 base、kind、name、label    |
| GET /api/links/{id}                       | 显式复制单条链接，含 token                            |
| DELETE /api/links/{id}                    | 删除单条分享链接                                      |
| GET、POST /api/bots                       | 列出或创建机器人密钥，创建时指定 label、scope         |
| DELETE /api/bots/{id}                     | 删除机器人密钥                                        |
| GET /subscriptions/{name}?token=…         | 完整配置，附加 dl=1 可下载为文件                      |
| GET /providers/{name}?token=…             | 单个来源的节点列表                                    |
| GET /rules/{name}?token=…                 | 单个规则集的 YAML payload，行为为 classical            |
| GET /templates/routing?token=…            | 可导入 Mio 的分流模板                               |

完整请求字段见 [Go 端改动定义](../internal/service/edit.go) 和 [面板调用](../web/src/api.ts)。管理接口只供可信管理员使用。

## 机器人接入

在面板「设置」创建机器人密钥，明文仅显示一次。每个助手使用独立密钥，请保存在客户端的凭据设置中。删除后新请求立即失效。远程客户端需要能访问本站的 HTTPS 入口。使用 `Authorization: Bearer <机器人密钥>`，不要将密钥放进 URL。机器人凭据不能登录管理面板，面板登录也不能用于 MCP。

唯一的机器人入口是 `POST /mcp`，使用 [MCP 2026-07-28 的 Streamable HTTP](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http)。选择支持该协议和 Bearer 认证的客户端，地址填写 `https://你的域名/mcp`。服务端按密钥权限提供工具列表。通过 `server/discover` 发现能力，`tools/list` 查询工具和参数，`tools/call` 调用工具。每次请求都校验密钥，服务端无需维护协议会话。当前使用预先创建的密钥，不提供 OAuth 授权服务器。

反向代理需保留 `Host`、`Authorization`、`Mcp-Protocol-Version`、`Mcp-Method`、`Mcp-Name`、`Accept` 和 `Content-Type` 请求头。代理应覆盖客户端传来的 `X-Forwarded-Proto`，HTTPS 站点设为 `https`。

本机直连可使用 `http://127.0.0.1:8787/mcp`。向远程客户端提供 MCP 时，推荐用上面的 Compose 部署和 HTTPS 反向代理。直接运行二进制时，如果代理通过回环地址连接 Mio，却传入公网域名作为 `Host`，官方 SDK 会拒绝请求并返回 403。此时可让代理通过受限的私有网络地址连接 Mio，只允许代理访问该端口。

| 权限 | 可执行操作 |
| --- | --- |
| 只读 `read` | `state` 读取脱敏配置摘要和版本，`resolve` 查询域名 |
| 分流 `routing` | 另可用 `preview` 预览个人规则、修改分流、添加本地规则集、删除规则集，用 `apply` 提交自己的预览 |
| 管理 `admin` | 另可用 `nodes` 查看节点，`configuration` 读取含凭据的完整 YAML，预览全部配置或历史恢复，`refresh` 刷新，`links` 查看链接元数据，`create_link` 创建链接，`delete_link` 删除链接 |

写权限允许助手直接提交预览，请在客户端开启操作确认。先用 `state` 获取 `version`，再用 `preview` 传 `base` 和单项修改。新建来源或订阅时省略 `name`，返回 `sourceId` 或 `subscriptionId`。若同时新建，自动把来源追加到订阅。编辑时使用已有 ID。向用户展示影响后再提交 `apply` 的 `key`。预览归创建者所有，最多保留 5 分钟。数据变化时需要重新预览。完整配置和新建链接的结果可能包含凭据，只向信任的服务授予管理权限。

## 开发和验证

- 从仓库根目录执行 `mise tasks` 查看任务。`mise run deps` 在 `web/` 内用 pnpm 按锁文件安装前端依赖。添加依赖用 `mise exec -- pnpm --dir web add 包名`，版本默认精确锁定。
- `mise run dev` 构建面板到 `web/dist`，然后运行 `cmd/mio`。另开终端可用 `mise run dev:panel` 启动 Vite 热更新，接口代理到 `127.0.0.1:8787`。
- `mise run preview:fixture` 运行 `cmd/preview`，使用临时数据库和固定的虚构网络，启动后用终端里的链接设置本次预览的密码，详见[首页](../README.md)。远程规则夹具是占位数据，部分预期域名会显示偏差。
- `mise run validate` 执行面板静态检查、Go vet、GoReleaser 配置检查、发布构建和 Go 测试。发布测试重启 SQLite 后用设备接口逐份核对完整配置。
- `mise run test:race` 按需安装 Zig，用 `zig cc` 和 cgo 运行 Go 竞态检测。普通测试和发布构建不依赖 C 编译器。
- `mise run test:kernel` 按需安装与 Go 模块版本一致的 Mihomo，对三份夹具额外运行内核校验。Geo 数据放在 `.cache/kernel`。

## GitHub Actions 发版

[工作流](../.github/workflows/ci.yaml) 对 push、拉取请求和手动运行执行验证。只有推送以 `v` 开头的标签，且验证成功，才会运行 GoReleaser。在要发布的提交上创建语义化版本标签。以下命令以首个稳定版为例。

```sh
git tag -a v1.0.0 -m "Mio v1.0.0"
git push origin refs/tags/v1.0.0
```

使用 `v1.0.0-rc.1` 一类标签会生成预发布版。GoReleaser 从完整 Git 历史生成变更记录，上传六个纯 Go 压缩包和 SHA-256 清单。若上传中断，可重跑该标签的原工作流，同名附件会被替换。发布不会重启或更新自托管实例。

发布任务使用 GitHub Actions 自动提供的 `GITHUB_TOKEN`。验证只读，仅发布任务申请 `contents: write`。如无法上传附件，请检查仓库的 [Actions 权限](https://docs.github.com/actions/security-for-github-actions/security-guides/automatic-token-authentication)。

在本地仓库试打包时，先安装依赖并构建面板，再运行快照模式。产物写入 `dist/release`，不会创建远端 Release。

```sh
mise run deps
mise run snapshot
```

以下为出厂规则的设计取舍。具体实例以面板里保存的配置为准。

## DNS 与嗅探

- 默认用国内 DoH（阿里、腾讯）：国内站点，以及 Apple、微软、游戏下载这类在国内有 CDN 的全球服务，都能拿到就近节点，最后的 `GEOIP,CN` 也据此判断直连。
- `geosite:gfw` 中的被墙域名只交给国外 DoH（`1.1.1.1`、`8.8.8.8`），`#RULES` 让查询按分流规则经代理发出：在国内既不受污染，也不会把这些查询发给国内 DNS；出国后 Proxy 切到直连，同样解析正确。不要把默认 DNS 整体换成国外，否则上述全球服务会失去国内 CDN。
- 被墙域名里服务器在境外的，不能再被域名规则送去直连。`.cn` 规则和国内列表整段收走了几个（`google.cn`、`google.ms`、`bloomberg.cn`、`lightnovel.cn`、`baidu.jp`、`c.mi.com`），已在本地规则里交回代理。富途、长桥、老虎等券商的 `.cn` 域名服务器在境内，只是 DNS 被污染，解析正确后直连可用，保持不动。
- `proxy-server-nameserver` 固定国内 DoH，节点域名的解析不依赖代理本身。
- fake-ip 下连接自带域名，分流按域名进行。嗅探只补没有域名的纯 IP 连接（例如设备另设了加密 DNS），结果只用于匹配规则，不改写目标地址。

## 出国使用

默认选择在国外照常可用：国外流量继续经代理，被墙域名的 DNS 经代理查询。按需调整：

- 国外网站直连：Dialer 选 DIRECT（链式出口节点也改为直连），Proxy 选 Dialer。
- 需要中国 IP 的国内服务：`🇨🇳 CN` 选回国节点；用完切回 DIRECT，国内列表中的微软、Windows 更新等才不会绕回国内。
- 美卡、AI 等分组保持原节点，出口 IP 与平时一致。

## 服务分组

专门的分组只给挑出口的服务，其余走 `Proxy`：

- 挑地区：`🎬 Streaming`、`🤖️ AI`、`🔍 Google` 的内容和功能随出口地区变化，银行固定在所属国家组。
- 挑出口稳定：`💳 PayPal`、`💳 Stripe`、`📈 Crypto` 的风控不接受出口来回变。
- 需要单独开关：`🎮 Gaming`、`🚀 Speedtest`、`📍 IPinfo` 要能在直连和某个节点之间切换。
- 只要求出口不在大陆的服务不设分组、不固定国家，直接走 `Proxy`，Apple 推送和 Duolingo 即是如此。

## 国家分组

`🇺🇸 US`、`🇭🇰 HK` 等国家组是手动选择组：选定的节点不会因测速或一次健康检查失败被换掉，银行、AI 这类要求出口稳定的服务依赖这一点。两类订阅的默认值不同：

- 地区优先策略 `regional` 默认使用对应地区的第一个节点，`Proxy` 排在最后。默认节点不可用时需手动选择其他节点。
- 通用策略 `standard`：默认 `Proxy`。没有对应国家的节点、也没人手动选过，照样能上网；需要固定国家时再选节点。

已在客户端选过节点的国家组不受默认值影响。

带国旗的分组按国家代码排序（CN、DE、HK、US），各分组里的国家选项同理；每组第一项是默认值，不参与排序。国家组只给有规则指向的国家；没有国家组的节点（日本、新加坡、台湾等）仍列在各服务分组里，可以直接选。

## Apple 推送

iPhone、iPad、Mac 上所有应用的推送共用一条到 `*.push.apple.com` 的长连接（TCP 5223，回退 443）。2026 年 5 月前后起，多个社区反馈这条连接的出口 IP 在大陆时，Telegram、X、Signal 等未在国区上架的应用收不到推送，换到境外出口即恢复。Apple 没有公开说明，这是经验结论。

- `push.apple.com` 与 [Apple 公布的 APNs 网段](https://support.apple.com/102266) 走 `Proxy`。它只要求出口不在大陆，不挑地区，因此不单独设组。不使用上游的 Apple 整包列表：它会把 App Store 下载、iCloud 和系统更新一并带进代理。
- 规则生效要等系统重建长连接：更新订阅后开关一次飞行模式。
- 微信等国内应用的通知也走这条连接，稳定性取决于 `Proxy` 当前的节点。节点不稳导致通知延迟或漏收时换一个节点；节点全部不可用时把 `Dialer` 选为 DIRECT、`Proxy` 选为 `Dialer`，国内应用的通知即恢复（境外应用的推送随之失效）。
- 只对经过 Mihomo 的流量有效。手机用 VPN 类客户端时，系统可能让这条连接绕过隧道，需在客户端打开「包含 APNs」或「包含所有网络」一类的开关。

## 国际服务的国区版本

不少国际服务在大陆另有一套域名，上游的品牌列表会把它们一并收进代理分组。去向按它是不是独立运营的版本来定，不看域名后缀：

- 独立运营的国区版本走 `🇨🇳 CN`：账号、内容和服务器都与国际版分开，要从大陆出口访问。暴雪国服（网易运营）、完美世界运营的 CS 与 Dota 2 国服站点、`xboxlive.cn` 下载节点、云上贵州 iCloud、世纪互联运营的 Azure 与 Microsoft 365、AWS 中国区都属于这一类，本地规则把 `.cn` 和网易的域名在服务列表之前交回 CN。抖音的 `snssdk.com`、腾讯视频的 `smtcdns` 同理，上游是按 TikTok、WeTV 收录的。
- 国际版仍在使用、或直连不通的 `.cn` 域名跟随国际版，排在 `.cn` 规则之前：
  - `duolingo.cn` 随 Duolingo 走 `Proxy`。国际版 App 在国内也请求它，直连时国际账号加载不出课程和排行榜。按社区经验，Duolingo 只看出口是否在大陆（另外还看设备时区和账号绑定的手机号），不挑地区，因此不固定国家。
  - 带 `paypal` 的域名随 `💳 PayPal`，包括跳转到全球站的 `paypal.com.cn` 和贝宝的国区站点 `paypal.cn`。PayPal 的风控对出口 IP 敏感，整个品牌只用一个出口。
  - `google.cn`、`googleapis.cn` 随 `🔍 Google`。`google.cn` 在被墙域名列表里，DNS 交给国外 DoH，解析到的境外地址直连不通，开发者镜像站走代理同样可用。`googleapis.cn` 是国行 Android 手机上 Play 服务的入口：直连时商店分到境内下载节点，这些节点又随 Google 列表走代理，应用会一直停在等待下载。`gstatic.cn` 等其余 Google 的 `.cn` 域名解析在境内，保持直连。
  - 带 `speedtest` 的域名随 `🚀 Speedtest`。国内运营商的测速节点多挂在 `.cn` 域名下，和测速站点走同一个组，该组选了节点时测到的才是那条线路；测速网 `speedtest.cn` 也在其中。
  - QUIC 不跟随这几条规则：`.cn` 整段在 `GEOSITE,CN` 里，UDP 443 先按国内 QUIC 例外交给 `🇨🇳 CN`。这些域名目前要么不应答 QUIC，要么不通告 HTTP/3（`paypal.com.cn`），客户端实际走的都是 TCP。
- Apple 与微软没有整包规则，由上游列表和解析结果决定：
  - App Store、系统更新这类在国内有 CDN 的直连，iCloud、Apple ID 等解析到 Apple 自有网段的走 `Proxy`。
  - Apple 的地区查询 `gspe1-ssl.ls.apple.com` 随上游 AI 列表走 `🤖️ AI`，Apple Intelligence 依赖它。iOS、macOS 26 起地图按定位判断，人在大陆仍是高德数据；更早的系统上，没有国内蜂窝网络的设备可能被切到国际版地图。这是社区经验，Apple 没有公开说明。
  - 国内列表收录了关键词 `microsoft` 以及 `office.com`、`sharepoint.com`，Microsoft 365 国际版与 Windows 更新直连；`live.com`、`bing.com` 在代理列表里，必应看到的是国际版。

## 游戏平台

登录和下载是不同的域名，分开处理：平台的登录、商店与社区走 `🎮 Gaming`，下载 CDN 直连，下载规则排在平台规则之前。

- Steam：商店、社区和网页登录走 `🎮 Gaming`，其中商店与社区在被墙域名列表里。下载（`steamcontent.com` 与国内 CDN）和客户端自身的连接（`steamserver.net`）直连；按社区经验，Steam 靠这条连接判断所在位置，直连才会分到国内下载节点。
- PlayStation：游戏下载（`dl.playstation.net`）与系统更新（`update.playstation.net`）直连，主下载域名在国内有 CDN 节点。PSN 其余部分走 `🎮 Gaming`，包括被国内列表整段收录的两个登录域名 `account.sony.com`、`sonyentertainmentnetwork.com`，登录与商店因此是同一个出口。PSN 不在被墙域名列表里，直连通常也能登录，默认走代理只是沿用上游的归属；节点出口被 Sony 封禁（错误 WS-37397-9）时在该组换一个节点。
- 主机联机不归订阅管。NAT 检测与对战流量直接发往 IP，不带域名（`stun.playstation.net` 等在 `fake-ip-filter` 里，主机拿到的是真实地址），只能按 IP 归属地分流：国内直连，国外走 `Proxy`。同一局对战里两种出口都可能出现，NAT 类型和联机因此会出问题。遇到时在路由器上让主机整机绕过代理，或整机固定一个支持 UDP 的节点；这属于设备本地设置，不往订阅里加规则。

## 可选的 Tailscale 出站

需要 MagicDNS 时，在配置文档中设置自己的 `tailnet` 域名并添加 `type: tailscale` 节点。只在包含该节点的订阅中生成相应的 `nameserver-policy`。出厂不预设任何私有网络。客户端须支持 Tailscale 出站，授权在设备上完成，不要把认证密钥写入订阅。
