# Mio · 澪

**Self-hosted Mihomo subscription manager**

Mio 把多个来源的节点和你的分流规则组合成 Mihomo 订阅。可以直接粘贴订阅地址、分享链接、Clash YAML 或 Base64，预览结果后再保存。日常修改和恢复都在面板完成，无需重新部署。

想让朋友用上你的分流，又各自保留节点账号？把「分流 → 分流模板」里的链接发给朋友，对方在自己的 Mio 导入模板、添加来源即可。也可以直接分享完整订阅，为每个人生成不同的链接。

[下载正式版](https://github.com/imbytecat/mio/releases/latest) · [部署与备份](docs/deployment.md) · [连接 AI 助手](#连接-ai-助手)

## 用 Docker Compose 自部署

在装有 Docker 和 Compose 的主机上执行以下命令。

```bash
git clone https://github.com/imbytecat/mio.git
cd mio
docker compose up -d
docker compose logs mio
```

首次启动会在日志里显示一个 **15 分钟内有效的一次性链接**。打开链接，设置管理员密码即可进入面板。以后直接访问 <http://127.0.0.1:8787> 并用密码登录。未设置密码时，重启服务可获取新链接。请勿转发链接或公开启动日志。

数据保存在 `mio-data` 命名卷。默认只有本机可以访问。远程部署时，先配置 HTTPS 反向代理，在自己的 HTTPS 站点粘贴启动链接或设置码。更新、备份和密码重置见[部署说明](docs/deployment.md)。

## 直接运行

从 [GitHub Releases](https://github.com/imbytecat/mio/releases) 下载对应系统的压缩包，核对 `checksums.txt`，解压后在终端运行 `./mio`。Windows 使用 `mio.exe`。打开终端显示的链接完成首次设置。运行二进制无需安装 Node.js、Go 或数据库服务。

在「设置 → 登录与安全」修改密码或退出其他设备。忘记密码时，在主机执行 `./mio reset-password`，使用 Compose 时执行 `docker compose exec mio /mio reset-password -data /data`。重置会退出所有面板登录，保留订阅、分享链接和机器人密钥。

## 创建和分享

1. 在「代理」添加订阅链接，点「拉取节点」，检查后保存。JustMySocks 可选线路命名预设。「自定义节点」里的参数表单和 Clash YAML 同步编辑，可以粘贴单节点、节点列表或带 `proxies` 的配置。分享链接和 Base64 可用「批量导入」。「服务商账号」支持按名称搜索。
2. 在「代理组」选手动选择、自动测速、故障转移或负载均衡。把其他组拖进成员列表即可引用，点组名展开。可直接沿用预置代理组。
3. 用「分流 → 规则集合」维护匹配条件，在「路由规则」指定出口和顺序。可以直接加单条规则，也可以多次引用同一集合。
4. 在「配置订阅 → 生成配置」选择来源、代理组和路由分段。预览 YAML 后下载或分享。Mio 将节点和规则展开写入 `proxies` 与 `rules`，设备无需访问上游订阅。

在「配置订阅 → 查看节点」点节点名即可模拟连接路径。代理组成员是备选项。要让流量依次经过入口和落地节点，在自定义节点中把入口拖到「前置代理」即可写入 `dialer-proxy`。入口选 `DIRECT` 时仍由落地节点访问网站。

为每位朋友或设备各建一条链接。要换 token，先创建新链接，再删除原链接。删除只影响该链接，已下载的文件仍在接收方手中。

| 想分享什么 | 从哪里创建 | 对方拿到什么 |
| --- | --- | --- |
| 完整订阅 | 配置订阅 → 分享链接 | 可直接使用的 Mihomo YAML，含节点凭据 |
| 一份来源 | 代理 → 分享 | `proxy-provider` 的 `proxies`，含节点凭据 |
| 一份规则集 | 分流 → 规则集合 → 分享 | `rule-provider` 的 `payload`，采用 `classical` 规则 |
| 一套分流 | 分流 → 分流模板 → 分享 | 可导入 Mio 的分组、策略、规则和顺序，不带节点、上游地址、个人规则或设备链接 |

在「分流 → 添加规则」里拖动高亮行，选好匹配顺序后预览保存。代理组成员和配置订阅里的节点来源也能拖动排序。路由规则列表上的拖动直接保存，可撤销。把规则拖到「新建分段」可以直接分段。按 Ctrl / ⌘ + K 查询域名，「历史」可预览并恢复最近 20 个版本。

## 连接 AI 助手

在「设置 → MCP 助手」给每个客户端单独创建密钥。只查分流选「只读」，让助手改规则选「分流」。需要读取完整配置、管理来源或生成分享链接时才授予「管理」。不要把密钥粘贴到聊天中。

机器人统一使用 [MCP Streamable HTTP](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http)。在支持 `2026-07-28` 版协议的客户端填写 `https://你的域名/mcp`，认证选 Bearer。连接后，助手只会看到该密钥能使用的工具。

例如可以要求助手「查一下 `news.example` 为什么走这个出口，预览只改这个域名的效果，等我确认后再保存」。接入条件和权限边界见[部署说明](docs/deployment.md#机器人接入)。

## 本地体验与开发

安装 [mise](https://mise.jdx.dev/) 后，检查并信任仓库的 `mise.toml`。在根目录执行以下命令。

```sh
mise trust
mise install
mise run deps
mise run preview:fixture
```

打开终端显示的 `127.0.0.1:8788` 一次性链接，设置预览密码。加 `--empty` 体验空库，加 `--outage` 模拟上游故障。预览只读虚构夹具，不访问真实订阅。默认退出后丢弃更改，加 `--keep` 可在 `.cache/preview` 保留试用数据。

- `mise run dev` 启动本地服务，`mise run dev:panel` 单独运行 Vite 热更新。
- 面板使用 Ant Design 和 CodeMirror。`mise run check:antd` 使用同版本的 Ant Design CLI 检查组件用法。
- `mise run validate` 检查、构建并测试，生成 `dist/mio`。前端依赖与锁文件都在 `web/`，由 pnpm 管理，工具用 Node.js 运行。
- `cmd/` 放服务和预览入口，`internal/` 放引擎、服务、机器人接口和内核校验，`test/` 放跨模块验证与虚构夹具。出厂配置见 [seed.yaml](internal/engine/seed.yaml)。

## 许可

Mio 使用 [GNU GPL v3.0](LICENSE)（GPL-3.0-only）。分享链接转换和规则匹配使用 [Mihomo 的 Go 包](https://github.com/MetaCubeX/mihomo)。外部规则列表由各自的维护者提供。分发修改版或二进制前请遵守相应许可证并提供对应源码。
