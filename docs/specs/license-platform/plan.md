# 手写模拟器 Web 商业化平台 Plan

> 基于已批准的 [spec.md](spec.md)。技术栈：Go 1.23+、MySQL 8、Redis 7、S3 兼容存储、Vue 3 + Naive UI、Rust 渲染 Worker。

## 1. 架构概览

| 组件 | 职责 | 部署 | 扩展方式 |
|---|---|---|---|
| `license-service` | 产品/SKU/调用方、密钥模板与批次、密钥生命周期、额度预占/提交/释放、订单对账、管理员、审计 | Go 单体二进制 | 无状态，可多副本（共享 MySQL/Redis） |
| `handwriting-api` | Web 客户端 API、资产上传、PDF 任务编排、结果消费、S3 签名下载 | Go 单体二进制 | 无状态，可多副本 |
| `render-worker` | 消费渲染队列、通过预签名 URL 下载资产、调用核心生成 300 DPI PDF、预签名上传 S3 | Rust 独立 crate + 预构建镜像 | 多消费者水平扩展 |
| `admin-web` | 管理后台静态站点 | CloudBase 静态托管 | CDN |
| MySQL | 授权库 `license` + 手写业务库 `handwriting` | 现有实例，独立 schema | 主从/备份 |
| Redis | 限流、渲染队列、结果队列、管理员会话 | 现有实例 | 哨兵/集群 |
| S3 | 私有资产与 PDF 产物 | 现有兼容存储 | 生命周期清理 |

```
Browser ──HTTPS──> Caddy ──┬── /admin/*  ──> admin-web (CloudBase)
                           ├── /admin/api ─> license-service (HTTP, admin)
                           └── /api/*     ─> handwriting-api (HTTP, client)
                                                   │
                                                   ├─ gRPC/TLS ─> license-service
                                                   ├─ Redis Streams ─> render-worker
                                                   ├─ MySQL(handwriting)
                                                   └─ S3(private)

admin-web ──HTTP──> license-service Admin API
license-service ──MySQL(license) / Redis(session, rate limit)
render-worker ──Redis(render:jobs/results) / S3 / 临时目录
handwriting-api ──Redis(render:results 消费) / MySQL(handwriting) / S3
```

设计原则：

- 授权服务不依赖手写业务；手写业务下线不影响其他产品接入。
- 授权扣减同步、强一致；渲染异步、至少一次、幂等。
- 密钥只在授权服务内处理；渲染 Worker 与手写业务都不持有密钥明文。
- 业务库与授权库分 schema，禁止跨库 JOIN。

## 2. 数据模型

### 2.1 通用约定

- 主键统一用 `CHAR(26)` ULID，便于跨服务传递与排序；时间列统一 UTC `DATETIME(3)`，展示层转 Asia/Shanghai。
- 金额用整数分；所有状态用 `VARCHAR(24)` + 应用层枚举，避免 MySQL ENUM 迁移成本。
- 软删除只用于产品/管理员；密钥与订单不删除，只改状态。
- `remaining_uses IS NULL` 表示不限次；`expires_at IS NULL` 表示不过期。
- 密钥校验值：`key_hash = HMAC-SHA256(server_pepper, normalized_key)`；`key_ciphertext = AES-256-GCM(KEK, plaintext, AAD=product_id|key_id)`。

### 2.2 授权库 `license`

**products**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| code | VARCHAR(32) UNIQUE | 如 `handwriting` |
| name | VARCHAR(128) | |
| key_prefix | CHAR(4) UNIQUE | 密钥展示前缀，如 `HW` |
| status | VARCHAR(24) | active/disabled |
| created_at / updated_at | DATETIME(3) | |

**skus**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| product_id | CHAR(26) | |
| code / name | VARCHAR | 如 `pdf_10` |
| price_cents | INT | 展示与对账用，不参与支付 |
| currency | CHAR(3) | CNY |
| status | VARCHAR(24) | |
| metadata | JSON | 渠道、备注等 |
| UNIQUE(product_id, code) | | |

**service_clients**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| product_id | CHAR(26) | |
| name | VARCHAR(64) | |
| client_id | CHAR(32) UNIQUE | 调用方标识 |
| secret_hash | BINARY(32) | HMAC-SHA256 |
| status | VARCHAR(24) | active/disabled |
| last_used_at | DATETIME(3) NULL | |

**key_templates**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| product_id | CHAR(26) | |
| name | VARCHAR(64) | |
| quota_kind | VARCHAR(24) | one_time / limited_uses / limited_time / combo |
| validity_days | INT NULL | 限时/组合 |
| max_uses | BIGINT NULL | 限次/组合 |
| daily_export_cap | INT | 每日导出上限 |
| daily_page_cap | INT | 每日页数上限 |
| max_pages_per_job | INT | 默认 100 |
| status | VARCHAR(24) | |

**key_batches**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| product_id / sku_id / template_id | CHAR(26) | |
| quantity | INT | |
| note | VARCHAR(255) | |
| status | VARCHAR(24) | generated/uploaded/partial_sold/sold_out/void |
| created_by | CHAR(26) | admin id |
| created_at | DATETIME(3) | |

**license_keys**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| product_id / batch_id / sku_id | CHAR(26) | |
| key_hash | BINARY(32) UNIQUE | 校验 |
| key_ciphertext | VARBINARY(512) | 授权导出用 |
| key_enc_version | SMALLINT | KEK 版本 |
| key_prefix / key_last4 | CHAR(6) / CHAR(4) | 检索与展示 |
| status | VARCHAR(24) | active/exhausted/expired/revoked |
| expires_at | DATETIME(3) NULL | |
| remaining_uses | BIGINT NULL | NULL=不限 |
| daily_export_cap / daily_page_cap / max_pages_per_job | INT | 快照自模板 |
| active_reservation_id | CHAR(26) NULL | 并发锁，非空表示有进行中任务 |
| revoked_at / revoked_by / revoke_reason | | |
| created_at / updated_at | DATETIME(3) | |

