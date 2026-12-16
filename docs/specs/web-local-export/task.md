# Web 本地导出 Tasks

## 文件清单

| 操作 | 文件 | 职责 |
|------|------|------|
| 修改 | `Handwriting-sim-rs/.worktrees/local-export/crates/core/Cargo.toml` | 新增 `pdf-stream` feature 与 `flate2` 依赖 |
| 修改 | `.../crates/core/src/core/mod.rs` | 注册 `pdf_stream` 模块 |
| 新建 | `.../crates/core/src/core/pdf_stream.rs` | 流式 PDF 组装与测试 |
| 修改 | `.../crates/wasm/Cargo.toml` | 启用 `pdf-stream` |
| 修改 | `.../crates/wasm/src/lib.rs` | `Renderer.export_pdf` |
| 修改/新增 | `web/src/wasm/pkg/*` | 重新构建并提交 WASM 产物 |
| 新建 | `backend/migrations/handwriting/0003_local_export_grants.sql` | grant 表 |
| 新建 | `backend/internal/handwriting/domain/local_grant.go` | grant 领域类型 |
| 新建 | `backend/internal/handwriting/store/local_grant.go` | grant 持久化 |
| 新建 | `backend/internal/handwriting/job/local_export.go` | token 签发与 grant 生命周期 |
| 修改 | `backend/internal/handwriting/job/service.go` | Store 接口扩展、`CreateExport` 复用 grant |
| 新建/修改 | `backend/internal/handwriting/job/local_export_test.go`、`service_test.go` | 后端单测 |
| 新建/修改 | `backend/internal/handwriting/api/handlers_local.go`、`handlers.go`、`router.go` | 本地导出三接口与错误映射 |
| 修改 | `backend/internal/handwriting/reconcile/reconcile.go`（+ tests） | 过期 grant 清理 |
| 修改 | `backend/cmd/handwriting-api/main.go` | 注入 token secret 与 reconcile 依赖 |
| 新建/修改 | `web/src/platform/web/zip.ts`、`localExport.ts`、`jobs.ts`、`renderProtocol.ts`、`renderClient.ts`、`web/src/workers/render.worker.ts`、`web/src/api.web.ts`、`web/src/store.ts` | 前端本地导出链路 |

## T1: core 新增 `pdf-stream` feature 与模块骨架

**文件：** `crates/core/Cargo.toml`、`crates/core/src/core/mod.rs`、`crates/core/src/core/pdf_stream.rs`
**依赖：** 无
**步骤：**
1. `Cargo.toml` 增加 `pdf-stream = ["dep:lopdf", "dep:flate2"]`（`lopdf` 复用已有 optional 依赖），新增 `flate2 = { version = "1", optional = true }`。
2. `mod.rs` 中以 `#[cfg(feature = "pdf-stream")] pub mod pdf_stream;` 注册模块。
3. `pdf_stream.rs` 定义 `export_pdf_streaming_with(provider, params, seed, on_progress)` stub（返回 `Err` 未实现）。

**验证：** `cargo check -p handwrite-sim --no-default-features --features wasm,pdf-stream --target wasm32-unknown-unknown` 通过。

## T2: 实现流式 PDF 逐页组装

**文件：** `crates/core/src/core/pdf_stream.rs`
**依赖：** T1
**步骤：**
1. 调用 `engine::plan_pages(provider, params, seed)` 获取页计划。
2. 创建 `lopdf::Document` Catalog/Pages 结构；每页渲染 `render_planned_page_with_provider`，RGBA 去 alpha 转 RGB。
3. 用 `flate2::write::ZlibEncoder` 压缩 RGB 字节，构造 Image XObject（MediaBox 按 `px * 25.4 / 300.0 mm` 转 pt、`/Interpolate true`、`/ColorSpace /DeviceRGB`、`/BitsPerComponent 8`、`/Filter /FlateDecode`）及页面内容流 `q w 0 0 h 0 0 cm /ImN Do Q`。
4. 每页完成后释放像素并回调 `on_progress(page_index + 1, total)`；最后 `doc.save_to(&mut out)` 返回 `Vec<u8>`。

