# Web 文档导入与导出 Plan

## 架构概览

在现有「Go API + Redis Stream + render-worker + S3」基础上扩两条任务链路，另增一个无网络的栅格化容器：

```
Web SPA ──multipart──▶ handwriting-api ──import_jobs──▶ Redis import:jobs
   │                        │                                  │
   │                        │◀── import:results ◀── render-worker
   │                        │                          │  ├─ 下载输入、写共享卷 /work/jobs/<id>/
   │                        ▼                          │  ├─ 触发 import-rasterizer(无网络)
   │                   S3(页图/输入文档)                 │  │    soffice + pdfium + 区域提取
   │                                                     │  └─ 读取页图 → PUT(预签名) → S3
   └─轮询/下载──────────────────────────────────────────────┘

Web SPA ──上传字体/底图──▶ /api/v1/assets
   └──创建导出(format,seed,params,bindings)──▶ export_jobs ──▶ Redis render:jobs
                                                     └── render-worker 出 PDF 或 PNG ZIP → S3
```

**组件职责**

- **Web SPA**：参数/资源采集、license key 管理、任务进度 UI、把页图字节注册进 WASM、断线后恢复导出任务。
- **handwriting-api（Go）**：校验与频控、任务落库、S3 预签名、队列发布、结果回写、过期清理；不执行渲染。
- **render-worker（Rust）**：新增 `import:jobs` 消费者；负责下载输入、共享卷协议、页图上传、结果回写；仅通过预签名 URL 访问 S3，不持有 DB 凭据；导出逻辑保持不变。
- **import-rasterizer（新容器，无网络）**：独立的 Rust 二进制，复用 core 现有 `document_to_page_images_opt`（soffice + pdfium + 区域提取），只通过共享卷收任务、出页图与 `result.json`，不接触 Redis/S3/数据库。
- **core / api crate**：直接复用现有算法，无需改动 core。

## 核心数据结构

### 数据库迁移 `backend/migrations/handwriting/0002_imports_and_format.sql`

```sql
ALTER TABLE export_jobs ADD COLUMN format VARCHAR(16) NOT NULL DEFAULT 'pdf' AFTER pages;

CREATE TABLE IF NOT EXISTS import_jobs (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  idempotency_key VARCHAR(64) NOT NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'queued',   -- queued/running/succeeded/failed
  stage VARCHAR(24) NULL,                          -- converting/rasterizing/extracting
  input_object_key VARCHAR(512) NOT NULL,
  input_kind VARCHAR(8) NOT NULL,                  -- pdf/docx
  extract_regions TINYINT NOT NULL DEFAULT 0,
  pages_count INT NULL,
  pages_json JSON NULL,        -- [{"object_key","width","height"}]
  regions_json MEDIUMTEXT NULL,-- UiRegion[]（camelCase JSON）
  omml_count INT NOT NULL DEFAULT 0,
  error_code VARCHAR(32) NULL,
  error_message VARCHAR(255) NULL,
  worker_id VARCHAR(64) NULL,
  attempts INT NOT NULL DEFAULT 0,
  created_at DATETIME(3) NOT NULL,
  queued_at DATETIME(3) NULL,
  started_at DATETIME(3) NULL,
  finished_at DATETIME(3) NULL,
  expires_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_import_idempotency (product_id, idempotency_key),
  KEY idx_import_status_created (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### Go 领域模型（`domain`）

```go
type ImportJob struct {
    ID, ProductID, IdempotencyKey string
    Status JobStatus            // 复用 queued/running/succeeded/failed
    Stage  string               // "", converting, rasterizing, extracting
    InputObjectKey, InputKind   string
    ExtractRegions              bool
    PagesCount                  int
    PagesJSON, RegionsJSON      []byte
    OMMLCount                   int
    ErrorCode, ErrorMessage     *string
    WorkerID                    *string
    Attempts                    int
    CreatedAt, QueuedAt, StartedAt, FinishedAt, ExpiresAt ...
}

type ImportPage struct {
    ObjectKey string `json:"object_key"`
    Width     int    `json:"width"`
    Height    int    `json:"height"`
}

