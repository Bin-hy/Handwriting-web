# 手写模拟器 Web 商业化平台 Tasks

> 基于已批准的 [spec.md](spec.md) 与 [plan.md](plan.md)。每个任务是一个聚焦改动，带明确验证；完成一个提交一次。

## 执行约定

- Go module：`handwriting/web/backend`；命令默认在 `backend/` 下执行。
- 前端命令默认在 `admin-web/` 下执行；包管理器用 `pnpm`。
- Rust Worker 位于核心仓库 `Handwriting-sim-rs/crates/render-worker/`，本仓库不编译。
- 单元测试不依赖外部服务；集成测试用 testcontainers，设置 `INTEGRATION=1` 才运行。
- 每个阶段结束运行一次 `go test ./...` / `pnpm build` / `pnpm test`。

## 文件清单

| 操作 | 文件/目录 | 职责 |
|---|---|---|
| 新建 | `backend/go.mod` | Go module 与依赖 |
| 新建 | `backend/cmd/license-service/main.go` | 授权服务入口 |
| 新建 | `backend/cmd/handwriting-api/main.go` | 手写业务入口 |
| 新建 | `backend/internal/platform/{config,logging,middleware,mysql,redis,s3,crypto}` | 基础设施 |
| 新建 | `backend/internal/license/{domain,service,store,rpc,admin}` | 授权域 |
| 新建 | `backend/internal/handwriting/{api,job,render,assets,reconcile}` | 手写业务 |
| 新建 | `backend/api/proto/license/v1/license.proto` | gRPC 契约 |
| 新建 | `backend/migrations/license/0001_init.sql` | 授权库表 |
| 新建 | `backend/migrations/handwriting/0001_init.sql` | 业务库表 |
| 新建 | `admin-web/**` | Vue 3 管理后台 |
| 新建 | `deploy/{docker-compose.yml,caddy/Caddyfile,env.example}` | 部署 |
| 新建 | `Handwriting-sim-rs/crates/render-worker/**` | Rust 渲染 Worker（外部仓库） |
| 修改 | `docs/specs/license-platform/checklist.md` | 验收清单（后续生成） |

---

## 阶段 0：仓库与基础设施

### T0.1 初始化 Go module 与目录骨架

**文件：** `backend/go.mod`、`backend/cmd/license-service/main.go`、`backend/cmd/handwriting-api/main.go`
**依赖：** 无
**步骤：**
1. 在 `backend/` 执行 `go mod init handwriting/web/backend`。
2. 创建两个 `main.go`，仅读取 `PORT` 环境变量并启动 `http.Server` 的 `/healthz`。
3. 创建 `internal/{platform,license,handwriting}` 目录骨架与 `doc.go` 占位包。
4. 添加 `Makefile`：`build`、`test`、`lint`、`migrate` 目标。

**验证：** `go build ./...` 通过；分别运行两个二进制，`curl localhost:8080/healthz` 返回 200。

### T0.2 配置加载

**文件：** `backend/internal/platform/config/config.go`、`backend/internal/platform/config/config_test.go`、`deploy/env.example`
**依赖：** T0.1
**步骤：**
1. 定义 `Config`：两个 DSN、Redis、S3、授权 gRPC 地址、哈希 pepper、KEK/版本、会话/CSRF 密钥、队列名、TTL、限额默认值。
2. 从环境变量加载并校验必填项；缺失时返回聚合错误。
3. 提供 `Load()` 与测试用 `DefaultForTest()`。
4. 在 `env.example` 写全变量与中文注释。

**验证：** `go test ./internal/platform/config` 通过；缺少 `LICENSE_DB_DSN` 时启动报出明确错误。

### T0.3 日志、请求 ID 与恢复中间件

**文件：** `backend/internal/platform/logging/logger.go`、`backend/internal/platform/middleware/request.go`
**依赖：** T0.1
**步骤：**
1. 用 `log/slog` 输出 JSON；字段含 `service`、`request_id`、`route`、`status`、`latency_ms`。
2. 中间件生成/透传 `X-Request-ID`，panic 恢复为 500 并记录堆栈。
3. 提供 `RedactKey`，把形如密钥的字符串替换为前缀+`****`。
4. 单元测试覆盖 panic 恢复与脱敏。

**验证：** `go test ./internal/platform/...` 通过；手动请求触发 panic 返回 500 且日志含 request_id。

### T0.4 MySQL / Redis / S3 客户端

**文件：** `backend/internal/platform/{mysql,redis,s3}/client.go`
**依赖：** T0.2
**步骤：**
1. MySQL：`go-sql-driver/mysql`，连接池参数、`PingContext`、`WithTx` 助手。
2. Redis：`go-redis/v9`，`Ping`、限流脚本占位。
3. S3：`minio-go/v7`，兼容 endpoint、PresignPut/Get、Put/Delete。
4. 各写一个连接失败测试（使用无效地址，断言错误信息）。

**验证：** `go test ./internal/platform/mysql ./internal/platform/redis ./internal/platform/s3` 通过（不要求外部服务）。

---

## 阶段 1：授权核心

### T1.1 授权库迁移