**验证：** `cargo check -p handwrite-sim --no-default-features --features wasm,pdf-stream --target wasm32-unknown-unknown` 通过，无 `printpdf` 依赖。

## T3: 流式 PDF 单元测试

**文件：** `crates/core/src/core/pdf_stream.rs`（`#[cfg(test)]`）
**依赖：** T2
**步骤：**
1. 用内存 provider 加载仓库测试字体/背景或构造最小参数（沿用 engine 测试辅助）。
2. 生成 2 页 PDF，用 `lopdf::Document::load_mem` 校验页数=2、MediaBox 尺寸、XObject `/Interpolate true`、图片宽高。
3. 校验进度回调按 `(1,2),(2,2)` 触发。

**验证：** `cargo test -p handwrite-sim --features pdf-stream` 全部通过。

## T4: WASM `export_pdf` 方法

**文件：** `crates/wasm/Cargo.toml`、`crates/wasm/src/lib.rs`
**依赖：** T2
**步骤：**
1. 依赖改为 `features = ["wasm", "pdf-stream"]`。
2. `Renderer` 增加 `export_pdf(&self, params_json, seed, on_progress: &js_sys::Function) -> Result<Vec<u8>, JsValue>`，解析 `UiParams`，调用 `pdf_stream::export_pdf_streaming_with`，闭包内 `on_progress.call2(..., current, total)`。
3. 错误统一转 `JsValue::from_str("EXPORT_PDF_FAILED: ...")`。

**验证：** `cargo check --manifest-path crates/wasm/Cargo.toml --target wasm32-unknown-unknown` 通过。

## T5: 构建 WASM 并同步到 Web 工作区

**文件：** `web/src/wasm/pkg/*`
**依赖：** T4
**步骤：**
1. 在 rs 工作区执行 `wasm-pack build crates/wasm --target web --release`。
2. 将 `crates/wasm/pkg` 产物复制到 `Handwriting-sim-web-local-export/web/src/wasm/pkg/`。
3. 记录 `handwrite_wasm_bg.wasm` raw/gzip 体积。

**验证：** 文件替换完成且 `gzip -c ... | wc -c` 体积有记录；`web/src/wasm/pkg/handwrite_wasm.d.ts` 含 `export_pdf`。

## T6: 后端迁移、Domain 与 Store

**文件：** `backend/migrations/handwriting/0003_local_export_grants.sql`、`domain/local_grant.go`、`store/local_grant.go`
**依赖：** 无
**步骤：**
1. 添加建表 SQL（与 plan 一致）。
2. 定义 `LocalGrantStatus` 常量与 `LocalExportGrant` 结构体。
3. 实现 `GetLocalGrantByID`、`GetLocalGrantByIdempotency`、`CreateLocalGrant`、`UpdateLocalGrantStatus`、`ListExpiredLocalGrants`。

**验证：** `cd backend && go build ./...` 通过。

## T7: token 签发与授权创建

**文件：** `backend/internal/handwriting/job/local_export.go`
**依赖：** T6
**步骤：**
1. 实现 `signLocalGrantToken(secret, grantID) string`（HMAC-SHA256 + base64url）与 `hashLocalGrantToken` / `hashKey`。
2. 实现 `AuthorizeLocalExport`：参数校验（pages/format/idempotency）、幂等查已有 grant（存在则重算 token 返回；已 released/expired 返回 `ErrGrantConflict`）、生成 id/jobID、调用 `license.Reserve`、写 grant（落库失败则 release reservation）。
3. 增加 grant 相关 sentinel errors。

**验证：** `go build ./...` 通过。

## T8: Complete / Release / 过期清理