// 扩展现有结构（旧字段不动）
type RenderAsset struct { Kind, ObjectKey, URL, SHA256 string; URI string `json:"uri,omitempty"` }
type RenderJobMessage struct { ...; Format string `json:"format"`; ParamsFormat string `json:"params_format"` }
```

### Go 服务接口（`importjob` 包）

```go
type Store interface {
    CreateImportJob(ctx, *domain.ImportJob) error
    GetImportJob(ctx, id) (*domain.ImportJob, error)
    GetImportByIdempotency(ctx, productID, key) (*domain.ImportJob, error)
    MarkImportRunning(ctx, id, workerID string, at time.Time) error
    SetImportStage(ctx, id, stage string, at time.Time) error
    CompleteImport(ctx, id string, pages, regions []byte, omml int, workerID string, at time.Time) error
    FailImport(ctx, id, code, msg string, at time.Time) error
    RequeueImport(ctx, id string, at time.Time) (int, error)
    ListStuckImports(ctx, olderThan time.Time) ([]*domain.ImportJob, error)
    ListExpiredImports(ctx, now time.Time) ([]*domain.ImportJob, error)
}

type Objects interface { PresignGet(ctx, key, ttl) (string, error); PresignPut(...); Delete(...) }
type Publisher interface { Publish(ctx, domain.ImportJobMessage) error }
```

### Redis 消息契约

`import:jobs`（每次任务一条，重试时 attempt+1）：

```json
{
  "job_id": "...", "product_id": "...", "attempt": 0,
  "input_url": "https://s3/...", "input_kind": "pdf|docx",
  "extract_regions": true, "dpi": 200, "max_pages": 100,
  "page_upload_urls": ["https://s3/.../pages/0.png", "..."]
}
```

`import:results`：

```json
{"job_id":"...","event":"stage","stage":"converting"}
{"job_id":"...","status":"succeeded","worker_id":"...","pages":[{"object_key":"...","width":1654,"height":2339}],"regions":[...],"omml_count":5}
{"job_id":"...","status":"failed","worker_id":"...","error_code":"CONVERT_FAILED","error_message":"..."}
```

`render:jobs` 仅在既有字段上追加 `format`、`params_format`，`assets[]` 追加 `uri`；`render:results` 结构不变。

### HTTP 接口

**POST `/api/v1/imports`**（multipart：`file`、`extract_regions=true|false`；Header `Idempotency-Key` 必填）

```json
202 {"id":"01J...","status":"queued"}
```

**GET `/api/v1/imports/{id}`**

```json
{
  "id":"...","status":"running","stage":"rasterizing",
  "pages":[{"url":"https://signed/...","width":1654,"height":2339}],
  "regions":[], "ommlCount":0,
  "errorCode":null,"errorMessage":null
}
```

`pages[].url` 为成功时按 2h 现场签名；`regions` 直接透传 UiRegion（camelCase）。

**POST `/api/v1/exports`**（在既有 body 上新增字段，默认值保证旧调用方兼容）

```json
{
  "key":"...", "idempotency_key":"...", "pages":12, "seed":123456,
  "format":"pdf|png_zip",
  "params_format":"ui|handwriting",
  "params":{...},
  "assets":[{"asset_id":"01J...","uri":"asset://font/ab12"}],
  "asset_ids":[]
}
```

**GET `/api/v1/exports/{id}`** 响应新增 `format`、`file_name`（`handwrite.pdf` / `handwrite-png.zip`）。

### 前端契约

```ts
// platform/web/jobs.ts
type ExportState = { id: string; status: "queued"|"rendering"|"succeeded"|"failed";
  format: "pdf"|"png_zip"; downloadUrl?: string; expiresAt?: string; error?: {code:string;message:string} };
type ImportState = { id: string; status: "queued"|"running"|"succeeded"|"failed";
  stage?: string; pages: {url:string;width:number;height:number}[];
  regions: UiRegion[]; ommlCount: number; error?: {code:string;message:string} };

