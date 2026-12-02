# 运行手册

## 组件

| 组件 | 端口 | 说明 |
|---|---|---|
| `license-service` | 8081 / gRPC 9090 | 密钥、额度、订单、管理员、gRPC 授权 |
| `handwriting-api` | 8082 | Web 客户端 API、导出任务、结果消费、巡检 |
| `render-worker` | 无 | 消费 Redis 渲染队列，调用核心生成 PDF |
| `nginx` | 80 | 静态后台 + 反向代理 |
| MySQL | 3306 | `license` 与 `handwriting` 两个 schema |
| Redis | 6379 | 队列、限流、会话 |
| S3 | — | 私有资产与 PDF |

## 本地开发

依赖：Go 1.26+、Node 22 + pnpm 12、Rust 1.97+、Docker（MySQL/Redis）。本地没有 MinIO 时可用 `fake-s3`。

```bash
# 1. 数据库
docker run -d --name hw-mysql -e MYSQL_ROOT_PASSWORD=root -p 13306:3306 mysql:8.0
docker exec hw-mysql mysql -uroot -proot -e "CREATE DATABASE license; CREATE DATABASE handwriting;"

# 2. Redis
docker run -d --name hw-redis -p 6379:6379 redis:7-alpine

# 3. 本地 S3（开发用，数据在内存）
cd backend && go run ./cmd/fake-s3 handwriting-private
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
ADMIN_BOOTSTRAP_USERNAME=root ADMIN_BOOTSTRAP_PASSWORD='change-me-at-least-12-chars' \
go run ./cmd/license-service

# 6. 手写业务（需要先在后台创建产品/调用方，拿到 PRODUCT_ID / CLIENT_ID / SECRET）
cd backend
HANDWRITING_DB_DSN='root:root@tcp(127.0.0.1:3306)/handwriting?parseTime=true' \
REDIS_ADDR=127.0.0.1:6379 LICENSE_GRPC_ADDR=127.0.0.1:9090 \
LICENSE_CLIENT_ID=xxx LICENSE_CLIENT_SECRET=xxx PRODUCT_ID=xxx \
S3_ENDPOINT=127.0.0.1:9000 S3_BUCKET=handwriting-private S3_ACCESS_KEY=minio S3_SECRET_KEY=minio-secret \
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

## 生产部署

1. 准备外部 MySQL、Redis、S3 兼容存储，创建私有 bucket。
2. `cp deploy/env.example deploy/.env`，填写全部必填项；`REDIS_URL` 使用容器可达地址。
3. 构建并启动：
   ```bash
   cd deploy
   docker compose up -d --build
   ```
4. 执行迁移：
   ```bash
   docker compose run --rm license-service /usr/local/bin/migrate all
   ```
5. 首次启动会按 `ADMIN_BOOTSTRAP_*` 创建超级管理员。
6. Nginx 对外提供 80；生产需在上层加 HTTPS 与备案域名。

Worker 镜像构建上下文是上级目录（需要同时包含 `Handwriting-sim-rs` 与 `Handwriting-sim-web`），首次构建会编译 Rust 核心，耗时较长。生产可把镜像推到私有 registry 后固定版本。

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
- 建议给 MySQL/Redis/S3 使用独立账号与最小权限；S3 bucket 保持私有。

## 常见问题

| 现象 | 排查 |
|---|---|
| Worker 不消费 | `XLEN render:jobs`、`XINFO GROUPS`；确认 `REDIS_URL` 与消费组 |
| 任务一直 queued | 检查 Worker 日志、预签名 URL 是否可访问、S3 bucket 是否存在 |
| 资产校验失败 | 预签名下载内容与 SHA-256 不一致，检查 S3 对象与上传流程 |
| 密钥忙碌 | 同名密钥有进行中的任务；等待巡检释放或检查 Worker |
| 导出 403 | reauth token 过期（5 分钟）；重新验证 |
| 卡密 CSV 打不开 | 文件带 UTF-8 BOM，Excel 应可直接打开 |

## 当前实现边界

- 死信流 `render:dead` 尚未接入；失败任务由重试上限 + 巡检处理。
- KEK 版本字段已入库，但运行时只加载当前 KEK；轮换需同时提供旧 KEK 的解密能力（后续补 CLI）。
- 淘宝为卡密池 + CSV 对账；TOP API 适配器未实现。
- docx/PDF 底图转换不在本期范围，渲染输入只接受图片资产。