索引：`(product_id, status, expires_at)`、`(batch_id)`、`(key_prefix)`、`(key_last4)`、`(active_reservation_id)`。

**license_daily_usage**

| 字段 | 类型 | 说明 |
|---|---|---|
| key_id | CHAR(26) | |
| usage_date | DATE | Asia/Shanghai 自然日 |
| exports | INT | 预占时 +1，释放时 -1 |
| pages | INT | 预占时 +pages，释放时 -pages |
| PRIMARY KEY(key_id, usage_date) | | 唯一约束保证并发累加正确 |

**export_reservations**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | 即 reservation_id |
| product_id / key_id | CHAR(26) | |
| job_id | CHAR(26) UNIQUE | 手写业务任务 id |
| idempotency_key | VARCHAR(64) | |
| pages | INT | |
| status | VARCHAR(24) | reserved/committed/released |
| expires_at | DATETIME(3) | 预占超时（默认 30 分钟） |
| created_at / committed_at / released_at | DATETIME(3) | |
| release_reason | VARCHAR(64) NULL | |
| UNIQUE(product_id, idempotency_key) | | 幂等 |
| INDEX(key_id, status) | | |

**redemptions**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| product_id / key_id / reservation_id / job_id | CHAR(26) | |
| ip | VARCHAR(45) | 仅存 IP，不存文档内容 |
| user_agent | VARCHAR(512) | 截断 |
| pages | INT | |
| status | VARCHAR(24) | reserved/success/failed |
| error_code | VARCHAR(32) NULL | |
| created_at / updated_at | DATETIME(3) | |
| UNIQUE(job_id) | | |

**orders**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| product_id | CHAR(26) | |
| order_no | VARCHAR(64) | 淘宝订单号 |
| sku_id | CHAR(26) NULL | 未匹配时为空 |
| amount_cents | INT | |
| paid_at | DATETIME(3) NULL | |
| status | VARCHAR(24) | paid/refunded/closed/pending |
| key_id | CHAR(26) NULL | 绑定密钥 |
| buyer_note | VARCHAR(255) | 可能含密钥，导入时脱敏存储 |
| import_id | CHAR(26) NULL | |
| created_at / updated_at | DATETIME(3) | |
| UNIQUE(product_id, order_no) | | 幂等 |

**order_imports**：`id, product_id, filename, total, matched, unmatched, duplicates, status, created_by, created_at`。

**card_pool_exports**：`id, batch_id, count, exported_by, created_at, ip`，用于审计导出行为。

**audit_logs**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| product_id | CHAR(26) NULL | 全局操作为空 |
| actor_type / actor_id | VARCHAR(24) / CHAR(26) | admin/system |
| action | VARCHAR(64) | 如 `key.revoke` |
| target_type / target_id | VARCHAR(32) / CHAR(26) | |
| before_json / after_json | JSON NULL | 脱敏后快照 |
| ip | VARCHAR(45) | |
| created_at | DATETIME(3) | |

索引：`(created_at)`、`(target_type, target_id)`、`(actor_id, created_at)`。

**admin_users**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| username | VARCHAR(64) UNIQUE | |
| password_hash | VARCHAR(255) | Argon2id |
| totp_secret_ciphertext | VARBINARY(255) NULL | AES-GCM |
| role | VARCHAR(24) | super_admin/operator/support/auditor |
| status | VARCHAR(24) | active/disabled |
| failed_attempts / locked_until | | 登录锁定 |
| last_login_at / created_at / updated_at | DATETIME(3) | |

**system_settings**：`scope(global|product), product_id NULL, key, value JSON, updated_by, updated_at`，唯一键 `(scope, product_id, key)`。

**delivery_channels**：`id, product_id, type(manual|taobao_auto_delivery|top_api|third_party), config_json, status, created_at`。v1 只用 `manual`/`taobao_auto_delivery` 配置；适配器接口后续实现。

### 2.3 手写业务库 `handwriting`

**export_jobs**

| 字段 | 类型 | 说明 |
|---|---|---|
| id | CHAR(26) PK | |
| product_id | CHAR(26) | |
| reservation_id | CHAR(26) | 授权预占 |
| key_prefix | CHAR(6) | 仅展示，不存完整密钥 |
| idempotency_key | VARCHAR(64) | |
| status | VARCHAR(24) | queued/rendering/succeeded/failed/canceled/expired |
| pages | INT | |
| input_json | JSON | 资产引用 + 渲染参数（不含密钥） |
| error_code / error_message | VARCHAR(32/255) | |
| pdf_object_key | VARCHAR(512) NULL | |
| pdf_size_bytes | BIGINT NULL | |
| worker_id | VARCHAR(64) NULL | |
| attempts | INT | |
| created_at / queued_at / started_at / finished_at / expires_at | DATETIME(3) | |
| UNIQUE(product_id, idempotency_key) | | 防重复任务 |

**job_events**：`id BIGINT AUTO_INCREMENT, job_id, status, message, created_at`，用于时间线与排障。

**assets**：`id CHAR(26), product_id, kind(font|background), object_key, sha256 BINARY(32), size_bytes, mime, created_at, expires_at`；`INDEX(product_id, sha256)` 做去重。

