# 部署

按照 [README](../README.md#开始使用) 启动后，仅本机可访问 Mio。从手机等其他设备访问时，需配置[域名](#通过域名访问)或[局域网](#在局域网中访问)访问。

修改 `compose.yaml` 后，运行 `docker compose up -d` 使修改生效。

## 通过域名访问

首先将域名解析到服务器，然后根据反向代理的部署情况选择以下一种方式。

### 尚未部署反向代理

将 Caddy 与 Mio 一同部署，由 Caddy 自动申请 HTTPS 证书。将 `compose.yaml` 修改为以下内容并替换其中的域名，同时在服务器防火墙中开放 80 和 443 端口：

```yaml
services:
  mio:
    image: ghcr.io/imbytecat/mio:7
    restart: unless-stopped
    environment:
      MIO_URL: https://mio.example.com
    volumes:
      - mio-data:/data

  caddy:
    image: caddy:2
    restart: unless-stopped
    command: caddy reverse-proxy --from mio.example.com --to mio:8787
    ports:
      - "80:80"
      - "443:443"
    volumes:
      - caddy-data:/data

volumes:
  mio-data:
  caddy-data:
```

### 反向代理运行在主机上

在 `compose.yaml` 中设置访问地址，用于生成设备和 Agent 的链接：

```yaml
services:
  mio:
    environment:
      MIO_URL: https://mio.example.com
```

然后将域名反向代理到 Mio。Caddy：

```caddyfile
mio.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

nginx：

```nginx
server {
    listen 443 ssl;
    server_name mio.example.com;
    ssl_certificate     /etc/ssl/mio.example.com.pem;
    ssl_certificate_key /etc/ssl/mio.example.com.key;

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        client_max_body_size 0;  # 恢复备份时需要上传文件
    }
}
```

### 反向代理运行在 Docker 中

将 Mio 与反向代理加入同一网络，无需 `ports`。使用 Traefik 时，`compose.yaml` 示例如下：

```yaml
services:
  mio:
    image: ghcr.io/imbytecat/mio:7
    restart: unless-stopped
    environment:
      MIO_URL: https://mio.example.com
    volumes:
      - mio-data:/data
    networks: [proxy]
    labels:
      traefik.enable: true
      traefik.http.routers.mio.rule: Host(`mio.example.com`)
      traefik.http.routers.mio.entrypoints: websecure
      traefik.http.routers.mio.tls: true

networks:
  proxy:
    external: true

volumes:
  mio-data:
```

`proxy` 为 Traefik 所在的网络，`websecure` 为监听 443 端口的 entryPoint，请替换为实际名称。由 Traefik 申请证书时，还需添加 `traefik.http.routers.mio.tls.certresolver`。

其他反向代理转发到 `http://mio:8787`。

### 使用 Cloudflare 等 CDN

设置 `MIO_IP_HEADER: CF-Connecting-IP`，使 Mio 获取访问者的真实 IP。仅在所有访问均经过 CDN 时设置，否则该请求头可被伪造。

启用人机验证时，请将 `/sub/` 和 `/mcp` 设为例外，否则客户端和 Agent 无法访问。

## 在局域网中访问

将 `compose.yaml` 中的 `127.0.0.1:8787:8787` 改为 `8787:8787`，然后访问 `http://服务器 IP:8787`。

此方式的传输未加密。服务器具有公网 IP 时，任何人均可访问该地址，请改用域名。

## 环境变量

在 `compose.yaml` 的 `environment` 中设置：