**文件：** `backend/migrations/license/0001_init.sql`
**依赖：** T0.1
**步骤：**
1. 按 plan 2.2 创建 `products`、`skus`、`service_clients`、`key_templates`、`key_batches`、`license_keys`、`license_daily_usage`、`export_reservations`、`redemptions`、`orders`、`order_imports`、`card_pool_exports`、`audit_logs`、`admin_users`、`system_settings`、`delivery_channels`。
2. 加唯一键与查询索引（密钥哈希、`(product_id, idempotency_key)`、订单号等）。
3. 全部使用 `utf8mb4`、UTC `DATETIME(3)`。

**验证：** `docker run --rm mysql:8 mysql ... < 0001_init.sql` 或本地 MySQL 执行成功；`SHOW TABLES` 列出 16 张表。

### T1.2 领域类型与密钥编解码

**文件：** `backend/internal/license/domain/{types.go,keycodec.go,keycodec_test.go}`
**依赖：** T1.1
**步骤：**
1. 定义 Product、SKU、KeyTemplate、LicenseKey、Reservation、Order、AdminUser 结构体与状态常量。
2. 实现密钥生成：`HW-XXXX-XXXX-XXXX-XXXX`，Crockford Base32，15 位数据 + 1 位校验。
3. 实现归一化（大写、去分隔符、I/L→1、O→0）与校验位验证。
4. 表驱动测试：合法、手误、非法字符、长度错误。

**验证：** `go test ./internal/license/domain` 通过；生成 10 万个密钥无重复、校验位全部通过。

### T1.3 密钥哈希与加密

**文件：** `backend/internal/platform/crypto/{keycrypto.go,keycrypto_test.go}`
**依赖：** T0.2、T1.2
**步骤：**
1. `HashKey(pepper, normalized) []byte`：HMAC-SHA256。
2. `EncryptKey(KEK, plaintext, aad) (ciphertext, version)` / `DecryptKey`：AES-256-GCM，随机 nonce。
3. 支持 KEK 版本字段；解密失败返回明确错误。
4. 测试：加解密往返、篡改密文失败、AAD 不匹配失败、不同 pepper 哈希不同。

**验证：** `go test ./internal/platform/crypto` 通过。

### T1.4 授权仓储

**文件：** `backend/internal/license/store/{products.go,templates.go,keys.go,batches.go,reservations.go,orders.go,audit.go,store_test.go}`
**依赖：** T1.1、T1.2
**步骤：**
1. 实现产品/SKU/模板/批次的 CRUD 与列表筛选。
2. 实现密钥批量插入、按哈希查询、按前缀/后四位/批次/状态分页。
3. 实现预占/每日用量/订单/审计的基础读写。
4. 集成测试（`INTEGRATION=1`）覆盖唯一键冲突与分页。

**验证：** `INTEGRATION=1 go test ./internal/license/store` 通过；重复密钥插入返回唯一键错误。

### T1.5 额度预占 / 提交 / 释放事务

**文件：** `backend/internal/license/service/quota.go`、`backend/internal/license/service/quota_test.go`
**依赖：** T1.4
**步骤：**
1. 实现 `Reserve`：哈希查密钥 → `FOR UPDATE` → 幂等检查 → 状态/到期/次数/页数校验 → 并发锁 → 每日用量 upsert 与上限校验 → 扣次、写预占/核销、设置 active_reservation。
2. 实现 `Commit`：幂等；released 返回 `FAILED_PRECONDITION`；清 active。
3. 实现 `Release`：恢复次数、回减每日用量（不低于 0）、清 active；已提交不回滚。
4. 所有错误映射到稳定错误码。
5. 单元测试用内存仓储或 sqlmock 覆盖：一次性、限次、限时、组合、并发、重复幂等、失败释放。

**验证：** `go test ./internal/license/service` 通过；并发测试中同一密钥只有一个预占成功。

### T1.6 批次生成与卡密导出服务

**文件：** `backend/internal/license/service/batch.go`、`backend/internal/license/service/batch_test.go`
**依赖：** T1.3、T1.4
**步骤：**
1. 生成 N 个密钥，计算哈希与密文，分块插入，返回样本 20 个。
2. 记录批次与 `card_pool_exports`。
3. 实现流式导出：逐行解密、写 CSV、不落盘；支持按批次筛选。
4. 测试：数量一致、CSV 列头正确、导出计数记录、样本不重复。

**验证：** `go test ./internal/license/service -run Batch` 通过；导出 1000 行 CSV 可被 `encoding/csv` 解析。

---

## 阶段 2：授权管理 API

### T2.1 管理员登录与会话

**文件：** `backend/internal/license/admin/auth.go`、`backend/internal/license/admin/session.go`、`backend/internal/license/admin/auth_test.go`
**依赖：** T1.1、T0.3、T0.4
**步骤：**
1. Argon2id 密码哈希与校验；密码策略最小 12 位。
2. `POST /auth/login`：校验账号、状态、锁定；成功写 Redis 会话，Set-Cookie（HttpOnly、Secure、SameSite=Lax）。
3. `POST /auth/logout`、`GET /auth/me`；会话 8 小时滑动过期。
4. 登录失败计数与 15 分钟锁定；CSRF Token 下发。
5. 测试：正确/错误密码、禁用账号、锁定、Cookie 属性。

**验证：** `go test ./internal/license/admin -run Auth` 通过；curl 登录返回 200 与 Cookie，错误密码返回 401。

### T2.2 TOTP 与敏感操作二次认证

