# Web 文档导入与导出 Tasks

## 文件清单

### Go 后端

| 操作 | 文件 | 职责 |
|------|------|------|
| 新建 | `backend/migrations/handwriting/0002_imports_and_format.sql` | `export_jobs.format` 列 + `import_jobs` 表 |
| 修改 | `backend/internal/handwriting/domain/types.go` | `ImportJob`、`ImportPage`、`ImportJobMessage`；`RenderAsset.URI`、`RenderJobMessage.Format/ParamsFormat` |
| 修改 | `backend/internal/platform/config/config.go` | `IMPORT_*` 配置 |
| 新建 | `backend/internal/handwriting/store/imports.go` | import_jobs CRUD/状态机/过期查询 |
| 修改 | `backend/internal/handwriting/store/store.go` | `scanJob` 读取 `format`；导出任务写入 format |
| 修改 | `backend/internal/handwriting/job/service.go` | 导出 format/params_format/bindings；输出键扩展名 |
| 新建 | `backend/internal/handwriting/importjob/publisher.go` | 发布 `import:jobs` |
| 新建 | `backend/internal/handwriting/importjob/service.go` | CreateImport/GetImport/HandleResult/重排队 |
| 新建 | `backend/internal/handwriting/api/imports.go` | multipart、魔数/大小校验、限流、页图签名 |
| 修改 | `backend/internal/handwriting/api/handlers.go` | 导出请求/响应新字段；错误映射补充 |
| 修改 | `backend/internal/handwriting/api/router.go` | 挂 `/api/v1/imports` |
| 修改 | `backend/internal/handwriting/render/queue.go` | 通用 stream 消费者 + `ImportResultConsumer` |
| 修改 | `backend/internal/handwriting/reconcile/reconcile.go` | 导入卡死重排/超时失败；输入与页图过期清理 |
| 修改 | `backend/cmd/handwriting-api/main.go` | 组装导入服务、结果消费者、reconcile |

### render-worker / import-rasterizer

| 操作 | 文件 | 职责 |
|------|------|------|
| 修改 | `render-worker/Cargo.toml` | 第二 bin、`handwrite-sim-api`、`zip`、`image` 依赖 |
| 新建 | `render-worker/src/lib.rs` | 共享消费循环、错误类型 |
| 新建 | `render-worker/src/protocol.rs` | 共享卷 `job.json`/`result.json` 结构 |
| 新建 | `render-worker/src/bin/render-worker.rs` | 原 `main` 迁入；导出 + 导入编排 |
| 新建 | `render-worker/src/bin/import-rasterizer.rs` | 无网络栅格化循环 |
| 修改 | `render-worker/src/render.rs` | 原渲染逻辑迁入；PNG ZIP；params_format |
| 新建 | `render-worker/src/import.rs` | 导入任务下载/卷目录/等待/上传/回写 |
| 新建 | `render-worker/src/assets.rs` | URI→预签名 URL 重写（四类参数） |
| 新建 | `deploy/import-rasterizer.Dockerfile` | LibreOffice + CJK 字体 + 无网络运行时 |
| 修改 | `deploy/docker-compose.yml`、`docker-compose.prod.yml` | rasterizer 服务、共享卷、`IMPORT_*` 环境 |
| 修改 | `deploy/env.example` | 新增 `IMPORT_*` |
| 修改 | `.github/workflows/deploy.yml` | 构建/推送 import-rasterizer 镜像 |

### Web 前端

| 操作 | 文件 | 职责 |
|------|------|------|
| 新建 | `web/src/platform/web/jobs.ts` | 导入/导出任务 API、轮询、下载、错误规约 |
| 新建 | `web/src/platform/web/license.ts` | key 存取、错误码→中文 |
| 新建 | `web/src/components/LicenseKeyModal.vue` | key 输入/更换/清除 |
| 修改 | `web/src/components/ParamsPanel.vue` | 导出按钮接 key 弹窗与进度 |
| 修改 | `web/src/types.ts` | `DocumentImportResult.ommlCount` |
| 修改 | `web/src/api.web.ts` | 实现 `exportPdf/exportFiles/importDocument`；记录 `lastSeed`；页图注册 |
| 修改 | `web/src/store.ts` | seed、导出进度/恢复、导入 stage、公式提示、错误映射 |

## T1: 迁移 0002

**文件：** `backend/migrations/handwriting/0002_imports_and_format.sql`
**依赖：** 无
**步骤：**
1. 按 plan 的 DDL 写 `ALTER TABLE export_jobs ADD COLUMN format ... DEFAULT 'pdf'`。
2. 写 `import_jobs` 建表语句（含唯一键 `uk_import_idempotency` 与 `idx_import_status_created`）。