| 变量 | 说明 |
| --- | --- |
| `MIO_URL` | Mio 的访问地址，用于生成链接。未设置时使用打开面板的地址 |
| `MIO_IP_HEADER` | [CDN](#使用-cloudflare-等-cdn) 传递访问者 IP 的请求头 |
| `MIO_LISTEN` | 监听地址，默认为 `127.0.0.1:8787`，Docker 中为 `0.0.0.0:8787` |
| `MIO_DATA` | 数据目录，默认为当前目录下的 `data`，Docker 中为 `/data` |
| `MIO_LOG_LEVEL` | 日志级别：`debug`、`info`（默认）、`warn`、`error` |
| `MIO_LOG_FORMAT` | 日志格式：`text`（默认）、`json` |
| `HTTPS_PROXY`、`HTTP_PROXY`、`NO_PROXY` | 获取订阅、规则集、GEO 数据库和更新，以及运行脚本时使用的代理 |
| `TZ` | 日志使用的时区，例如 `Asia/Shanghai` |
| `GOMEMLIMIT` | 内存使用的软限制，默认为 `256MiB` |

不使用 Docker 时，以 `MIO_` 开头的变量也可通过命令行选项设置，例如 `mio -listen 0.0.0.0:8787`。运行 `mio -h` 查看全部选项。

## 数据与备份

数据保存在 `mio-data` 卷中。如需保存到 `compose.yaml` 所在目录，将 `mio-data:/data` 改为 `./data:/data`，无需另行设置权限。已有数据时，请先下载备份，修改后再恢复。

备份可在“设置 → 常规”中下载。定时备份可使用以下命令：

```bash
docker compose exec -T mio /mio backup - > mio.sqlite
```

备份包含节点密码、设备的配置链接和分享的订阅链接，请妥善保管。管理员密码和 Agent 不包含在内，迁移到其他服务器后需要重新设置。

恢复时，在“设置 → 常规”中选择备份文件。迁移服务器时，也可将备份命名为 `mio.sqlite` 并放入新的数据目录，然后启动 Mio。

## 更新

```bash
docker compose pull && docker compose up -d
```

从 7.1.0 起的任何版本均可直接更新到最新版，原有的设置、配置、备份和设备链接继续有效。

镜像标签决定更新范围：

| 标签 | 内容 |
| --- | --- |
| `7` | 7.x 的最新版本 |
| `7.2`、`7.2.0` | 固定的次版本或具体版本 |
| `latest` | 最新的正式版，包括新的主版本 |
| `nightly` | `main` 分支的最新构建，用于提前试用 |

### 回退版本

将镜像标签改为原来的版本，然后运行 `docker compose up -d`。

旧版本提示无法读取数据库时，需同时恢复更新前的数据，即数据目录中的 `mio-before-update.sqlite`。更新后的修改将丢失：

```bash
docker compose down
docker run --rm -v mio_mio-data:/data busybox sh -c \
  'cd /data && rm -f mio.sqlite-wal mio.sqlite-shm && mv mio-before-update.sqlite mio.sqlite'
docker compose up -d
```

`mio_mio-data` 为数据卷的名称，可运行 `docker volume ls` 查看。使用目录保存数据时，请替换为该目录的完整路径。

## 不使用 Docker

[下载](https://github.com/imbytecat/mio/releases/latest)并解压，运行 `mio`（Windows 为 `mio.exe`）。数据保存在当前目录下的 `data` 中。更新在“设置 → 系统信息”中安装，原程序保留为 `mio.old`。

在 Linux 上作为服务运行时，将程序安装到 `/opt/mio`：

```bash
sudo useradd --system --home-dir /opt/mio --create-home mio
sudo tar -xzf mio_*_linux_*.tar.gz -C /opt/mio
sudo chown -R mio: /opt/mio
```

然后创建 `/etc/systemd/system/mio.service`：

```ini
[Unit]
Description=Mio
Wants=network-online.target
After=network-online.target

[Service]
User=mio
WorkingDirectory=/opt/mio
ExecStart=/opt/mio/mio
Environment=MIO_URL=https://mio.example.com
Restart=always

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl enable --now mio
journalctl -u mio
```

## 重置密码

```bash
docker compose exec mio /mio reset-password
```

不使用 Docker 时，在启动 Mio 的目录中运行 `./mio reset-password`。按上述方法作为服务运行时：

```bash
cd /opt/mio && sudo -u mio ./mio reset-password
```

## 故障排查

| 现象 | 处理方法 |
| --- | --- |
| 域名无法访问，或提示证书错误 | 检查域名是否已解析到服务器，以及 80 和 443 端口是否开放。使用 Caddy 时，运行 `docker compose logs caddy` 查看原因 |
| 访问域名返回 `404 page not found` | 反向代理未将域名转发到 Mio。使用 Traefik 时，检查 `entrypoints` 和 `tls` 标签 |
| 访问域名返回 `502 Bad Gateway` 或 `504 Gateway Timeout` | 反向代理无法连接 Mio。均运行在 Docker 中时，检查是否位于同一网络 |
| 生成的链接地址有误，设备无法访问 | 设置 `MIO_URL` |
| 订阅或 GEO 数据库下载失败 | 设置 `HTTPS_PROXY`，或在节点库中为该订阅设置代理 |

其他问题可在“设置 → 日志”中查看原因，或运行 `docker compose logs mio`。