createExport(req): Promise<ExportState>; getExport(id): Promise<ExportState>;
createImport(file: File, extract: boolean): Promise<ImportState>; getImport(id): Promise<ImportState>;
uploadAsset(bytes: Uint8Array, kind: "font"|"background", name: string): Promise<string>;
```

- `types.ts` 的 `DocumentImportResult` 增加 `ommlCount?: number`。
- localStorage：`hw.licenseKey`；`hw.pendingExport = {jobId, format, createdAt}`。

### 服务端错误码（前端按表映射中文）

| 场景 | code |
|------|------|
| 导出授权 | `INVALID_KEY` `KEY_NOT_FOUND` `KEY_REVOKED` `KEY_EXPIRED` `KEY_EXHAUSTED` `KEY_BUSY` `DAILY_EXPORT_LIMIT` `DAILY_PAGE_LIMIT` `PAGE_LIMIT` `IDEMPOTENCY_CONFLICT` `ASSETS_NOT_FOUND` |
| 导入 | `INVALID_FILE` `UNSUPPORTED_TYPE` `FILE_TOO_LARGE` `TOO_MANY_PAGES` `CONVERT_FAILED` `CONVERT_TIMEOUT` `RENDER_FAILED` `PDFIUM_UNAVAILABLE` `RATE_LIMITED` `BUSY` `NOT_FOUND` `INTERNAL` |

### 对象存储键位

```
imports/<product_id>/<job_id>/input.<pdf|docx>
imports/<product_id>/<job_id>/pages/<index>.png
exports/<product_id>/<yyyymm>/<job_id>.<pdf|zip>   // 沿用现有 pdfObjectKey 规则，仅扩展名
```

## 模块设计

**Web（`Handwriting-sim-web/web`）**

| 模块 | 职责 / 对外接口 | 依赖 |
|------|----------------|------|
| `platform/web/jobs.ts`（新） | `createExport/getExport/createImport/getImport/uploadAsset/pollUntilDone/download`；统一错误规约 | fetch、VITE_API_BASE |
| `platform/web/license.ts`（新） | key 读写/清除、错误码→中文映射 | localStorage |
| `components/LicenseKeyModal.vue`（新） | 输入/更换/清除 key；未配置时由导出动作唤起 | license.ts |
| `api.web.ts`（改） | 实现 `exportPdf/exportFiles/importDocument`；记录 `lastSeed`；页图字节→File→`web-file://` | jobs.ts、assets.ts、renderClient |
| `store.ts`（改） | `lastPreviewSeed`；导出进度与恢复（`hw.pendingExport`）；导入 stage 文案与公式提示 | api、license |
| `types.ts`（改） | `DocumentImportResult.ommlCount` | — |
| `components/ParamsPanel.vue`（改） | 导出按钮接 key 弹窗与进度状态 | store |

**Go（`backend`）**

| 模块 | 职责 / 对外接口 | 依赖 |
|------|----------------|------|
| `handwriting/importjob/service.go`（新） | `CreateImport/GetImport/HandleResult`；预签名输入/页图；重排队 | store、objects、publisher |
| `handwriting/importjob/publisher.go`（新） | 发布 `import:jobs` JSON | Redis |
| `handwriting/store/imports.go`（新） | import_jobs CRUD/状态机/过期查询 | MySQL |
| `handwriting/api/imports.go`（新） | multipart 解析、魔数校验、限流、GET 签名页图 | importjob |
| `handwriting/api/handlers.go`（改） | 导出请求/响应新增 `format`、`params_format`、`assets[]` | job |
| `handwriting/job/service.go`（改） | 保存 bindings/format；输出键扩展名；消息透传 | license、objects |
| `handwriting/render/queue.go`（改） | 抽象出通用 stream 消费器，新增 `ImportResultConsumer`（导出行为不变） | Redis |
| `handwriting/reconcile/reconcile.go`（改） | import 卡死任务重排/超时失败；过期页图与输入清理 | store、objects |
| `platform/config/config.go`（改） | `IMPORT_*` 配置项 | — |
| `cmd/handwriting-api/main.go`（改） | 组装 import 服务、结果消费者、reconcile | 以上 |