**文件：** `backend/internal/license/admin/totp.go`、`backend/internal/license/admin/reauth.go`
**依赖：** T2.1
**步骤：**
1. 管理员绑定 TOTP：生成 secret、二维码 URI、确认码校验；secret 加密存储。
2. 登录流程支持待验证状态：密码通过后要求 TOTP。
3. `POST /auth/reauth`：重新输入密码 + TOTP，签发 5 分钟 `X-Reauth-Token`。
4. 中间件校验敏感接口的 reauth token。
5. 测试：绑定、验证、过期、错误码。

**验证：** `go test ./internal/license/admin -run TOTP` 通过；无 reauth token 调用导出返回 403。

### T2.3 RBAC 中间件

**文件：** `backend/internal/license/admin/rbac.go`、`backend/internal/license/admin/rbac_test.go`
**依赖：** T2.1
**步骤：**
1. 定义权限点：`key.generate`、`key.export`、`key.revoke`、`order.manage`、`admin.manage`、`audit.read`、`support.read`。
2. 角色到权限点映射：super_admin 全量；operator 除 admin.manage；support 仅 read；auditor 仅 audit/redemption。
3. 中间件按路由要求校验；未登录 401，无权限 403。
4. 表驱动测试覆盖 4 角色 × 7 权限。

**验证：** `go test ./internal/license/admin -run RBAC` 通过；客服调用撤销接口返回 403。

### T2.4 产品、SKU、调用方接口

**文件：** `backend/internal/license/admin/products.go`、`backend/internal/license/admin/clients.go`
**依赖：** T2.3、T1.4
**步骤：**
1. 产品 CRUD；禁用产品阻止新密钥生成与授权调用。
2. SKU CRUD（含价格展示、状态）。
3. 调用方创建：生成 client_id + secret，secret 只显示一次；支持禁用与轮换。
4. 所有写操作写审计。
5. 测试：CRUD、唯一键、轮换后旧 secret 失效。

**验证：** `go test ./internal/license/admin -run Product` 通过；轮换后旧凭据调用 gRPC 返回未认证（后续阶段复验）。

### T2.5 密钥模板接口

**文件：** `backend/internal/license/admin/templates.go`
**依赖：** T2.3、T1.4
**步骤：**
1. 模板 CRUD；校验额度形态与字段组合（一次性/限次/限时/组合）。
2. 校验每日上限、单任务页数 > 0。
3. 停用模板不影响已生成密钥。
4. 审计与测试。

**验证：** `go test ./internal/license/admin -run Template` 通过；非法组合返回 400。

### T2.6 批次生成与卡密导出接口

**文件：** `backend/internal/license/admin/batches.go`、`backend/internal/license/admin/export.go`
**依赖：** T2.2、T2.3、T1.6
**步骤：**
1. `POST /key-batches`：要求 reauth；调用批次服务；返回 batch_id、样本、数量。
2. `GET /key-batches`、`GET /key-batches/{id}`：批次与库存统计。
3. `POST /key-batches/{id}/export`：要求 reauth；流式 CSV，列：密钥、SKU、批次、模板、生成时间。
4. 记录 `card_pool_exports` 与审计；响应头 `Content-Disposition`。
5. 测试：生成 100 个、导出行数一致、无 reauth 403、审计存在。

**验证：** `go test ./internal/license/admin -run Batch` 通过；curl 导出得到 `text/csv` 且首行表头正确。

### T2.7 密钥列表、详情与生命周期操作

**文件：** `backend/internal/license/admin/keys.go`
**依赖：** T2.3、T1.4、T1.5
**步骤：**
1. `GET /keys`：状态/模板/批次/SKU/到期/前缀/后四位筛选，分页。
2. `GET /keys/{id}`：额度、订单绑定、任务摘要、核销与审计时间线。
3. `POST /keys/{id}/revoke|extend|add-uses`：事务更新、写审计；撤销立即生效。
4. 列表与详情只返回前缀+后四位，不返回密文。
5. 测试：筛选、撤销后状态、延期/加次数值、审计。

**验证：** `go test ./internal/license/admin -run Key` 通过；撤销后密钥详情状态为 revoked。

### T2.8 订单导入、绑定与退款

**文件：** `backend/internal/license/admin/orders.go`、`backend/internal/license/admin/csvimport.go`、`backend/internal/license/admin/csvimport_test.go`
**依赖：** T2.3、T1.4
**步骤：**
1. CSV 解析：UTF-8/BOM、GBK；列映射；日期与金额规范化。
2. 预览接口：统计总数、匹配、重复、未匹配；不写库。
3. 提交：按 `(product_id, order_no)` upsert；匹配 SKU 与密钥；备注脱敏密钥。
4. 退款：未使用密钥自动撤销；已使用进人工队列。
5. 测试：重复订单幂等、GBK 文件、备注密钥提取与脱敏、退款分支。

**验证：** `go test ./internal/license/admin -run Order` 通过；同一 CSV 导入两次订单数不增。

### T2.9 卡密池接口

**文件：** `backend/internal/license/admin/cardpool.go`
**依赖：** T2.6、T1.4
**步骤：**
1. `GET /card-pool`：按批次/SKU 聚合可售、已导出、已上传、已售出、已撤销。
2. `POST /card-pool/{batchId}/mark-uploaded`：更新批次状态与审计。
3. 回填售出数量时校验不超过批次数量。
4. 测试：聚合数值、状态流转、越界拒绝。

**验证：** `go test ./internal/license/admin -run CardPool` 通过。

### T2.10 总览、核销、审计、客服查询