### 2.4 Redis 键与流

| Key | 类型 | 用途 | TTL |
|---|---|---|---|
| `render:jobs` | Stream | 渲染任务，消费组 `render-workers` | 7 天 |
| `render:results` | Stream | 渲染结果，消费组 `handwriting-api` | 7 天 |
| `render:dead` | Stream | 超过重试上限的死信 | 30 天 |
| `render:job:{id}` | Hash | Worker 幂等与 attempt 计数 | 24 小时 |
| `rl:key:{hash}:{window}` | String | 密钥维度限流 | 窗口 |
| `rl:ip:{ip}:{window}` | String | IP 维度限流 | 窗口 |
| `sess:{sid}` | Hash | 管理员会话（或 DB） | 8 小时 |
| `reauth:{admin_id}` | String | 敏感操作短时二次认证 | 5 分钟 |

### 2.5 S3 布局

私有 bucket `handwriting-private`：

- `assets/{product_id}/{asset_id}/{filename}`：上传字体/背景，生命周期 7 天。
- `pdf/{product_id}/{yyyy}/{mm}/{job_id}.pdf`：PDF 产物，生命周期 1 天，SSE-S3。
- 不存储卡密 CSV；导出为流式响应。

### 2.6 Go 领域类型与接口

```go
type Product struct { ID, Code, Name, KeyPrefix, Status string }
type KeyTemplate struct {
    ID, ProductID, Name, QuotaKind string
    ValidityDays *int
    MaxUses *int64
    DailyExportCap, DailyPageCap, MaxPagesPerJob int
}
type LicenseKey struct {
    ID, ProductID, BatchID, SKUID string
    Status string
    ExpiresAt *time.Time
    RemainingUses *int64
    DailyExportCap, DailyPageCap, MaxPagesPerJob int
    ActiveReservationID *string
}
type Reservation struct {
    ID, ProductID, KeyID, JobID, IdempotencyKey string
    Pages int
    Status string
    ExpiresAt time.Time
}

type LicenseClient interface {
    Validate(ctx context.Context, key string) (*Entitlement, error)
    Reserve(ctx context.Context, req ReserveRequest) (*Reservation, error)
    Commit(ctx context.Context, reservationID string) error
    Release(ctx context.Context, reservationID, reason string) error
}

type JobQueue interface {
    Enqueue(ctx context.Context, job RenderJob) error
    ConsumeResults(ctx context.Context, handler func(RenderResult) error) error
}

type ObjectStore interface {
    PresignPut(ctx context.Context, key string, ttl time.Duration) (string, error)
    PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
    Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
    Delete(ctx context.Context, key string) error
}
```

### 2.7 授权 gRPC 契约

```proto
syntax = "proto3";
package license.v1;
option go_package = "handwriting/web/backend/gen/license/v1;licensev1";

service LicenseService {
  rpc Validate(ValidateRequest) returns (ValidateResponse);
  rpc Reserve(ReserveRequest) returns (ReserveResponse);
  rpc Commit(CommitRequest) returns (CommitResponse);
  rpc Release(ReleaseRequest) returns (ReleaseResponse);
  rpc GetEntitlement(GetEntitlementRequest) returns (GetEntitlementResponse);
}

message ValidateRequest { string key = 1; uint32 pages = 2; }
message ValidateResponse {
  bool valid = 1;
  string reason = 2;
  optional int64 remaining_uses = 3;
  optional int64 expires_at = 4;
}

message ReserveRequest {
  string key = 1;
  string job_id = 2;
  string idempotency_key = 3;
  uint32 pages = 4;
  string client_ip = 5;
  string user_agent = 6;
}
message ReserveResponse {
  string reservation_id = 1;
  optional int64 remaining_uses = 2;
  optional int64 expires_at = 3;
  int64 reservation_expires_at = 4;
}

message CommitRequest { string reservation_id = 1; }
message CommitResponse { bool ok = 1; }

message ReleaseRequest { string reservation_id = 1; string reason = 2; }
message ReleaseResponse { bool ok = 1; }

message GetEntitlementRequest { string key = 1; }
message GetEntitlementResponse {
  string status = 1;
  optional int64 remaining_uses = 2;
  optional int64 expires_at = 3;
  int64 daily_exports_used = 4;
  int64 daily_pages_used = 5;
}
```

- 调用方认证：metadata `authorization: Bearer <client_secret>` + `x-client-id`；TLS 必开，内网可加 IP 白名单。
- 产品由调用方凭据推导，请求中不允许传 product_id，避免越权。
- `Commit`/`Release` 按 `reservation_id` 幂等；重复调用返回 `ok=true`。
- 错误通过 gRPC status + `google.rpc.ErrorInfo.reason` 返回稳定字符串：`INVALID_KEY`、`KEY_EXPIRED`、`KEY_EXHAUSTED`、`KEY_REVOKED`、`DAILY_EXPORT_LIMIT`、`DAILY_PAGE_LIMIT`、`KEY_BUSY`、`PAGE_LIMIT`、`IDEMPOTENCY_CONFLICT`、`INVALID_ARGUMENT`、`INTERNAL`。

### 2.8 管理后台 HTTP API

