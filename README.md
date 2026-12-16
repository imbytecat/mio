# Mio · 澪

**自托管的 Mihomo 配置面板**

Mio 管理的就是 Mihomo 配置文件本身。节点、策略组、规则、DNS 都有对应的编辑页面，改动会直接写回 YAML，注释、顺序和你手写的内容都会保留；也可以随时切到 YAML 编辑器直接改文本，两边始终是同一份配置。改好后发布一个版本，设备通过订阅链接拿到编译好的完整配置。

[下载正式版](https://github.com/imbytecat/mio/releases/latest) · [预发布版](https://github.com/imbytecat/mio/releases/tag/prerelease)

## 用 Docker Compose 部署

镜像发布在 `ghcr.io/imbytecat/mio`，支持 amd64 和 arm64。在装有 Docker 和 Compose 的主机上执行：

```bash
mkdir mio && cd mio
curl -fsSLO https://raw.githubusercontent.com/imbytecat/mio/main/compose.yaml
docker compose up -d
docker compose logs mio
```

首次启动会在日志里打印一个 **15 分钟内有效的设置链接**。打开它，设置管理员密码后进入面板。以后访问 <http://127.0.0.1:8787> 用密码登录即可。链接过期后重启服务会生成新的。请勿转发链接或公开启动日志。

数据（一个 SQLite 文件 `mio.sqlite`）保存在 `mio-data` 命名卷里。默认只监听本机。要从其他设备访问面板或更新订阅，请在前面放一个 HTTPS 反向代理，并传递 `X-Forwarded-Proto: https`，这样订阅链接里的地址才会是 `https://`。

更新：`docker compose pull && docker compose up -d`。`latest` 是最新正式版；想锁定大版本或小版本，可以把 `compose.yaml` 里的标签换成 `4` 或 `4.0`；`prerelease` 是 main 分支最新提交的预发布版。

## 直接运行

从 [Releases](https://github.com/imbytecat/mio/releases) 下载对应系统的压缩包，核对 `checksums.txt`，解压后运行 `./mio`（Windows 为 `mio.exe`），打开终端里的设置链接。不需要安装 Node.js、Go 或数据库。

```text
mio [-listen 127.0.0.1:8787] [-data data] [-log-level info] [-log-format text]
mio reset-password [-data data]
```

日志写到标准错误，默认是便于阅读的文本，`-log-format json` 输出 JSON；`-log-level` 可选 `debug`（含每个请求）、`info`、`warn`、`error`。两项也可以用环境变量 `MIO_LOG_LEVEL`、`MIO_LOG_FORMAT` 设置。面板的「日志」页显示最近 1000 条。日志里的订阅和规则列表地址只保留域名，订阅链接的令牌、密码和 Cookie 不会写进日志。

和 Mihomo 一样，Mio 不自己写日志文件，保存和轮转交给运行环境：用 Compose 时 `compose.yaml` 把日志限制为 3 个 10 MB 的文件，`docker compose logs mio` 查看；用 systemd 运行时日志进 journald，`journalctl -u mio` 查看。

忘记密码时在主机上运行 `mio reset-password`；用 Compose 时运行 `docker compose exec mio /mio reset-password -data /data`。重置会退出所有登录，配置和订阅链接不受影响。备份在面板的「系统设置」页：「下载备份」得到一个 `.sqlite` 文件，「从备份恢复」用它替换当前的配置、节点库、规则库和订阅链接（登录密码和登录状态不变，订阅和规则列表会重新下载）。停止服务后复制整个数据目录也可以备份。

## 使用

1. **新建配置**：从模板开始（「简洁」或面向中国大陆网络的「精细分流」），也可以粘贴现有 YAML、从网址导入，或复制一份已有配置。
2. **节点**：机场订阅和自己的节点都存在**节点库**里，所有配置共用。添加只有一个入口「添加节点」：粘贴机场给的订阅地址，或者分享链接、Base64、Clash/Mihomo、sing-box、SIP008、Surge、Loon、Quantumult X 格式的节点（这些格式也都可以作为订阅），或者手动填写，Mio 自己认出是哪一种。按地区筛选、排除剩余流量之类的提示节点、改名、按地区加国旗、加前缀、统一开关 UDP 等在节点库里设一次，用到它的配置都跟着变，设备下次更新就拿到，不需要重新发布；编辑时旁边实时列出处理之后的节点。每份配置在「节点」页用开关勾选要用的订阅和节点，勾上的自动加进合适的策略组，也可以给它选一个前置代理（`dialer-proxy`）；节点库里的节点在策略组、规则里都可以直接按名称使用。导入的配置自带的 `proxy-providers` 和直接写的节点会移入节点库，库里已有相同内容的直接复用。
3. **策略组**：选择、自动测速、故障转移、负载均衡，成员可以拖动排序，也可以点选地区或写正则从订阅里筛选节点。设了前置代理的节点不会自动放进它的前置代理会经过的策略组，免得选中后绕回自己。
4. **规则**：每条规则匹配**规则库**里的一个规则集合，或者一个 GEOSITE、GEOIP 分类，选好再选出口就是一条规则。规则集合在规则库里编辑，所有配置共用：可以是网上的规则列表（Surge、Quantumult X、Clash 等格式都行，Mio 定时下载并转换成 Mihomo 的写法），也可以自己写域名、IP 段或规则；改了以后，用到它的配置都跟着变，设备下次更新就拿到，不需要重新发布。导入的配置里直接写的规则和 `rule-providers` 会整理进规则库，库里已有相同内容的直接复用。规则可以分组、折叠、拖动、停用（写成注释，随时恢复）；分组标题保存为规则之间的 YAML 注释，不影响匹配；兜底的 MATCH 总在最后。「测试域名」里可以让某个域名或 IP 改走别的出口，Mio 把它加进这份配置专用的规则集合，排在最前面。
5. **发布**：所有修改自动保存为草稿，设备只会拿到已发布的版本。发布前会检查缺失的引用、写错的规则、策略组循环等问题，并显示与上一版的差异。「历史版本」保留最近 50 个版本，可以对比，也可以恢复到草稿。
6. **订阅链接**：为每台设备或每个人各建一条链接，可随时更换或删除。链接旁标着它给的格式（目前是 Mihomo）和能用的客户端；「访问记录」列出设备每次来拿配置和 Geo 数据库的时间、IP 和客户端，没拿到的也记下原因。用了多个订阅时，可以选客户端显示哪个订阅的流量和到期时间，或者全部合计。
7. **分享给朋友**：YAML 页或「系统设置」配置列表里的「分享给朋友」生成一份能发给别人的副本：节点、订阅地址、控制接口密码和入站账号都去掉，用到的订阅和节点只留名称，策略组里按名称用到的节点也去掉，规则用到的规则集合一起带上（网上的列表带地址，自己写的带内容，对方导入时放进自己的规则库），策略组、规则和其他设置原样保留，注释也在；私人 DNS、带参数的链接、hosts 这类可能还藏着个人信息的地方会列出来请你看一眼。对方也用 Mio 的话，在「新建配置」里粘贴或读取这个文件，再到「节点」页从自己的节点库里选上就能发布。

设备拿到的是编译好的配置，只用最基础的写法，没有什么要设备自己算的：订阅里的节点按筛选、改名处理好，直接列在 `proxies` 里；策略组的 `filter`、`exclude-filter`、`include-all`、`use` 由 Mio 算成具体的成员列表；远程规则列表写成内联的规则集合；YAML 的锚点和合并键也都展开。整份配置压成一行 JSON（JSON 是 YAML 的子集，Mihomo 直接读），没有注释和空白；面板里的「预览」把同样的内容排版成 YAML 显示。机场订阅和规则列表由 Mio 定时下载、缓存，设备不用再访问各个上游，也看不到订阅地址和里面的令牌。不同来源的节点重名时，后面的在设备上会带上「(2)」这样的编号，面板会提示，在节点库里加个前缀就能分清。GEOSITE、GEOIP 用的 Geo 数据库体积太大，不展开成规则，设备从 Mio 下载 Mio 缓存的那一份：第一次有设备要的时候 Mio 去下载，之后每天更新，下载状态和手动更新在「规则库」页。上游暂时打不开时，Mio 用最后一次成功下载的内容；某个订阅或规则列表从来没有下载成功过，就不能发布。

Mio 的下载遵循 `HTTPS_PROXY` / `HTTP_PROXY` 环境变量（`compose.yaml` 里有注释掉的示例）。单个订阅也可以在「下载设置」里指定代理，比如服务商不接受 Mio 所在的网络（机房或海外 IP）时；下载失败时面板会提示可能的原因。

常用快捷键：<kbd>⌘/Ctrl</kbd> + <kbd>K</kbd> 搜索页面、策略组和操作，<kbd>⌘/Ctrl</kbd> + <kbd>J</kbd> 测试某个域名会命中哪条规则、走哪个出口，<kbd>⌘/Ctrl</kbd> + <kbd>S</kbd> 发布，<kbd>⌘/Ctrl</kbd> + <kbd>Z</kbd> 撤销。

## 开发

安装 [mise](https://mise.jdx.dev/)，检查并信任仓库的 `mise.toml` 后，在根目录执行：

```sh
mise install
mise run deps
mise run dev            # 构建面板并启动服务
mise run dev:panel      # 单独运行 Vite 热更新
mise run validate       # 检查、测试并构建 dist/mio
mise run test:kernel    # 用真实的 Mihomo 内核加载内置模板
mise run image          # 构建本机架构的 Docker 镜像
mise run release 4.0.1  # 把 main 上已推送的提交发布为 v4.0.1
```

日常开发直接提交到 `main`，每次推送都会自动测试，并更新预发布版和 `prerelease` 镜像。发正式版只需要一个版本号：CI 会构建各平台的压缩包和镜像，并按提交自动生成更新说明。

- 后端：Go，配置的解析、校验、规则匹配和节点格式转换直接使用 [Mihomo 的 Go 包](https://github.com/MetaCubeX/mihomo)，数据存放在 SQLite。
- 面板：React、TypeScript、Vite、Tailwind CSS、Radix UI、CodeMirror，用 `yaml` 库在保留格式的前提下修改配置。依赖由 `web/` 下的 pnpm 管理。
- 目录：`cmd/mio` 是程序入口；`internal/` 下 `node` 读取各种格式的节点并做筛选和改名，`rule` 读取各种格式的规则列表，`source` 是节点库，`ruleset` 是规则库，`profile` 负责配置的解析、检查与编译，`target` 把配置渲染成客户端读的文件（目前是 Mihomo），`server` 是 HTTP 接口，`store` 是数据库，`upstream` 负责下载和缓存订阅、规则列表和 Geo 数据库，`auth` 负责登录，`logs` 是日志，`templates` 是内置模板；`web/` 是面板。

## 许可

Mio 使用 [GNU GPL v3.0](LICENSE)（GPL-3.0-only），并使用了 [Mihomo](https://github.com/MetaCubeX/mihomo) 的 Go 包。面板里的 emoji 来自 [Twemoji](https://github.com/jdecked/twemoji)（图形 © Twitter, Inc. 及其他贡献者，[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)）。外部规则列表由各自的维护者提供。分发修改版或二进制前请遵守相应许可证并提供对应源码。
