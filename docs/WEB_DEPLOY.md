# 部署为 Web 服务（远程服务器）

Fireneb Router 的同一个二进制同时支持两种运行方式：

| 方式 | 命令 | 说明 |
| --- | --- | --- |
| 桌面版 | `FirenebRouter run` | Wails 窗口 + 托盘，配置本机使用 |
| Web 版 | `FirenebRouter serve` | 纯 HTTP 服务，浏览器打开面板，可跨平台部署 |

`serve` 与 `run` 使用同一份 `config.json`、同一套统计与凭证，**同一份配置只能运行一个实例**。
桌面版和服务器版请各用各的配置（`-c` 指定）。

## 1. 构建

在开发机（Windows 也可以）执行：

```bash
make web
```

产物在 `dist/web/`：

```
fireneb-router-linux-amd64     # 单二进制，前端已嵌入
fireneb-router.service         # systemd unit 模板
WEB_DEPLOY.md                  # 本文档
CONFIGURATION.md               # 配置字段说明
NOTICE.txt                         # 版权与第三方组件声明
```

不装 GNU Make 时手动构建：

```bash
cd frontend && npm install && npm run build && cd ..
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -X main.version=$(cat VERSION 2>/dev/null || git describe --tags --abbrev=0) -X main.commit=$(git rev-parse --short HEAD) -X main.releaseDate=$(date +%Y-%m-%d)" \
  -o dist/web/fireneb-router-linux-amd64 .
```

> 前端产物通过 `go:embed` 打进二进制，服务器上不需要 Node、Nginx 静态目录或额外文件。

## 2. 服务器目录与用户

```bash
sudo useradd -r -s /usr/sbin/nologin fireneb
sudo mkdir -p /opt/fireneb-router
sudo cp fireneb-router-linux-amd64 /opt/fireneb-router/
sudo cp config.json /opt/fireneb-router/
sudo chown -R fireneb:fireneb /opt/fireneb-router
sudo chmod 600 /opt/fireneb-router/config.json
```

首次部署没有 `config.json` 时，可以先在服务器上生成模板：

```bash
sudo -u fireneb /opt/fireneb-router/fireneb-router-linux-amd64 \
  -c /opt/fireneb-router/config.json gen-config
```

然后编辑 `providers`，填入上游 `api_key`。

## 3. 监听地址

两种常见拓扑：

**A. 反向代理终结 HTTPS（推荐）**

```json
{ "listen": "127.0.0.1:4169" }
```

Nginx / Caddy 对外提供 443，转发到本机 4169。4169 不直接暴露公网。

**B. 直接暴露端口**

```json
{ "listen": "0.0.0.0:4169" }
```

此时必须使用 HTTPS（反代或云厂商负载均衡），并设置管理令牌，同时用防火墙限制来源。

## 4. 管理令牌

Web 面板的数据接口（统计、配置、凭证、Claude/Codex 配置）默认只允许本机访问。
远程管理需要设置管理令牌：

```bash
export FIRENEB_ROUTER_ADMIN_TOKEN="$(openssl rand -hex 32)"
```

或启动参数：

```bash
fireneb-router-linux-amd64 serve -c config.json --admin-token '<token>'
```

设置后：

- 浏览器打开面板会先显示登录页，输入令牌后进入；
- 令牌保存在浏览器本地，后续请求自动携带 `X-Admin-Token`；
- 未带令牌的 API 请求返回 `401`，错误码 `admin_token_required`；
- 静态页面、`/dashboard/api/session`、`/dashboard/api/health`、`/dashboard/api/stream` 匿名可访问。

> 管理令牌与「访问凭证」（`fbr_...`）是两套东西：
> 管理令牌只用于登录面板，访问凭证用于客户端调用模型。不要混用或分发管理令牌。

推荐用 systemd 环境文件注入，避免令牌出现在 `ps` 和 shell 历史里：

```bash
sudo install -m 600 /dev/null /etc/fireneb-router.env
sudo tee /etc/fireneb-router.env >/dev/null <<'EOF'
FIRENEB_ROUTER_ADMIN_TOKEN=替换成足够长的随机串
EOF
```

## 5. systemd 托管

```bash
sudo cp fireneb-router.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now fireneb-router
sudo systemctl status fireneb-router
sudo journalctl -u fireneb-router -f
```

常用操作：

```bash
sudo systemctl restart fireneb-router
sudo systemctl stop fireneb-router
```

程序自身把访问日志与调用记录写到 `config.json` 里的 `log_file` / `stats_file`
（相对路径以配置文件所在目录为基准）。

## 6. 反向代理

### Nginx

```nginx
server {
    listen 443 ssl http2;
    server_name router.example.com;

    ssl_certificate     /etc/letsencrypt/live/router.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/router.example.com/privkey.pem;

    # 模型请求体可能较大
    client_max_body_size 64m;

    location / {
        proxy_pass http://127.0.0.1:4169;
        proxy_http_version 1.1;

        # 面板「快速接入」用这两个头生成外部地址。
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Real-IP $remote_addr;

        # 流式模型响应与面板 SSE 都不能被缓冲。
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
}
```

### Caddy

```caddyfile
router.example.com {
    reverse_proxy 127.0.0.1:4169 {
        flush_interval -1
    }
}
```

Caddy 会自动签发证书并传递 `X-Forwarded-*`。

## 7. 防火墙

```bash
# 只放行 SSH 与 Web
sudo ufw allow 22/tcp
sudo ufw allow 80,443/tcp
sudo ufw enable
# 不要放行 4169（反向代理拓扑下）
```

云厂商安全组同样只开放 22 / 80 / 443。

## 8. 升级

```bash
sudo systemctl stop fireneb-router
sudo cp fireneb-router-linux-amd64 /opt/fireneb-router/
sudo chown fireneb:fireneb /opt/fireneb-router/fireneb-router-linux-amd64
sudo systemctl start fireneb-router
```

`config.json`、统计库与凭证文件不受影响。配置里的 `listen` / `log_file` / `stats_file`
变更需要重启；路由、模型、API Key 等改动保存后立即生效。

## 9. 常见问题

**面板打不开 / 502**
确认进程在监听：`ss -lntp | grep 4169`，并检查 `journalctl -u fireneb-router -n 100`。

**登录后仍然 401**
浏览器里存的是旧令牌。清除站点数据，或在开发者工具里删掉 `fireneb.admin-token` 后重新登录。

**统计不实时刷新**
反向代理关闭了缓冲或超时配置不对，SSE 连接会退回轮询（默认 10 秒）。确认 `proxy_buffering off`。

**快速接入显示 127.0.0.1**
反代没有传 `X-Forwarded-Host`。按上面的 Nginx / Caddy 示例补齐请求头。

**端口被占用 / 提示已在运行**
同一份配置已有实例在跑。`serve` 会在配置文件同目录的 `data\` 下写 pid 文件（`data/fireneb-router-config.pid`），
停止旧进程后重启；不同环境请用不同的 `-c` 配置文件。

**配置里的 API Key 会暴露吗**
`/dashboard/api/config` 会返回完整配置，因此必须启用管理令牌并走 HTTPS。
`config.json` 与凭证文件权限应保持 `600`。
