# 运行手册

## 组件

| 组件 | 端口 | 说明 |
|---|---|---|
| `license-service` | 8081 / gRPC 9090 | 密钥、额度、订单、管理员、gRPC 授权 |
| `handwriting-api` | 8082 | Web 客户端 API、导出任务、结果消费、巡检 |
| `render-worker` | 无 | 消费 Redis 渲染队列，调用核心生成 PDF |
| `caddy` | 8080（映射容器 80） | API 反向代理；宿主机 Caddy 终止 TLS |
| MySQL | 3306 | `license` 与 `handwriting` 两个 schema |
| Redis | 6379 | 队列、限流、会话 |
| S3 | — | 私有资产与 PDF（S3 兼容，生产推荐 Cloudflare R2）；字体桶独立配置 |

## 本地开发

依赖：Go 1.26+、Node 22 + pnpm 12、Rust 1.97+、Docker（MySQL/Redis）。本地没有 MinIO 时可用 `fake-s3`。

```bash
# 1. 数据库
docker run -d --name hw-mysql -e MYSQL_ROOT_PASSWORD=root -p 13306:3306 mysql:8.0
docker exec hw-mysql mysql -uroot -proot -e "CREATE DATABASE license; CREATE DATABASE handwriting;"

# 2. Redis
docker run -d --name hw-redis -p 6379:6379 redis:7-alpine

# 3. 本地 S3（开发用，数据在内存；私有桶 + 字体桶）
cd backend && go run ./cmd/fake-s3 handwriting-private fonts-dev
# 默认监听 :9000；可用 PORT 覆盖

# 4. 迁移
cd backend
LICENSE_DB_DSN='root:root@tcp(127.0.0.1:3306)/license?parseTime=true' \
HANDWRITING_DB_DSN='root:root@tcp(127.0.0.1:3306)/handwriting?parseTime=true' \
go run ./cmd/migrate all

# 5. 授权服务
cd backend
KEY_KEK="$(openssl rand -base64 32)" KEY_HASH_PEPPER="$(openssl rand -hex 16)" \
ADMIN_SESSION_SECRET="$(openssl rand -hex 16)" CSRF_SECRET="$(openssl rand -hex 16)" \
LICENSE_DB_DSN='root:root@tcp(127.0.0.1:3306)/license?parseTime=true' \
REDIS_ADDR=127.0.0.1:6379 LICENSE_GRPC_LISTEN_ADDR=:9090 \
FONT_S3_ENDPOINT=127.0.0.1:9000 FONT_S3_REGION=us-east-1 FONT_S3_BUCKET=fonts-dev \
FONT_S3_ACCESS_KEY=minio FONT_S3_SECRET_KEY=minio-secret FONT_S3_USE_SSL=false FONT_S3_FORCE_PATH_STYLE=true \
ADMIN_BOOTSTRAP_USERNAME=root ADMIN_BOOTSTRAP_PASSWORD='change-me-at-least-12-chars' \
go run ./cmd/license-service

# 6. 手写业务（需要先在后台创建产品/调用方，拿到 PRODUCT_ID / CLIENT_ID / SECRET）
cd backend
HANDWRITING_DB_DSN='root:root@tcp(127.0.0.1:3306)/handwriting?parseTime=true' \
REDIS_ADDR=127.0.0.1:6379 LICENSE_GRPC_ADDR=127.0.0.1:9090 \
LICENSE_CLIENT_ID=xxx LICENSE_CLIENT_SECRET=xxx PRODUCT_ID=xxx \
S3_ENDPOINT=127.0.0.1:9000 S3_REGION=us-east-1 S3_FORCE_PATH_STYLE=true S3_BUCKET=handwriting-private S3_ACCESS_KEY=minio S3_SECRET_KEY=minio-secret \
ALLOWED_ORIGIN=http://localhost:5173 \
go run ./cmd/handwriting-api

# 7. Worker
cd render-worker
REDIS_URL=redis://127.0.0.1:6379 WORKER_NAME=local ./target/debug/render-worker

# 8. 管理后台
cd admin-web && pnpm install && pnpm dev

# 9. Playwright mock 主路径（无需后端）
cd admin-web && pnpm e2e
```

## 首次配置

1. 登录管理后台（bootstrap 管理员）。
2. 在「系统」创建产品（前缀 2–4 位 Crockford 字符）、SKU、模板、调用方。
3. 把产品 ID、client_id、secret 写入 `handwriting-api` 环境变量并重启。
4. 在「批次」生成密钥并导出 CSV；导入淘宝自动发货工具。
5. 导入订单 CSV 对账；退款时未使用的绑定密钥会自动撤销。

## 生产部署（GitHub Actions + 自建服务器）

后端以 Docker 镜像部署；GitHub Actions 在 main 分支触发，SSH 到服务器本地构建镜像、执行迁移并重启，不依赖外部镜像仓库。

### 服务器准备