**render-worker（Rust）**：拆为 `src/lib.rs`（共享循环/协议）、`src/bin/render-worker.rs`（现有导出逻辑 + 导入编排）、`src/bin/import-rasterizer.rs`（无网络栅格化）；模块 `render.rs`（导出）、`import.rs`（导入消费者/上传）、`assets.rs`（URI 重写）、`protocol.rs`（共享卷协议）。

**import-rasterizer（新二进制/镜像）**：复用 core `document_to_page_images_opt` 完成 soffice 转换、pdfium 栅格化、区域提取；轮询 `/work/jobs/<id>/job.json`，写 `pages/*.png` 与 `result.json`，不支持网络/凭据。

**core / api crate**：不改动，直接依赖现有公开 API。部署检出分支（`CORE_REF`）不含 `crates/api`，故 worker 内置同源复制的 `ui_params.rs`（UiParams→HandwritingParams、UiRegion 映射），并兼容不同 core 分支的纸张尺寸字段差异。

## 模块交互

**导入时序**

1. Web 选文件 → `POST /imports`（multipart + Idempotency-Key）。
2. Go 校验扩展名与魔数（`%PDF-` / `PK\x03\x04`）、大小 → 输入文档存 S3 → 落库 queued → 预签名输入 GET 与最多 100 个页图 PUT → 发布 `import:jobs` → 202。
3. Worker 消费：发 stage `converting`（仅 docx）→ 下载输入到本地 → 在共享卷创建 `/work/jobs/<id>/`，写入 `input.<ext>` 与 `job.json` → import-rasterizer 离线完成转换/栅格化/区域提取，落 `pages/*.png` + `result.json` → worker 读页数与区域，页数超限则 `TOO_MANY_PAGES` → 逐页 PUT 上传 → 区域转 UiRegion、统计 OMML → 发布 succeeded → 删除共享卷目录。
4. Go 结果消费者：stage 消息更新 `stage` 列；终态更新状态并**立即删除输入对象**；失败按错误码落库（转换类错误不自动重试）。
5. Web 每 1s 轮询：展示阶段；成功后逐页下载 PNG → File → `web-file://` → 写入 `docPages`，区域走现有角色合并逻辑，含公式时状态区提示。

**导出时序**

1. Web 收集参数内全部资源 URI → 取字节 → `POST /assets` 得 asset_id → 构造 `assets[{asset_id,uri}]`。
2. WASM `pageCount` 校验 ≤100；无 key 先弹窗；`POST /exports`（key、幂等键、pages、`seed=lastPreviewSeed`、format、`params_format=ui`）。
3. Go 校验并 Reserve 配额 → 预签名输出 PUT → 落库（含 format）→ 发布 `render:jobs`。
4. Worker 下载资源并校验 sha → 按 URI 重写参数 → `UiParams::to_handwriting_params()` → 渲染 PDF 或 PNG 并打包 ZIP → PUT 输出 → 发布结果。
5. Go 消费者 Commit 配额、完成任务；`GET /exports/{id}` 现场签名下载 URL。
6. Web 轮询：rendering → succeeded 自动下载 → 清除 pendingExport；页面重进时从 localStorage 恢复轮询（有效期内）。

**失败语义**：导出沿用现有「失败重试 3 次后释放配额」；导入转换/格式错误直接终态，worker 崩溃遗留的 running 由 reconcile 重排一次，超过即失败并删输入。

## 文件组织

