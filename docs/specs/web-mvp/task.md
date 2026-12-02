# Web 版手写模拟器 Tasks

> 状态：待批准
> 日期：2026-12-02
> 依据：[spec.md](./spec.md) + [plan.md](./plan.md)

## 文件清单

| 操作 | 文件 | 职责 |
|---|---|---|
| 修改 | `Cargo.toml` | workspace 增加 shared / wasm / server / xtask |
| 修改 | `crates/core/Cargo.toml` | feature：native / wasm / pdfium / parallel |
| 修改 | `crates/core/build.rs` | wasm 目标跳过 pdfium 嵌入 |
| 新建 | `crates/core/src/core/resource.rs` | ResourceProvider / FsProvider |
| 新建 | `crates/core/src/core/plan.rs` | PagePlan / plan_pages / page_seed |
| 修改 | `crates/core/src/core/engine.rs` | provider、逐页渲染、流式导出 |
| 修改 | `crates/core/src/core/font.rs` | load_with |
| 修改 | `crates/core/src/core/docx_io.rs` | load_paragraphs_from_bytes |
| 修改 | `crates/core/src/core/mod.rs` | 注册 resource / plan |
| 新建 | `crates/shared/Cargo.toml`、`src/{lib,params,api,assets,error}.rs` | 跨端契约 |
| 新建 | `crates/wasm/Cargo.toml`、`src/lib.rs` | wasm-bindgen 外壳 |
| 新建 | `crates/server/Cargo.toml`、`src/**` | axum 渲染服务 |
| 新建 | `crates/xtask/Cargo.toml`、`src/main.rs` | 资产清单 / 缩略图 / TS 类型 |
| 修改 | `src-tauri/Cargo.toml`、`src/main.rs` | 依赖 shared |
| 删除 | `src-tauri/src/params.rs` | 迁移到 shared |
| 新建 | `src/platform/types.ts`、`index.ts`、`desktop.ts`、`web/*.ts` | 平台适配 |
| 新建 | `src/workers/render.worker.ts` | WASM 预览 worker |
| 新建 | `src/generated/api.ts` | ts-rs 生成 |
| 修改 | `src/api.ts`、`src/types.ts` | 改为 re-export |
| 修改 | `src/store.ts` | asset URI、pageCount、导入导出状态 |
| 新建 | `src/components/FontGallery.vue`、`ExportProgress.vue`、`ImportProgress.vue` | Web 专有 UI |
| 修改 | `src/components/{FontPicker,PreviewPane,ParamsPanel,RegionDialog,ShapeProps,AboutModal,UpdateModal}.vue` | 适配 PlatformApi |
| 修改 | `package.json`、`vite.config.ts` | `build:web`、VITE_TARGET |
| 新建 | `scripts/fetch-fonts.mjs`、`build-web.mjs` | 字体下载 / Web 构建 |
| 新建 | `deploy/{Dockerfile.web,Dockerfile.api,nginx.conf,docker-compose.yml}` | 部署 |
| 修改 | `.github/workflows/build.yml` | wasm / web / server / 一致性 CI |
| 修改 | `.gitignore` | `dist-web/`、`web-assets/fonts/` |
| 新建 | `docs/specs/web-mvp/{task.md,checklist.md}` | 本文档与验收 |

---

## Phase 0：基线与骨架

### T0.1 处理当前 WIP，确认可编译基线

**文件：** 工作区
**依赖：** 无
**步骤：**
1. 确认未提交的 math WIP（`models.rs`、`core/math/`）归属：提交到独立分支或 stash，保留可追溯记录。
2. 运行 `cargo check -p handwrite-sim` 与现有测试，确认基线通过。
3. 从当前分支创建 `feat/web-mvp`。

**验证：** `cargo check -p handwrite-sim` 通过；`git status` 干净（或仅剩已说明的 WIP）。

### T0.2 建立 workspace 骨架

**文件：** `Cargo.toml`、`crates/shared/Cargo.toml`、`crates/wasm/Cargo.toml`、`crates/server/Cargo.toml`、`crates/xtask/Cargo.toml`
**依赖：** T0.1
**步骤：**
1. 在 workspace members 增加 4 个 crate。
2. 各 crate 建最小 `lib.rs` / `main.rs`，确保 `cargo check --workspace` 通过。
3. 添加共享依赖版本：`serde`、`ts-rs`、`axum`、`tokio`、`sqlx`、`opendal`。

**验证：** `cargo check --workspace` 通过。

### T0.3 安装 WASM 工具链并记录基线失败

