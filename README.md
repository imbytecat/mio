# Mio · 澪

自托管的 Mihomo 订阅转换与配置管理平台。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/overview-dark.webp">
  <img src="docs/images/overview-light.webp" alt="概览页：节点、策略组和规则的数量，订阅的流量，以及每台设备是否已更新">
</picture>

- 统一管理订阅、节点和分流规则，设备扫码导入，以后自动更新。
- 适用于 Clash Verge Rev、FlClash、Clash Meta for Android、OpenClash 等使用 Mihomo 的客户端。
- 自动识别 Clash、sing-box、Surge、Loon、Quantumult X 等格式的节点和规则。
- 输入网址就能知道它匹配哪条规则、使用哪个出口。
- 每次发布都会留下一个版本，可以对比和恢复。
- 配置就是 Mihomo 的 YAML，可以在面板中编辑，也可以交给 Claude Code、Codex 等 Agent。

## 开始使用

```bash
mkdir mio && cd mio
curl -fsSLO https://raw.githubusercontent.com/imbytecat/mio/main/compose.yaml
docker compose up -d
docker compose logs mio
```

Mio 默认只能从本机访问。安装在服务器上，或要在手机等其他设备上使用时，先看[部署说明](docs/deploy.md)，设置域名或局域网访问。

1. 打开 <http://127.0.0.1:8787>，输入日志中的初始化码，设置管理员密码。
2. 添加订阅。
3. 添加设备，按提示导入客户端。

## 交给 Agent

在“设置 → Agent 接入”中添加 Agent，选择允许的操作，再把面板显示的内容复制到 Claude Code、Codex、Cursor 等客户端。然后可以直接说：

> 让 ChatGPT 使用美国节点。

> 添加这个订阅，再给我的平板添加一台设备。

Agent 修改的是草稿，由你检查后发布。允许“全部操作”时，它可以直接发布，面板能做的它都能做，只有密码、登录、密钥和备份除外。

## 常见问题

**设备没有得到最新的修改？**
修改配置后需要发布，修改节点库和规则库则不需要。设备在下次更新配置时得到新内容，也可以在客户端中手动更新。

**订阅下载失败或节点消失时会怎样？**
下载失败时，Mio 继续使用上一次下载的内容。节点消失时，策略组会跳过它。如果没有可用的内容，设备保留原来的配置，面板会显示原因。

**设备需要能访问订阅地址吗？**
不需要。节点和规则都写在配置中，GEO 数据库也由 Mio 提供。

**Mio 会记录什么？**
每台设备最近 200 次访问的时间、IP 地址和客户端，以及已登录的浏览器。所有数据只保存在你的服务器上。

## 更多

- [部署](docs/deploy.md)：域名和反向代理、全部设置、备份、更新，以及不使用 Docker 的方法
- [配置格式](docs/config.md)：和 Mihomo 有哪些不同
- [参与开发](CONTRIBUTING.md)
- [报告安全问题](SECURITY.md)

## 许可

Mio 使用 [GNU GPL v3.0](LICENSE)（GPL-3.0-only）。面板中的 emoji 来自 [Twemoji](https://github.com/jdecked/twemoji)（© Twitter, Inc. 及其他贡献者，[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)）。所用组件的许可证见发布文件中的 `THIRD-PARTY-LICENSES.md`。