```
Handwriting-sim-web/
├── backend/
│   ├── migrations/handwriting/0002_imports_and_format.sql   (新)
│   ├── internal/handwriting/
│   │   ├── importjob/{service,publisher}.go                 (新)
│   │   ├── store/imports.go                                 (新)
│   │   ├── api/{imports.go,handlers.go,router.go}           (新/改)
│   │   ├── job/service.go                                   (改)
│   │   ├── render/queue.go                                  (改)
│   │   ├── reconcile/reconcile.go                           (改)
│   │   └── domain/types.go                                  (改)
│   ├── internal/platform/config/config.go                   (改)
│   └── cmd/handwriting-api/main.go                          (改)
├── render-worker/
│   ├── Cargo.toml                                           (改: handwrite-sim-api, zip, image)
│   ├── src/lib.rs                                           (新: 共享循环/协议)
│   ├── src/protocol.rs                                      (新: 共享卷任务协议)
│   ├── src/bin/{render-worker,import-rasterizer}.rs         (新)
│   └── src/{render,import,assets}.rs                        (改/新)
├── web/src/
│   ├── platform/web/{jobs,license}.ts                       (新)
│   ├── components/{LicenseKeyModal.vue,ParamsPanel.vue}     (新/改)
│   ├── api.web.ts, store.ts, types.ts                       (改)
├── deploy/
│   ├── import-rasterizer.Dockerfile                         (新)
│   ├── docker-compose.yml, docker-compose.prod.yml          (改: import-rasterizer 服务、共享卷)
│   └── env.example                                          (改)
└── .github/workflows/deploy.yml                             (改: 构建 import-rasterizer 镜像)
```

**部署变化**：新增 `import-rasterizer` 容器（`network_mode: none` + `import-work` 卷，无凭据，非 root）；render-worker 挂同一卷并新增 `IMPORT_*` 环境变量；后端 CORS 加 `https://hw-app.gataccay.com`；迁移由现有 migrate 工具执行；Caddy 40MB 上限不变；CORE_REF 不变。

## 技术决策

| 决策点 | 选择 | 理由 |
|--------|------|------|
| 文档栅格化隔离 | 独立 import-rasterizer 容器（无网络、无凭据）+ 共享卷，复用 core 现有 API | docx/pdf 不可信；worker 持有 Redis/S3 环境变量与 pdfium，不能在进程内跑 soffice；独立容器免去 core 改动与 CORE_REF 切换 |
| 页图上传 | 任务消息里预签名最多 100 个 PUT URL | worker 保持零凭据，沿用导出任务的既有模式 |
| 导入文件入口 | multipart 经 API（≤30MB，Caddy 限 40MB） | 少一个直传票据接口；30MB 上限可接受 |
| 导入结果存储 | import_jobs 单表，页图清单与区域存 JSON 列 | ≤100 页规模，读取/清理都简单，不引入第二张表 |
| 参数格式 | 请求新增 `params_format: "ui" \| "handwriting"`，默认 handwriting | Web 发 camelCase UiParams，worker 用 `UiParams::to_handwriting_params()` 转换；旧调用方（管理台）不变 |
| 资源绑定 | 需求新增 `assets: [{asset_id, uri}]`；保留 `asset_ids` 回退 | worker 按 URI 精确重写参数（多角色字体/多页底图）；旧调用方走原「首个字体+背景顺序」逻辑 |
| PNG 导出 | `format: "pdf" \| "png_zip"`，worker 用 core `export()` + zip 打包 | 与 PDF 共用任务/配额/进度；避免依赖未公开的 WASM 全分辨率能力 |
| 预览一致性 | Web 记录最后一次预览 seed，导出请求显式携带 | 保证导出与所见一致（spec N1/AC9） |
| 断线恢复 | 导出任务 ID 与格式记入 localStorage，重进页面恢复轮询 | 满足 F12/AC14；导入不恢复（F6） |
| 清理策略 | 输入文档在结果回写时立即删除；页图/导出产物按 TTL 由 reconcile 清理 | 隐私优先，复用现有 reconcile |
| 分支策略 | Web/后端/worker：`feat/web-import-export`；core 不改动，`CORE_REF` 保持不变 | 不污染当前 `feat/docx-answer-handwriting` 工作树，也不引入 core 分支同步 |

## 技术风险与验证策略

### 主要风险与对策