**文件：** 无
**依赖：** T0.1
**步骤：**
1. `rustup target add wasm32-unknown-unknown`。
2. 安装 `wasm-pack` 与 `wasm-bindgen-cli`。
3. 运行 `cargo check -p handwrite-sim --target wasm32-unknown-unknown`，记录当前仅 pdfium 相关错误。

**验证：** 命令输出中除 pdfium 外无其他错误。

---

## Phase 1：core 改造

### T1.1 增加 feature 并门控 pdfium

**文件：** `crates/core/Cargo.toml`、`build.rs`、`src/core/mod.rs`
**依赖：** T0.2、T0.3
**步骤：**
1. 定义 `default = ["native"]`、`native = ["pdfium","parallel"]`、`wasm = []`。
2. `pdfium-render` 改为 optional；`doc_render` 模块 `#[cfg(feature = "pdfium")]`。
3. `build.rs` 在 `CARGO_CFG_TARGET_ARCH == "wasm32"` 或未启用 pdfium 时跳过嵌入，并写空占位文件。
4. `fast_image_resize` 的 `rayon` 放到 `parallel` feature。

**验证：** `cargo check -p handwrite-sim --no-default-features --features wasm --target wasm32-unknown-unknown` 通过。

### T1.2 新增 ResourceProvider 与 FsProvider

**文件：** `crates/core/src/core/resource.rs`、`mod.rs`
**依赖：** T1.1
**步骤：**
1. 定义 `ResourceProvider`、`ResourceError`、`FsProvider`。
2. `FsProvider::read` 读文件；URI 支持普通路径与 `file://`。
3. 添加单元测试：存在/缺失文件、非法 URI。

**验证：** `cargo test -p handwrite-sim resource` 通过。

### T1.3 font / background 改走 provider

**文件：** `crates/core/src/core/font.rs`、`engine.rs`
**依赖：** T1.2
**步骤：**
1. `FontFace::load_with(provider, uri, size)`；保留 `load(path)` 作为 FsProvider 包装。
2. 背景加载改为 `provider.read(uri)` + `image::load_from_memory`。
3. 更新 engine 中所有字体/背景加载点（主字体、角色、区域、多页背景）。
4. 运行现有引擎测试。

**验证：** `cargo test -p handwrite-sim` 通过，现有渲染结果不变。

### T1.4 docx 内存解析

**文件：** `crates/core/src/core/docx_io.rs`
**依赖：** T1.2
**步骤：**
1. 抽出 `load_paragraphs_from_bytes(bytes, font_size)`。
2. 现有 `load_paragraphs(path)` 改为读文件后调用新函数。
3. 添加测试：用现有 fixture 对比两种入口输出一致。

**验证：** `cargo test -p handwrite-sim docx` 通过。

### T1.5 PagePlan 与每页独立种子

**文件：** `crates/core/src/core/plan.rs`、`engine.rs`
**依赖：** T1.3
**步骤：**
1. 定义 `PagePlan`，包含页尺寸、背景 URI、排版结果、`page_seed`。
2. 实现 `page_seed = mix(seed, page_index)`，替换顺序 RNG 依赖。
3. 实现 `plan_pages` 与 `render_planned_page`。
4. 现有 `render_pages` 改为 plan + 逐页渲染。
5. 测试：全量渲染第 N 页 == 单独渲染第 N 页（像素一致）。

**验证：** `cargo test -p handwrite-sim plan` 通过。

### T1.6 流式 PDF 与 PNG 字节导出

**文件：** `crates/core/src/core/engine.rs`
**依赖：** T1.5
**步骤：**
1. 新增 `export_pdf_bytes_with`：逐页渲染 → 写入 PDF → 释放。
2. 新增 `export_png_pages_with`：逐页返回 PNG 字节。
3. 保留现有 `export_pdf(path)` 作为字节版 + 写文件包装。
4. 测试：3 页 PDF 页数/尺寸正确；内存峰值不随页数线性增长（记录日志）。

**验证：** `cargo test -p handwrite-sim export` 通过。

### T1.7 清理 wasm 不可用调用

**文件：** `crates/core/src/core/engine.rs`、`presets.rs`、`font.rs`
**依赖：** T1.6
**步骤：**
1. `std::thread::scope` 在 `feature = "wasm"` 下改为串行。
2. `Instant::now` 改为 `web-time`（wasm）或条件编译。
3. 经由 provider 的路径不再触碰 `std::fs`；presets 在 wasm 下不编译或返回错误。
4. 运行 wasm check。

**验证：** `cargo check -p handwrite-sim --no-default-features --features wasm --target wasm32-unknown-unknown` 通过。