**文件：** `backend/internal/license/admin/dashboard.go`、`backend/internal/license/admin/audit.go`、`backend/internal/license/admin/support.go`
**依赖：** T2.7、T1.4
**步骤：**
1. 总览：今日生成/核销/成功率/可售库存、7 天趋势、最近失败。
2. 核销列表：按密钥/IP/任务/时间筛选。
3. 审计列表：按操作人/动作/对象/时间筛选；详情返回脱敏 JSON diff。
4. 客服查询：输入密钥片段/订单号/任务号，聚合返回密钥、订单、核销。
5. 测试：聚合查询、筛选、空结果。

**验证：** `go test ./internal/license/admin -run 'Dashboard|Audit|Support'` 通过。

### T2.11 管理员与系统设置接口

**文件：** `backend/internal/license/admin/admins.go`、`backend/internal/license/admin/settings.go`
**依赖：** T2.2、T2.3
**步骤：**
1. 管理员 CRUD、禁用、重置密码、重置 2FA；禁止删除最后一个超级管理员。
2. 系统设置读写：每日上限、页数、PDF 保留、水印、默认模板；产品级覆盖全局。
3. 所有写操作审计。
4. 测试：权限、最后一个超管保护、设置优先级。

**验证：** `go test ./internal/license/admin -run 'Admin|Setting'` 通过。

### T2.12 管理 API 路由与集成测试

**文件：** `backend/internal/license/admin/router.go`、`backend/internal/license/admin/admin_integration_test.go`
**依赖：** T2.1–T2.11
**步骤：**
1. 用 chi 注册全部路由，挂载日志、恢复、CORS、CSRF、会话、RBAC 中间件。
2. 统一错误响应 `{code, message, request_id}`。
3. 集成测试：登录 → 生成批次 → 导出 → 撤销 → 审计；四角色权限矩阵。
4. 验证 Cookie/CSRF/reauth 三条安全链路。

**验证：** `INTEGRATION=1 go test ./internal/license/admin/...` 通过；未带 CSRF 的写请求返回 403。

---

## 阶段 3：授权 gRPC 服务

### T3.1 Proto 定义与代码生成

**文件：** `backend/api/proto/license/v1/license.proto`、`backend/buf.gen.yaml`、`backend/gen/license/v1/*`
**依赖：** T1.2
**步骤：**
1. 按 plan 2.7 写 proto，包含 5 个 RPC 与消息。
2. 配置 buf 生成 Go + gRPC 代码到 `gen/license/v1`。
3. 加 `make proto` 目标。
4. 生成后 `go build ./...`。

**验证：** `make proto` 成功；`go build ./...` 通过；生成文件含 `LicenseServiceClient/Server`。

### T3.2 gRPC 服务端认证与错误映射

**文件：** `backend/internal/license/rpc/server.go`、`backend/internal/license/rpc/auth.go`、`backend/internal/license/rpc/errors.go`
**依赖：** T3.1、T2.4
**步骤：**
1. 一元拦截器校验 `authorization: Bearer <secret>` 与 `x-client-id`，解析产品与调用方。
2. 未认证返回 `Unauthenticated`；禁用产品/调用方拒绝。
3. 领域错误映射到 gRPC status + `ErrorInfo.reason` 稳定字符串。
4. 记录调用日志（脱敏密钥）。

**验证：** `go test ./internal/license/rpc -run Auth` 通过；错误密钥返回 Unauthenticated。

### T3.3 Validate 与 GetEntitlement

**文件：** `backend/internal/license/rpc/validate.go`
**依赖：** T3.2、T1.5
**步骤：**
1. `Validate`：只读校验密钥、到期、剩余次数、页数；不预占。
2. `GetEntitlement`：返回状态、剩余次数、到期、今日用量。
3. 错误码覆盖无效/过期/用尽/撤销/页数超限。
4. 测试：各状态返回值。

**验证：** `go test ./internal/license/rpc -run 'Validate|Entitlement'` 通过。

### T3.4 Reserve / Commit / Release

**文件：** `backend/internal/license/rpc/reserve.go`
**依赖：** T3.3、T1.5
**步骤：**
1. `Reserve` 调用额度服务；透传 job_id、幂等键、页数、IP、UA。
2. `Commit`/`Release` 按 reservation_id 幂等；未知 id 返回 NotFound。
3. 校验调用方产品与 reservation 产品一致，防越权。
4. 测试：成功、忙碌、上限、重复幂等、跨产品拒绝。

**验证：** `go test ./internal/license/rpc -run 'Reserve|Commit|Release'` 通过。

### T3.5 gRPC 客户端与集成测试

**文件：** `backend/internal/license/rpc/client.go`、`backend/internal/license/rpc/rpc_integration_test.go`
**依赖：** T3.4
**步骤：**
1. 实现 `LicenseClient` 接口的 gRPC 客户端，带超时、重试（仅幂等方法）、连接复用。
2. 测试服务器用 bufconn 或 testcontainers MySQL/Redis。
3. 集成测试：预占 → 提交；预占 → 释放后可再次预占；并发预占。
4. 验证客户端错误码映射。

**验证：** `INTEGRATION=1 go test ./internal/license/rpc/...` 通过。

---

## 阶段 4：手写业务 API

### T4.1 业务库迁移