**文件：** `backend/internal/handwriting/job/local_export.go`
**依赖：** T7
**步骤：**
1. `CompleteLocalExport`：查 grant（不存在 `ErrGrantNotFound`）、校验 token、状态 committed 幂等返回、released/expired 返回 conflict、`license.Commit` 后更新 `committed`。
2. `ReleaseLocalExport`：校验 token、状态 committed 不释放（返回 conflict 或幂等）、`license.Release` 后更新 `released`。
3. `ReleaseExpiredLocalGrants`：取过期 `authorized` grant（limit 100），逐个 `license.Release("local grant expired")` 成功后标记 `expired`。

**验证：** `go build ./...` 通过。

## T9: `CreateExport` 支持 grant 兜底

**文件：** `backend/internal/handwriting/job/service.go`
**依赖：** T7、T8
**步骤：**
1. `CreateExportRequest` 增加 `LocalGrantID`、`LocalGrantToken`。
2. 在 idempotency 查重之后：若带 grant，则查 grant 并校验 token、key_hash 与 `req.Key`、pages/format 一致、未过期、状态 `authorized`/`fallback`；跳过 `Reserve`，复用 grant 的 `ReservationID/JobID/KeyPrefix/IdempotencyKey`。
3. 建任务/入队失败时保留现有 `Release` 并更新 grant=`released`；成功后将 grant 标记 `fallback`。`job.New` 增加 token secret 参数并更新调用方。

**验证：** `go test ./internal/handwriting/job/...` 通过（含既有测试适配）。

## T10: 本地导出 API 与路由

**文件：** `backend/internal/handwriting/api/handlers_local.go`、`handlers.go`、`router.go`
**依赖：** T7–T9
**步骤：**
1. 新增 `AuthorizeLocalExport`、`CompleteLocalExport`、`ReleaseLocalExport` handler：解析 `Idempotency-Key` 头或 body、token、reason；release 支持 `text/plain`/JSON body。
2. `writeExportError` 增加 grant 错误码映射（404/410/403/409）；CORS 无需改（已有 Content-Type、Idempotency-Key）。
3. `router.go` 注册 `/api/v1/local-exports/authorize`、`/{id}/complete`、`/{id}/release`。

**验证：** `go build ./...` 通过；路由注册无冲突。

## T11: Reconcile 与 main 接线

**文件：** `backend/internal/handwriting/reconcile/reconcile.go`、`reconcile_test.go`、`backend/cmd/handwriting-api/main.go`
**依赖：** T8、T10
**步骤：**
1. `Runner` 增加 `LocalGrants` 接口并在 `Run` 启动与 job ticker 调用 `ReleaseExpiredLocalGrants`。
2. `main.go` 将 `cfg.LicenseClientSecret` 传入 `job.New`，把 jobs 传给 `reconcile.New`。
3. 更新 reconcile 测试 fake 与 main 编译。

**验证：** `go build ./... && go test ./internal/handwriting/reconcile/...` 通过。

## T12: 后端单测

**文件：** `backend/internal/handwriting/job/local_export_test.go`、`service_test.go`、`api` 测试
**依赖：** T9–T11
**步骤：**
1. 覆盖：授权成功扣次、幂等重试返回同 grant/token、无效 key/错误映射、complete 幂等、release 恢复配额、release 已 committed 不恢复。
2. 覆盖：CreateExport 携带 grant 不再 Reserve、pages/format/key 不一致拒绝、失败释放、过期拒绝。
3. 覆盖：`ReleaseExpiredLocalGrants` 仅清理过期 authorized。

**验证：** `cd backend && go test ./...` 全部通过。

## T13: 前端授权客户端与 `createExport` 扩展

**文件：** `web/src/platform/web/jobs.ts`
**依赖：** T10（接口契约）
**步骤：**
1. 新增 `LocalExportGrant` 类型与 `authorizeLocalExport`、`completeLocalExport`、`releaseLocalExport`（keepalive 使用 `fetch` + `keepalive: true`，失败回退 `sendBeacon`）。
2. `CreateExportBody` 增加 `local_grant_id?`、`local_grant_token?`。

**验证：** `cd web && pnpm typecheck` 通过。

## T14: 浏览器 ZIP 工具