---

## Phase 2：共享契约

### T2.1 迁移 UiParams 到 crates/shared

**文件：** `src-tauri/src/params.rs` → `crates/shared/src/params.rs`
**依赖：** T1.1
**步骤：**
1. 迁移 `UiParams`、`UiParagraph`、`UiTextRun`、`UiRegion`、`UiShape`、`UiHandwritingRole`、转换函数与测试。
2. `crates/shared` 依赖 `handwrite-sim`，提供 `to_engine` / `from_engine`。
3. 更新 `src-tauri` 引用，删除旧文件。
4. 运行桌面测试。

**验证：** `cargo test --workspace` 通过；桌面行为不变。

### T2.2 定义 API DTO、资产清单与错误码

**文件：** `crates/shared/src/{api,assets,error}.rs`
**依赖：** T2.1
**步骤：**
1. 定义 `UploadResponse`、`ImportRequest`、`ImportJob`、`ExportRequest`、`ExportJob`、`PageRef`、`AssetBinding`、`AssetSource`、`AssetManifest`、`ApiError`。
2. 定义错误码枚举与 HTTP 映射。
3. 为 DTO 加 `ts-rs::TS` derive。

**验证：** `cargo check --workspace` 通过。

### T2.3 生成 TS 类型并加契约测试

**文件：** `src/generated/api.ts`、`crates/shared/tests/contract.rs`
**依赖：** T2.2
**步骤：**
1. `xtask gen-types` 生成 TS。
2. 添加测试：UiParams ↔ HandwritingParams 双向转换、预设 v2 JSON 往返。
3. CI 增加生成文件 diff 检查。

**验证：** `cargo test -p handwrite-shared` 通过；生成文件与提交一致。

## Phase 3：WASM 与前端骨架

### T3.1 创建 wasm crate 与单页渲染

**文件：** `crates/wasm/Cargo.toml`、`src/lib.rs`
**依赖：** T1.7、T2.2
**步骤：**
1. 配置 `crate-type = ["cdylib"]`，依赖 core（`default-features=false, features=["wasm"]`）与 shared。
2. 实现 `Renderer::{new, put_asset, clear_assets, render_page_preview}`。
3. 错误映射为 `{code, message}` JSON。

**验证：** `wasm-pack build crates/wasm --target web` 成功。

### T3.2 多页预览与 docx 解析接口

**文件：** `crates/wasm/src/lib.rs`
**依赖：** T3.1
**步骤：**
1. 实现 `render_preview`：`plan_pages` + 当前页 ±1，返回 PNG 字节、尺寸、页数、warnings。
2. 实现 `parse_docx`：调用 `load_paragraphs_from_bytes`，返回 JSON。
3. 添加 wasm 单元测试（浏览器/Node）。

**验证：** 在示例页面渲染 3 页文档，页数与 PNG 尺寸正确；docx fixture 解析成功。

### T3.3 WASM 包体积/性能/内存 spike

**文件：** `docs/specs/web-mvp/spike-wasm.md`（记录）
**依赖：** T3.2
**步骤：**
1. 用 `wasm-opt -Oz` 构建，记录 wasm 体积（不含字体）。
2. 在桌面 Chrome 与中端手机测单页 A4 预览耗时、内存峰值。
3. 记录与 N1 目标的差距和优化项。

**验证：** spike 报告含实测数据；若单页 > 2s 或 wasm > 8MB，列出优化方案。

### T3.4 PlatformApi 与桌面适配器

**文件：** `src/platform/{types,index,desktop}.ts`、`src/api.ts`
**依赖：** T2.3
**步骤：**
1. 定义 `PlatformApi` 与统一 `PreviewPage`（url/width/height）。
2. `desktop.ts` 包装现有 Tauri 命令，把本地路径转 asset URL。
3. `index.ts` 按 `VITE_TARGET` 选择实现；`api.ts` 改为 re-export。
4. 运行 `vue-tsc` 与桌面构建。

**验证：** 桌面端功能不变；`pnpm build` 通过。

### T3.5 Web 资产客户端

**文件：** `src/platform/web/assets.ts`、`session.ts`
**依赖：** T3.4
**步骤：**
1. 拉取 `assets/manifest.json`，按 sha256 命中 Cache Storage。
2. 未命中则下载并写入缓存；提供 `getFontBytes` / `getImageBytes`。
3. 生成匿名会话 ID（Cookie 由服务端设置，客户端只读取状态）。

**验证：** 刷新页面后字体/背景不重复下载；缓存命中日志正确。

### T3.6 Worker RPC 与渲染客户端