**文件：** `backend/migrations/handwriting/0001_init.sql`
**依赖：** T0.1
**步骤：**
1. 创建 `export_jobs`、`job_events`、`assets`，字段与索引按 plan 2.3。
2. 加 `(product_id, idempotency_key)`、`(status, created_at)`、`(sha256)` 索引。
3. 所有时间列 UTC `DATETIME(3)`。

**验证：** 本地 MySQL 执行成功；`SHOW TABLES` 列出 3 张表。

### T4.2 资产上传与 S3 存储

**文件：** `backend/internal/handwriting/assets/service.go`、`backend/internal/handwriting/api/assets.go`
**依赖：** T0.4、T4.1
**步骤：**
1. `POST /api/v1/assets`：multipart，限制字体 ≤30MB、背景 ≤30MB，MIME 白名单（ttf/otf、png/jpeg/webp）。
2. 计算 SHA-256；同产品同哈希复用已有对象。
3. 上传到 `assets/{product_id}/{asset_id}/{filename}`；写 `assets` 表。
4. 返回 `asset_id`、`sha256`、`kind`；清理失败残留。
5. 测试：类型/大小拒绝、去重、返回字段。

**验证：** `go test ./internal/handwriting/assets ./internal/handwriting/api -run Asset` 通过；上传 31MB 返回 413。

### T4.3 导出任务创建

**文件：** `backend/internal/handwriting/api/exports.go`、`backend/internal/handwriting/job/create.go`
**依赖：** T4.2、T3.5、T0.4
**步骤：**
1. 校验请求：密钥非空、页数 1–100、资产属于当前产品、参数非空。
2. 按 `(product_id, idempotency_key)` 查已有任务，存在则直接返回。
3. 调用授权 `Reserve`；失败映射为 400/409/429 与稳定错误码。
4. 创建 `export_jobs`（queued）与 `job_events`；发布 `render:jobs`。
5. 入队失败：任务置 failed、调用 `Release`、返回 5xx。
6. 成功返回 202 `{job_id, status}`。

**验证：** `go test ./internal/handwriting/job -run Create` 通过；同一幂等键两次请求只生成一个任务、只预占一次。

### T4.4 任务状态、下载地址与密钥预检

**文件：** `backend/internal/handwriting/api/jobs.go`
**依赖：** T4.3
**步骤：**
1. `GET /exports/{job_id}`：返回状态、页数、错误码/消息；成功时附 15 分钟签名 URL。
2. `POST /exports/{job_id}/download-url`：重新签发，不调用授权、不扣次。
3. `POST /keys/validate`：调用授权 `Validate`，只读，返回可读状态。
4. ULID 作为不可枚举能力；日志不记录完整 URL。
5. 测试：成功/失败/过期状态、重复签发不扣次。

**验证：** `go test ./internal/handwriting/api -run Job` 通过；成功后连续两次取下载地址均 200。

### T4.5 渲染结果消费与授权提交

**文件：** `backend/internal/handwriting/job/result.go`
**依赖：** T4.3、T3.5
**步骤：**
1. 消费组 `handwriting-api` 读取 `render:results`；按 job_id 幂等更新。
2. `rendering` 更新开始时间；`succeeded` 写 PDF 键与大小，调用 `Commit`，写 redemption success。
3. `failed` 写错误、调用 `Release`、redemption failed；attempt 未满则重新入队。
4. Commit 返回 `FAILED_PRECONDITION`（晚到成功）：删除 PDF、任务失败、告警。
5. DB 事务成功后再 `XACK`；重复消息不重复提交。

**验证：** `go test ./internal/handwriting/job -run Result` 通过；重复成功消息只 Commit 一次。

### T4.6 巡检与补偿

**文件：** `backend/internal/handwriting/reconcile/reconcile.go`
**依赖：** T4.5
**步骤：**
1. 每 5 分钟：超时预占释放；queued/rendering 超 45 分钟置 failed 并 Release。
2. 每小时：清理过期 PDF/资产记录；孤儿对象清理。
3. 每天：成功但未提交、失败未释放的补偿扫描。
4. 指标与告警：积压数、补偿数。
5. 测试：构造超时任务，断言释放与状态。

**验证：** `go test ./internal/handwriting/reconcile` 通过；超时任务从 queued 变 failed 且 Release 被调用。

### T4.7 限流、CORS 与健康检查

**文件：** `backend/internal/handwriting/api/middleware.go`
**依赖：** T4.3
**步骤：**
1. CORS 限定生产域名；允许 `POST, GET, OPTIONS` 与必要 Header。
2. IP 维度滑动窗口限流；导出接口更严格；`429` 带 `Retry-After`。
3. `/healthz` 存活、`/readyz` 检查 MySQL/Redis/授权连接。
4. 请求体大小上限与超时。
5. 测试：限流触发、CORS 预检、ready 失败。

**验证：** `go test ./internal/handwriting/api -run Middleware` 通过；第 N+1 次请求返回 429。

### T4.8 手写业务集成测试

**文件：** `backend/internal/handwriting/api/handwriting_integration_test.go`
**依赖：** T4.1–T4.7、T3.5
**步骤：**
1. testcontainers 启动 MySQL/Redis/MinIO + bufconn 授权服务。
2. 覆盖：上传资产 → 导出成功 → 下载；渲染失败释放；幂等重复；页数超限；授权不可用。
3. 断言密钥只扣一次、每日用量正确、任务时间线完整。

**验证：** `INTEGRATION=1 go test ./internal/handwriting/...` 通过。

---

## 阶段 5：Rust 渲染 Worker