1. 准备域名、ICP 备案、MySQL、Redis、S3 兼容对象存储（私有 bucket；生产推荐 Cloudflare R2，字体桶与私有资产桶双桶独立配置）。
2. 在服务器克隆仓库到固定目录，例如 `/opt/handwriting-web`；该目录只用于部署，不做手工修改。
3. 配置环境变量：
   ```bash
   cd /opt/handwriting-web
   cp deploy/env.example deploy/.env
   # 编辑 deploy/.env：数据库、Redis、FONT_S3_*（字体桶）、S3_*（私有资产桶）、CLOUDFLARE_API_TOKEN（R2 桶 CORS 自动配置）、KEY_KEK、pepper、ALLOWED_ORIGIN、COOKIE_*、镜像地址
   ```
4. 安装 Docker + Compose，确保部署用户能执行 `docker`。
5. HTTPS 在宿主机 Caddy 或腾讯云 CLB 终止，转发到容器 Caddy 的 `127.0.0.1:8080`。

### 对象存储切换（COS → R2）

1. 在 Cloudflare R2 创建双桶与 API 令牌：字体桶 `handwriting-fonts`（令牌仅授权 `pending/*`、`fonts/*` 读写与列举（HEAD））和私有资产桶 `handwriting-private`（令牌仅授权 `assets/*`、`imports/*`、`pdf/*` 等业务前缀）；两桶均为私有读。endpoint 填 `<account_id>.r2.cloudflarestorage.com`，region `auto`，`FONT_S3_USE_SSL=true`、`S3_USE_SSL=true`，`FONT_S3_FORCE_PATH_STYLE=true`、`S3_FORCE_PATH_STYLE=true`。两个桶的 CORS 由部署脚本 `deploy/configure-r2-cors.sh` 自动刷新（允许来源取 `ALLOWED_ORIGIN`、`HANDWRITING_ALLOWED_ORIGINS` 及 `http://localhost:5173`，Methods `PUT`/`GET`/`HEAD`，Headers `Content-Type`/`Range`，Expose `ETag`）；需在服务器 `deploy/.env` 配置账号级 `CLOUDFLARE_API_TOKEN`（具备 R2 桶 CORS 配置编辑权限）。
2. 保留 key 迁移存量对象：用 rclone 或控制台把旧 COS 字体桶的 `fonts/`（如有未完成上传再带上 `pending/`）复制到 R2 字体桶，把旧私有桶的 `assets/`、`imports/`、`pdf/` 等按原 key 复制到 R2 私有资产桶；数据库记录与清单键保持不变。
3. 备份旧 `deploy/.env` 后更新配置：删除 `COS_*`，配置 `FONT_S3_*` 与 `S3_*`（R2 的 `REGION=auto`、`FORCE_PATH_STYLE=true`、`USE_SSL=true`）；`FONT_CDN_BASE` 按当前 CDN 域名保留或调整。
4. 部署并验收：管理端字体上传/预览/发布/下线、公共清单 URL、私有资产预签名上传下载与导出任务、`/readyz` 与日志；确认预签名 URL 的 host 为 R2 endpoint。
5. 回滚：使用旧镜像与备份的旧 `.env`（含旧 `COS_*` 配置）重启；原 COS/旧桶对象保留不删。注意：切换后新写入 R2 的对象不会自动回到旧桶。

### GitHub 配置

在仓库 Settings → Environments 创建 `production`，配置 Secrets：

| Secret | 说明 |
|---|---|
| `SSH_HOST` | 服务器 IP/域名 |
| `SSH_USER` | 部署用户 |
| `SSH_KEY` | 部署私钥 |
| `SSH_PORT` | SSH 端口，可省略（默认 22） |
| `DEPLOY_PATH` | 服务器仓库路径，如 `/opt/handwriting-web` |
| `CORE_REPO_TOKEN` | 可选；CI 的 Worker 检查读取核心仓库，public 可留空 |

推送 `main` 后 `.github/workflows/deploy.yml` 会：

1. 运行 Go 测试与管理台构建。
2. SSH 到服务器：`git reset --hard origin/main`。
3. 在服务器本地构建 `handwriting-backend` 与 `handwriting-render-worker` 镜像（tag 为提交 SHA）。
4. 启动 MySQL/Redis → 运行 `migrate all` → `up -d` → 健康检查 `/readyz`。

镜像不推送到 GHCR；服务器直接使用本地构建的镜像，避免跨境 registry 不稳定。

服务器 `.env` 不在 Git 中，**不会被 reset 覆盖**；但也意味着环境变量变更需要手动维护。

### 手工回退

```bash
cd /opt/handwriting-web
docker compose -f deploy/docker-compose.prod.yml ps
docker compose -f deploy/docker-compose.prod.yml logs -f handwriting-api
# 回滚到某个 tag
IMAGE_TAG=<旧的12位sha> docker compose -f deploy/docker-compose.prod.yml up -d
```

### 前端

