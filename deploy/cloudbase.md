# CloudBase 静态托管部署指南

本指南用于把手写模拟器前端部署到腾讯云 CloudBase 静态托管；后端仍部署在自己的服务器（Docker Compose + Caddy）。

## 1. 前置条件

- 已备案域名（CloudBase 自定义域名、API 域名都需要 ICP 备案）。
- CloudBase 环境（静态网站托管已开通）。
- 后端 API 已通过 `https://api.example.com` 暴露，且 Caddy/证书正常。
- 管理后台与 API 建议使用同一主域名的不同子域：
  - `admin.example.com` → CloudBase 静态托管
  - `api.example.com` → 后端 Caddy

同主域名下 Cookie 才默认按 `SameSite=Lax` 发送；跨站部署需要改 `COOKIE_SAME_SITE=none`。

管理端和 C 端 Web 可以是不同 Origin：

```ini
ALLOWED_ORIGIN=https://admin.example.com
HANDWRITING_ALLOWED_ORIGINS=https://app.example.com
```

## 2. 构建管理后台

```bash
cd admin-web
VITE_API_BASE=https://api.example.com/admin/api/v1 \
  pnpm install --frozen-lockfile --allow-build=esbuild
VITE_API_BASE=https://api.example.com/admin/api/v1 pnpm build
```

产物在 `admin-web/dist`。

> `VITE_API_BASE` 必须是完整 API 前缀；不设置时默认 `/admin/api/v1`，只适合同源/Caddy 托管。

## 3. 上传到 CloudBase

控制台：云开发 CloudBase → 静态网站托管 → 上传 `dist` 目录内容。

CLI：

```bash
npm i -g @cloudbase/cli
tcb login
tcb hosting deploy admin-web/dist -e <env-id>
```

上传后先使用 CloudBase 分配的默认域名验证页面能打开。

## 4. 绑定自定义域名与 HTTPS

1. 静态网站托管 → 域名管理 → 添加自定义域名 `admin.example.com`。
2. 按控制台提示在 DNS 添加 CNAME。
3. 申请/上传 SSL 证书，开启 HTTPS。
4. 确认域名 ICP 备案已通过；未备案会被拦截。

## 5. SPA 路由

后台使用 history 路由，必须把未知路径回退到 `index.html`：

- 优先使用 CloudBase 的“重写规则”：`/*` → `/index.html`。
- 若只有“错误文档”配置，把 404 文档设为 `index.html`；页面能打开，但 HTTP 状态仍是 404。
- 本仓库 Web 客户端（`web/`）同样使用 history 路由（`/` 与 `/word-editor`），构建产物已包含 `web/public/_redirects`（`/* /index.html 200`）；CloudBase 不读取 `_redirects`，部署到 CloudBase 时仍须按上面的重写规则/错误文档配置回退。

刷新 `/keys`、`/orders`、`/word-editor` 等页面应正常，不应出现 404 空白。

## 6. 缓存策略

- `/index.html`：不缓存或短缓存（`no-cache`），保证发布后立即生效。
- `/assets/*`：长缓存（带 hash 文件名，可设 30 天以上）。
- 字体包已迁至腾讯云 COS + CDN（见 [font-cdn.md](font-cdn.md)），Web 构建产物不再包含 `/fonts/`，此处无需配置字体缓存。
- 背景图与字体样张由后端 `/api/assets/files/*` 提供，跟随后端缓存策略。

在 CloudBase 控制台的缓存配置中按路径设置；改完发布一次生效。

## 7. 后端 CORS 与 Cookie

后端 `deploy/.env`：

```ini
# 管理后台前端 Origin，必须是精确值
ALLOWED_ORIGIN=https://admin.example.com
COOKIE_SECURE=true

# 同主域名（推荐）
COOKIE_SAME_SITE=lax

# 如果前端只能用 CloudBase 默认域名（跨站）：
# COOKIE_SAME_SITE=none
# 同时 ALLOWED_ORIGIN 填 CloudBase 默认域名
```

修改后重启 `license-service`：

```bash
docker compose -f deploy/docker-compose.prod.yml up -d license-service
```

验证：

```bash
curl -i -X OPTIONS https://api.example.com/admin/api/v1/auth/login \
  -H 'Origin: https://admin.example.com' \
  -H 'Access-Control-Request-Method: POST'
```

应看到 `Access-Control-Allow-Origin` 与 `Access-Control-Allow-Credentials: true`。

## 8. API 域名与 TLS

- `api.example.com` 解析到你的服务器/CLB。
- 容器内 Caddy 监听 80；在宿主机 Caddy 或腾讯云 CLB 终止 TLS，转发到 `127.0.0.1:8080`。

宿主机 Caddy 示例：

```caddyfile
api.example.com {
  encode zstd gzip
  reverse_proxy 127.0.0.1:8080
}
```
- 必须使用 HTTPS，否则 `COOKIE_SECURE=true` 时 Cookie 不会下发。

## 9. C 端 Web 客户端

Web 客户端（另一个迁移仓库/产物）同样可放 CloudBase：

```bash
VITE_API_BASE=https://api.example.com pnpm build
```

注意：

- C 端 Web 的 `VITE_API_BASE` 只填 origin，**不要带 `/api/v1`**：代码内部固定拼接 `/api/assets/manifest`，多带前缀会请求成 `/api/v1/api/assets/manifest` 并返回 404。
- WASM 文件需要正确的 `application/wasm` MIME；若控制台未自动识别，在响应头配置。
- 只有使用 SharedArrayBuffer/多线程时才需要 COOP/COEP 响应头；普通 WASM 不需要。

## 10. 常见问题

| 现象 | 排查 |
|---|---|
| 登录后立刻回登录页 | 前端 Origin 未加入 `ALLOWED_ORIGIN`，或 Cookie 被跨站拦截 |
| 预检 403 | `ALLOWED_ORIGIN` 与浏览器 Origin 不完全一致（协议/端口/尾斜杠） |
| 刷新子页面 404 | 未配置 SPA 回退到 `index.html` |
| 页面加载旧版本 | `index.html` 被 CDN 缓存；设置为 no-cache |
| API 请求到 CloudBase 域名 | `VITE_API_BASE` 未设置或构建时未生效 |
| 清单报 404，路径含 `/api/v1/api/...` | C 端构建的 `VITE_API_BASE` 多带了 `/api/v1`，只填 origin |
| Cookie 不下发 | `COOKIE_SECURE=true` 但站点不是 HTTPS；或 `SameSite=None` 未配 Secure |

## 11. 建议

- 管理后台是内部工具，可在 CloudBase 访问控制或上层网关加 IP 白名单/SSO。
- 前端发布与后端 CI/CD 解耦：后端由 GitHub Actions 推镜像；前端用 CloudBase CLI 或控制台上传。
- 发布前确认 `admin.example.com` 与 `api.example.com` 的证书、备案、CORS、Cookie 四项同时正确。