### T5.1 Crate 骨架与配置

**文件：** `Handwriting-sim-rs/crates/render-worker/Cargo.toml`、`src/main.rs`、`src/config.rs`
**依赖：** 核心库现有 `export_pdf_with_warnings`
**步骤：**
1. 新建 bin crate，路径依赖 `../core`。
2. 读取 `REDIS_URL`、`S3_*`、`RENDER_JOB_STREAM`、`RENDER_RESULT_STREAM`、`WORKER_CONCURRENCY`。
3. 初始化 JSON 日志、信号处理、启动/退出日志。
4. 不引入 tonic/AWS 全量 SDK；S3 用轻量客户端。

**验证：** `cargo build -p render-worker` 通过；缺少必填环境变量时启动报错。

### T5.2 队列消费与重试

**文件：** `render-worker/src/queue.rs`
**依赖：** T5.1
**步骤：**
1. `XREADGROUP` 消费 `render:jobs`，消费组 `render-workers`。
2. 启动时 `XAUTOCLAIM` 接管超过 10 分钟的 pending。
3. 消息含 `attempt`；超过 3 次写 `render:dead` 并 ACK。
4. 处理成功/失败均 ACK；panic 不 ACK 以便重投。
5. 心跳写 Redis，供健康检查。

**验证：** 单元测试模拟消息解析与 attempt 递增；手动投递消息可被消费并 ACK。

### T5.3 资产下载、校验与路径重写

**文件：** `render-worker/src/assets.rs`、`src/rewrite.rs`
**依赖：** T5.1
**步骤：**
1. 按消息资产列表从 S3 下载到 `/tmp/render/{job_id}`。
2. 校验 SHA-256；不匹配立即失败并清理。
3. 把 `HandwritingParams` 的字体/背景路径重写为本地路径；多页背景按顺序。
4. RAII Guard 确保任务结束删除临时目录。
5. 单元测试：重写单页/多页、SHA 不匹配、清理。

**验证：** `cargo test -p render-worker rewrite` 通过；临时目录在成功/失败后均不存在。

### T5.4 渲染、上传与结果发布

**文件：** `render-worker/src/render.rs`、`src/s3.rs`、`src/result.rs`
**依赖：** T5.3
**步骤：**
1. 调用 `export_pdf_with_warnings` 生成临时 PDF；记录耗时。
2. 上传到消息指定 `pdf_object_key`，Content-Type `application/pdf`。
3. 发布 `rendering` 与 `succeeded`/`failed` 结果到 `render:results`。
4. 失败分类：资产错误、参数错误、渲染错误、上传错误。
5. 日志只含 job_id、页数、耗时，不含文档内容。

**验证：** 本地 MinIO + Redis 跑一页样例，S3 出现 PDF、结果流收到 succeeded。

### T5.5 镜像与 CI

**文件：** `render-worker/Dockerfile`、核心仓库 CI workflow
**依赖：** T5.4
**步骤：**
1. 多阶段构建：Rust 构建 → 运行镜像仅含二进制与 CA 证书。
2. 镜像标签与核心版本一致；推送私有 registry。
3. 健康检查与只读根文件系统；临时目录挂载。
4. CI 在核心标签发布时构建，Web 仓库只引用镜像。

**验证：** `docker build` 成功；`docker run` 能连 Redis/S3 并处理一条消息。

### T5.6 Worker 回归测试

**文件：** `render-worker/tests/render_smoke.rs`
**依赖：** T5.4
**步骤：**
1. 固定参数/seed 渲染单页与十页，断言页数、PDF 尺寸（A4 @300 DPI）。
2. 背景缺失、字体损坏返回失败且不 panic。
3. 记录单页/十页耗时作为基线。
4. 与桌面导出同参数页面尺寸对比。

**验证：** `cargo test -p render-worker --test render_smoke` 通过；单页 ≤5s、十页 ≤20s（参考机）。

---

## 阶段 6：管理后台

### T6.1 前端骨架与设计令牌

**文件：** `admin-web/{package.json,vite.config.ts,tsconfig.json,index.html}`、`src/{main.ts,App.vue,styles/tokens.css,styles/global.css}`
**依赖：** T2.12（接口已稳定）
**步骤：**
1. Vite + Vue 3 + TypeScript + Naive UI + Pinia + Vue Router + ECharts + dayjs。
2. 定义颜色、间距、字号、圆角、阴影令牌；深浅色变量。
3. 全局重置、字体、表格密度、状态色。
4. 配置开发代理到 `license-service`。

**验证：** `pnpm install && pnpm build` 通过；空页面可启动。

### T6.2 API 客户端、会话与错误处理

**文件：** `admin-web/src/api/{http.ts,types.ts,auth.ts}`、`src/stores/session.ts`
**依赖：** T6.1、T2.1
**步骤：**
1. fetch 封装：携带 Cookie、CSRF Header、`X-Reauth-Token`；401 跳登录，403 提示。
2. 统一错误码到中文提示；`request_id` 可复制。
3. 会话 store：当前管理员、角色、权限点；路由守卫。
4. 登录页：用户名/密码 → 可选 TOTP → 进入后台。

**验证：** `pnpm build` 通过；错误密码显示后端消息，登录后刷新保持会话。

### T6.3 布局、导航与全局搜索