**验证：** 本地 MySQL 执行 `go run ./cmd/migrate`，`SHOW COLUMNS FROM export_jobs LIKE 'format'` 有行，`SHOW TABLES LIKE 'import_jobs'` 有行；重复执行不报错。

## T2: domain 类型

**文件：** `backend/internal/handwriting/domain/types.go`
**依赖：** 无
**步骤：**
1. 新增 `ImportJob`、`ImportPage`、`ImportJobMessage`（字段按 plan）。
2. `RenderAsset` 加 `URI`；`RenderJobMessage` 加 `Format`、`ParamsFormat`。

**验证：** `cd backend && go build ./internal/handwriting/domain/...` 通过。

## T3: 配置项

**文件：** `backend/internal/platform/config/config.go`
**依赖：** 无
**步骤：**
1. 新增 `IMPORT_JOB_STREAM`、`IMPORT_RESULT_STREAM`、`IMPORT_MAX_BYTES`（默认 30MB）、`IMPORT_PAGE_TTL_HOURS`（默认 24）、`IMPORT_MAX_PAGES`（默认 100）、`IMPORT_RATE_LIMIT_PER_HOUR`。
2. 沿用现有 env 读取与默认值风格。

**验证：** `cd backend && go build ./internal/platform/...` 通过；`go vet ./internal/platform/...` 无告警。

## T4: import 存储层

**文件：** `backend/internal/handwriting/store/imports.go`
**依赖：** T1、T2
**步骤：**
1. 实现 `CreateImportJob/GetImportJob/GetImportByIdempotency`。
2. 实现 `MarkImportRunning/SetImportStage/CompleteImport/FailImport/RequeueImport`（`attempts+1` 条件更新）。
3. 实现 `ListStuckImports/ListExpiredImports`。

**验证：** `go build ./internal/handwriting/store/...` 通过；对本地 MySQL 跑一次手工 CRUD（临时 `go test -run TestImportStoreCRUD` 或小脚本），状态迁移符合预期。

## T5: 导出任务持久化 format

**文件：** `backend/internal/handwriting/store/store.go`
**依赖：** T1、T2
**步骤：**
1. `export_jobs` 插入/查询补 `format`。
2. `scanJob` 读取 `format`，旧行默认 `pdf`。

**验证：** `go test ./internal/handwriting/store/...` 通过；`CreateJob` 后 `GetJob` 的 `Format` 与入参一致。

## T6: 导出服务扩展

**文件：** `backend/internal/handwriting/job/service.go`
**依赖：** T5
**步骤：**
1. `CreateExportRequest` 增加 `Format`、`ParamsFormat`、`Assets []AssetBinding`；无值时 `format=pdf`、`params_format=handwriting`。
2. 输出对象键按 format 取 `.pdf`/`.zip`。
3. 构造 `RenderJobMessage` 透传 format、params_format、assets（含 uri）。
4. 校验 `png_zip` 只允许 `params_format=ui`（与 worker 能力一致）。

**验证：** `go test ./internal/handwriting/job/...` 通过；新增表驱动用例覆盖默认值、非法 format、非法组合。

## T7: 导入 publisher

**文件：** `backend/internal/handwriting/importjob/publisher.go`
**依赖：** T2、T3
**步骤：**
1. 定义 `Publisher` 接口与 Redis 实现，XAdd 到 `import:jobs`。
2. JSON 字段与 plan 的 `import:jobs` 契约逐字段一致。

**验证：** 单测用 fake 客户端断言字段名与必填项；`go test ./internal/handwriting/importjob/...` 通过。

## T8: 导入服务 CreateImport

**文件：** `backend/internal/handwriting/importjob/service.go`
**依赖：** T4、T7
**步骤：**
1. 幂等查询 → 新建任务（`input.<ext>` 对象键）。
2. 预签名输入 PUT、最多 100 个页图 PUT。
3. 发布 `import:jobs`，返回 job。

**验证：** fake store/objects/publisher 单测：重复幂等键返回同一任务、页图 URL 数量等于 max_pages、发布消息含 input_url。

## T9: 导入结果处理

**文件：** `backend/internal/handwriting/importjob/service.go`
**依赖：** T4、T8
**步骤：**
1. `HandleResult` 处理 `stage` 消息更新 `stage` 列。
2. `succeeded`：写 pages/regions/omml、终止状态、删除输入对象。
3. `failed`：错误码落库、删除输入；转换类错误不重试。
4. `Requeue` 路径供 reconcile 使用。

