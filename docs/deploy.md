# 部署

按 [README](../README.md#开始使用) 启动后，只有本机能访问 Mio。手机等其他设备要通过[域名](#通过域名访问)或[局域网](#在局域网中访问)访问。

每次修改 `compose.yaml` 后，运行 `docker compose up -d` 生效。

## 通过域名访问

先把域名解析到服务器，再根据有没有反向代理选择下面的一种。

### 还没有反向代理

让 Caddy 和 Mio 一起运行，它会自动申请 HTTPS 证书。把 `compose.yaml` 改成下面这样，换成你的域名，并在服务器的防火墙中开放 80 和 443 端口：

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

### 代理直接运行在主机上

在 `compose.yaml` 中写明网址，设备和 Agent 的链接会使用它：

```yaml
services:
  mio:
    environment:
      MIO_URL: https://mio.example.com
```

再让代理把域名转给 Mio。Caddy：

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

### 代理也运行在 Docker 中

让 Mio 和代理使用同一个网络，不需要 `ports`。使用 Traefik 时，`compose.yaml` 可以这样写：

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

`proxy` 是 Traefik 所在的网络，`websecure` 是它监听 443 端口的入口，请换成你的名称。由 Traefik 申请证书时，再加上 `traefik.http.routers.mio.tls.certresolver`。

其他代理转发到 `http://mio:8787`。

### 使用 Cloudflare 等 CDN

设置 `MIO_IP_HEADER: CF-Connecting-IP`，Mio 才能看到访问者自己的 IP。只在所有访问都经过 CDN 时设置，否则别人可以伪造。

开启了人机验证时，让 `/sub/` 和 `/mcp` 跳过它，否则客户端和 Agent 无法访问。

## 在局域网中访问

把 `compose.yaml` 中的 `127.0.0.1:8787:8787` 改为 `8787:8787`，再打开 `http://服务器的 IP:8787`。

这样传输的内容没有加密。服务器有公网 IP 时，任何人都能打开这个地址，请改用域名。

## 设置

在 `compose.yaml` 的 `environment` 中设置：

| 环境变量 | 作用 |
| --- | --- |
| `MIO_URL` | 访问 Mio 的网址，用于生成链接。不设置时使用打开面板的网址 |
| `MIO_IP_HEADER` | [CDN](#使用-cloudflare-等-cdn) 用来说明访问者 IP 的请求头 |
| `MIO_LISTEN` | 监听地址，默认为 `127.0.0.1:8787`，在 Docker 中为 `0.0.0.0:8787` |
| `MIO_DATA` | 数据目录，默认为当前目录下的 `data`，在 Docker 中为 `/data` |
| `MIO_LOG_LEVEL` | 日志级别：`debug`、`info`（默认）、`warn`、`error` |
| `MIO_LOG_FORMAT` | 日志格式：`text`（默认）、`json` |
| `HTTPS_PROXY`、`HTTP_PROXY`、`NO_PROXY` | 下载订阅、规则集、GEO 数据库和更新时使用的代理 |
| `TZ` | 日志的时区，例如 `Asia/Shanghai` |
| `GOMEMLIMIT` | 尽量不超过多少内存，默认为 `256MiB` |

不使用 Docker 时，以 `MIO_` 开头的几项也可以写成选项，例如 `mio -listen 0.0.0.0:8787`。运行 `mio -h` 查看。

## 数据和备份

数据保存在 `mio-data` 卷中。要保存在 `compose.yaml` 旁边的目录里，把 `mio-data:/data` 改为 `./data:/data`，不需要另外设置权限。已经在使用时，先下载备份，改完后再恢复。

备份可以在“设置 → 常规”中下载。需要定时备份时，运行：

```bash
docker compose exec -T mio /mio backup - > mio.sqlite
```

备份中有节点的密码和设备的链接，请妥善保管。管理员密码和 Agent 不在其中，换服务器后需要重新设置。

恢复时，在“设置 → 常规”中选择备份文件。换一台服务器时，也可以把备份以 `mio.sqlite` 为名放进新的数据目录，再启动 Mio。

## 更新

```bash
docker compose pull && docker compose up -d
```

从 7.1.0 起的任何版本都可以直接更新到最新版，原来的设置、配置、备份和设备的链接都能继续使用。

镜像的标签决定更新到哪里：

| 标签 | 内容 |
| --- | --- |
| `7` | 第 7 版中最新的 |
| `7.2`、`7.2.0` | 固定在次版本或某个版本 |
| `latest` | 最新的正式版，包括新的主版本 |
| `nightly` | `main` 分支的最新构建，用来提前试用 |

### 退回旧版本

把镜像标签改为原来的版本，再运行 `docker compose up -d`。

旧版本提示无法读取数据库时，需要一同退回更新前的数据，它在数据目录的 `mio-before-update.sqlite` 中。更新之后的修改会丢失：

```bash
docker compose down
docker run --rm -v mio_mio-data:/data busybox sh -c \
  'cd /data && rm -f mio.sqlite-wal mio.sqlite-shm && mv mio-before-update.sqlite mio.sqlite'
docker compose up -d
```

`mio_mio-data` 是数据所在的卷，用 `docker volume ls` 查看。使用目录时，换成它的完整路径。

## 不使用 Docker

[下载](https://github.com/imbytecat/mio/releases/latest)并解压，运行 `mio`（Windows 为 `mio.exe`）。数据保存在当前目录下的 `data` 中。更新在“设置 → 系统信息”中安装，原来的程序会留作 `mio.old`。

在 Linux 上作为服务运行时，把程序放在 `/opt/mio`：

```bash
sudo useradd --system --home-dir /opt/mio --create-home mio
sudo tar -xzf mio_*_linux_*.tar.gz -C /opt/mio
sudo chown -R mio: /opt/mio
```

再写入 `/etc/systemd/system/mio.service`：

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

## 忘记密码

```bash
docker compose exec mio /mio reset-password
```

不使用 Docker 时，在平时启动 Mio 的目录中运行 `./mio reset-password`。按上面的方法作为服务运行时：

```bash
cd /opt/mio && sudo -u mio ./mio reset-password
```

## 遇到问题

| 现象 | 处理办法 |
| --- | --- |
| 域名打不开，或提示证书错误 | 检查域名是否解析到服务器，80 和 443 端口是否开放。使用 Caddy 时，运行 `docker compose logs caddy` 查看原因 |
| 打开域名显示 `404 page not found` | 代理没有把域名转给 Mio。使用 Traefik 时，检查 `entrypoints` 和 `tls` 两个标签 |
| 打开域名显示 `502 Bad Gateway` 或 `504 Gateway Timeout` | 代理连接不到 Mio。都在 Docker 中时，检查它们是否在同一个网络 |
| 链接的地址不对，设备打不开 | 设置 `MIO_URL` |
| 订阅或 GEO 数据库下载失败 | 设置 `HTTPS_PROXY`，或在节点库中为这个订阅设置代理 |

其他问题可以在“设置 → 日志”中查看原因，或运行 `docker compose logs mio`。