**文件：** `src/workers/render.worker.ts`、`src/platform/web/renderClient.ts`
**依赖：** T3.1、T3.5
**步骤：**
1. 实现 Worker 消息协议（putAsset / renderPreview / renderPage / parseDocx）。
2. 用 transfer list 传递 ArrayBuffer。
3. `renderClient` 封装请求/响应、超时、取消与错误映射。
4. 添加 Vitest 测试（mock Worker）。

**验证：** 单页渲染返回 PNG Blob；过期请求被丢弃。

### T3.7 store 适配 Web 预览

**文件：** `src/store.ts`、`src/components/PreviewPane.vue`
**依赖：** T3.6
**步骤：**
1. `buildParams` 的字体/背景字段改为 asset URI；保留桌面路径分支。
2. 预览页改为 `{url,width,height}`；引入 `pageCount` 与当前页 ±1 渲染。
3. 实现 Blob URL 生命周期与请求序号守卫。
4. 保持 300ms debounce 与原有交互。

**验证：** 修改字号/字距/背景后预览自动更新；快速连续修改无闪烁/错页。

### T3.8 字体画廊与上传

**文件：** `src/components/FontGallery.vue`、`FontPicker.vue`
**依赖：** T3.5、T3.7
**步骤：**
1. 画廊展示内置字体样张、名称、许可证标签。
2. 选择后下载字体字节并 `putAsset`，写入 store。
3. 上传 TTF/OTF/TTC，校验后加入“我的字体”。
4. 损坏字体显示错误横幅。

**验证：** 选择内置字体正文变化；上传字体可用；损坏文件提示 `FONT_INVALID`。

### T3.9 docx 段落导入（本地）

**文件：** `src/store.ts`、`src/components/ParamsPanel.vue`
**依赖：** T3.7
**步骤：**
1. 文件选择器读取 docx 为 ArrayBuffer。
2. 调 Worker `parseDocx`，弹出“全文手写 / 混排”选择。
3. 合并段落/角色，保留对齐与缩进。
4. 损坏 docx 显示错误。

**验证：** 含对齐/缩进/高亮的 fixture 导入后，编辑器与预览符合预期。

---

## Phase 4：服务端基础

### T4.1 axum 服务骨架

**文件：** `crates/server/src/{main,config,routes/health}.rs`
**依赖：** T2.2
**步骤：**
1. 建 axum + tokio + tracing + tower-http。
2. 读取环境变量配置（端口、存储、限额、LibreOffice 路径）。
3. 提供 `/healthz` 与统一错误响应。

**验证：** `cargo run -p handwrite-server` 启动；`curl /healthz` 返回 200。

### T4.2 SQLite 迁移与任务表

**文件：** `crates/server/migrations/*.sql`、`src/services/db.rs`
**依赖：** T4.1
**步骤：**
1. 建 `uploads`、`import_jobs`、`export_jobs`、`rate_limits` 表。
2. 用 sqlx 启动时自动迁移。
3. 任务状态枚举与索引（session_id、expires_at）。

**验证：** 启动后表存在；插入/查询任务成功。

### T4.3 OpenDAL 存储服务

**文件：** `crates/server/src/services/storage.rs`
**依赖：** T4.1
**步骤：**
1. 定义 `Storage` trait：put/get/delete/signed_url。
2. 实现 fs 后端（开发）与 OSS 后端（feature 或配置）。
3. 为 fs 后端提供 `/api/files/{key}` 开发路由。

**验证：** 上传→读取→删除闭环通过；切换配置不改业务代码。

### T4.4 会话、请求 ID 与错误映射

**文件：** `crates/server/src/middleware/*.rs`
**依赖：** T4.1
**步骤：**
1. 匿名 HttpOnly Cookie（UUID），首次访问下发。
2. 每请求生成 `X-Request-Id`，写入 tracing span。
3. `ApiError` → HTTP 状态码/JSON 统一映射。

**验证：** 两次请求携带同一会话；错误响应含 code/message/requestId。

### T4.5 限额与限流

**文件：** `crates/server/src/services/rate_limit.rs`、`middleware/rate_limit.rs`
**依赖：** T4.2
**步骤：**
1. 实现 N9 限额：文件大小/页数/每日导出次数与页数。
2. 按 IP + 会话计数，SQLite 持久化。
3. 超限返回 `RATE_LIMITED` / `TOO_MANY_PAGES`。

**验证：** 超过每日额度返回明确错误；次日重置。

### T4.6 Entitlement 与 AllowAll

