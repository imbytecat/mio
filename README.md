# Mio · 澪

自托管的 Mihomo 订阅转换与配置管理平台。

- 统一管理订阅、节点和分流规则，设备扫码导入，以后自动更新。
- 适用于 Clash Verge Rev、FlClash、Clash Meta for Android、OpenClash 等使用 Mihomo 的客户端。
- 自动识别 Clash、sing-box、Surge、Loon、Quantumult X 等格式的节点和规则。
- 配置就是 Mihomo 的 YAML，可以在面板中编辑，也可以交给 Claude Code、Codex 等 Agent。

## 开始使用

```bash
mkdir mio && cd mio
curl -fsSLO https://raw.githubusercontent.com/imbytecat/mio/main/compose.yaml
docker compose up -d
docker compose logs mio
```

1. 打开日志中的链接，设置管理员密码。
2. 添加订阅。
3. 添加设备，在客户端中扫描二维码。

Mio 默认只能从本机访问。要在手机等其他设备上使用，请先设置[反向代理](#反向代理)。

不使用 Docker 时，[下载](https://github.com/imbytecat/mio/releases/latest)并解压，运行 `mio`（Windows 为 `mio.exe`）。

## 部署

### 反向代理

Caddy 和 Traefik 使用默认设置即可，nginx 需要写明：

```nginx
location / {
    proxy_pass http://127.0.0.1:8787;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    client_max_body_size 0;  # 恢复备份时需要上传文件
}
```

### 数据目录

数据保存在 `mio-data` 卷中。要保存在主机的目录里，请先创建目录，再把 `compose.yaml` 中的 `mio-data:/data` 改为 `./data:/data`：

```bash
mkdir -p data && sudo chown -R 65532:65532 data
```

### 更新

```bash
docker compose pull && docker compose up -d
```

不使用 Docker 时，在“设置 → 系统信息”中安装更新。

镜像标签 `latest` 对应最新的正式版，`7`、`7.0` 固定主版本或次版本，`nightly` 对应 `main` 分支的最新构建（也可以[下载程序](https://github.com/imbytecat/mio/releases/tag/nightly)）。

更新前建议在“设置 → 常规”中下载备份。不同版本的数据格式可能不同，格式不同时 Mio 不会启动，也不会改动数据，换回原来的版本即可：

- 使用 Docker 时，请在更新前运行 `docker tag ghcr.io/imbytecat/mio:latest mio:old`，需要时把 `compose.yaml` 中的镜像改为 `mio:old`。
- 在面板中安装更新时会先检查数据格式。旧程序保留为 `mio.old`，更新前的数据保留为数据目录中的 `mio-before-update.sqlite`。

### 忘记密码

```bash
docker compose exec mio /mio reset-password
```

不使用 Docker 时，运行 `mio reset-password`。

### 启动选项

运行 `mio -h` 查看全部选项，例如监听地址、数据目录和日志级别。使用 Docker 时通过环境变量设置。

下载订阅、规则集、GEO 数据库和更新需要经过代理时，设置环境变量 `HTTPS_PROXY`。

## 常见问题

**设备没有得到最新的修改？**
修改配置后需要发布，修改节点库和规则库则不需要。设备在下次更新配置时得到新内容，也可以在客户端中手动更新。

**订阅下载失败或节点消失时会怎样？**
下载失败时，Mio 继续使用上一次下载的内容。节点消失时，策略组会跳过它。如果没有可用的内容，设备保留原来的配置，面板会显示原因。

**设备需要能访问订阅地址吗？**
不需要。节点和规则都写在配置中，GEO 数据库也由 Mio 提供。

**Mio 会记录什么？**
每台设备最近 200 次访问的时间、IP 地址和客户端，以及已登录的浏览器。所有数据只保存在你的服务器上。

## Agent 接入

在“设置 → Agent 接入”中添加 Agent，选择允许的操作，再把面板显示的配置复制到 Claude Code、Codex、Cursor 等客户端。Agent 会通过 MCP 得到[配置格式](docs/config.md)的说明。

## 参与开发

见 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 许可

Mio 使用 [GNU GPL v3.0](LICENSE)（GPL-3.0-only）。面板中的 emoji 来自 [Twemoji](https://github.com/jdecked/twemoji)（© Twitter, Inc. 及其他贡献者，[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)）。所用组件的许可证见发布文件中的 `THIRD-PARTY-LICENSES.md`。
