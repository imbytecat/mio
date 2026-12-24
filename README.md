# Mio · 澪

**自托管的代理订阅转换与配置管理平台**

Mio 集中管理节点订阅、规则集和配置版本。节点和规则可以来自不同格式的来源，配置只写一份，Mio 为每台设备生成对应内核的文件，通过独立的订阅链接分发。

[下载正式版](https://github.com/imbytecat/mio/releases/latest) · [Nightly 版](https://github.com/imbytecat/mio/releases/tag/nightly)

## 格式支持

| 输出格式 | 设备拿到的文件 | 要求 |
| --- | --- | --- |
| Mihomo | 标准 YAML | Mihomo 内核或使用它的客户端 |
| sing-box | JSON | sing-box 1.14 或更新版本 |
| dae | dae 配置 | dae 2.1 或更新版本，仅 Linux |

- **输入** 节点支持分享链接、Clash / Mihomo、sing-box、Surge、Loon、Quantumult X 和 SIP008，规则集支持这些客户端的规则列表、Mihomo 的 MRS 和 sing-box 的 JSON 源文件。Mio 根据内容识别格式。
- **配置** 写法沿用 Clash，见[配置格式](docs/config.md)。各内核通用的设置只写一次，只有某个内核支持的设置写在它自己的部分，用它自己的写法。
- **差异** 某个内核没有对应功能时，Mio 尽量换成接近的写法，并在面板中逐条说明。差异不影响发布。

规则集预览显示转换结果和跳过原因。在「概览」或发布窗口打开「输出预览」，可查看草稿生成的文件，内容与设备下载的一致。设备订阅使用已发布版本。

## 使用 Docker Compose 部署

镜像发布在 `ghcr.io/imbytecat/mio`，支持 amd64 和 arm64。在装有 Docker 和 Compose 的主机上执行：

```bash
mkdir mio && cd mio
curl -fsSLO https://raw.githubusercontent.com/imbytecat/mio/main/compose.yaml
docker compose up -d
docker compose logs mio
```

首次启动时，日志会输出**有效期为 15 分钟的初始化链接**。请使用此链接设置管理员密码。链接过期后，重启服务可生成新链接。请勿转发链接或公开启动日志。

默认访问地址为 <http://127.0.0.1:8787>。SQLite 数据库文件 `mio.sqlite` 保存在 `mio-data` 命名卷中。默认仅允许本机访问。如需从其他设备访问面板或更新订阅，请配置 HTTPS 反向代理，并传递 `X-Forwarded-Proto: https` 和 `X-Forwarded-For`。缺少后者时，访问记录只有代理的地址，不同来源的登录失败也会合并计数。

运行 `docker compose pull && docker compose up -d` 更新服务。镜像标签 `latest` 对应最新正式版，`nightly` 对应 `main` 分支的最新构建。如需固定主版本或次版本，可在 `compose.yaml` 中指定 `6` 或 `6.0` 等标签。

## 直接运行

从 [Releases](https://github.com/imbytecat/mio/releases) 下载对应系统的压缩包，核对 `checksums.txt`，解压后运行 `./mio`（Windows 为 `mio.exe`），打开终端输出的初始化链接。无需安装 Node.js、Go 或数据库。

```text
mio [-listen 127.0.0.1:8787] [-data data] [-log-level info] [-log-format text]
mio -check [-data data]             # 检查此版本能否读取现有的数据库，不改动数据
mio reset-password [-data data]
```

## 系统信息与更新

「系统信息」显示 Mio 版本、运行时长、Go 堆内存、协程数、SQLite 数据库大小和运行环境。「复制系统信息」仅复制页面上的版本和运行数据，便于反馈问题。Go 堆内存统计 Go 堆上的对象，数据库大小按 SQLite 逻辑页计算。

打开此页时，发布版会向 GitHub 检查更新，不会自动安装。正式版和预发布版（如 `6.0.0-rc.1`）跟踪最新正式版。Nightly 版跟踪 `main` 分支的最新构建，版本号末尾是提交时间（UTC），例如 `6.0.1-nightly.20261224072655`。

- **独立程序** 选择「安装更新」并确认后，Mio 会下载当前平台的安装包，核对 `checksums.txt` 中的 SHA-256 并备份数据库。新程序通过版本检查，并确认能读取现有的数据库和启动参数后，才会替换旧程序，用原启动参数重启。检查未通过时，旧程序保持不变。程序文件应保留原名 `mio` 或 `mio.exe`，运行账号需要程序目录和数据目录的写入权限。
- **Docker** 使用镜像更新。在 Compose 目录运行 `docker compose pull && docker compose up -d`。固定版本标签的部署需先调整标签。
- **开发版** 可以手动查询正式版，通过重新构建更新程序。

### 数据格式与版本回退

Mio 仍在快速开发，数据格式可能随版本变化，每个版本只读取自己的格式。遇到其他格式的数据库时，Mio 不会启动，日志会提示原因，原有数据保持不变。此时可以换回原来的版本，或指定空的数据目录重新开始（Docker 部署在 `compose.yaml` 中换用新的数据卷）。在线更新会提前检查，格式不同时不会替换程序。

在线更新保留一份旧程序（`mio.old` 或 `mio.exe.old`），并在替换前将配置、节点库、规则库和订阅链接备份为数据目录中的 `mio-before-update.sqlite`。这份备份含有订阅地址和节点密码，请勿分享。如需回退：

1. 停止服务，换回旧程序并启动。Docker 部署请将 `compose.yaml` 中的镜像改为旧版本标签。
2. 更新后所做的修改仍然保留。如需放弃这些修改，请在「系统设置」中恢复 `mio-before-update.sqlite`。

## 登录会话与设备识别

在「系统设置 → 登录会话」中查看浏览器、系统、登录时间及其他会话的最近活动时间。可单独退出指定会话，或一次退出当前浏览器以外的所有会话。修改管理员密码会注销其他会话并撤销所有 MCP 密钥。退出管理面板不影响设备订阅链接和 MCP 密钥。

- 会话最长有效期为 30 天，连续 7 天未活动会提前失效。最近活动时间按面板请求统计，后台请求也可能更新此时间。
- 服务端根据登录时的 User-Agent 识别浏览器和设备类型，结果仅用于展示。浏览器可能省略或简化版本信息。同一设备上的不同浏览器可以建立多个会话。
- 登录时的 User-Agent 经清理后随会话保存在本机 SQLite 数据库中，最多 512 字节。会话注销时删除，过期记录由后台定期清理。
- 订阅访问记录为每条链接保留最近 200 次请求，包含 IP 地址和最多 200 字节的 User-Agent。会话列表、访问记录接口和应用日志仅展示解析后的客户端摘要。面板导出的备份不含登录会话和访问记录。

## MCP 接入

1. 在「系统设置 → MCP 接入」选择「创建密钥」。为 Agent 命名，选择可访问的配置、访问权限和有效期。默认仅查询，有效期 90 天。
2. 选择客户端格式，点击「复制 MCP 配置」，将 `mio` 条目合并到客户端配置中。支持通用 JSON（如 Claude Code 的 `.mcp.json`）、Cursor 的 `.cursor/mcp.json` 和 Codex 的 `config.toml`。
3. 如果客户端单独填写密钥，使用「复制密钥」和面板显示的服务地址。选择 Streamable HTTP，使用 Bearer 认证。连接后可让 Agent 列出允许访问的配置，再测试某个域名的分流结果。

**密钥仅在创建或重新生成时显示一次。** 复制的配置包含完整密钥，勿将其提交到代码仓库。Mio 在 SQLite 中保存密钥摘要和显示前缀。重新生成会立即使旧密钥失效，保留访问范围与权限，并重新计算有效期。可随时撤销单个密钥。

| 访问权限 | 可用工具（每档包含上一级） |
| --- | --- |
| 仅查询 | `mio_config_guide`、`mio_list_profiles`、`mio_list_targets`、`mio_inspect`、`mio_resolve`、`mio_list_versions` |
| 读取配置 | `mio_get_config`、`mio_list_nodes`、`mio_list_library`，可读取可能含有敏感信息的 YAML |
| 编辑草稿 | `mio_validate_draft`、`mio_edit_draft`、`mio_save_draft`，写入前校验 YAML 和草稿修订号 |
| 编辑并发布 | `mio_publish`，设备下次更新订阅时生效 |

Agent 和面板编辑同一份 YAML。`mio_config_guide` 返回[配置格式](docs/config.md)的完整说明，`mio_list_library` 列出共享库中可以引用的节点来源和规则集，`mio_edit_draft` 只替换指定的片段，检查结果注明所在的行。`mio_inspect` 和 `mio_validate_draft` 可以指定输出格式，列出配置在该格式中的差异。

密钥可以限定为单份配置，也可以访问全部配置（含以后新建的配置）。限定为单份配置的密钥只能看到该配置已引用的共享资源。删除配置会撤销绑定该配置的密钥。账号管理、系统更新、备份和设备订阅令牌不对 MCP 开放。

服务地址为面板所在站点的 `/mcp`。其他设备上的 Agent 需要能访问这个地址，请使用 HTTPS 并让反向代理转发 `Authorization`、`Accept` 和 MCP 协议请求头。如果 Mio 监听回环地址，请让反向代理将上游 `Host` 设为 Mio 的本地监听地址。客户端配置格式见 [Claude Code](https://code.claude.com/docs/en/mcp)、[Cursor](https://cursor.com/docs/context/mcp) 和 [Codex](https://developers.openai.com/codex/mcp/) 文档。

## 日志与备份

Mio 将日志写入标准错误流。默认格式为文本，可通过 `-log-format json` 启用 JSON 输出。日志级别支持 `debug`、`info`、`warn` 和 `error`。可使用 `-log-level` 参数或环境变量 `MIO_LOG_LEVEL`、`MIO_LOG_FORMAT` 设置级别和格式。

面板通过服务端流接收实时日志，断线后从最后收到的序号继续。关闭「实时日志」后可手动刷新。服务端保留最近 1000 条日志，重启后清空。订阅和规则集地址仅记录域名。日志文件的存储与轮转由运行环境管理。

- Docker Compose 默认保留 3 个日志文件，每个上限 10 MB。使用 `docker compose logs mio` 查看日志。
- 使用 systemd 时，运行 `journalctl -u mio` 查看日志。

忘记管理员密码时，请运行 `mio reset-password`。Docker Compose 用户可运行 `docker compose exec mio /mio reset-password -data /data`。重置密码将注销所有会话并撤销全部 MCP 密钥，不影响配置和订阅链接。

在「系统设置」中可下载或恢复 SQLite 备份。恢复备份将覆盖当前配置、历史版本、节点库、规则库和订阅链接，保留管理员密码和登录状态。备份不含 MCP 密钥。恢复会撤销绑定单份配置的密钥，授权给全部配置的密钥继续有效。订阅内容和远程规则集将在后台重新下载。备份只能由数据格式相同的版本恢复，也可以选择更新前自动保存的 `mio-before-update.sqlite`。需要完整副本时，请停止服务后备份整个数据目录。

## 快速开始

1. 选择「添加订阅」或「添加节点」，Mio 将使用「简洁」模板创建首个配置。也可导入已有配置或手动选择模板。
2. 在「节点」和「策略组」中核对节点来源及生效成员。
3. 在「概览」中发布配置，然后为设备生成订阅链接。在客户端中扫码或粘贴链接即可导入。

### 更改范围与生效时间

| 操作 | 影响范围 | 生效时间 |
| --- | --- | --- |
| 编辑节点库或规则库 | 所有引用该资源的配置 | 设备下次更新订阅时 |
| 编辑节点设置、策略组、分流规则、DNS、通用设置或输出格式 | 当前配置草稿 | 发布后，设备下次更新订阅时 |
| 恢复历史版本 | 当前配置草稿 | 重新发布后，设备下次更新订阅时 |

### 节点与策略组

「节点库」集中管理订阅和自建节点。可手动输入节点参数，也可通过剪贴板、二维码图片或 YAML 导入节点。无法使用的节点（例如缺少密码或端口无效）会被跳过，不影响其他节点，节点库会列出原因。

在配置的「节点」页选择来源，打开「节点设置」即可按地区、名称或协议筛选节点，设置名称前后缀、重命名规则及 UDP 等参数。Mio 先应用节点库设置，再应用当前配置的设置。

「节点预览」按行对照原始名称和处理结果。「全部」保留来源顺序，「保留」显示筛选后的顺序，「排除」显示排除原因，「重命名」可核对名称变化。支持按名称、协议或服务器搜索。配置中的预览支持直接排除和恢复指定节点。

新建策略组时选择策略类型，并指定是否包含全部节点。创建后在「成员筛选」中设置名称匹配、地区和排除协议，也可批量添加手动成员并拖动排序。为避免循环引用，自动收集成员时会排除经当前策略组连接的节点。

### 分流与发布

- **分流规则** 按顺序匹配，支持域名、网址、IP 网段、端口、应用、共享规则集、GEOSITE 和 GEOIP 分类，也可以输入完整的条件，例如 `AND,((NETWORK,udp),(DST-PORT,443))`。规则可以写备注、分组、排序和停用，分组可以整组停用。
- **测试分流** 可分别模拟草稿和已发布版本。「指定出口」为当前域名或 IP 添加精确匹配规则，优先级最高。更改写入草稿，可撤销。
- **历史版本** 保留最近 50 个版本，支持对比和恢复。恢复仅还原配置文件，引用的共享资源仍使用最新内容。
- **设备与订阅** 支持为不同设备创建独立链接。访问记录显示获取时间和版本。跨设备导入时，请使用目标设备可访问的地址打开面板。

### DNS、通用设置与输出格式

「DNS」和「通用设置」只包含各内核通用的设置。只有某个内核支持的设置在「输出格式」页，每种格式一个标签页，列出常用的专属设置，以及当前配置在这种格式中的差异。没有列出的设置可以写进 YAML 中 `mihomo`、`sing-box` 或 `dae` 部分，使用该内核自己的写法，合并方式见[配置格式](docs/config.md#只属于某个客户端的设置)。

导入现成的 Clash / Mihomo 配置时，Mio 会将节点和规则集移入共享库，并将 Mihomo 专属设置移入 `mihomo` 部分。规则上方的简短注释会成为分组名称，规则后的注释会成为备注，其余注释原样保留。此后注释只是注释，Mio 不读取其中的内容，生成的文件也不含注释。

### 配置管理与分享

「管理配置」支持新建、复制、重命名、分享和删除。复制配置时保留草稿和共享资源引用，不复制订阅链接和历史版本。

在「YAML 编辑器」或「管理配置」中选择「分享配置」。分享副本移除节点、订阅地址、控制接口密钥和入站账号等信息，包括各内核专属部分中的内容，保留节点来源名称、策略组、分流规则、DNS 设置及注释。远程规则集保留地址，自定义规则集保留完整内容。分享前请核对私人 DNS、Hosts、规则内容和链接参数。接收方导入副本后，需在「节点」页重新关联来源。

### 配置分发与缓存

Mio 先算出每个策略组的成员，再连同节点和规则集一起写入设备的文件，设备无需自行下载订阅和规则。Geo 数据按各内核的方式提供：Mihomo 从 Mio 下载数据库，sing-box 从 Mio 下载用到的分类，dae 的文件直接包含用到的内容。GEOSITE 的 `cn` 分类有十万多个域名，dae 读取时需要几百 MB 内存，内存小的路由器可换用 `geolocation-cn`。节点重名时，Mio 自动添加序号，可在「节点设置」中设置名称前缀。

Mio 定期下载并缓存节点订阅和远程规则集。更新失败时使用最近一次成功下载的内容。首次下载失败且没有可用缓存时，相关配置无法发布。GEO 数据库在首次请求时下载，此后每天更新，可在「规则库」查看状态或手动更新。

下载支持 `HTTPS_PROXY` 和 `HTTP_PROXY` 环境变量，示例见 `compose.yaml`。单个订阅可在「下载设置」中指定代理。

### 快捷键

| 快捷键 | 操作 |
| --- | --- |
| ⌘/Ctrl + K | 打开命令面板 |
| ⌘/Ctrl + J | 测试分流 |
| ⌘/Ctrl + S | 检查并发布草稿，或查看已发布版本 |
| ⌘/Ctrl + Z | 撤销 |

## 开发

安装 [mise](https://mise.jdx.dev/)，检查并信任仓库的 `mise.toml` 后，在根目录执行：

```sh
mise install
mise run deps
mise run dev            # 构建面板并启动服务
mise run dev:panel      # 单独运行 Vite 热更新
mise run generate       # 修改 .proto 后重新生成 Go 和 TypeScript 代码
mise run check:proto    # 检查契约格式和生成代码是否一致
mise run validate       # 检查、测试并构建 dist/mio
mise run test:kernel    # 用三个内核的官方程序加载 Mio 生成的文件
mise run audit          # 检查代码和依赖的已知漏洞
mise run image          # 构建本机架构的 Docker 镜像
mise run release 6.0.0  # 把 main 上已推送的提交发布为 v6.0.0
```

推送至 `main` 后，CI 自动运行测试，用三个内核的官方程序验证生成的文件，全部通过后更新 Nightly 版和 `nightly` 镜像。发布正式版时，CI 将构建各平台的压缩包和镜像，并根据提交记录生成更新说明。漏洞检查每周运行一次，不影响发布。`nightly` 标签会随推送移动，拉取标签时请使用 `git fetch --tags --force`。

修改 `internal/store` 中的表结构或存入数据库的内容格式时，请增加 `store.go` 中的 `format`。表结构变化而 `format` 未变时，测试会失败。

- 后端：Go，数据存放在 SQLite。配置的解析与校验、规则匹配和格式转换均由 Mio 实现。[Mihomo](https://github.com/MetaCubeX/mihomo)、[sing-box](https://github.com/SagerNet/sing-box) 和 [dae](https://github.com/daeuniverse/dae) 只作为行为参考，并用它们的官方程序验证生成的文件。
- 面板：React、TypeScript、Vite、Tailwind CSS、Radix UI、CodeMirror，用 `yaml` 库在保留格式的前提下修改配置。依赖由 `web/` 下的 pnpm 管理。

### 管理接口

面板和服务端使用 [ConnectRPC](https://connectrpc.com/)。[mio.v1](proto/mio/v1) 定义服务、消息、枚举和错误详情。Buf 在 [gen/mio/v1](gen/mio/v1) 生成 Go 服务端接口与客户端，在 [web/src/gen/mio/v1](web/src/gen/mio/v1) 生成 TypeScript 消息和服务描述。修改契约后，请将生成结果一同提交。`mise run validate` 会重新生成到临时目录并检查差异。

Connect 的基础路径为 `/api`，例如 `POST /api/mio.v1.ProfileService/ListProfiles`。面板使用二进制 Protobuf。调用 Connect JSON 接口时需携带 `Connect-Protocol-Version: 1` 和 `Content-Type: application/json`。会话由同源 Cookie 管理，除查询会话状态、初始化、登录和退出外，所有方法都要求管理员登录。

| 服务 | 职责 |
| --- | --- |
| `SessionService` | 管理员登录、密码与会话 |
| `McpKeyService` | 创建、列出、重新生成和撤销 MCP 密钥 |
| `SystemService` | 系统信息、更新、日志查询和实时日志 |
| `ProfileService` | 配置、模板、草稿、发布与历史版本 |
| `SubscriptionService` | 设备链接与访问记录 |
| `SourceService`、`RuleSetService` | 节点库与规则库 |
| `ConfigService` | 输出格式、检查、分流测试、转换、编译与导入共享库 |
| `GeoService` | Geo 数据库与 GeoSite 分类 |

- `SaveDraft` 和 `Publish` 校验草稿修订号。冲突时返回 `ABORTED` 和 `DraftConflict`，其中包含最新草稿和修订号。发布校验失败时返回 `FAILED_PRECONDITION` 和 `PublishDiagnostics`。
- `WatchLogs` 使用 Connect HTTP 服务端流。反向代理应及时转发响应，避免缓冲日志。不需要额外配置 WebSocket。
- 设备订阅 `/sub/{token}`、Geo 文件 `/sub/{token}/geo/{name}` 和 SQLite 备份 `/api/backup` 使用 HTTP 文件传输。

MCP 使用 [官方 Go SDK](https://github.com/modelcontextprotocol/go-sdk) 的无状态 Streamable HTTP 传输。每次请求均验证密钥。工具通过 Connect 进程内客户端调用明确授权的服务方法，并单独定义输入和输出。`mio_edit_draft`、`mio_save_draft` 和 `mio_publish` 接受 `expected_revision`，对应 `mio_get_config` 读取草稿时返回的 `revision`。

### 格式扩展

配置经过三步变成设备的文件，中间一步不涉及任何内核：

1. **读取** `internal/node` 和 `internal/rule` 将各种写法的节点和规则读成统一的形式，`internal/source` 和 `internal/ruleset` 管理共享资源。新的输入格式只需在这里增加识别和读取。
2. **规划** `internal/profile` 解析草稿、检查引用、算出策略组成员，得到 `Plan`：用户想要什么。
3. **生成** `internal/target` 中的每个 `Target` 将 `Plan` 写成一种内核的文件，记录无法表达的部分，最后合并配置中该内核的专属部分。

新增输出格式时，在 `internal/target` 中声明一个 `Target`（名称、要求、专属设置和生成函数）并加入 `All`。面板的表单、差异列表、设备链接和 MCP 工具由声明得出，无需修改。设备链接通过 `?format=<id>` 指定输出格式，省略时使用列表中的第一个。

`internal/server` 提供 HTTP 接口和 MCP，`internal/store` 负责持久化，`internal/upstream` 负责下载与缓存。

## 许可

Mio 使用 [GNU GPL v3.0](LICENSE)（GPL-3.0-only）。面板中的 emoji 来自 [Twemoji](https://github.com/jdecked/twemoji)（图形 © Twitter, Inc. 及其他贡献者，[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)）。外部规则列表由各自的维护者提供。分发修改版或二进制前请遵守相应许可证并提供对应源码。