**文件：** `admin-web/src/layouts/{AdminLayout.vue,Sidebar.vue,Topbar.vue}`、`src/router/index.ts`
**依赖：** T6.2
**步骤：**
1. 232px 侧栏分组导航；56px 顶栏含产品切换、环境标识、⌘K 搜索、主题、账号。
2. 路由按 plan 5.2 注册；页面标题与面包屑。
3. 全局搜索弹层：密钥/订单/任务，跳转客服详情。
4. 1280 以下侧栏折叠为图标。

**验证：** `pnpm build` 通过；所有路由可访问，未登录重定向登录。

### T6.4 总览页

**文件：** `admin-web/src/views/DashboardView.vue`、`src/components/KpiCard.vue`、`src/components/QueueHealth.vue`
**依赖：** T6.3、T2.10
**步骤：**
1. 四张 KPI 卡：今日生成、核销、PDF 成功率、可售库存。
2. 7 天趋势图（ECharts）与队列健康卡。
3. 最近异常表；点击跳转核销详情。
4. 加载骨架、空状态、错误重试。

**验证：** 页面数据与后端聚合一致；断网显示错误与重试。

### T6.5 模板管理

**文件：** `admin-web/src/views/TemplatesView.vue`、`src/components/TemplateForm.vue`
**依赖：** T6.3、T2.5
**步骤：**
1. 列表：名称、额度形态、有效期、次数、每日上限、状态。
2. 新建/编辑表单：按形态动态显示字段；前端校验与后端错误回显。
3. 停用确认；无权限隐藏操作。
4. 表单提交成功刷新列表。

**验证：** 创建限次模板并出现在列表；非法组合显示字段错误。

### T6.6 批次与生成向导

**文件：** `admin-web/src/views/BatchesView.vue`、`src/views/GenerateBatchView.vue`、`src/components/ReauthDialog.vue`
**依赖：** T6.5、T2.6
**步骤：**
1. 批次列表：批次号、SKU、模板、数量、库存状态、生成人、时间。
2. 三步向导：模板/SKU/数量/备注 → 确认 → 结果（样本 20 个 + 下载）。
3. 生成前弹出重新认证；成功后不可返回上一步重复提交。
4. 导出 CSV：重新认证后触发浏览器下载；提示明文保管。

**验证：** 生成 100 个批次，样本与数量正确；取消 reauth 不生成。

### T6.7 密钥列表与详情

**文件：** `admin-web/src/views/KeysView.vue`、`src/components/KeyDetailDrawer.vue`、`src/components/QuotaBar.vue`
**依赖：** T6.3、T2.7
**步骤：**
1. 筛选：状态、模板、批次、SKU、到期、前缀/后四位；筛选写入 URL。
2. 表格列：密钥片段、批次、SKU、额度进度、到期、状态、操作。
3. 详情抽屉：额度环、每日用量、绑定订单、任务时间线、审计；撤销/延期/加次。
4. 危险操作二次确认；成功后刷新。

**验证：** 筛选可分享；撤销后状态变红且操作按钮禁用。

### T6.8 卡密池

**文件：** `admin-web/src/views/CardPoolView.vue`
**依赖：** T6.6、T2.9
**步骤：**
1. 按批次/SKU 展示库存条：可售、已导出、已上传、已售出、已撤销。
2. 导出 CSV（reauth）；标记已上传；回填售出数量。
3. 低于阈值高亮；空状态引导生成批次。

**验证：** 标记上传后状态与计数变化；回填超过数量被拒绝。

### T6.9 订单与导入向导

**文件：** `admin-web/src/views/OrdersView.vue`、`src/views/OrderImportView.vue`、`src/components/ImportWizard.vue`
**依赖：** T6.3、T2.8
**步骤：**
1. 订单列表：订单号、SKU、金额、状态、绑定密钥、导入批次。
2. 导入向导：上传 → 列映射 → 预览（匹配/重复/未匹配）→ 提交 → 结果与错误行下载。
3. 订单详情：绑定密钥、退款撤销、进入人工队列。
4. 重复导入提示幂等结果。

**验证：** 导入 100 行样例，预览计数正确；重复导入订单数不增。

### T6.10 核销、审计与客服查询

**文件：** `admin-web/src/views/RedemptionsView.vue`、`src/views/AuditView.vue`、`src/views/SupportView.vue`
**依赖：** T6.3、T2.10
**步骤：**
1. 核销表：密钥片段、任务、IP、UA、页数、状态、错误码；详情跳任务。
2. 审计表：操作人、动作、对象、时间；抽屉展示脱敏 JSON diff。
3. 客服查询：单一搜索框，聚合密钥/订单/核销；复制前缀。
4. 审计员只读；操作按钮按权限隐藏。

**验证：** 审计详情可读；客服查询空结果显示引导。

### T6.11 系统管理

**文件：** `admin-web/src/views/system/{ProductsView.vue,ClientsView.vue,AdminsView.vue,SettingsView.vue}`
**依赖：** T6.3、T2.4、T2.11
**步骤：**
1. 产品/SKU 列表与编辑；调用方创建、轮换、禁用（secret 只显示一次）。
2. 管理员列表、角色、2FA 状态、禁用、重置。
3. 系统设置：每日上限、页数、PDF 保留、水印、默认模板；产品级覆盖。
4. 所有危险操作二次确认与审计提示。

**验证：** 创建调用方后 secret 只出现一次；设置保存后回显正确。

### T6.12 Playwright 主路径