Base `/admin/api/v1`，Cookie 会话 + CSRF Header；敏感操作要求 `X-Reauth-Token`。

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/auth/login` | 用户名密码；返回会话 |
| POST | `/auth/totp` | 二次验证 |
| POST | `/auth/reauth` | 敏感操作短时令牌（5 分钟） |
| POST | `/auth/logout` | |
| GET | `/auth/me` | 当前管理员与权限 |
| GET | `/dashboard` | 指标卡、趋势、队列健康 |
| GET | `/stats` | 轻量运维统计：队列长度/pending、今日失败、Worker 心跳 |
| CRUD | `/products`、`/products/{id}/skus`、`/products/{id}/clients` | 产品/SKU/调用方 |
| CRUD | `/key-templates` | 模板 |
| POST | `/key-batches` | 生成批次，返回明文一次 |
| GET | `/key-batches`、`/key-batches/{id}` | 批次与库存 |
| POST | `/key-batches/{id}/export` | 重新认证后流式导出 CSV |
| GET | `/keys`、`/keys/{id}` | 检索与详情 |
| POST | `/keys/{id}/revoke`、`/extend`、`/add-uses` | 生命周期操作 |
| POST | `/keys/{id}/bind-order` | 人工绑定订单 |
| GET | `/card-pool` | 卡密库存 |
| POST | `/card-pool/{batchId}/mark-uploaded` | 标记已上传 |
| POST | `/orders/import` | CSV 导入（multipart） |
| GET | `/order-imports/{id}`、`/orders` | 导入结果与订单 |
| POST | `/orders/{id}/bind`、`/refund` | 绑定/退款撤销 |
| GET | `/redemptions` | 核销记录 |
| GET | `/audit` | 审计日志 |
| CRUD | `/admins` | 管理员；禁用/重置 2FA |
| GET/PUT | `/settings` | 系统与产品设置 |
| GET | `/support?q=` | 密钥/订单/任务聚合查询 |

### 2.9 客户端 HTTP API

Base `/api/v1`，匿名；CORS 限定 Web 域名；IP + 密钥双维度限流。

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/assets` | multipart 上传字体/背景，返回 asset_id 与 sha256 |
| POST | `/exports` | `{key, idempotency_key, pages, params, asset_ids}` → 202 `{job_id}` |
| GET | `/exports/{job_id}` | 状态、错误、`download_url`（成功时） |
| POST | `/exports/{job_id}/download-url` | 重新签发 15 分钟下载地址，不扣次 |
| POST | `/keys/validate` | 只读预检，不预占 |
| GET | `/healthz` | 健康检查 |

`/exports` 错误码与 gRPC 对齐；`429` 附带 `retry_after`；参数/页数超限在入队前拒绝。

### 2.10 渲染任务与结果消息

`render:jobs` 消息（JSON）：

```json
{
  "job_id": "01J...",
  "product_id": "01J...",
  "seed": 123456,
  "pages": 10,
  "attempt": 1,
  "assets": [
    {"kind": "font", "object_key": "assets/.../font.ttf", "url": "https://s3.../font.ttf?X-Amz-...", "sha256": "..."},
    {"kind": "background", "object_key": "assets/.../bg.png", "url": "https://s3.../bg.png?X-Amz-...", "sha256": "..."}
  ],
  "params": { "...": "渲染参数，路径字段由 Worker 重写为本地临时文件" },
  "pdf_object_key": "pdf/.../job.pdf",
  "pdf_upload_url": "https://s3.../job.pdf?X-Amz-..."
}
```

`render:results` 消息：

```json
{
  "job_id": "01J...",
  "status": "succeeded",
  "pdf_object_key": "pdf/.../job.pdf",
  "pdf_size_bytes": 1234567,
  "worker_id": "render-7f9c",
  "elapsed_ms": 4200,
  "error_code": null,
  "error_message": null
}
```

## 3. 模块设计

### 3.1 `license-service`

**职责：** 授权域的唯一事实来源；不接触渲染参数、文档内容与 PDF 文件。

| 模块 | 内容 |
|---|---|
| `internal/license/domain` | Product、SKU、KeyTemplate、LicenseKey、Reservation、Order、AdminUser；额度状态机；密钥编解码与校验位 |
| `internal/license/service` | 批次生成、密钥生命周期、预占/提交/释放、订单导入与对账、审计写入 |
| `internal/license/store` | MySQL 仓储；事务边界；`SELECT ... FOR UPDATE` 并发控制 |
| `internal/license/rpc` | gRPC 服务端、调用方认证、错误码映射 |
| `internal/license/admin` | 管理 HTTP API、登录/2FA/会话、RBAC、CSRF、CSV 流式导出 |
| `internal/platform/crypto` | HMAC-SHA256 密钥哈希、AES-256-GCM 加解密、KEK 版本轮换 |
| `internal/platform/mysql` | 连接池、迁移、事务助手 |
| `internal/platform/redis` | 限流、会话；额度计数以 MySQL 为准 |

关键约束：

- 预占、提交、释放都在单个 MySQL 事务内完成；Redis 只做限流与会话，不参与额度判定。
- 所有管理端写操作先鉴权、再事务、再审计；审计写入失败则主操作回滚。
- 明文密钥仅在生成样本与导出流中出现；结构化日志统一脱敏。

### 3.2 `handwriting-api`

**职责：** 面向 Web 客户端的 BFF 与 PDF 任务编排；不实现授权规则。

| 模块 | 内容 |
|---|---|
| `internal/handwriting/api` | `/assets`、`/exports`、`/keys/validate`；参数与页数校验；CORS；IP 限流 |
| `internal/handwriting/job` | 创建任务、幂等检查、调用授权预占、入队；结果消费；提交/释放；状态机 |
| `internal/handwriting/render` | Redis Streams 发布、结果消费组、重试与死信；S3 对象键规划 |
| `internal/handwriting/assets` | 资产上传、类型/大小校验、SHA-256 去重、临时生命周期 |
| `internal/handwriting/reconcile` | 定时扫描：超时预占释放、卡住任务失败、过期 PDF 清理、孤儿资产清理 |

