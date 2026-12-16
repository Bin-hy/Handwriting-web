# Web 本地导出 Plan

## 架构概览

整体链路（本地优先 + 服务端兜底）：

1. **授权（服务端）**：桌面端导出前调用新增轻量接口向服务端申请授权，服务端复用现有 license 配额 `Reserve` 扣次，签发一个带 token 的本地导出授权（grant），返回 `reservation_id` / `grant_token` / 过期时间。
2. **本地渲染（浏览器）**：WASM Worker 渲染全分辨率页面。PNG ZIP 由 JS 逐页取 PNG 并用内置 stored-ZIP 打包；PDF 由 core 新增的流式 PDF 组装函数逐页压缩写入。
3. **完成（服务端）**：本地文件组装成功后调用 complete 接口 `Commit` 配额，随后触发浏览器下载。
4. **失败兜底（服务端）**：本地任意阶段失败时释放本地资源，携带同一授权向现有 `POST /api/v1/exports` 兜底；服务端复用该授权的 reservation 创建渲染任务（不再 Reserve），后续 worker 成功/失败沿用现有提交/释放逻辑。
5. **中途放弃清理**：页面刷新/关闭时用 `pagehide` + `keepalive` 请求释放；服务端 reconcile 定时清理过期未完成的本地授权（TTL 30 分钟）兜底恢复配额。

关键发现：core 存在两条分叉线——浏览器 WASM 基于 `feat/web-mvp`，服务端 worker 基于较新的 core。本次本地导出工作区基于 `feat/web-mvp`（与当前预览完全同源，保证与预览逐页一致），不动服务端兜底线。已实测 `pdf-export` 依赖可编译到 `wasm32-unknown-unknown`。

## 关键技术决策

| 决策点 | 选择 | 理由 |
|--------|------|------|
| 分支/工作区 | web：`Handwriting-sim-web-local-export`（`feat/local-export`，基于 main）；rs：`.worktrees/local-export`（`feat/local-export`，基于 `feat/web-mvp`） | 隔离现有脏工作区；WASM 与当前预览同源 |
| 浏览器渲染 | 复用现有 WASM `Renderer`、`plan_pages`、`render_planned_page_with_provider` | 不改渲染算法，天然与预览一致 |
| 本地 PDF 生成 | core 新增 `pdf-stream` feature（`lopdf` + `flate2`）实现流式 PDF 组装：逐页渲染→RGBA 转 RGB→Flate 压缩为图片流→写入文档→释放页像素；wasm 只启用 `pdf-stream` 不启用 `printpdf` | 现有 `pdf_bytes_from_plans` 会把所有原始页图驻留内存后一次性保存，多页 WASM 易爆内存；流式实现内存只保留单页像素 + 压缩流。不拉入 printpdf 可控制 WASM 体积 |
| 本地 PNG ZIP | 前端逐页调用现有 `render_page` 取 PNG，TS 实现 stored（不压缩）ZIP + CRC32 打包为 Blob | 与服务端 `zip_pages` 同为 stored 方式；无需新增 Rust 依赖；逐页释放内存 |
| 服务端授权存储 | 新增 handwriting 库表 `local_export_grants`（id、product_id、reservation_id、job_id、key_hash、idempotency_key、pages、format、token_hash、status、expires_at） | 复用已有 license `Reserve/Commit/Release`，不改 gRPC proto 与 license 库表；token/hash 防止伪造和盗用 reservation |
| 授权接口 | `POST /api/v1/local-exports/authorize`、`/{id}/complete`、`/{id}/release` | 与现有 `/api/v1/exports` 分离，行为清晰；错误码沿用现有映射 |
| 兜底复用扣次 | 扩展 `POST /api/v1/exports` 支持 `local_grant_id` + `local_grant_token`：校验 grant 后复用 reservation/job_id，不再调用 Reserve | 同一笔授权只扣一次；worker 侧提交/释放路径零改动 |
| 中途放弃 | 客户端 `pagehide` 时 `fetch keepalive` 调 release；服务端 reconcile 每轮清理过期 `authorized` grant 并 `Release` 配额 | 刷新立即释放；异常退出最迟 TTL 30 分钟内自动恢复，不永久占用 |
| 设备判定 | 桌面 = `matchMedia("(pointer: fine)")` 且 UA 非移动设备；否则直接走原服务端路径 | 落实 F9「仅桌面本地」 |
| 授权失败兜底测试 | 仅在 `import.meta.env.DEV` 下提供 localStorage 开关强制本地失败/强制服务端，用于验证 AC8/AC9 | 生产包无测试后门 |