**文件：** `crates/server/src/services/entitlement.rs`
**依赖：** T4.1
**步骤：**
1. 定义 `Entitlement` trait 与 `ExportQuota`。
2. 实现 `AllowAll`，受 N9 限额约束。
3. 在导出路由前调用 `authorize`。

**验证：** 导出请求经过授权钩子；日志可见授权结果。

### T4.7 资产清单与内置资源解析

**文件：** `crates/server/src/routes/assets.rs`、`src/assets.rs`
**依赖：** T4.3、T2.2
**步骤：**
1. 读取 `web-assets/manifest.json` 并提供 `/api/assets/manifest`。
2. 实现 `AssetBinding::Builtin` → 服务器资产路径解析。
3. 校验资产 ID，未知返回 `ASSET_NOT_FOUND`。

**验证：** manifest 可访问；导出请求能解析内置字体/背景。

### T4.8 上传接口

**文件：** `crates/server/src/routes/uploads.rs`、`services/upload.rs`
**依赖：** T4.3、T4.4、T4.5
**步骤：**
1. multipart 接收 font/image/pdf/docx。
2. 校验 MIME/扩展名/大小/页数（PDF 先读页数）。
3. 计算 SHA256，写临时存储，TTL 1 小时。

**验证：** 合法文件返回 upload_id；超大/错误类型返回明确错误码。

### T4.9 清理任务

**文件：** `crates/server/src/services/cleanup.rs`
**依赖：** T4.3、T4.2
**步骤：**
1. 定时扫描过期 uploads/import pages/exports。
2. 删除存储对象与 DB 记录。
3. 记录清理数量。

**验证：** 将 TTL 调为 1 分钟后，过期文件被删除。

---

## Phase 5：文档导入服务

### T5.1 任务队列与状态机

**文件：** `crates/server/src/jobs/{queue,worker}.rs`
**依赖：** T4.2
**步骤：**
1. tokio mpsc + Semaphore（并发数可配）。
2. 状态 Queued→Running→Succeeded/Failed；进度 0–100。
3. 启动时把 Running 标记为 Failed（可重试）。
4. 提供 `GET /api/jobs/{id}` 通用查询。

**验证：** 提交假任务可看到状态迁移；重启后不残留 Running。

### T5.2 PDF 导入服务

**文件：** `crates/server/src/services/import.rs`
**依赖：** T5.1、T4.3、T4.7
**步骤：**
1. 下载 upload 到临时目录。
2. 调 `doc_render::pdf_to_images_opt` 生成 200 DPI 页图。
3. 调高亮/区域提取函数生成 `UiRegion[]`。
4. 页图上传存储，更新 ImportJob。

**验证：** 上传含高亮的 fixture PDF，返回页数、页图 URL、区域坐标正确。

### T5.3 docx→PDF LibreOffice 转换

**文件：** `crates/server/src/services/import.rs`、`deploy/Dockerfile.api`
**依赖：** T5.2
**步骤：**
1. 调用 `soffice --headless --convert-to pdf`，独立临时目录。
2. 设置超时（如 120s）、非 root、无网络、禁用宏。
3. 失败返回 `DOC_CONVERT_FAILED`，提示另存 PDF。

**验证：** 简单 docx 转换成功；损坏/超时文件返回明确错误。

### T5.4 docx 底图区域与表格

**文件：** `crates/server/src/services/import.rs`
**依赖：** T5.3
**步骤：**
1. 复用 `doc_render` 的表格/高亮/标签提取。
2. 输出单元格区域、`tableIndex`、角色映射。
3. 支持“提取填空 / 保留底图”两种模式。

**验证：** 含表格与高亮的 fixture docx 返回正确的区域与 tableIndex。

### T5.5 导入 API 与前端进度

**文件：** `crates/server/src/routes/imports.rs`、`src/components/ImportProgress.vue`、`src/platform/web/exports.ts`
**依赖：** T5.2、T5.4、T3.7
**步骤：**
1. `POST /api/imports` / `GET /api/imports/{id}`。
2. 前端轮询状态，显示“转换中/栅格化/提取区域”。
3. 完成后写入 store 的 `docPages` 与 `regions`。
4. 错误码映射到错误横幅。

**验证：** 上传 PDF/docx 后能看到进度与页图；失败时提示原因。

### T5.6 页图进入 Worker 并生成背景页

**文件：** `src/platform/web/assets.ts`、`src/store.ts`
**依赖：** T5.5
**步骤：**
1. 下载导入页图字节，`putAsset("asset://page/<job>/<i>")`。
2. `backgroundPages` 填对应 URI；主文字仅首页。
3. 触发本地预览，确认与页图对齐。