**验证：** fake 单测覆盖 stage/succeeded/failed 三条路径；断言输入对象删除恰好一次。

## T10: 导入 HTTP handler

**文件：** `backend/internal/handwriting/api/imports.go`
**依赖：** T8
**步骤：**
1. 解析 multipart，限 `IMPORT_MAX_BYTES`，扩展名 + 魔数（`%PDF-`、`PK\x03\x04`）校验。
2. 读取 `Idempotency-Key`，缺失返回 400。
3. IP 频控（内存令牌桶）。
4. `GET` 成功时现场签名页图 URL（2h）。

**验证：** httptest 用例：合法 PDF 202、伪扩展名 415/`UNSUPPORTED_TYPE`、超限 413、缺幂等键 400、超频 429。

## T11: 路由与导出 handler 扩展

**文件：** `backend/internal/handwriting/api/{router.go,handlers.go}`
**依赖：** T6、T10
**步骤：**
1. 挂 `POST/GET /api/v1/imports`。
2. 导出请求解码 `format/params_format/assets`，响应加 `format/file_name`。
3. 错误映射补 `INVALID_FILE/UNSUPPORTED_TYPE/FILE_TOO_LARGE/TOO_MANY_PAGES/CONVERT_FAILED/CONVERT_TIMEOUT/RENDER_FAILED/PDFIUM_UNAVAILABLE/RATE_LIMITED/BUSY`。

**验证：** `go test ./internal/handwriting/api/...` 通过；httptest 断言路由返回 JSON 形状。

## T12: 通用结果消费者

**文件：** `backend/internal/handwriting/render/queue.go`
**依赖：** T3、T9
**步骤：**
1. 抽出 stream/group/idle-claim 通用的读取循环（导出行为不变）。
2. 新增 `ImportResultConsumer`，group `import-workers`，回调 `importjob.HandleResult`。

**验证：** `go build ./...` 通过；现有导出消费者测试仍绿。

## T13: reconcile 扩展

**文件：** `backend/internal/handwriting/reconcile/reconcile.go`
**依赖：** T9
**步骤：**
1. 卡死 import 任务：`attempts<2` 重排，否则失败并删输入。
2. 过期页图/输入对象按 `expires_at` 删除。

**验证：** 单测（fake store/objects）：running 超时任务被重排一次；过期任务页图键被 Delete。

## T14: main 装配

**文件：** `backend/cmd/handwriting-api/main.go`
**依赖：** T10–T13
**步骤：**
1. 构造 import service、publisher、consumer、handler。
2. 启动 import 结果消费者与 reconcile 循环。

**验证：** `cd backend && go build ./...` 通过；`go test ./...` 全绿。

## T15: 后端整体检查

**文件：** 无（验证任务）
**依赖：** T14
**步骤：**
1. `cd backend && gofmt -l . | grep -v vendor` 输出为空。
2. `go vet ./...`、`go test ./...`。

**验证：** 三条命令均成功；记录输出到 PR 描述。

## T16: worker 骨架拆分

**文件：** `render-worker/{Cargo.toml,src/lib.rs,src/bin/render-worker.rs}`
**依赖：** 无
**步骤：**
1. 依赖加 `handwrite-sim-api`、`zip`、`image`。
2. 原 `main.rs` 逻辑迁入 `src/bin/render-worker.rs`，共享错误/循环放 `lib.rs`。
3. `src/render.rs` 承接原渲染函数（先不新增能力）。

**验证：** `cd render-worker && cargo build` 通过，行为与旧二进制定点一致（同一消息可重放）。

## T17: 资源 URI 重写

**文件：** `render-worker/src/assets.rs`
**依赖：** T16
**步骤：**
1. 遍历 UiParams：顶层字体/底图、`backgroundPages`、`roles[].fontPath`、paragraphs/runs、regions 内字体。
2. URI→下载后本地路径；未绑定 URI 返回 `ASSETS_NOT_FOUND`。

**验证：** 表驱动单测覆盖四类参数 + 多角色 + 多页底图 + 未绑定 URI；`cargo test assets` 通过。

## T18: 共享卷协议

**文件：** `render-worker/src/protocol.rs`
**依赖：** T16
**步骤：**
1. 定义 `VolumeJob {job_id, input_kind, extract_regions, dpi, max_pages}` 与 `VolumeResult {status, pages[], regions[], omml_count, error_code?}`。
2. 提供原子写 `job.json`（`.tmp`+rename）、读取 `result.json`、清理目录。