## 核心数据结构

### 3.1 Rust core（`feat/local-export` on `feat/web-mvp`）

**Cargo feature**（`crates/core/Cargo.toml`）：
```toml
# 浏览器端流式 PDF 组装：仅 lopdf + flate2，不包含 printpdf
pdf-stream = ["dep:lopdf", "dep:flate2"]
flate2 = { version = "1", optional = true }
```

**流式 PDF 组装函数**（新增 `crates/core/src/core/pdf_stream.rs`）：
```rust
pub fn export_pdf_streaming_with<F>(
    provider: &dyn ResourceProvider,
    params: &HandwritingParams,
    seed: u64,
    on_progress: F,
) -> Result<Vec<u8>, EngineError>
where
    F: FnMut(usize, usize), // (当前页序号 1-based, 总页数)
```
- 行为：`plan_pages` → 逐页 `render_planned_page_with_provider` → RGBA 去 alpha 转 RGB → `ZlibEncoder` 压缩 → `lopdf` 图片 XObject（`/Filter /FlateDecode`、`/Interpolate true`、`/ColorSpace /DeviceRGB`、`/BitsPerComponent 8`）→ 页面 MediaBox 按 `px * 25.4 / 300.0 mm` 折算 → 释放该页像素 → 回调进度 → 全部完成后 `save_to` 输出 `Vec<u8>`。

**WASM 导出方法**（`crates/wasm/src/lib.rs`，`Renderer` 新增）：
```rust
#[wasm_bindgen]
impl Renderer {
    pub fn export_pdf(
        &self,
        params_json: &str,
        seed: u64,
        on_progress: &js_sys::Function, // JS 回调 (currentPage: u32, totalPages: u32)
    ) -> Result<Vec<u8>, JsValue>;
}
```
- `crates/wasm/Cargo.toml`：`handwrite-sim` features 改为 `["wasm", "pdf-stream"]`。
- PNG 不新增 WASM 方法，继续用已有 `render_page`。

### 3.2 Go 后端

**表结构**（新增 `backend/migrations/handwriting/0003_local_export_grants.sql`）：
```sql
CREATE TABLE IF NOT EXISTS local_export_grants (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  reservation_id CHAR(26) NOT NULL,
  job_id CHAR(26) NOT NULL,
  key_prefix VARCHAR(16) NOT NULL,
  key_hash CHAR(64) NOT NULL,
  idempotency_key VARCHAR(64) NOT NULL,
  pages INT NOT NULL,
  format VARCHAR(16) NOT NULL,
  token_hash CHAR(64) NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'authorized',
  expires_at DATETIME(3) NOT NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_local_grant_idem (product_id, idempotency_key),
  UNIQUE KEY uk_local_grant_res (reservation_id),
  KEY idx_local_grant_status_expiry (status, expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

**Domain**（`backend/internal/handwriting/domain/local_grant.go`）：
```go
type LocalGrantStatus string
const (
    LocalGrantAuthorized LocalGrantStatus = "authorized"
    LocalGrantCommitted  LocalGrantStatus = "committed"
    LocalGrantReleased   LocalGrantStatus = "released"
    LocalGrantFallback   LocalGrantStatus = "fallback"
    LocalGrantExpired    LocalGrantStatus = "expired"
)