**文件：** `admin-web/e2e/{auth.spec.ts,batch.spec.ts,order.spec.ts,key.spec.ts}`、`playwright.config.ts`
**依赖：** T6.4–T6.11
**步骤：**
1. 登录 → 总览。
2. 生成批次 → 导出 CSV。
3. 密钥列表 → 撤销。
4. 订单导入 → 预览 → 提交。
5. 无权限角色看不到操作入口。

**验证：** `pnpm e2e` 通过；失败截图与 trace 可查。

---

## 阶段 7：部署与端到端

### T7.1 Docker Compose 与 Caddy

**文件：** `deploy/docker-compose.yml`、`deploy/caddy/Caddyfile`、`deploy/env.example`
**依赖：** T2.12、T4.8、T5.5、T6.12
**步骤：**
1. 定义 `license-service`、`handwriting-api`、`render-worker`、`caddy` 四个服务；MySQL/Redis/S3 用外部地址。
2. Caddy：`/admin/api` 与 `/api` 反代、上传大小、超时；TLS 由宿主机 Caddy 终止。
3. 环境变量模板；健康检查与重启策略。
4. Worker 镜像按版本固定，不本地构建。

**验证：** `docker compose config` 通过；本机 `docker compose up` 后健康检查全绿。

### T7.2 迁移与启动流程

**文件：** `backend/cmd/migrate/main.go`、`deploy/entrypoint.sh`
**依赖：** T7.1
**步骤：**
1. 用 `golang-migrate` 分别迁移 license/handwriting schema。
2. 迁移幂等；失败退出非零；支持 `up`/`version`。
3. 启动前检查 schema 版本，不匹配拒绝启动。
4. 文档写入部署说明。

**验证：** 空库执行迁移成功；重复执行无副作用。

### T7.3 轻量健康检查与运维统计

**文件：** `backend/internal/license/admin/handlers_stats.go`、各服务 `/readyz`
**依赖：** T7.1
**步骤：**
1. 增加 `/admin/api/v1/stats`：返回渲染队列长度、结果流长度、`render-workers` pending、今日成功/失败核销。
2. Worker 每 15 秒写 `worker:heartbeat:{name}`（TTL 60 秒）；`/stats` 聚合心跳与存活时长。
3. `/healthz` 与 `/readyz` 分离；ready 检查 MySQL/Redis/S3。
4. 不引入 Prometheus；告警用外部 uptime 检查或 cron 调用 `/readyz` 与 `/stats`。

**验证：** `curl /stats` 返回队列、今日失败与 Worker 心跳；停 Redis 后 `/readyz` 返回 503。

### T7.4 端到端验收脚本

**文件：** `scripts/e2e.sh`、`scripts/fixtures/{sample.png,sample.ttf,sample-orders.csv}`
**依赖：** T7.1–T7.3
**步骤：**
1. 管理员登录 → 生成 1 个一次性密钥 → 导出 CSV。
2. 上传背景/字体 → 提交导出 → 轮询成功 → 下载 PDF。
3. 验证 PDF 页数/DPI；再次使用同一密钥被拒绝。
4. 导入订单并退款，验证密钥撤销。
5. 输出每一步的 HTTP 状态与断言。

**验证：** `bash scripts/e2e.sh` 全绿；失败时打印 request_id 与响应体。

### T7.5 运维手册与版本固定

**文件：** `docs/runbook.md`、`docs/specs/license-platform/checklist.md`
**依赖：** T7.4
**步骤：**
1. 记录 Worker 镜像版本、核心版本、迁移版本。
2. 运行手册：队列积压、死信重试、KEK 轮换、误导出处置、密钥恢复边界。
3. 备份与恢复演练步骤。
4. 生成 checklist 并逐项验收。

**验证：** 按手册在测试环境完成一次 KEK 轮换与死信重试。

---

## 执行顺序

```
基础：
T0.1 → T0.2 → T0.3 → T0.4

授权核心：
T0.4 → T1.1 → T1.2 → T1.3 → T1.4 → T1.5 → T1.6

并行三条线（T1.5 完成后）：
A. 管理 API：T2.1 → T2.2 → T2.3 → T2.4 → T2.5 → T2.6 → T2.7 → T2.8 → T2.9 → T2.10 → T2.11 → T2.12
B. gRPC：    T3.1 → T3.2 → T3.3 → T3.4 → T3.5
C. 业务库：  T4.1（可与 T2.x 并行）

汇合：
T2.12 + T3.5 + T4.1 → T4.2 → T4.3 → T4.4 → T4.5 → T4.6 → T4.7 → T4.8
T4.3 → T5.1 → T5.2 → T5.3 → T5.4 → T5.5 → T5.6
T2.12 → T6.1 → T6.2 → T6.3 → T6.4 → T6.5 → T6.6 → T6.7 → T6.8 → T6.9 → T6.10 → T6.11 → T6.12
T4.8 + T5.5 + T6.12 → T7.1 → T7.2 → T7.3 → T7.4 → T7.5
```

建议提交点：

1. 阶段 0 完成：基础设施可编译。
2. 阶段 1 完成：额度状态机与批次生成有测试。
3. 阶段 2 完成：管理 API 全链路可用。
4. 阶段 3 完成：授权 gRPC 可被调用。
5. 阶段 4 完成：导出任务可编排。
6. 阶段 5 完成：Worker 可产出 PDF。
7. 阶段 6 完成：后台主路径可用。
8. 阶段 7 完成：端到端与部署验收。