**验证：** 单测：序列化/反序列化往返一致；残缺 `result.json` 返回结构化错误；清理后目录不存在。

## T19: 导入编排

**文件：** `render-worker/src/import.rs`
**依赖：** T17、T18
**步骤：**
1. 消费 `import:jobs`：下载输入 → 建 `/work/jobs/<id>/` → 写 input 与 job.json。
2. 轮询 `result.json`（超时 `IMPORT_RASTERIZE_TIMEOUT`，默认 300s）→ 读页图。
3. 逐页 PUT 预签名 URL；区域转 UiRegion；发布 stage/succeeded/failed；删除卷目录。

**验证：** 单测用临时目录 + fake HTTP：正常路径发布 succeeded 且上传次数=页数；超时删除目录并发布 `CONVERT_TIMEOUT`。

## T20: 导出 PNG ZIP 与 params_format

**文件：** `render-worker/src/render.rs`
**依赖：** T16、T17
**步骤：**
1. `format=pdf` 走现有 `export_pdf_with_warnings`。
2. `format=png_zip` 用 core `export()` 出全分辨率 PNG，`zip` 打包 `page-001.png` 递增命名。
3. `params_format=ui` 时先 `UiParams::to_handwriting_params()` + 资源重写。

**验证：** 单测：3 页 ZIP 条目数与命名正确、解压后 PNG 可解码；pdf 路径回归通过。

## T21: import-rasterizer 二进制

**文件：** `render-worker/src/bin/import-rasterizer.rs`
**依赖：** T18
**步骤：**
1. 启动自检：最小 PDF 栅格化一次，失败则对每个任务写 `PDFIUM_UNAVAILABLE`。
2. 轮询 `/work/jobs/*/job.json`，串行处理：读 input → `document_to_page_images_opt` → 写 `pages/*.png` + `result.json`（原子）。
3. 单文件错误写 `result.json` 错误码，不退出循环；启动时清理 >1h 残留。

**验证：** `cargo build --bins` 通过；fixture PDF/DOCX 集成测试（`cargo test --bin import-rasterizer` 或 `#[ignore]` 集成用例）产出页数与区域非空；损坏 PDF 产出 `CONVERT_FAILED`。

## T22: worker 整体检查

**文件：** 无（验证任务）
**依赖：** T19–T21
**步骤：**
1. `cd render-worker && cargo fmt --check`（仅限本 crate）。
2. `cargo test`、`cargo build --release`。

**验证：** 三条命令成功；记录二进制大小与测试数。

## T23: rasterizer 镜像

**文件：** `deploy/import-rasterizer.Dockerfile`
**依赖：** T21
**步骤：**
1. rust 构建阶段编 `import-rasterizer`。
2. 运行阶段装 `libreoffice-writer`、`fonts-noto-cjk`、pdfium 运行依赖；非 root 用户；`ENTRYPOINT` 指向二进制。

**验证：** `docker build -f deploy/import-rasterizer.Dockerfile .` 成功；`docker run --rm --network none <img> --self-check` 输出 OK。

## T24: compose 与环境变量

**文件：** `deploy/docker-compose.yml`、`docker-compose.prod.yml`、`env.example`
**依赖：** T23
**步骤：**
1. 新增 `import-rasterizer` 服务：`network_mode: none`、`read_only`、挂 `import-work:/work`、无 env_file。
2. worker 挂同一卷，加 `IMPORT_WORK_DIR`、`IMPORT_*`。
3. `env.example` 补 `IMPORT_*` 注释。

**验证：** `docker compose -f deploy/docker-compose.prod.yml config` 解析成功；`docker compose config` 中 rasterizer 无网络、无 env。

## T25: 部署 workflow

**文件：** `.github/workflows/deploy.yml`
**依赖：** T24
**步骤：**
1. 增加 import-rasterizer 镜像 build/push（与 render-worker 同 tag 策略）。
2. 远端 `docker compose pull` 覆盖新服务；确认 `CORE_REF` 未改。

**验证：** `actionlint .github/workflows/deploy.yml` 通过（或 YAML 解析）；diff 中 CORE_REF 行无变化。

## T26: Web 任务/授权模块

**文件：** `web/src/platform/web/{jobs.ts,license.ts}`、`web/src/types.ts`
**依赖：** T11
**步骤：**
1. 实现 `createExport/getExport/createImport/getImport/uploadAsset/pollUntilDone/download`，统一抛 `{code,message}`。
2. `license.ts`：`hw.licenseKey` 读写/清除 + 错误码中文表。
3. `types.ts` 加 `ommlCount?: number`。

