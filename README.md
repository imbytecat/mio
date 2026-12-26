# Mio · 澪

**自托管的代理订阅转换与配置管理平台**

Mio 集中管理节点订阅、规则集和配置版本。节点和规则可以来自不同格式的来源，配置只写一份，Mio 为每台设备生成它的客户端能读取的文件。每台设备有自己的配置链接，可以单独重置或删除。

[下载正式版](https://github.com/imbytecat/mio/releases/latest) · [Nightly 版](https://github.com/imbytecat/mio/releases/tag/nightly)

## 格式支持

| 客户端 | 设备拿到的文件 | 适用的应用 |
| --- | --- | --- |
| Mihomo | YAML | Clash Verge Rev、FlClash、Clash Meta for Android、OpenClash 等 |
| sing-box | JSON | 官方客户端和命令行版，1.14 或更新版本 |
| dae | dae 配置 | dae 2.1 或更新版本，仅 Linux |

- **输入** 节点支持分享链接、Clash / Mihomo、sing-box、Surge、Loon、Quantumult X、SIP008 和 WireGuard 的配置文件，规则集支持这些客户端的规则列表、Mihomo 的 MRS 和 sing-box 的 JSON 源文件。Mio 根据内容识别格式。
- **配置** 写法沿用 Clash，见[配置格式](docs/config.md)。各客户端通用的设置只写一次，只有某个客户端支持的设置写在它自己的部分，用它自己的写法。
- **差异** 客户端没有对应功能时，Mio 尽量换成接近的写法，并在「客户端设置」页逐条说明。差异不影响发布。

「概览」、发布窗口和「客户端设置」页都有「预览」，可以查看草稿为每种客户端生成的文件。设备获取的始终是已发布的版本。

## 部署

### 使用 Docker Compose

镜像发布在 `ghcr.io/imbytecat/mio`，支持 amd64 和 arm64。在装有 Docker 和 Compose 的主机上执行：

```bash
mkdir mio && cd mio
curl -fsSLO https://raw.githubusercontent.com/imbytecat/mio/main/compose.yaml
docker compose up -d
docker compose logs mio
```

首次启动时，日志会输出**有效期为 15 分钟的初始化链接**。请使用此链接设置管理员密码。链接过期后，重启服务可生成新链接。请勿转发链接或公开启动日志。

默认访问地址为 <http://127.0.0.1:8787>，只允许本机访问。SQLite 数据库文件 `mio.sqlite` 保存在 `mio-data` 命名卷中。如需从其他设备访问面板或获取配置，请设置 [HTTPS 反向代理](#反向代理)。

运行 `docker compose pull && docker compose up -d` 更新服务。镜像标签 `latest` 对应最新正式版，`nightly` 对应 `main` 分支的最新构建。如需固定主版本或次版本，可在 `compose.yaml` 中指定 `6` 或 `6.0` 等标签。

### 反向代理

反向代理需要转发原始的 `Host`，并传递 `X-Forwarded-Proto` 和 `X-Forwarded-For`。Caddy 的 `reverse_proxy` 默认满足要求，nginx 需要写明：

```nginx
location / {
    proxy_pass http://127.0.0.1:8787;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    client_max_body_size 0;  # 恢复备份时上传的文件可能很大
}
```

缺少 `Host` 时，配置中 GEO 数据库的下载地址指向 Mio 的本机地址，设备无法下载。代理不设置 `X-Forwarded-For` 时，访问记录只有代理的地址或客户端自称的地址，不同来源的登录失败也会合并计数。

### 直接运行

从 [Releases](https://github.com/imbytecat/mio/releases) 下载对应系统的压缩包，核对 `checksums.txt`，解压后运行 `./mio`（Windows 为 `mio.exe`），打开终端输出的初始化链接。无需安装 Node.js、Go 或数据库。

```text
mio [-listen 127.0.0.1:8787] [-data data] [-log-level info] [-log-format text]
mio -check [-data data]             # 检查此版本能否读取现有的数据库，不改动数据
mio reset-password [-data data]
```

## 快速开始

1. 选择「添加订阅」或「添加节点」，Mio 用「简洁」模板生成第一份配置。也可以导入已有的 Clash / Mihomo 配置，或选择其他模板。
2. 在「节点」和「策略组」页核对节点来源和每个策略组的成员。
3. 发布配置，然后添加设备，选择它使用的客户端。
4. 在设备上扫描二维码，或复制配置链接，在客户端中添加为订阅。dae 使用面板给出的命令下载配置。窗口会显示设备是否已经获取到配置。

## 使用

### 更改何时生效

设备按客户端设置的间隔更新配置，也可以在客户端中手动更新。

| 操作 | 影响范围 | 生效时间 |
| --- | --- | --- |
| 编辑节点库或规则库 | 所有使用该资源的配置 | 设备下次更新时 |
| 编辑节点来源的设置、策略组、分流规则、DNS、通用设置或客户端设置 | 当前配置的草稿 | 发布后，设备下次更新时 |
| 恢复历史版本 | 当前配置的草稿 | 重新发布后，设备下次更新时 |
| 为设备换用其他配置 | 这台设备 | 设备下次更新时 |

### 节点

「节点库」集中管理订阅和自建节点，所有配置共用。自建节点可以粘贴分享链接、读取二维码图片、粘贴其他客户端的配置，或手动填写。无法使用的节点（例如缺少密码或端口无效）会被跳过，不影响其他节点，节点库会列出原因。

节点库的设置对所有配置生效，配置的「节点」页中的设置只对当前配置生效，在节点库的设置之后应用。两处都可以：

- 按地区、关键词（正则表达式）和协议保留或排除节点。新添加的订阅默认排除「订阅信息」，也就是只用来显示流量、到期时间或网址的条目。
- 为名称加上前后缀或替换其中的文字，统一开启或关闭 UDP 等参数。
- 逐个对照原始名称和处理结果，查看节点被排除的原因。

「节点」页还可以排除单个节点，以及为节点设置前置代理。节点重名时，Mio 自动添加序号。

### 策略组

策略组的成员由两部分组成：

- **固定成员** 策略组、内置出口或单个节点，排在最前面，不受筛选影响。
- **从来源加入的节点** 来自全部或指定的来源，按地区、关键词和协议筛选。以后更新的节点会自动加入。

没有成员的策略组不会出现在客户端中，其他策略组会跳过它。规则、DNS 或前置代理仍在使用它时，经过它的连接会直连，面板会给出警告。可以为它设置「备用出口」。经过某个策略组连接的节点不会成为它的成员，避免循环引用。

### 分流、测试与发布

- **分流规则** 按顺序匹配，支持域名、网址、IP 网段、端口、应用、规则集、GEOSITE 和 GEOIP 分类，也可以输入完整的条件，例如 `AND,((NETWORK,udp),(DST-PORT,443))`。规则可以写备注、分组、排序和停用，分组可以整组停用。从 Mio、Clash、Surge、Loon、Quantumult X 或 sing-box 复制的规则可以一次粘贴多条，分组、备注和停用状态会保留，无法添加的行会说明原因。
- **规则库** 集中管理规则集，内容可以从网址下载，也可以自己编写或粘贴整个规则文件。编辑时会显示读取到的规则和跳过的原因。
- **测试** 模拟草稿或已发布的版本，显示匹配的规则和经过的策略组。「指定出口」为当前域名或 IP 添加精确匹配规则，优先级最高，写入草稿，可以撤销。
- **发布** 列出与上一版的区别、存在的问题，以及各客户端的差异。有错误时无法发布。
- **发布之后** 来源的内容可能变化，例如节点改名或消失。设备仍会得到可用的文件：策略组跳过消失的节点，指向它的规则不再生效，由后面的规则接着匹配。面板会提示已发布的版本存在哪些问题。文件无法使用时（例如所有节点都已消失，或默认规则直接指向的节点已消失），设备保留原来的配置，访问记录会显示原因。
- **历史版本** 保留最近 50 个版本，支持对比和恢复。恢复仅还原配置文件，引用的共享资源仍使用最新内容。

### 设备

每台设备有名称、客户端和自己的配置链接。更换配置或名称时链接不变，更换客户端后需要重新导入。重置链接后，旧链接立即失效。访问记录显示设备获取配置的时间、IP 地址、客户端和版本，失败时显示原因。

配置链接使用打开面板时的地址。为其他设备导入时，请先用它们能访问的地址打开面板。配置中有多个订阅时，可以选择客户端显示哪个订阅的流量和到期时间。

### DNS、通用设置与客户端设置

「DNS」和「通用设置」只包含各客户端通用的设置。只有某个客户端支持的设置在「客户端设置」页，每种客户端一个标签页，列出常用的专属设置，以及当前配置在这种客户端中的差异。没有列出的设置可以写进 YAML 中 `mihomo`、`sing-box` 或 `dae` 部分，使用该客户端自己的写法，合并方式见[配置格式](docs/config.md#只属于某个客户端的设置)。

在页面上修改设置时，YAML 中没有涉及的内容保持原来的写法和注释。

### 导入、复制与分享

导入现成的 Clash / Mihomo 配置时，Mio 将节点和规则集移入共享库，将只属于 Mihomo 的设置移入 `mihomo` 部分。订阅的健康检查成为使用它的策略组的测速设置，新加入的订阅同样默认排除「订阅信息」。GEO 数据库由 Mio 提供，因此去掉 `geox-url`，需要其他地址时可在「规则库」中设置。无法使用的节点留在配置中，「节点」页列出原因，可以在那里删除。规则上方的简短注释成为分组名称，规则后的注释成为备注，其余注释原样保留，锚点和合并键照旧使用。此后注释只是注释，Mio 不读取其中的内容，生成的文件也不含注释。把这样的内容直接粘贴到「YAML 编辑器」时，页面上方会出现「一键整理」。

配置菜单中的「管理配置」支持复制、重命名、排序、分享和删除。复制配置时保留草稿和对共享资源的引用，不复制设备和历史版本。

「分享配置」生成一份副本，移除节点、订阅地址、控制接口密钥和入站账号等信息，包括各客户端专属部分中的内容，保留节点来源名称、策略组、分流规则、DNS 设置及注释。从网址下载的规则集保留地址，自己编写的规则集保留完整内容。分享前请核对私人 DNS、Hosts、规则内容和链接参数。接收方导入副本后，需在「节点」页重新选择来源。

### 下载与缓存

Mio 先算出每个策略组的成员，再连同节点和规则集一起写入设备的文件，设备无需自行下载订阅和规则。GEO 数据库按各客户端的方式提供：Mihomo 从 Mio 下载数据库，sing-box 从 Mio 下载用到的分类，dae 的文件直接包含用到的内容。GEOSITE 的 `cn` 分类有十万多个域名，dae 读取时需要几百 MB 内存，内存小的路由器可换用 `geolocation-cn`。

Mio 定期下载并缓存节点订阅和规则集。更新失败时使用最近一次成功下载的内容。首次下载失败且没有可用缓存时，相关配置无法发布。GEO 数据库在首次使用时下载，此后每天更新，可在「规则库」中查看状态、手动更新或更换下载地址。

下载和在线更新支持 `HTTPS_PROXY` 和 `HTTP_PROXY` 环境变量，示例见 `compose.yaml`。单个订阅可在「下载设置」中指定代理和请求头。

### 快捷键

| 快捷键 | 操作 |
| --- | --- |
| ⌘/Ctrl + K | 搜索页面和操作 |
| ⌘/Ctrl + J | 测试分流 |
| ⌘/Ctrl + S | 发布草稿，没有修改时查看历史版本 |
| ⌘/Ctrl + Z、⌘/Ctrl + Shift + Z | 撤销、重做 |
| / | 在「分流规则」页搜索规则 |
| Alt + ↑、Alt + ↓ | 在「分流规则」页移动规则 |

## Agent 接入

Claude Code、Codex、Cursor 等 Agent 可以通过 MCP 查看和编辑配置。

1. 在「设置 → Agent 接入」选择「添加 Agent」，填写名称，选择可访问的配置、访问权限和有效期。默认仅查询，有效期 90 天。
2. 选择客户端格式，点击「复制 MCP 配置」，将 `mio` 条目合并到客户端配置中。支持通用 JSON（如 Claude Code 的 `.mcp.json`）、Cursor 的 `.cursor/mcp.json` 和 Codex 的 `config.toml`。
3. 如果客户端单独填写密钥，使用「复制密钥」和面板显示的服务地址。选择 Streamable HTTP，使用 Bearer 认证。连接后可让 Agent 列出允许访问的配置，再测试某个域名的分流结果。

**密钥仅在创建或重新生成时显示一次。** 复制的配置包含完整密钥，勿将其提交到代码仓库。Mio 只保存密钥摘要和显示前缀。重新生成会立即使旧密钥失效，保留访问范围与权限，并重新计算有效期。可随时撤销单个密钥。

| 访问权限 | 可用工具（每档包含上一级） |
| --- | --- |
| 仅查询 | `mio_config_guide`、`mio_list_profiles`、`mio_list_targets`、`mio_inspect`、`mio_resolve`、`mio_list_versions` |
| 读取配置 | `mio_get_config`、`mio_list_nodes`、`mio_list_library`，可读取可能含有敏感信息的 YAML |
| 编辑草稿 | `mio_validate_draft`、`mio_edit_draft`、`mio_save_draft`，写入前校验 YAML 和草稿修订号，可以向共享库添加草稿所需的内容 |
| 编辑并发布 | `mio_publish`，设备下次更新配置时生效 |

Agent 和面板编辑同一份 YAML。`mio_config_guide` 返回[配置格式](docs/config.md)的完整说明，`mio_list_library` 列出共享库中可以引用的节点来源和规则集，`mio_edit_draft` 只替换指定的片段。Agent 可以把新的订阅、节点或规则集直接写进草稿，保存时将 `tidy` 设为 true，Mio 像「一键整理」一样把它们移入共享库。检查时，能读取配置的密钥会得到每个问题的内容和所在的行，还可以在 `mio_inspect` 和 `mio_validate_draft` 中用 `target` 指定客户端，列出配置在该客户端中的差异；「仅查询」的密钥只得到错误和警告的数量。

密钥可以限定为单份配置，也可以访问全部配置（含以后新建的配置）。限定为单份配置的密钥只能看到该配置已引用的共享资源。删除配置会撤销绑定该配置的密钥。账号管理、系统更新、备份和设备的配置链接不对 MCP 开放。

服务地址为面板所在站点的 `/mcp`。其他设备上的 Agent 需要能访问这个地址，请使用 HTTPS 并让反向代理转发 `Authorization`、`Accept` 和 MCP 协议请求头。客户端配置格式见 [Claude Code](https://code.claude.com/docs/en/mcp)、[Cursor](https://cursor.com/docs/context/mcp) 和 [Codex](https://developers.openai.com/codex/mcp/) 文档。

## 维护

### 更新

「设置 → 系统信息」显示 Mio 版本、运行时长、内存、数据库大小和运行环境。「复制」只复制页面上的版本和运行数据，便于反馈问题。

打开此页时，发布版会向 GitHub 检查更新，不会自动安装。正式版和预发布版（如 `6.0.0-rc.1`）跟踪最新正式版。Nightly 版跟踪 `main` 分支的最新构建，版本号末尾是提交时间（UTC），例如 `6.0.1-nightly.20261224072655`。

- **独立程序** 选择「安装更新」并确认后，Mio 在后台下载当前平台的安装包，关闭页面不影响安装。下载完成后，Mio 核对 `checksums.txt` 中的 SHA-256，再检查新程序的版本，以及它能否使用现有的数据库和启动参数。全部通过后，Mio 备份数据库、替换旧程序，并用原启动参数重启。任何一项未通过时，旧程序和上一次更新前的备份都保持不变。程序文件应保留原名 `mio` 或 `mio.exe`，运行账号需要程序目录和数据目录的写入权限。
- **Docker** 使用镜像更新。先在「设置 → 常规」下载备份，再到 Compose 目录运行 `docker compose pull && docker compose up -d`。固定版本标签的部署需先调整标签。
- **开发版** 可以手动查询正式版，通过重新构建更新程序。

### 数据格式与版本回退

Mio 仍在快速开发，数据格式可能随版本变化，每个版本只读取自己的格式。遇到其他格式的数据库时，Mio 不会启动，日志会提示原因，原有数据保持不变。此时可以换回原来的版本，或指定空的数据目录重新开始（Docker 部署在 `compose.yaml` 中换用新的数据卷）。在线更新会提前检查，格式不同时不会替换程序。

能否回退，取决于更新前留下了什么：

- **独立程序** 在线更新会保留旧程序（`mio.old` 或 `mio.exe.old`），并在替换前将配置、节点库、规则库和设备备份为数据目录中的 `mio-before-update.sqlite`。手动更换程序时，请自行保留旧程序并下载备份。
- **Docker** 更新镜像前不会自动备份。只有写明版本的标签（例如 `6.0.0`）可以换回，`latest` 和 `nightly` 会指向新的镜像，换下的 Nightly 镜像会被删除。

如需回退：

1. 停止服务，换回旧程序，或将 `compose.yaml` 中的镜像改为旧版本的标签，然后启动。
2. 更新后所做的修改仍然保留。如需放弃这些修改，请在「设置 → 常规」中恢复更新前的备份。

备份含有订阅地址和节点密码，请勿分享。

### 备份与恢复

在「设置 → 常规」中可下载或恢复 SQLite 备份。恢复备份将覆盖当前的配置、历史版本、节点库、规则库和设备，保留管理员密码和登录状态。备份不含 MCP 密钥、登录会话和访问记录。恢复会撤销绑定单份配置的密钥，授权给全部配置的密钥继续有效。缺少或过期的订阅内容和规则集将在后台下载。备份只能由数据格式相同的版本恢复，也可以选择在线更新前自动保存的 `mio-before-update.sqlite`。需要完整副本时，请停止服务后备份整个数据目录。

### 日志

Mio 将日志写入标准错误流。默认格式为文本，可通过 `-log-format json` 启用 JSON 输出。日志级别支持 `debug`、`info`、`warn` 和 `error`。可使用 `-log-level` 参数或环境变量 `MIO_LOG_LEVEL`、`MIO_LOG_FORMAT` 设置级别和格式。日志文件的存储与轮转由运行环境管理。

- Docker Compose 默认保留 3 个日志文件，每个上限 10 MB。使用 `docker compose logs mio` 查看日志。
- 使用 systemd 时，运行 `journalctl -u mio` 查看日志。

「设置 → 日志」实时显示最近 1000 条日志，重启后清空。关闭「实时日志」后可手动刷新。订阅和规则集地址仅记录域名。

### 登录与隐私

「设置 → 常规」列出所有登录会话，可以单独退出，或一次退出其他会话。修改管理员密码会注销其他会话并撤销所有 MCP 密钥。退出面板不影响设备和 MCP 密钥。

忘记管理员密码时，请运行 `mio reset-password`。Docker Compose 用户可运行 `docker compose exec mio /mio reset-password -data /data`。重置密码将注销所有会话并撤销全部 MCP 密钥，不影响配置和设备。

- 会话最长有效期为 30 天，连续 7 天未活动会提前失效。最近使用时间按面板请求统计，后台请求也可能更新此时间。
- 服务端根据 User-Agent 识别浏览器、客户端和设备类型，结果仅用于展示。登录时的 User-Agent 最多保存 512 字节，会话结束时删除。
- 访问记录为每台设备保留最近 200 次请求，包含 IP 地址和最多 200 字节的 User-Agent。面板和日志只显示识别出的客户端。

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
mise run test:kernel    # 用官方客户端程序加载 Mio 生成的文件
mise run test:race      # 开启竞态检测运行 Go 测试
mise run audit          # 检查代码和依赖的已知漏洞
mise run image          # 构建本机架构的 Docker 镜像
mise run release 6.0.0  # 把 main 上已推送的提交发布为 v6.0.0
```

推送至 `main` 后，CI 自动运行测试，用 Mihomo、sing-box 和 dae 的官方程序验证生成的文件，全部通过后更新 Nightly 版和 `nightly` 镜像。发布正式版时，CI 将构建各平台的压缩包和镜像，并根据提交记录生成更新说明。漏洞检查每周运行一次，不影响发布。`nightly` 标签会随推送移动，拉取标签时请使用 `git fetch --tags --force`。

修改 `internal/store` 中的表结构或存入数据库的内容格式时，请增加 `store.go` 中的 `format`。表结构变化而 `format` 未变时，测试会失败。

- 后端：Go，数据存放在 SQLite。配置的解析与校验、规则匹配和格式转换均由 Mio 实现。[Mihomo](https://github.com/MetaCubeX/mihomo)、[sing-box](https://github.com/SagerNet/sing-box) 和 [dae](https://github.com/daeuniverse/dae) 只作为行为参考，并用它们的官方程序验证生成的文件。
- 面板：React、TypeScript、Vite、Tailwind CSS、Radix UI、CodeMirror，用 `yaml` 库在保留格式的前提下修改配置。依赖由 `web/` 下的 pnpm 管理。

### 结构

配置经过三步变成设备的文件，中间一步不涉及任何客户端：

1. **读取** `internal/node` 和 `internal/rule` 将各种写法的节点和规则读成统一的形式，`internal/source` 和 `internal/ruleset` 定义共享库中的节点来源和规则集。新的输入格式只需在这里增加识别和读取。
2. **规划** `internal/profile` 解析草稿、检查引用、算出策略组成员，得到 `Plan`：用户想要什么。
3. **生成** `internal/target` 中的每个 `Target` 将 `Plan` 写成一种客户端的文件，记录无法表达的部分，最后合并配置中该客户端的专属部分。

草稿的 YAML 由 `internal/yaml` 读写，它不了解配置的含义：`tree` 读取和组装语法树，`page` 在原文上改写，没有改动的内容（包括注释和空行）一字不变。面板在 `web/src/lib/yaml` 中用同样的规则实现，两边共用 `internal/yaml/page/testdata/edits.txt` 中的用例。

支持新的客户端时，在 `internal/target` 中声明一个 `Target`（名称、要求、导入方式、专属设置和生成函数）并加入 `All`。面板的表单、差异列表、设备的客户端选项和 MCP 工具由声明得出，无需修改。它在配置中的专属部分，以及其中哪些列表放着出口，登记在 `internal/profile/sections.go` 和 `web/src/lib/config.ts`，测试会核对两处是否一致。后者还列出了分享配置时要移除的设置。

`internal/library` 是所有配置共用的资源：节点来源、规则集和 GEO 数据库，以及它们的缓存和定期更新。`internal/download` 描述一次下载（地址、代理和请求头），`internal/upstream` 负责执行，`internal/store` 负责持久化，`internal/server` 提供 HTTP 接口和 MCP。上面的三步不接触网络和数据库，测试会核对。

### 管理接口

面板和服务端使用 [ConnectRPC](https://connectrpc.com/)。[mio.v1](proto/mio/v1) 定义服务、消息、枚举和错误详情。Buf 在 [gen/mio/v1](gen/mio/v1) 生成 Go 服务端接口与客户端，在 [web/src/gen/mio/v1](web/src/gen/mio/v1) 生成 TypeScript 消息和服务描述。修改契约后，请将生成结果一同提交。`mise run validate` 会重新生成到临时目录并检查差异。

Connect 的基础路径为 `/api`，例如 `POST /api/mio.v1.ProfileService/ListProfiles`。面板使用二进制 Protobuf。调用 Connect JSON 接口时需携带 `Connect-Protocol-Version: 1` 和 `Content-Type: application/json`。会话由同源 Cookie 管理，除查询会话状态、初始化、登录和退出外，所有方法都要求管理员登录。

| 服务 | 职责 |
| --- | --- |
| `SessionService` | 管理员登录、密码与会话 |
| `ProfileService` | 配置、模板、草稿、发布与历史版本 |
| `DeviceService` | 设备、配置链接与访问记录 |
| `ConfigService` | 支持的客户端、检查、分流测试、节点与规则转换、编译与整理 |
| `SourceService` | 节点库与节点预览 |
| `RuleSetService` | 规则库与规则预览 |
| `GeoService` | GEO 数据库与 GeoSite 分类 |
| `McpKeyService` | 创建、列出、重新生成和撤销 MCP 密钥 |
| `SystemService` | 系统信息、更新、日志查询和实时日志 |

- `SaveDraft` 和 `Publish` 校验草稿修订号。冲突时返回 `ABORTED` 和 `DraftConflict`，其中包含最新草稿和修订号。发布校验失败时返回 `FAILED_PRECONDITION` 和 `PublishDiagnostics`。
- `WatchLogs` 使用 Connect HTTP 服务端流，断线后从最后收到的序号继续。反向代理应及时转发响应，避免缓冲日志。不需要额外配置 WebSocket。
- 设备的配置 `/sub/{token}`、GEO 文件 `/sub/{token}/geo/{name}` 和 SQLite 备份 `/api/backup` 使用 HTTP 文件传输。

MCP 使用 [官方 Go SDK](https://github.com/modelcontextprotocol/go-sdk) 的无状态 Streamable HTTP 传输。每次请求均验证密钥。工具通过 Connect 进程内客户端调用明确授权的服务方法，并单独定义输入和输出。`mio_edit_draft`、`mio_save_draft` 和 `mio_publish` 接受 `expected_revision`，对应 `mio_get_config` 读取草稿时返回的 `revision`。

## 许可

Mio 使用 [GNU GPL v3.0](LICENSE)（GPL-3.0-only）。面板中的 emoji 来自 [Twemoji](https://github.com/jdecked/twemoji)（图形 © Twitter, Inc. 及其他贡献者，[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)）。外部规则列表由各自的维护者提供。发布的压缩包和镜像附有所用组件的许可证（`THIRD-PARTY-LICENSES.md`）。分发修改版或二进制前请遵守相应许可证并提供对应源码。