关键约束：

- 任务 `input_json` 只存资产引用与渲染参数，不存密钥。
- 任何入队失败都必须释放预占，避免“扣了次数但没有任务”。
- 结果消费与提交/释放均幂等；重复结果不重复扣减。
- 任务状态只由 `handwriting-api` 写 MySQL；Worker 只发消息。

### 3.3 `render-worker`（Rust，独立 crate + 预构建镜像）

**职责：** 把渲染参数变成 300 DPI PDF；不解析密钥、不访问授权库。

实现位于 `Handwriting-sim-web/render-worker/`，通过 path 依赖核心 crate，不修改核心仓库。v1 为单文件 `main.rs`：

| 逻辑 | 内容 |
|---|---|
| 配置与消费循环 | `XREADGROUP` 消费 `render:jobs`，按 `WORKER_CONCURRENCY` 并发处理 |
| 资产下载 | 通过消息中的预签名 GET URL 下载字体/背景，校验 SHA-256，写入临时目录 |
| 参数重写 | 把 `HandwritingParams` 的 `font_path`/`background_path`/`background_pages` 重写为本地临时路径 |
| 渲染 | 调用 `handwrite-sim` 核心的 `export_pdf_with_warnings` |
| 上传 | 通过消息中的预签名 PUT URL 上传 PDF，不引入 S3 SDK |
| 结果 | 发布 `rendering`/`succeeded`/`failed` 到 `render:results`；`XACK` |

关键约束：

- 依赖只引入 `redis`、`reqwest`、`serde`、`sha2`、`tempfile`、核心库；不引入 tonic/gRPC 或 S3 SDK。
- 预签名 URL 由 `handwriting-api` 在入队与重试时生成，有效期 2 小时，足以覆盖 45 分钟巡检窗口。
- 每个 Worker 默认并发 2 个渲染任务；临时目录用 `tempfile` 自动清理。
- Worker 崩溃留下的 pending 消息由 `handwriting-api` 的巡检在 45 分钟后标记失败并释放预占；更完善的 `XAUTOCLAIM` 可作为后续增强。
- 镜像通过 `deploy/render-worker.Dockerfile` 构建（构建上下文需同时包含核心仓库与 Web 仓库），CI 打版本标签；日常 Go/Vue 开发不触发 Rust 构建。

### 3.4 `admin-web`

| 模块 | 内容 |
|---|---|
| `src/api` | 生成 typescript 客户端的 HTTP 封装；统一错误码与 401/403 处理 |
| `src/layouts` | 侧边栏 + 顶栏 + 内容区；产品切换、环境标识、全局搜索 |
| `src/views` | 总览、密钥、交易、核销、审计、系统、客服 |
| `src/components` | StatusTag、KeyMask、CopyButton、QuotaBar、ImportWizard、JsonDiff、ConfirmDialog、EmptyState |
| `src/stores` | 会话、当前产品、主题、权限 |
| `src/styles` | 设计令牌（颜色/间距/字号/圆角）、深浅色、表格密度 |

约束：前端隐藏无权限操作，但权限一律由服务端强制；不缓存密钥明文。

## 4. 核心流程

### 4.1 预占 / 提交 / 释放（授权服务事务）

**预占 Reserve(key, job_id, idempotency_key, pages)：**

1. 归一化密钥（大写、去分隔符、Crockford 映射）→ HMAC 哈希；按调用方产品查 `license_keys`。
2. 开启事务；`SELECT ... FOR UPDATE` 锁密钥行。
3. 若 `(product_id, idempotency_key)` 已有预占：同 key_hash/job_id 则直接返回；否则返回 `IDEMPOTENCY_CONFLICT`。
4. 校验：状态 active、未撤销、`expires_at` 未过、`remaining_uses` 为空或 >0、`pages <= max_pages_per_job`。
5. 若 `active_reservation_id` 非空 → `KEY_BUSY`。
6. 对 `license_daily_usage` 做 upsert；校验 `exports + 1 <= daily_export_cap` 且 `pages + pages <= daily_page_cap`。
7. `remaining_uses` 非空则减 1；写入 `export_reservations`（reserved，30 分钟超时）、`redemptions`（reserved）、设置 `active_reservation_id`、累加每日用量。
8. 提交事务，返回 reservation_id 与剩余额度。

**提交 Commit(reservation_id)：**

- 锁预占行；已 committed 直接返回成功；已 released 返回 `FAILED_PRECONDITION`（任务晚到的成功不对外提供 PDF，标记失败并告警）。
- 清除 `active_reservation_id`，状态置 committed；每日用量保留，剩余次数保持已减。

**释放 Release(reservation_id, reason)：**

- 锁预占行；已 released 直接返回；已 committed 返回成功（不可回滚）。
- 恢复 `remaining_uses`（非空时 +1）；每日用量回减（不低于 0）；清空 `active_reservation_id`；状态置 released。

### 4.2 导出成功链路

```
Client          handwriting-api          license-service          Redis/Worker              S3
  | POST /exports      |                        |                       |                     |
  |------------------->| 校验参数/页数          |                       |                     |
  |                    |-- Reserve(gRPC) ------>| 事务扣减/预占          |                     |
  |                    |<-- reservation --------|                       |                     |
  |                    | 创建 export_jobs + XADD render:jobs ----------->|                     |
  |<-- 202 job_id -----|                        |                       |                     |
  |                    |                        |          XREADGROUP --> Worker 拉资产 <-----|
  |                    |                        |                       |  渲染 300 DPI PDF    |
  |                    |                        |                       |  上传 PDF ---------->|
  |                    |<-- render:results -----|-----------------------|                     |
  |                    | 更新 job；Commit(gRPC) ->|                       |                     |
  |                    | 写 redemption success   |                       |                     |
  | GET /exports/{id}  |                        |                       |                     |
  |------------------->| 返回状态 + 15 分钟签名 URL ---------------------|-------------------->|
```