**验证：** `cd web && npm run build`（含 vue-tsc）通过。

## T27: api.web 导出接入

**文件：** `web/src/api.web.ts`
**依赖：** T26
**步骤：**
1. `renderPreview` 记录 `lastSeed`。
2. `exportPdf`：收集资源→`uploadAsset`→`createExport(pdf, seed=lastSeed)`→轮询→下载并返回。
3. `exportFiles`：同上走 `png_zip`，触发下载后返回本地文件名数组。
4. 写 `hw.pendingExport` 并在成功后清除。

**验证：** 浏览器手测：导出 PDF 下载成功；ZIP 内含 PNG；同 seed 下与预览页一致。

## T28: api.web 导入接入

**文件：** `web/src/api.web.ts`
**依赖：** T26
**步骤：**
1. `importDocument`：`createImport(file, extractRegions)`→轮询→逐页 fetch PNG→`File`→`registerFile`→返回 `pages`、`regions`、`ommlCount`。
2. 失败映射为中文错误并抛出。

**验证：** 手测 PDF 与 DOCX 各一次：页图写入 `docPages`，区域合并正常，含公式文件出现 `ommlCount>0`。

## T29: key 弹窗与面板

**文件：** `web/src/components/{LicenseKeyModal.vue,ParamsPanel.vue}`
**依赖：** T26
**步骤：**
1. 弹窗：输入、保存、清除；无 key 时导出前自动唤起。
2. ParamsPanel：导出按钮展示任务状态（提交中/渲染中/完成/失败），失败展示映射文案。

**验证：** 手测：无 key 导出→弹窗→保存后继续；错误 key 显示中文提示；`KEY_EXHAUSTED` 文案正确。

## T30: store 接入

**文件：** `web/src/store.ts`
**依赖：** T27–T29
**步骤：**
1. `lastPreviewSeed` 与导出调用串联。
2. 导出进度状态、`hw.pendingExport` 恢复轮询（过期清理）。
3. 导入 stage 文案（转换中/栅格化中/提区中）、公式提示。
4. 错误统一按错误码映射。

**验证：** 手测导出中刷新页面→恢复轮询并完成下载；导入大文件时阶段文案依次出现。

## T31: Web 整体检查

**文件：** 无（验证任务）
**依赖：** T30
**步骤：**
1. `cd web && npm run build`。
2. `npm run lint`（若有配置）。

**验证：** 构建产物生成；无 TS 报错、无新增 lint 错误。

## T32: 本机 compose 集成

**文件：** 无（验证任务）
**依赖：** T14、T22、T24
**步骤：**
1. 本机起 MySQL/Redis/MinIO + api + worker + rasterizer（mock license）。
2. 跑：PDF 导入、DOCX 导入、导出 PDF、导出 PNG ZIP、配额扣减/释放、终止后输入删除、TTL 清理。
3. `docker exec` 进 rasterizer 验证无出网。

**验证：** 六条场景全部通过并记录耗时（20 页基线）。

## T33: 部署与线上 smoke

**文件：** 无（验证任务）
**依赖：** T25、T31、T32
**步骤：**
1. 推送分支 → CI 构建三个镜像 → 远端 compose up。
2. 线上：CORS 预检、真实 PDF/DOCX 导入、PDF/ZIP 导出各一次。

**验证：** hw-app 上两条原报错路径均成功；S3 输入对象在完成后消失；日志无文档正文与 key 明文。

## 执行顺序

```
T1 ─┬─ T2 ─┬─ T4 ── T8 ── T9 ──┬─ T10 ── T11 ─┐
    │      │                    │               │
    │      └─ T5 ── T6 ─────────┼───────────────┤
    │                           │               ├─ T12 ── T13 ── T14 ── T15
    └─ T3 ──────────────────────┴───────────────┘

T16 ─┬─ T17 ─┬─ T19 ─┐
     ├─ T18 ─┴─ T21 ─┼─ T22 ── T23 ── T24 ── T25
     └─ T20 ────────┘

T26 ── T27 ─┬─ T29 ── T30 ── T31
     └─ T28 ─┘

T32（依赖 T15/T22/T24）→ T33（依赖 T25/T31/T32）
```

Go 链（T1–T15）、Rust 链（T16–T25）、Web 链（T26–T31）可并行；T32 起汇合。