管理后台与 Web 客户端建议部署到腾讯云 CloudBase 静态托管，详见 [deploy/cloudbase.md](../deploy/cloudbase.md)。核心注意点：

- 管理端构建设置 `VITE_API_BASE=https://api.example.com/admin/api/v1`；C 端 Web 只填 origin（如 `https://api.example.com`，代码内部拼接 `/api/assets/manifest`）。
- 自定义域名需 ICP；管理后台与 API 用同一主域名的子域，Cookie `SameSite=Lax` 才能跨子域发送。
- 后端 `ALLOWED_ORIGIN` 必须等于前端 Origin；跨站场景改用 `COOKIE_SAME_SITE=none` + `COOKIE_SECURE=true`。

## 售出库存

- 卡密池“回填售出”按创建时间最早优先，把未售出的有效密钥标记为已售；数量超过可售会整体拒绝。
- “撤销售出”只撤销手工标记且未绑定订单的密钥；订单绑定的售出不可撤销。
- 已售出只影响库存，不改变额度状态；买家仍可正常导出。
- 订单绑定密钥时自动标记售出；退款保留售出记录。

## 2FA

1. 账号菜单 → 安全设置 → 启用 2FA，重新认证后扫码/输入密钥并确认验证码。
2. 启用后登录需要密码 + 6 位验证码。
3. 停用需重新认证并输入当前验证码。
4. 遗失验证器时，由超级管理员在“系统 → 管理员”执行“重置 2FA”。

## 队列与巡检

- 任务流：`render:jobs`，结果流：`render:results`，消费组：`render-workers` / `handwriting-api`。
- Worker 通过预签名 URL 下载资产并上传 PDF（URL 2 小时有效），不内置 S3 SDK。
- 渲染失败由 `handwriting-api` 自动重试 3 次；超过后任务失败并释放密钥预占。
- 巡检每 5 分钟处理超过 45 分钟的排队/渲染任务；每小时清理过期资产。
- 查看积压：
  ```bash
  redis-cli XLEN render:jobs
  redis-cli XINFO GROUPS render:jobs
  redis-cli XPENDING render:jobs render-workers
  ```
- 轻量运维统计（无需 Prometheus）：
  ```bash
  curl -b cookies "http://127.0.0.1:8081/admin/api/v1/stats?product_id=..."
  ```
  返回队列长度、pending、今日成功/失败、Worker 心跳；Worker 每 15 秒写心跳，60 秒过期。

## 密钥与安全

- `KEY_KEK` 是 32 字节 base64；`KEY_HASH_PEPPER`、`ADMIN_SESSION_SECRET`、`CSRF_SECRET` 必须长期保存。
- 密钥明文只在生成结果与卡密导出时出现；导出需要重新认证并写审计。
- 数据库存 HMAC 哈希与 AES-GCM 密文，不存明文。
- 生产必须设置 `COOKIE_SECURE=true` 并启用 HTTPS。
- 建议给 MySQL/Redis/S3（R2）使用独立账号与最小权限；S3/R2 bucket 保持私有。

## 常见问题

| 现象 | 排查 |
|---|---|
| Worker 不消费 | `XLEN render:jobs`、`XINFO GROUPS`；确认 `REDIS_URL` 与消费组 |
| 任务一直 queued | 检查 Worker 日志、预签名 URL 是否可访问、R2/S3 bucket 是否存在 |
| 资产校验失败 | 预签名下载内容与 SHA-256 不一致，检查对象存储对象与上传流程 |
| 管理端字体上传开始即失败 | 字体桶 CORS 未配置或未允许管理端 Origin / `PUT`/`HEAD`/`GET` / `Content-Type`，或未暴露 `ETag`；检查 R2 桶 CORS Policy |
| 预签名请求 403 SignatureDoesNotMatch | 检查 endpoint 是否为 `<account_id>.r2.cloudflarestorage.com`、`REGION=auto`、`FORCE_PATH_STYLE=true`、AccessKey/SecretKey 与令牌权限；确认系统时间准确且 URL host 为 R2 endpoint |
| 字体发布/预览 HEAD 404 | 确认对象已按原 key 迁入 R2 字体桶（`pending/`、`fonts/`），且令牌覆盖对应前缀 |
| 密钥忙碌 | 同名密钥有进行中的任务；等待巡检释放或检查 Worker |
| 导出 403 | reauth token 过期（5 分钟）；重新验证 |
| 卡密 CSV 打不开 | 文件带 UTF-8 BOM，Excel 应可直接打开 |

## 当前实现边界

- 死信流 `render:dead` 尚未接入；失败任务由重试上限 + 巡检处理。
- KEK 版本字段已入库，但运行时只加载当前 KEK；轮换需同时提供旧 KEK 的解密能力（后续补 CLI）。
- 淘宝为卡密池 + CSV 对账；TOP API 适配器未实现。
- docx/PDF 底图转换不在本期范围，渲染输入只接受图片资产。