**文件：** `web/src/platform/web/zip.ts`
**依赖：** 无
**步骤：**
1. 实现 `crc32(data: Uint8Array): number`。
2. 实现 `buildStoredZip(entries: {name: string; data: Uint8Array}[]): Blob`：写 local file header、central directory、EOCD（DOS 时间固定即可），分片构造 Blob。

**验证：** 用浏览器/Node 对 1–2 个文件打包后 `unzip -t` 通过。

## T15: Worker 与协议支持 `exportPdf`

**文件：** `web/src/platform/web/renderProtocol.ts`、`web/src/workers/render.worker.ts`、`web/src/platform/web/renderClient.ts`
**依赖：** T5
**步骤：**
1. 协议新增 `exportPdf` 请求与 `progress` 消息类型。
2. worker 处理 `exportPdf`：调用 `r.export_pdf(json, BigInt(seed), callback)`，回调中 `postMessage({id,type:"progress",current,total})`；成功后返回 `{id, ok:true, pdf: buffer}` 并转移 buffer。
3. `RenderClient.exportPdf(params, seed, onProgress)`：支持 progress 分发、超时 10 分钟且进度续期，返回 ArrayBuffer。

**验证：** `pnpm typecheck` 通过。

## T16: 本地导出构建模块

**文件：** `web/src/platform/web/localExport.ts`
**依赖：** T14、T15
**步骤：**
1. `isLocalExportSupported()`：`pointer: fine` 且 UA 非移动（Android/iPhone/iPad/iPod/Mobile/HarmonyOS）+ WASM/Blob 可用；`import.meta.env.DEV` 下支持 `hw.localExport = "off" | "fail"`。
2. `buildLocalExport`：PNG 逐页 `client.renderPage` → 进度文本 → `buildStoredZip`；PDF 调 `client.exportPdf` → 返回 PDF Blob；文件名沿用 `handwrite.pdf` / `handwrite-png.zip`。
3. DEV `"fail"` 时在渲染阶段抛出模拟错误用于验证回退。

**验证：** `pnpm typecheck` 通过。

## T17: `runExport` 本地优先与兜底

**文件：** `web/src/api.web.ts`
**依赖：** T13、T16
**步骤：**
1. `runExport` 重构：桌面支持本地时走 `authorizeLocalExport` → 注册 `pagehide` 释放 → `buildLocalExport` → `completeLocalExport`（最多重试 2 次）→ `downloadBlob`。
2. 本地阶段任一异常：清理监听，调用 helper 走现有资源上传 + `createExport`（携带 grant）+ `waitExport` + `finishExport`；创建任务失败时尝试 `releaseLocalExport`。
3. 移动/不支持时保持现有服务端导出路径不变。

**验证：** `pnpm typecheck` 通过；本地导出抓包无字体/底图上传。

## T18: 防重入与进度展示

**文件：** `web/src/store.ts`（必要时 `ParamsPanel.vue`）
**依赖：** T17
**步骤：**
1. `exportFiles` / `exportPdf` 入口加 `if (store.exportBusy) return;`，并在任何 await 前同步设置 `exportBusy = true`，确保 `finally` 复位。
2. 确认导出按钮在 busy 时禁用/loading，进度文案透传 `exportProgress`。

**验证：** `pnpm typecheck && pnpm build` 通过；快速连点只发起一次授权。

## T19: 联调与实测

**文件：** 无（验收记录写入 checklist 结果）
**依赖：** T5、T12、T17、T18
**步骤：**
1. 启动后端（本地 MySQL/Redis/worker）与 `pnpm dev`，执行桌面导出 PDF 与 PNG（10 页 A4 300DPI），记录耗时与内存峰值。
2. 验证移动 UA 走服务端、DEV 强制失败自动回退、刷新中途释放配额。
3. 检查控制台/网络请求满足隐私与进度要求。

**验证：** 各项结果记录在 checklist 验收报告中。

## 执行顺序

```
T1 → T2 → T3
     ↘ T4 → T5
T6 → T7 → T8 → T9 → T10 → T11 → T12
T5、T10 → T13 → T14 → T15 → T16 → T17 → T18 → T19
```