**验证：** 导入 3 页文档后，预览可翻页；区域坐标与页图一致。

## Phase 6：导出服务

### T6.1 导出 API 与资产绑定

**文件：** `crates/server/src/routes/exports.rs`、`services/export.rs`
**依赖：** T4.6、T4.7、T5.1
**步骤：**
1. `POST /api/exports` 接收 `ExportRequest`，校验参数与资产。
2. `AssetBinding` 解析为服务器可读 URI（内置资产/上传文件）。
3. 创建 `ExportJob`，返回 jobId。

**验证：** 合法请求创建任务；未知资产返回 `ASSET_NOT_FOUND`；非法参数返回 `PARAM_INVALID`。

### T6.2 逐页流式 PDF 渲染

**文件：** `crates/server/src/services/export.rs`
**依赖：** T6.1、T1.6
**步骤：**
1. 调 `plan_pages` 得到页面计划。
2. 逐页 `render_planned_page`，写入 `printpdf` 后释放。
3. 产物写入存储，更新进度与状态。
4. 超时/失败记录错误码。

**验证：** 10 页导出成功；内存峰值接近单页；PDF 页尺寸 300 DPI 正确。

### T6.3 PNG ZIP 导出

**文件：** `crates/server/src/services/export.rs`
**依赖：** T6.2
**步骤：**
1. 逐页渲染 PNG，写入 zip 流（`0.png`、`1.png`…）。
2. 完成后上传 zip，更新任务。
3. 复用同一页面计划，保证与 PDF 版式一致。

**验证：** ZIP 内页数与命名正确；解压后 PNG 尺寸与预览一致。

### T6.4 签名下载 URL

**文件：** `crates/server/src/services/storage.rs`、`routes/exports.rs`
**依赖：** T6.2
**步骤：**
1. 生成短期签名 URL（fs 后端用一次性 token，OSS 用原生签名）。
2. 过期时间写入任务响应。
3. 过期后重新请求任务状态换取新 URL。

**验证：** 过期 URL 返回 403；重新请求可获得新 URL。

### T6.5 前端导出进度与自动下载

**文件：** `src/platform/web/exports.ts`、`src/components/ExportProgress.vue`
**依赖：** T6.1、T6.4、T3.7
**步骤：**
1. 提交导出，轮询任务状态，展示阶段与百分比。
2. 成功后创建隐藏 `<a>` 自动下载；失败显示错误码与重试。
3. 导出使用当前预览 seed。

**验证：** 点击导出能看到进度并下载 PDF；失败可重试。

### T6.6 幂等、重试与队列满

**文件：** `crates/server/src/routes/exports.rs`、`jobs/queue.rs`
**依赖：** T6.5
**步骤：**
1. 支持 `Idempotency-Key`，重复请求返回同一 jobId。
2. 队列满返回 `QUEUE_FULL`；超时返回 `RENDER_TIMEOUT`。
3. 允许失败任务重试，不产生重复产物。

**验证：** 重复提交同一 key 只生成一个任务；队列满有明确提示。

---

## Phase 7：桌面功能对齐

### T7.1 框选区域适配 Web

**文件：** `src/components/PreviewPane.vue`、`RegionList.vue`、`store.ts`
**依赖：** T3.7
**步骤：**
1. 预览坐标从图片 URL 尺寸映射到背景原始像素。
2. 创建/拖动/8 向缩放/双击编辑/删除。
3. 区域页码与列表定位。
4. 手写/打印混排参数随区域提交。

**验证：** 在 2 页文档第 2 页创建区域，预览与导出都出现在第 2 页。

### T7.2 区域对话框与逐区域覆盖

**文件：** `src/components/RegionDialog.vue`、`RegionTextEditor.vue`
**依赖：** T7.1
**步骤：**
1. 段落编辑器、对齐、首行缩进、导入 docx 段落。
2. 逐区域覆盖字距/行距/字号/扰动/错字/颜色/边距/字体。
3. 未设置项跟随主设置；打印体零扰动零错字。
4. 表格区域“一键应用到整表”。

**验证：** 覆盖项只影响该区域；打印体区域无扰动/错字。

### T7.3 多笔迹角色

**文件：** `src/components/RoleManager.vue`、`src/store.ts`
**依赖：** T7.1
**步骤：**
1. 新增/删除/重命名角色，配置字体/颜色/扰动。
2. 划选文字设为角色/打印体/清除。
3. docx 高亮首次/次次映射角色 1/2。
4. 角色在预览与导出中一致。

**验证：** 两个角色字体/颜色不同；切换角色预览即时变化。

### T7.4 形状标注