type LocalExportGrant struct {
    ID             string
    ProductID      string
    ReservationID  string
    JobID          string
    KeyPrefix      string
    KeyHash        string // sha256(原始 key) hex
    IdempotencyKey string
    Pages          int
    Format         string // pdf | png_zip
    TokenHash      string // sha256(token) hex
    Status         LocalGrantStatus
    ExpiresAt      time.Time
    CreatedAt      time.Time
    UpdatedAt      time.Time
}
```

**API 接口**（`backend/internal/handwriting/api`、`job`）：

| 方法/路径 | 请求 | 响应 | 说明 |
|-----------|------|------|------|
| `POST /api/v1/local-exports/authorize` | `{key, pages, format}` + `Idempotency-Key` 头（或 body `idempotency_key`） | `{grant_id, reservation_id, token, pages, format, expires_at, remaining_uses}` | 校验参数 → 幂等查已有 grant → 调 license `Reserve` → 写入 grant；错误映射复用 `writeExportError` |
| `POST /api/v1/local-exports/{id}/complete` | `{token}` | `{ok: true}` | 校验 token/状态 → `Commit(reservation_id)` → 标记 `committed`（幂等） |
| `POST /api/v1/local-exports/{id}/release` | `{token, reason?}` | `{ok: true}` | 校验 token → `Release(reservation_id, reason)` → 标记 `released`（幂等） |
| `POST /api/v1/exports`（扩展） | 原有字段 + 可选 `local_grant_id`、`local_grant_token` | 原响应不变 | 携带 grant 时校验 token/key_hash/pages/format/未过期，复用 `reservation_id` 与 `job_id`，不再调用 `Reserve`；标记 `fallback` 后照常建任务入队 |

新增错误码（`writeExportError` 分支）：`GRANT_NOT_FOUND`(404)、`GRANT_EXPIRED`(410)、`GRANT_TOKEN_INVALID`(403)、`GRANT_CONFLICT`(409)。

**Service 接口**（`job.Service` 新增，Store 接口同步扩展）：
```go
func (s *Service) AuthorizeLocalExport(ctx context.Context, req LocalAuthorizeRequest) (*LocalExportGrant, string, error)
func (s *Service) CompleteLocalExport(ctx context.Context, grantID, token string) error
func (s *Service) ReleaseLocalExport(ctx context.Context, grantID, token, reason string) error
func (s *Service) ReleaseExpiredLocalGrants(ctx context.Context) error