- 客户端轮询间隔建议 1s，指数退避；成功后 `download_url` 可直接下载。
- 重新下载只重新签发 URL，不调用授权服务、不扣次。

### 4.3 失败与恢复

| 场景 | 处理 |
|---|---|
| 预占成功但任务落库/入队失败 | 立即 `Release`，返回 5xx；不产生扣次 |
| 渲染失败（参数/资产/核心错误） | Worker 发布 failed；api 更新 job、`Release`、redemption failed |
| Worker 崩溃 | 10 分钟后 `XAUTOCLAIM` 接管；attempt+1；超过 3 次进 `render:dead`，api 释放预占 |
| 任务卡住（queued/rendering 超 45 分钟） | 巡检标记 failed 并 `Release`；告警 |
| 结果重复投递 | job 状态与 Commit/Release 幂等，忽略重复 |
| PDF 生成晚于预占超时（Release 后） | Commit 失败；删除 PDF、job 标记 failed、告警；不对外发放 |
| 客户端不取件 | PDF 生命周期到期删除；已提交的扣次保留 |
| 结果消费服务重启 | 结果留存在 stream；消费组从未 ACK 位置继续 |

### 4.4 批次生成与卡密导出

1. 管理员提交模板、SKU、数量、备注；敏感操作先校验 `X-Reauth-Token`。
2. 服务端生成密钥：`HW-XXXX-XXXX-XXXX-XXXX`；15 位 Crockford Base32 数据 + 1 位校验；大小写不敏感。
3. 每个密钥计算 HMAC 哈希、AES-GCM 密文（AAD=product_id|key_id），批量插入；返回批次摘要与前 20 个样本。
4. 完整明文通过 `GET /key-batches/{id}/export` 流式导出；每次导出重新认证、记录 `card_pool_exports` 与审计；服务端不落盘 CSV。
5. 界面离开后不再展示明文；详情页只显示前缀与后四位。

### 4.5 订单导入与退款

1. 上传 CSV；支持 UTF-8（含 BOM）与 GBK；进入列映射（订单号、SKU、支付时间、金额、状态、密钥、买家备注）。
2. 预览：总数、可匹配、重复、未匹配；重复订单按 `(product_id, order_no)` 幂等。
3. 若备注含密钥，按格式提取后绑定；备注落库前把密钥替换为 `HW-****-****-1234`。
4. 提交后写入/更新订单；未匹配 SKU/密钥进入待处理队列。
5. 退款或关闭订单：已绑定且未使用的密钥自动撤销；已使用的进入人工队列，由运营决定撤销/保留。
6. 所有导入、绑定、退款操作写审计。

### 4.6 定时巡检

| 任务 | 频率 | 动作 |
|---|---|---|
| 预占超时 | 每 5 分钟 | reserved 且过期 → Release；对应 job 标记 failed |
| 卡住任务 | 每 5 分钟 | queued/rendering 超 45 分钟 → failed + Release + 告警 |
| 密钥状态 | 每小时 | 到期置 expired；剩余为 0 置 exhausted |
| 对象清理 | 每天 | 删除过期 PDF/资产；清理孤儿临时对象 |
| 对账补偿 | 每天 | 成功 job 但预占未提交 → 补 Commit；失败 job 未释放 → 补 Release |

## 5. 管理后台信息架构与界面设计

### 5.1 布局

- 左侧 232px 分组导航；顶部 56px：产品切换、环境标识、全局搜索（⌘K）、主题切换、账号菜单。
- 内容区：页头（标题 + 说明 + 主操作）→ 筛选条 → 数据表/卡片 → 分页；详情统一用右侧抽屉。
- 桌面优先（≥1280），1280 以下侧栏折叠为图标；不做移动端编辑。

### 5.2 路由

```
/login
/dashboard
/templates
/batches
/keys
/keys/:id
/card-pool
/orders
/orders/import
/redemptions
/audit
/system/products
/system/clients
/system/admins
/system/settings
/support
```

### 5.3 页面规格

| 页面 | 核心内容 | 主操作 |
|---|---|---|
| 总览 | 今日生成/核销/PDF 成功率/可售库存；7 天趋势；队列健康；最近异常 | 生成密钥、导出卡密 |
| 模板 | 额度形态、有效期、次数、每日上限、单任务页数 | 新建/编辑/停用 |
| 批次 | 批次号、SKU、模板、数量、库存状态、生成人 | 查看、导出、标记已上传 |
| 密钥 | 前缀+后四位、批次、SKU、额度进度、到期、状态 | 生成批次、批量导出、撤销/延期/加次 |
| 密钥详情 | 额度环、绑定订单、任务时间线、核销记录、审计 | 撤销、延期、加次、绑定订单 |
| 卡密池 | 按批次/SKU 的库存条、可售/已上传/已售出 | 导出 CSV、标记上传、回填售出 |
| 订单 | 订单号、SKU、金额、状态、绑定密钥、导入批次 | 绑定、退款撤销 |
| 导入 | 上传 → 列映射 → 预览 → 提交 → 结果 | 下载错误行 |
| 核销记录 | 密钥、任务、IP、UA、页数、状态、错误码 | 查看任务详情 |
| 审计 | 操作人、动作、对象、前后差异、IP、时间 | 查看 JSON diff |
| 系统 | 产品/SKU、调用方凭据、管理员、系统设置 | 轮换凭据、禁用账号 |
| 客服查询 | 单一搜索框：密钥/订单/任务；聚合结果 | 复制密钥片段、跳转详情 |