**文件：** `src/components/ShapeList.vue`、`ShapeProps.vue`、`store.ts`
**依赖：** T7.1
**步骤：**
1. 11 种形状绘制、选中、移动、缩放。
2. 线宽/抖动/颜色/填充/页码/排序/删除。
3. 换背景时提示并允许清空。
4. 确认形状不写入预设。

**验证：** 每种形状可绘制并导出；换背景出现清空提示。

### T7.5 预设系统

**文件：** `src/platform/web/presets.ts`、`ParamsPanel.vue`
**依赖：** T3.5
**步骤：**
1. 内置预设从 manifest 载入。
2. 保存预设为 JSON 下载；从文件载入。
3. 修改后显示“已修改”；损坏/旧版给出提示。
4. 与桌面 v2 JSON 双向兼容。

**验证：** 桌面导出预设→Web 载入参数一致；Web 导出→桌面载入一致。

### T7.6 背景、边界提示与纯背景预览

**文件：** `src/components/ParamsPanel.vue`、`PreviewPane.vue`
**依赖：** T3.5
**步骤：**
1. 内置背景画廊 + 上传。
2. 纯背景预览（无文字）。
3. 边界提示开关/颜色，仅预览生效。
4. 背景尺寸变化时提示区域/形状可能错位。

**验证：** 无文字可选背景并预览；导出不含边界提示。

### T7.7 错字与涂改

**文件：** `src/components/ParamsPanel.vue`、`src/store.ts`
**依赖：** T3.7
**步骤：**
1. 错字率 0–30%、重写模式、四种涂改样式。
2. 打印体/打印区域强制零错字。
3. 预览与导出一致。

**验证：** 30% 错字下四种样式可见；打印体无错字。

### T7.8 主题、使用指南与关于

**文件：** `src/components/{AboutModal,HelpModal,UpdateModal}.vue`、`src/store.ts`
**依赖：** T3.4
**步骤：**
1. Web 主题跟随 `prefers-color-scheme`，支持浅/深/自动并持久化。
2. 使用指南与关于弹窗可用。
3. Web 隐藏自动更新入口；桌面保留。

**验证：** 切换主题刷新后保留；Web 无更新按钮。

---

## Phase 8：资产、部署与 CI

### T8.1 资产生成与缩略图

**文件：** `crates/xtask/src/main.rs`、`web-assets/manifest.json`
**依赖：** T2.3
**步骤：**
1. 扫描 `backgrounds/`、`presets/`、字体清单。
2. 生成缩略图（WebP/PNG）与 manifest（尺寸、sha256、许可证）。
3. 输出到 `web-assets/`，字体原文件不提交。

**验证：** `cargo run -p xtask -- assets` 生成完整 manifest 与缩略图。

### T8.2 OFL 字体下载与许可证

**文件：** `scripts/fetch-fonts.mjs`、`fonts/licenses/*`
**依赖：** T8.1
**步骤：**
1. 维护首批 8–12 款 OFL 字体的 URL、版本、sha256、SPDX。
2. 脚本下载到 `web-assets/fonts/` 并校验。
3. 提交许可证文本与来源说明。

**验证：** 脚本可重复执行；校验失败会中止；manifest 许可证字段完整。

### T8.3 Web 构建脚本

**文件：** `package.json`、`vite.config.ts`、`scripts/build-web.mjs`
**依赖：** T3.2、T8.1
**步骤：**
1. 增加 `build:wasm`、`build:web` 脚本。
2. `VITE_TARGET=web` 构建到 `dist-web/`，不把 Tauri 依赖打入。
3. 开发模式提供 `/assets` 静态代理。

**验证：** `pnpm build:web` 产出可静态部署的 `dist-web/`；Tauri 构建不受影响。

### T8.4 Docker 与 Nginx

**文件：** `deploy/Dockerfile.web`、`Dockerfile.api`、`nginx.conf`、`docker-compose.yml`
**依赖：** T8.3、T6.2
**步骤：**
1. web 镜像：Nginx + dist-web + web-assets。
2. api 镜像：Rust server + pdfium + LibreOffice，非 root。
3. Compose 启动 web/api，挂载临时目录与数据卷。

**验证：** `docker compose up` 后浏览器可预览；导出 PDF 成功。

### T8.5 环境配置、OSS 与合规

**文件：** `deploy/.env.example`、`README`/部署文档、隐私/协议页面
**依赖：** T8.4
**步骤：**
1. 配置项：存储后端、OSS、限额、并发、LibreOffice/pdfium 路径。
2. 切换 OSS 后端并验证签名 URL。
3. 添加隐私政策、用户协议、免责声明；页脚 ICP 备案号。
4. 记录 HTTPS/备案/域名检查清单。