type LocalGrantStore interface {
    GetLocalGrantByID(ctx context.Context, productID, id string) (*domain.LocalExportGrant, error)
    GetLocalGrantByIdempotency(ctx context.Context, productID, idempotencyKey string) (*domain.LocalExportGrant, error)
    CreateLocalGrant(ctx context.Context, g *domain.LocalExportGrant) error
    UpdateLocalGrantStatus(ctx context.Context, productID, id string, status domain.LocalGrantStatus, at time.Time) error
    ListExpiredLocalGrants(ctx context.Context, now time.Time, limit int) ([]*domain.LocalExportGrant, error)
}
```

**Reconcile 扩展**：
```go
type LocalGrants interface {
    ReleaseExpiredLocalGrants(ctx context.Context) error
}
```
`Runner` 增加该依赖，在 `Run` 启动时及 job ticker 每轮调用。

### 3.3 前端（`Handwriting-sim-web-local-export`）

**`platform/web/jobs.ts`**：
```ts
export interface LocalExportGrant {
  grant_id: string; reservation_id: string; token: string;
  pages: number; format: "pdf" | "png_zip"; expires_at: string; remaining_uses?: number;
}
export async function authorizeLocalExport(
  body: { key: string; pages: number; format: "pdf" | "png_zip" }, signal?: AbortSignal
): Promise<LocalExportGrant>;
export async function completeLocalExport(id: string, token: string): Promise<void>;
export async function releaseLocalExport(id: string, token: string, keepalive?: boolean): Promise<void>;
```
`CreateExportBody` 增加可选 `local_grant_id?: string; local_grant_token?: string`。

**`platform/web/renderProtocol.ts`**：
```ts
| { id: number; type: "exportPdf"; params: UiParams; seed: number }
// 进度消息
| { id: number; type: "progress"; current: number; total: number }
```

**`platform/web/renderClient.ts`**：
```ts
exportPdf(params: UiParams, seed: number, onProgress?: (p: { current: number; total: number }) => void): Promise<ArrayBuffer>
```
导出调用超时延长至 10 分钟，收到 progress 时刷新超时并回调。

**`platform/web/zip.ts`**（新增）：`crc32(data)`、`buildStoredZip(entries)`，使用 Stored 方式组装 Blob（分片构造避免大拷贝）。

**`platform/web/localExport.ts`**（新增）：
```ts
export function isLocalExportSupported(): boolean // 桌面判定 + WASM/Blob 能力
export async function buildLocalExport(
  client: RenderClient, params: UiParams, seed: number, pages: number,
  format: "pdf" | "png_zip", onProgress: (msg: string) => void,
): Promise<{ blob: Blob; fileName: string }>
```
仅 `import.meta.env.DEV` 下识别 localStorage 调试开关（强制本地失败 / 强制服务端）。

**`api.web.ts` `runExport` 重构**：授权 → 本地构建 → complete → 下载；本地失败则携带 grant 调 `createExport` 兜底并复用现有轮询/下载流程；`pagehide` 时对未完成 grant 发 keepalive release。

## 模块设计

| 模块 | 职责 | 依赖 |
|------|------|------|
| core `pdf_stream` | 逐页渲染 + 流式组装 300DPI PDF 字节，回调进度 | engine、lopdf、flate2 |
| wasm `Renderer.export_pdf` | 暴露 `export_pdf(params_json, seed, on_progress)`，错误转 JsValue | core `pdf-stream` |
| worker `render.worker.ts` | 新增 `exportPdf` 消息，把 wasm 进度回调转为 `progress` 消息，返回 PDF 字节 | wasm pkg |
| `RenderClient` | 新增 `exportPdf`，支持进度回调、10 分钟超时并在进度时续期 | worker RPC |
| `zip.ts` | 浏览器端 Stored ZIP + CRC32，组装 Blob | 无 |
| `localExport.ts` | 桌面能力判定、本地 PDF/PNG 构建、进度文案、DEV 调试开关 | RenderClient、zip |
| `jobs.ts` | 本地导出授权三接口客户端；`createExport` 可选携带 grant | fetch |
| `api.web.ts` `runExport` | 本地优先编排：授权 → 本地构建 → complete → 下载；失败携带 grant 回退服务端；`pagehide` keepalive 释放 | jobs、localExport、license、assets |
| Go `local-exports` API/Service/Store | grant 生命周期（authorize/complete/release/过期清理）、授权幂等、token 校验 | license RPC、MySQL |
| Go `CreateExport` 扩展 | 携带 grant 时复用 reservation/job_id 创建服务端兜底任务，不再 Reserve | 现有 job store/queue/license |
| Go reconcile | 定时 `ReleaseExpiredLocalGrants` 恢复过期授权配额 | job.Service、license RPC |

**token 设计**：`token = base64url(HMAC-SHA256(LicenseClientSecret, "local-grant:" + grant_id))`，服务端只存 `token_hash`，幂等重试时用同一 grant_id 重新推导返回同一 token，不落明文。`job.Service` 新增 token secret 依赖（来自现有 `LICENSE_CLIENT_SECRET`，`job.New` 增参并在 main/测试中更新）。

## 模块交互

**本地成功路径**
```
点击导出 → requireLicense → 设置 exportBusy（同步防重入）
→ ensureAssets（仅确保浏览器内资源就绪，不上传）
→ seed = lastSeed，pages = pageCount
→ POST /api/v1/local-exports/authorize (Idempotency-Key)
   ├─ 已有同幂等键 grant：返回同 grant/token（不重复扣次）
   └─ 否则 license.Reserve 扣次 → 建 grant → 返回
→ 注册 pagehide 释放监听
→ 本地构建：
   PNG: 逐页 render_page → 进度"渲染第 N/M 页…" → buildStoredZip → "打包 ZIP…"
   PDF: worker exportPdf → wasm 回调进度 → 返回 PDF 字节 → "写入 PDF…"
