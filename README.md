# Mio · 澪

自托管的 Mihomo 订阅转换与配置管理平台。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/overview-dark.webp">
  <img src="docs/images/overview-light.webp" alt="概览页：节点、策略组和规则的数量，订阅流量，以及每台设备的更新状态">
</picture>

- 统一管理订阅、节点和分流规则，设备扫码导入后自动更新。
- 适用于 Clash Verge Rev、FlClash、Clash Meta for Android、OpenClash 等基于 Mihomo 的客户端。
- 自动识别 Clash、sing-box、Surge、Loon、Quantumult X 等格式的节点和规则，也可编写脚本从网页或接口获取节点。
- 将节点分享给他人，对方可在 Mihomo、v2rayN、Shadowrocket 等客户端中作为订阅使用，内容随节点库自动更新。
- 测试域名、网址或 IP 命中的规则和使用的策略。
- 每次发布生成一个版本，支持对比和恢复。
- 配置采用 Mihomo 的 YAML 格式，可在面板中编辑，也可通过 MCP 由 Claude Code、Codex 等 Agent 管理。

## 开始使用

```bash
mkdir mio && cd mio
curl -fsSLO https://raw.githubusercontent.com/imbytecat/mio/main/compose.yaml
docker compose up -d
docker compose logs mio
```

Mio 默认仅允许本机访问。部署在服务器上，或需要从手机等其他设备访问时，请先参阅[部署说明](docs/deploy.md)，配置域名或局域网访问。

1. 打开 <http://127.0.0.1:8787>，输入日志中的初始化码，设置管理员密码。
2. 添加订阅。
3. 添加设备，按提示导入客户端。

## 接入 Agent

在“设置 → Agent 接入”中添加 Agent 并选择权限，将面板生成的配置复制到 Claude Code、Codex、Cursor 等客户端，即可使用自然语言管理 Mio，例如：

> 让 ChatGPT 使用美国节点。

> 添加这个订阅，并为我的平板添加一台设备。

Agent 的修改保存为草稿，由用户检查后发布。选择“全部操作”权限时，Agent 可直接发布，并支持面板中除密码、登录、密钥和备份之外的全部功能。

## 常见问题

**设备没有获取到最新的修改？**
修改配置后需要发布，修改节点库和规则库无需发布。设备在下次更新配置时获取最新内容，也可在客户端中手动更新。

**订阅更新失败或节点消失时如何处理？**
Mio 长期缓存获取到的节点、规则集和 GEO 数据库。更新失败时，设备和分享继续使用缓存，面板会提示并显示原因。节点消失时，策略组自动跳过该节点。没有可用的缓存时，设备保留原有配置。

**设备是否需要访问订阅地址？**
不需要。节点和规则均包含在配置中，GEO 数据库也由 Mio 提供。

**分享节点时，对方可以看到哪些信息？**
仅包含所选节点的名称和连接参数，不含订阅链接、脚本和变量。停用分享或重置链接后，对方无法继续更新，但已获取的节点仍可使用。

**Mio 会记录哪些信息？**
每台设备和每个分享最近 200 次访问的时间、IP 地址和客户端，以及已登录的浏览器。所有数据仅保存在部署 Mio 的服务器上。

## 文档

- [部署](docs/deploy.md)：反向代理、环境变量、备份、更新，以及不使用 Docker 的部署方式
- [配置格式](docs/config.md)：与 Mihomo 的差异
- [参与开发](CONTRIBUTING.md)
- [报告安全问题](SECURITY.md)

## 许可证

Mio 使用 [GNU GPL v3.0](LICENSE)（GPL-3.0-only）。面板中的 emoji 来自 [Twemoji](https://github.com/jdecked/twemoji)（© Twitter, Inc. 及其他贡献者，[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)）。所用组件的许可证见发布文件中的 `THIRD-PARTY-LICENSES.md`。