### 5.4 关键线框

总览：

```
┌──────────────────────────────────────────────────────────────────────────┐
│ ◆ 商业化后台    [手写模拟器 ▾] [生产]    ⌘K 搜索      ☾   管理员 ▾      │
├──────────────┬───────────────────────────────────────────────────────────┤
│ 总览          │ 总览                                [生成密钥] [导出卡密]  │
│ 密钥          │ ┌────────┐ ┌────────┐ ┌────────┐ ┌────────┐             │
│  模板         │ │今日生成 │ │今日核销 │ │PDF成功率│ │可售库存 │             │
│  批次         │ │ 128     │ │ 96     │ │ 98.2%  │ │ 1,240  │             │
│  密钥         │ └────────┘ └────────┘ └────────┘ └────────┘             │
│ 交易          │ ┌──────────────────────────┐ ┌──────────────────────────┐│
│  卡密池       │ │ 近 7 天核销趋势           │ │ 队列健康                 ││
│  订单         │ │  ▁▃▅▆▇▆▅                  │ │ 排队 3 · 渲染 2 · 死信 0 ││
│  导入记录     │ └──────────────────────────┘ └──────────────────────────┘│
│ 核销记录      │ 最近异常                                                    │
│ 审计日志      │ 时间        密钥片段      错误码       操作                 │
│ 系统          │ 12:04       HW-7K2M…9F3A  RENDER_FAIL  重试                 │
└──────────────┴───────────────────────────────────────────────────────────┘
```

密钥列表与详情抽屉：

```
密钥                                         [生成批次] [批量导出] [批量撤销]
[状态▾] [模板▾] [批次▾] [SKU▾] [到期▾]   🔍 前缀/后四位
┌──────────────┬────────┬────────┬────────┬────────────┬────────┬──────┐
│ 密钥          │ 批次    │ SKU    │ 额度    │ 到期        │ 状态    │ 操作 │
├──────────────┼────────┼────────┼────────┼────────────┼────────┼──────┤
│ HW-7K2M…9F3A  │ B-1024 │ pdf_10 │ 7/10   │ 2026-12-09 │ 有效    │ ⋯   │
└──────────────┴────────┴────────┴────────┴────────────┴────────┴──────┘
                                             ┌────────────────────────────┐
                                             │ HW-7K2M…9F3A   [有效]       │
                                             │ 额度 ▓▓▓▓▓▓▓░░░ 7/10        │
                                             │ 每日 3/20 次 · 42/300 页    │
                                             │ 绑定订单 TA202612…          │
                                             │ 时间线：生成→核销→导出成功  │
                                             │ [撤销] [延期] [加次数]      │
                                             └────────────────────────────┘
```

生成批次：

```
① 模板与数量          ② 确认              ③ 结果
模板 [限次 10 次 ▾]   产品 手写模拟器      已生成 1000 个密钥
SKU  [pdf_10 ▾]      数量 1000            样本：HW-7K2M-…-9F3A
数量 [1000]          备注 双十二            [重新认证并导出 CSV]
备注 [双十二]                              ⚠ 明文仅导出时可见，请妥善保管
```

订单导入：

```
上传 CSV → 列映射（订单号/SKU/支付时间/金额/状态/密钥/备注）
        → 预览：匹配 980 · 重复 12 · 未匹配 8
        → 提交 → 结果摘要 + [下载错误行]
```

### 5.5 视觉与交互规范

- 中性灰底 + 单一靛蓝强调色；1px 边框、12px 圆角、极轻阴影；不使用大面积渐变。
- 表格行高 44px，紧凑但不拥挤；密钥/订单号用等宽字体；状态用徽章：绿/蓝/琥珀/红/灰。
- 空状态、加载骨架、错误重试、无权限提示必须完整；危险操作二次确认并说明影响。
- 复制按钮带“已复制”反馈；密钥默认只显示前缀与后四位，导出走重新认证。
- 深浅色跟随系统并可手动切换；键盘可达，焦点环清晰；筛选条件写入 URL，便于分享。

### 5.6 权限矩阵

| 能力 | 超级管理员 | 运营 | 客服 | 审计员 |
|---|---|---|---|---|
| 生成批次 / 导出卡密 | ✓ | ✓ | ✗ | ✗ |
| 撤销 / 延期 / 加次 | ✓ | ✓ | ✗ | ✗ |
| 订单导入 / 绑定 / 退款 | ✓ | ✓ | ✗ | ✗ |
| 查询密钥/订单/任务 | ✓ | ✓ | ✓ | ✓ |
| 查看审计/核销 | ✓ | ✓ | ✓ | ✓ |
| 管理管理员 / 调用方 / 系统设置 | ✓ | ✗ | ✗ | ✗ |

前端按权限隐藏入口，服务端逐请求强制校验。

## 6. 文件组织