→ POST /{id}/complete（重试 2 次）→ Commit 配额
→ 浏览器触发下载 handwrite.pdf / handwrite-png.zip
→ 移除 pagehide 监听，exportBusy=false
```

**失败兜底路径**
```
本地 buildLocalExport 抛错（or 能力判定不支持）
→ console.warn（不含正文/授权码），进度提示"本地渲染失败，切换服务端渲染…"
→ ensureAssets + 上传资源（复用现有 assets 绑定）
→ POST /api/v1/exports + {key, params, seed, pages, format, assets,
    local_grant_id, local_grant_token}
   ├─ 校验 grant（token/key_hash/pages/format/未过期/状态 authorized 或 fallback）
   ├─ 复用 reservation_id、job_id、idempotency_key，不调用 Reserve
   ├─ 建 export_job、标记 grant=fallback、入队
   └─ 建任务失败：FailJob + license.Release + grant=released
→ 现有 waitExport 轮询 → worker 成功 Commit（同 reservation）/失败 Release
→ 下载完成（配额只扣一次；最终失败时释放）
```

**中途放弃路径**
```
authorize 成功后注册 pagehide：
  releaseLocalExport(grantId, token, keepalive=true)（sendBeacon/keepalive fetch）
服务端兜底：
  reconcile 每轮扫描 status=authorized AND expires_at < now
  → license.Release("local grant expired") → 标记 expired
```

## 文件组织

```
Handwriting-sim-rs/.worktrees/local-export (feat/local-export)
├── crates/core/Cargo.toml                 — 新增 pdf-stream feature + flate2
├── crates/core/src/core/mod.rs             — 注册 pdf_stream 模块
├── crates/core/src/core/pdf_stream.rs      — 流式 PDF 组装（新增）
├── crates/wasm/Cargo.toml                  — features 改为 ["wasm","pdf-stream"]
└── crates/wasm/src/lib.rs                  — Renderer.export_pdf（新增）

Handwriting-sim-web-local-export (feat/local-export)
├── docs/specs/web-local-export/{spec,plan,task,checklist}.md
├── backend/migrations/handwriting/0003_local_export_grants.sql（新增）
├── backend/internal/handwriting/domain/local_grant.go（新增）
├── backend/internal/handwriting/store/local_grant.go（新增）
├── backend/internal/handwriting/job/local_export.go（新增：authorize/complete/release/expired/token）
├── backend/internal/handwriting/job/service.go（修改：CreateExport 支持 grant）
├── backend/internal/handwriting/job/service_test.go（修改）+ local_export_test.go（新增）
├── backend/internal/handwriting/api/handlers_local.go（新增）+ handlers.go/router.go（修改）
├── backend/internal/handwriting/reconcile/reconcile.go（修改）+ tests
├── backend/cmd/handwriting-api/main.go（修改：注入 token secret、LocalGrants）
├── web/src/wasm/pkg/*（新增 rebuilt pkg，提交入库）
├── web/src/platform/web/zip.ts（新增）
├── web/src/platform/web/localExport.ts（新增）
├── web/src/platform/web/jobs.ts（修改）
├── web/src/platform/web/renderProtocol.ts（修改）
├── web/src/platform/web/renderClient.ts（修改）
├── web/src/workers/render.worker.ts（修改）
├── web/src/api.web.ts（修改：runExport 本地优先 + 兜底）
└── web/src/store.ts（修改：exportBusy 同步防重入）
```

## 验证要点

- **Rust**：`cargo test -p handwrite-sim --features pdf-stream` 新增测试用 `lopdf` 加载流式 PDF 校验页数、MediaBox mm、XObject `/Interpolate true`、尺寸；`wasm-pack build crates/wasm --target web --release` 成功；记录 raw/gzip 体积。
- **Go**：`go test ./...` 覆盖授权幂等、token 校验、complete/release 幂等、grant 回退 CreateExport 不重复 Reserve、过期清理与 reconcile 清理；迁移本地 MySQL 生效。
- **Web**：`pnpm typecheck && pnpm build`（现有构建脚本）通过；Dev 环境实测桌面导出 PDF/PNG（与预览逐页比对）、移动 UA 走服务端、强制失败回退、刷新后配额释放、抓包确认本地请求不含资源字节；记录 10 页 A4 300DPI 耗时与内存峰值。
- **兼容回归**：现有 `go test ./...`、服务端导出/导入链路测试通过；不改 worker 与桌面/CLI/MCP。