| 风险 | 影响 | 对策 |
|------|------|------|
| 共享卷任务协议在重启/并发下出现重复处理或孤儿文件 | 任务卡住、磁盘泄漏 | 每任务独立目录；`job.json` 以 `.tmp` + 原子 rename 发布；rasterizer 串行处理目录；两端启动时清理 >1h 残留；worker 等待超时后删除目录并报 `CONVERT_TIMEOUT` |
| LibreOffice 与 Word 分页/字距差异 | 底图和 Word 预览不完全一致 | 已在 spec 声明不做逐像素兼容；fixture 覆盖常见公文/表格；状态区提示"以服务器渲染为准" |
| rasterizer 内 pdfium/LibreOffice 加载失败 | 导入全不可用 | rasterizer 启动自检（最小 PDF 栅格化）；失败写 `result.json` 的 `PDFIUM_UNAVAILABLE`/`CONVERT_FAILED`，worker 原样上报，导出不受影响 |
| UiParams→HandwritingParams 与 URI 重写遗漏（角色字体/runs/区域/shapes/多页底图） | 导出用错字体或空路径，渲染失败 | 统一 JSON 遍历重写 + 未绑定 URI 直接报 `ASSETS_NOT_FOUND`；单测覆盖多角色、多页、本地字体、导入页图四类参数 |
| seed 不一致导致"导出≠预览" | 用户可见笔画变化 | 预览每次记录 `lastSeed`；导出显式携带；验收对比同 seed 下预览页与 PDF/ZIP 页 |
| 并发点击/网络重试造成重复任务或重复扣次 | 配额损失 | 客户端一次操作生成一个幂等键；服务端唯一索引 + 现有 `IDEMPOTENCY_CONFLICT` 语义；失败重试复用同一键 |
| 大文档占用内存/带宽（30MB、100 页） | API/浏览器卡顿 | 服务端限制魔数+大小+页数；页图逐页顺序注册，不做全量并发下载；队列积压超阈值返回 `BUSY` |
| 转换器被恶意文档攻破 | 污染共享卷产物或攻击 pdfium | rasterizer 无网络、无凭据、非 root、只挂任务卷；worker 对 rasterizer 产物视为不可信（页数上限、尺寸校验、超时）；残余风险记录在 runbook |
| 迁移/部署顺序错误 | 线上 500 | `format` 带默认值，旧数据兼容；迁移先于服务启动（现有 deploy 已按序执行）；CORE_REF 不变，无需推送 core 分支 |
| Caddy/CloudBase 配置遗漏 | 跨域或上传失败 | 部署清单显式列出 `HANDWRITING_ALLOWED_ORIGINS`、40MB body 上限、静态站重新上传步骤 |

### 验证策略

**单元测试**

- Go：importjob 服务（fake store/objects/publisher）覆盖 创建/幂等/阶段回写/成功删输入/失败终态/重排；handler 覆盖扩展名与魔数、超限、限流；导出新增 format/bindings 的编解码。
- Rust worker：URL/资源重写（四类参数矩阵）；共享卷协议（假 rasterizer 产物：超时、缺 `result.json`、残留清理）；PNG ZIP 打包页数与命名。
- Rust import-rasterizer：用最小 PDF/DOCX fixture 跑 `document_to_page_images_opt`，输出页数与区域非空；损坏输入写 `result.json` 错误码不崩溃。

**集成测试（本机 compose + MinIO/Redis/MySQL）**

- PDF（含高亮+表格）导入 → 页数/尺寸/区域与桌面 CLI 输出对比；
- DOCX 导入走 import-rasterizer 容器，验证网络隔离（容器内无出网）与 CJK 字体；
- 导出 PDF / PNG ZIP，比对同 seed 预览；
- 配额：mock license 服务验证扣减/释放/幂等；
- 清理：终止任务后输入对象消失，页图 TTL 到期被 reconcile 删除。

**端到端与回归**

- 浏览器手测 hw-app 主路径（AC15/AC16）、断线恢复（AC14）、错误场景（AC3/AC8/AC13）；
- 回归 `cargo test`（rs 核心）、`go test ./...`、`web build`、管理台导出流程 smoke；
- 部署后线上验证：CORS 预检、真实导入/导出各一次、S3 对象与日志核对。

**性能基准**：按 N2 记录 20 页 PDF/DOCX 导入与导出的实际耗时，写入 runbook；不达标先定位（转换 vs 栅格化 vs 上传）再决定是否调并发。