```
Handwriting-sim-web/
├── backend/
│   ├── go.mod
│   ├── cmd/
│   │   ├── license-service/main.go
│   │   └── handwriting-api/main.go
│   ├── internal/
│   │   ├── license/{domain,service,store,rpc,admin}
│   │   ├── handwriting/{api,job,render,assets,reconcile}
│   │   └── platform/{config,mysql,redis,s3,crypto,logging,middleware}
│   ├── api/proto/license/v1/license.proto
│   ├── migrations/license/0001_init.sql
│   ├── migrations/handwriting/0001_init.sql
│   └── buf.gen.yaml
├── admin-web/
│   ├── package.json
│   ├── vite.config.ts
│   └── src/{api,components,layouts,router,stores,views,styles}
├── deploy/
│   ├── docker-compose.yml
│   ├── caddy/Caddyfile
│   └── env.example
└── docs/specs/license-platform/{spec,plan,task,checklist}.md
```

Rust Worker 位于 Web 仓库，通过 path 依赖核心，由 CI 构建镜像：

```
Handwriting-sim-web/render-worker/
├── Cargo.toml
├── Cargo.lock
└── src/main.rs
```

镜像构建文件：`deploy/render-worker.Dockerfile`（构建上下文为上级目录，同时包含两个仓库）。

关键环境变量：

| 变量 | 用途 |
|---|---|
| `LICENSE_DB_DSN` / `HANDWRITING_DB_DSN` | 两个 schema |
| `REDIS_ADDR` | 队列、限流、会话 |
| `S3_ENDPOINT` / `S3_BUCKET` / `S3_ACCESS_KEY` / `S3_SECRET_KEY` | 私有存储 |
| `LICENSE_GRPC_ADDR` | 手写业务调用授权 |
| `KEY_HASH_PEPPER` / `KEY_KEK` / `KEY_KEK_VERSION` | 密钥哈希与加密 |
| `ADMIN_SESSION_SECRET` / `CSRF_SECRET` | 管理会话 |
| `RENDER_JOB_STREAM` / `RENDER_RESULT_STREAM` | 队列名 |
| `PDF_TTL_HOURS` / `ASSET_TTL_HOURS` | 生命周期 |

## 7. 技术决策

| 决策点 | 选择 | 理由 |
|---|---|---|
| 授权与手写业务拆分 | 两个 Go 二进制 + 独立 schema | 授权可复用；故障隔离；避免业务耦合 |
| 授权内部协议 | gRPC + Protobuf | 同步强类型；Go 侧成熟；错误码稳定 |
| 渲染队列 | Redis Streams + 消费组 | 复用现有 Redis；支持 pending/claim；低运维 |
| 额度计数 | MySQL 事务 + 每日用量表 | 扣减强一致；避免 Redis/DB 双写不一致 |
| 限流/会话 | Redis | 高频、可过期；与额度判定解耦 |
| 密钥存储 | HMAC 哈希 + AES-GCM 密文 | 哈希校验；密文支持授权导出；KEK 可轮换 |
| 密钥格式 | 产品前缀 + 15 位 Crockford + 校验位 | 可手输、抗手误、80 位左右熵 |
| 管理员会话 | HttpOnly Cookie + CSRF + 可选 TOTP | 可撤销；比 JWT 更适合后台 |
| 任务幂等 | `(product, idempotency_key)` 唯一 + 预占幂等 | 防重复扣次；可安全重试 |
| 渲染 Worker | 独立 crate + 预签名 URL + 预构建镜像 | 不引入 S3 SDK；控制编译时间/体积；Web 仓库日常开发不需要 Rust |
| 管理前端 | Vue 3 + Naive UI + ECharts | 与现有前端技术栈一致；表格/表单成熟 |
| 卡密交付 | CSV 导出 + 列映射导入 | 兼容不同自动发货工具；短期成本最低 |
| 对象存储 | 私有 bucket + 15 分钟签名 URL | PDF 不公开；下载可控 |
| 底图转换 | v1 不做 | Worker 镜像最小；后续独立服务 |

## 8. 测试策略

- **单元测试**：额度状态机（一次性/限次/限时/组合/并发/失败释放）、密钥编解码与校验位、HMAC/AES 轮换、CSV 列映射、RBAC 矩阵、幂等冲突。
- **集成测试**：testcontainers 启动 MySQL/Redis/MinIO；gRPC 预占→提交/释放；两个并发预占同一密钥；每日上限边界；重复结果消费。
- **Worker 测试**：单页/十页 PDF 页数与 DPI；字体/背景临时文件重写；资产缺失失败；超时与重试；与桌面导出的同参数页面尺寸一致性。
- **端到端**：后台生成批次 → 导出 CSV → 客户端提交导出 → 轮询成功 → 下载；退款撤销；客服查询。
- **负载**：100 rps 业务 API、10 个并发渲染、队列积压恢复。
- **安全**：未认证/越权访问矩阵、CSRF、登录限流、密钥不出现在日志、签名 URL 过期。
- **前端**：Playwright 覆盖登录、生成批次、导出 CSV、订单导入、密钥撤销五条主路径。

## 9. 部署与运维

- Docker Compose：`license-service`、`handwriting-api`、`render-worker`、`caddy`；MySQL/Redis/S3 复用现有实例。
- 迁移用 `golang-migrate`，启动前执行；两个 schema 独立版本。
- 健康检查：`/healthz`（存活）、`/readyz`（DB/Redis）；Worker 心跳写入 Redis。
- 可观测：结构化 JSON 日志 + `/healthz` / `/readyz` + 管理端 `/stats`（队列深度、今日失败、Worker 心跳）；不引入 Prometheus，外部 uptime 检查告警。
- 备份：MySQL 每日全量 + binlog；KEK/pepper 独立备份，丢失将导致密文不可恢复。
- 运维手册：队列积压、死信重试、Worker 版本升级、KEK 轮换、密钥误导出处置。