**验证：** OSS 模式导出成功；合规页面可访问；备案信息展示。

### T8.6 CI 扩展

**文件：** `.github/workflows/build.yml`
**依赖：** T8.3、T5.2、T6.2
**步骤：**
1. 增加 wasm check/build、Web typecheck/build、server 测试。
2. 增加 ts-rs 生成文件 diff 检查。
3. 保留桌面三平台测试；LibreOffice 转换用可选 job。

**验证：** PR 上全部 job 通过；类型漂移会让 CI 失败。

### T8.7 性能调优

**文件：** `crates/server/src/config.rs`、`src/workers/render.worker.ts`
**依赖：** T8.4
**步骤：**
1. 调整服务端并发、队列、超时；测试 10 并发导出。
2. 调整 WASM 预览尺寸/缓存策略。
3. 记录 P95 耗时与内存。

**验证：** 达到 N1 目标或给出差距报告。

---

## Phase 9：一致性与验收

### T9.1 桌面 vs Web 一致性 fixture

**文件：** `crates/core/tests/parity_web.rs`、`tests/fixtures/*`
**依赖：** T3.2、T1.5
**步骤：**
1. 固定参数/种子/字体/背景，分别渲染桌面原生与 WASM。
2. 比较页数、区域/形状坐标、像素差异。
3. 差异超过阈值时输出定位信息。

**验证：** 坐标误差 ≤ 1px；视觉差异在允许阈值内。

### T9.2 Playwright 端到端

**文件：** `e2e/web-mvp.spec.ts`
**依赖：** T8.4
**步骤：**
1. 场景 A：选字体/背景→输入文本→调参→预览→导出 PDF→下载成功。
2. 场景 B：上传 docx 段落→混排→区域→角色→导出。
3. 场景 C：上传 PDF 底图→高亮填空→导出。
4. 场景 D：预设导入/导出。

**验证：** 四个场景全部通过；失败时保留截图/trace。

### T9.3 安全、清理与日志检查

**文件：** `crates/server/tests/security.rs`
**依赖：** T4.8、T4.9、T5.3
**步骤：**
1. 超大/错误类型/加密 PDF 被拒绝。
2. 含宏/外链 docx 不执行；转换进程无网络。
3. TTL 到期后文件删除；日志不含正文。

**验证：** 测试全部通过；日志抽样无敏感内容。

### T9.4 NFR 基准报告

**文件：** `docs/specs/web-mvp/benchmark.md`
**依赖：** T8.7、T9.1
**步骤：**
1. 记录首屏、WASM 加载、单页预览、10 页 PDF、字体解析 P95。
2. 记录 4 浏览器冒烟结果与移动端预览表现。
3. 对比 N1/N2 目标，列出未达标项。

**验证：** 报告含实测数据与结论。

### T9.5 执行 checklist 并出验收报告

**文件：** `docs/specs/web-mvp/checklist.md`（结果）
**依赖：** T9.1–T9.4
**步骤：**
1. 逐条执行 checklist，记录证据。
2. 修复未通过项并复验。
3. 输出通过/未通过清单与端到端结果。

**验证：** 所有条目有证据；未通过项有修复记录或明确阻塞说明。

---

## 执行顺序

```
T0.1 → T0.2 → T0.3
                 ↓
T1.1 → T1.2 → T1.3 → T1.4 → T1.5 → T1.6 → T1.7
                 ↓
T2.1 → T2.2 → T2.3
                 ↓
T3.1 → T3.2 → T3.3 → T3.4 → T3.5 → T3.6 → T3.7 → T3.8 → T3.9
                 ↓
T4.1 → T4.2 → T4.3 → T4.4 → T4.5 → T4.6 → T4.7 → T4.8 → T4.9
                 ↓
T5.1 → T5.2 → T5.3 → T5.4 → T5.5 → T5.6
                 ↓
T6.1 → T6.2 → T6.3 → T6.4 → T6.5 → T6.6
                 ↓
T7.1 → T7.2 → T7.3 → T7.4 → T7.5 → T7.6 → T7.7 → T7.8
                 ↓
T8.1 → T8.2 → T8.3 → T8.4 → T8.5 → T8.6 → T8.7
                 ↓
T9.1 → T9.2 → T9.3 → T9.4 → T9.5
```

可并行项：T7.x 在 T3.7 完成后可与 T4–T6 并行；T8.1/T8.2 可与 T4 并行；T9.1 可与 T7 并行。


