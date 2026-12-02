# Web 版手写模拟器 Plan

> 状态：待最终批准
> 日期：2026-12-02
> 依据：[spec.md](./spec.md)
> 范围：混合架构（浏览器 WASM 预览 + 服务端 300 DPI PDF），与桌面版功能对齐，除 LaTeX 公式外不删功能。

## 一、架构概览

保持“一个前端、两套平台适配、一个 Rust 核心、一个渲染服务”：

```
┌──────────────────────────── 浏览器（Vue 3 + Naive UI） ────────────────────────────┐
│  现有编辑器/预览/区域/角色/形状 UI                                                  │
│        │                                                                            │
│        ├─ PlatformApi（统一接口）                                                   │
│        │     ├─ desktop 适配器 → Tauri invoke                                       │
│        │     └─ web 适配器 → Web Worker(WASM) 预览 + REST API 导出/导入             │
│        └─ 预览画布（Blob URL / 图片页）                                              │
└───────────────────────────────────┬─────────────────────────────────────────────────┘
                                    │ HTTPS
┌───────────────────────────────────▼─────────────────────────────────────────────────┐
│ 渲染服务（Rust / axum）                                                             │
│  ├─ /api/uploads     字体、背景、PDF、docx 临时上传                                 │
│  ├─ /api/imports     PDF 栅格化 / docx→PDF + 高亮/表格区域提取                      │
│  ├─ /api/exports     PNG 打包 / 300 DPI PDF                                        │
│  ├─ /api/assets      内置字体/背景/预设清单（也可由静态站提供）                     │
│  ├─ Entitlement     v1 = AllowAll；后续接密钥/额度                                  │
│  ├─ Job Queue       tokio 信号量 + SQLite 任务状态                                  │
│  ├─ Storage         OpenDAL：本地磁盘（开发）/ 阿里云 OSS（生产）                   │
│  └─ Render Worker   复用 crates/core 原生渲染 + pdfium + LibreOffice                │
└─────────────────────────────────────────────────────────────────────────────────────┘
```

### 组件划分

| 组件 | 职责 | 与现状关系 |
|---|---|---|
| `crates/core` | 排版、扰动、区域、角色、形状、docx 解析、PDF 导入/导出 | 现有核心，增加 feature 与资源抽象 |
| `crates/shared` | `UiParams`、API DTO、资产引用、错误码 | 从 `src-tauri/params.rs` 抽出，桌面/Web/服务端共用 |
| `crates/wasm` | wasm-bindgen 入口、内存资源表、预览渲染 | 新建 |
| `crates/server` | axum API、上传/导入/导出任务、存储、限额、授权 | 新建 |
| `src/platform/` | 桌面/Web 两套 `PlatformApi` 实现 | 在现有 `api.ts` 上抽取 |
| `src/workers/render.worker.ts` | WASM 预览 worker，避免阻塞 UI | 新建 |
| `src-tauri` | 现有桌面壳 | 改为依赖 `crates/shared`，行为不变 |
| `xtask` | 资产生成清单/缩略图、TS 类型导出 | 新建 |

### 技术选型

| 决策点 | 选择 | 理由 |
|---|---|---|
| 本地预览 | Rust core → WASM，在 Web Worker 中运行 | 复用同一引擎；worker 避免 1s 级渲染卡 UI |
| 服务端 | Rust + axum + tokio | 与 core 同语言，直接复用；部署简单 |
| 任务状态 | SQLite（sqlx） | 首版单机足够；任务/限额/审计可持久化，后续可换 Postgres |
| 对象存储 | OpenDAL：本地 fs / 阿里云 OSS | 开发零依赖，生产切 OSS 不改业务代码 |
| 队列 | 进程内 tokio 信号量 + SQLite 状态 | 首版不引入 Redis；重启可恢复/标记失败，后续再换 MQ |
| docx 底图 | LibreOffice headless 转 PDF，进程隔离 | 与桌面 Word/PowerShell 路径对齐；避免自己实现排版 |
| PDF 栅格化 | 现有 pdfium | 与桌面一致，表格/文字框提取逻辑复用 |
| 类型契约 | `crates/shared` + ts-rs 生成 TS | 防止 Rust/TS 参数漂移 |
| 授权 | `Entitlement` trait，v1 `AllowAll` | 后续接淘宝激活码/额度不改导出流程 |
| 静态资源 | 构建期生成 manifest + 缩略图，原图放 OSS/CDN | 17MB 背景不塞进首屏；字体懒加载 |

### 关键边界

- 浏览器只做**预览**；最终 PDF/PNG 打包在服务端完成。这样密钥、额度、字体版权和内存都可控。
- 桌面端继续走 Tauri 本地渲染；Web 端走 WASM 预览 + 服务端导出；两端共用 `crates/core` 与 `crates/shared`。
- 首版不做账号；用匿名会话 Cookie 绑定上传/任务，下载 URL 短期签名。

## 二、核心数据结构与接口

### 1. 共享参数模型（`crates/shared`）

把现有 `src-tauri/src/params.rs` 的 `UiParams` 抽到共享 crate，桌面/Web/服务端共用；TS 类型由 `ts-rs` 生成，避免两端漂移。

```rust
// crates/shared/src/params.rs
pub struct UiParams {
    pub font_path: String,          // 桌面=文件路径；Web=asset://font/<id>
    pub background_path: String,    // 桌面=文件路径；Web=asset://image/<id>
    pub background_pages: Vec<String>,
    pub font_size: f32,
    pub word_spacing: f32,
    pub line_spacing: f32,
    pub word_spacing_sigma: f32,
    pub line_spacing_sigma: f32,
    pub font_size_sigma: f32,
    pub perturb_x_sigma: f32,
    pub perturb_y_sigma: f32,
    pub perturb_theta_sigma: f32,
    pub margin_top: f32,
    pub margin_bottom: f32,
    pub margin_left: f32,
    pub margin_right: f32,
    pub fill: String,               // #RRGGBB
    pub miswrite_rate: f32,
    pub miswrite_mode_index: u8,
    pub miswrite_strikeout_style_index: u8,
    pub text: String,
    pub math_enabled: bool,         // 保留字段用于预设兼容；Web 忽略并提示
    pub paragraphs: Vec<UiParagraph>,
    pub regions: Vec<UiRegion>,
    pub shapes: Vec<UiShape>,
    pub roles: Vec<UiHandwritingRole>,
    pub end_chars: String,
    pub start_chars: String,
    pub bounds_visible: bool,
    pub bounds_color: String,
}
```

`UiParagraph / UiTextRun / UiRegion / UiShape / UiHandwritingRole` 原样迁移；`math_enabled=true` 时 Web 返回警告 `MATH_UNSUPPORTED_WEB`，按普通文本渲染。

### 2. 资源抽象（`crates/core`）

新增统一资源提供者，替换引擎内部直接读写文件：

```rust
pub trait ResourceProvider: Send + Sync {
    fn read(&self, uri: &str) -> Result<Vec<u8>, ResourceError>;
}

pub struct FsProvider;        // 桌面 / 服务端临时文件
pub struct MemoryProvider;    // WASM：HashMap<String, Vec<u8>>
```

引擎入口扩展为“带 provider”的版本，现有 API 保留给桌面：

```rust
impl DefaultEngine {
    pub fn new(seed: u64) -> Self;                              // FsProvider
    pub fn with_provider(seed: u64, p: Arc<dyn ResourceProvider>) -> Self;
}

pub fn render_preview_with(p: &dyn ResourceProvider, params: &HandwritingParams, seed: u64)
    -> Result<RgbaImage, EngineError>;
pub fn render_all_pages_preview_with(...) -> Result<Vec<RgbaImage>, EngineError>;
pub fn export_pdf_bytes_with(p: &dyn ResourceProvider, params: &HandwritingParams, seed: u64)
    -> Result<Vec<u8>, EngineError>;
pub fn export_png_pages_with(...) -> Result<Vec<Vec<u8>>, EngineError>;
```

`FontFace::load_with(provider, uri, size)`、背景加载从 `image::open(path)` 改为 `provider.read(uri)` + `image::load_from_memory`；`docx_io` 增加 `load_paragraphs_from_bytes(bytes, font_size)`。

### 3. 页面计划与流式导出

现有 `export_pdf` 先把所有页渲染成 `Vec<RgbaImage>`，100 页会占数 GB。新增“先排版、后逐页渲染”的中间层：

```rust
pub struct PagePlan {
    pub index: usize,
    pub width: u32,
    pub height: u32,
    pub background_uri: String,
    pub page_seed: u64,             // mix(seed, page_index)
    // 该页的排版结果、区域、角色、形状
}

pub fn plan_pages(p: &dyn ResourceProvider, params: &HandwritingParams)
    -> Result<Vec<PagePlan>, EngineError>;

pub fn render_planned_page(p: &dyn ResourceProvider, plan: &PagePlan)
    -> Result<RgbaImage, EngineError>;
```

用途：

- Web 预览：只渲染当前页 ± 1 页，避免百页内存；页码总数来自 `plan_pages`。
- 服务端 PDF/PNG 导出：逐页 `render_planned_page` → 写入 PDF/ZIP → 释放该页，内存恒定。
- 桌面端：`render_pages` 内部改为 plan + 逐页渲染，行为不变。

**一致性关键**：`page_seed = mix(seed, page_index)`。现有实现若使用顺序 RNG，单独渲染第 N 页会与全量渲染不一致；必须改成每页独立派生种子。

### 4. WASM 接口（`crates/wasm`）

```rust
#[wasm_bindgen]
pub struct Renderer { /* MemoryProvider + 版本 */ }

#[wasm_bindgen]
impl Renderer {
    #[wasm_bindgen(constructor)]
    pub fn new() -> Renderer;

    pub fn put_asset(&mut self, uri: &str, bytes: &[u8]);
    pub fn clear_assets(&mut self);

    /// 返回单页 PNG 字节
    pub fn render_page_preview(&self, params_json: &str, page: usize, seed: u64)
        -> Result<Vec<u8>, JsValue>;

    /// 返回 { pageCount, pages: [{ png: Uint8Array, width, height }] }（当前页附近）
    pub fn render_preview(&self, params_json: &str, seed: u64)
        -> Result<JsValue, JsValue>;

    /// docx 段落解析（本地，不上传）
    pub fn parse_docx(&self, bytes: &[u8], font_size: f32)
        -> Result<String, JsValue>;
}
```

### 5. Web Worker 协议

```ts
type WorkerRequest =
  | { id: number; type: "putAsset"; uri: string; bytes: ArrayBuffer }
  | { id: number; type: "clearAssets" }
  | { id: number; type: "renderPreview"; params: UiParams; seed: number }
  | { id: number; type: "renderPage"; params: UiParams; page: number; seed: number }
  | { id: number; type: "parseDocx"; bytes: ArrayBuffer; fontSize: number };

type WorkerResponse =
  | { id: number; ok: true; pageCount?: number;
      pages?: { png: ArrayBuffer; width: number; height: number }[];
      warnings?: RenderWarning[]; docx?: DocxImportOutput }
  | { id: number; ok: false; error: { code: string; message: string } };
```

- 请求/响应都用 `ArrayBuffer`，通过 transfer list 转移，避免 structured clone 复制。
- 主线程把 PNG 字节转成 `Blob URL`；新预览生成后撤销旧 URL。
- 字体/背景按 `sha256` 缓存，重复预览不重复传输。

### 6. PlatformApi（前端统一接口）

```ts
export interface PlatformApi {
  listAssets(): Promise<AssetManifest>;
  renderPreview(params: UiParams): Promise<{ pages: PreviewPage[]; warnings: RenderWarning[] }>;
  exportPdf(params: UiParams): Promise<ExportHandle>;
  exportPngZip(params: UiParams): Promise<ExportHandle>;
  importDocx(file: File, fontSize: number): Promise<DocxImportOutput>;
  importDocument(file: File, opts: ImportOptions): Promise<ImportHandle>;
  loadPreset(file: File): Promise<UiParams>;
  savePreset(params: UiParams, name: string): Promise<Blob>;
  onExportProgress(cb: (p: ExportProgress) => void): () => void;
}
```

- `desktop` 实现：包一层现有 Tauri `api.ts`，行为不变。
- `web` 实现：WASM worker + REST API。
- 页面/组件只依赖 `PlatformApi`，不再直接 import Tauri。

### 7. 服务端 API DTO

```rust
pub struct UploadResponse { pub id: String, pub kind: UploadKind, pub size: u64, pub sha256: String, pub expires_at: String }

pub struct ImportRequest { pub kind: ImportKind, pub upload_id: String, pub extract_regions: bool, pub mode: ImportMode }
pub struct ImportJob {
    pub id: String, pub status: JobStatus, pub progress: u8,
    pub pages: Vec<PageRef>, pub regions: Vec<UiRegion>,
    pub doc_font_family: Option<String>, pub error: Option<ApiError>,
}

pub struct ExportRequest {
    pub format: ExportFormat,       // Pdf | PngZip
    pub params: UiParams,
    pub seed: u64,
    pub assets: Vec<AssetBinding>,  // uri -> Builtin{id} | Upload{id}
}
pub struct ExportJob {
    pub id: String, pub status: JobStatus, pub progress: u8,
    pub download_url: Option<String>, pub expires_at: Option<String>, pub error: Option<ApiError>,
}

pub enum AssetSource { Builtin { id: String }, Upload { id: String } }
pub struct AssetBinding { pub uri: String, pub source: AssetSource }
```

### 8. 授权与限额接口

```rust
pub trait Entitlement: Send + Sync {
    fn authorize(&self, req: &ExportRequest) -> Result<ExportQuota, ApiError>;
}
pub struct AllowAll; // v1：不限页数，仅受 N9 限额
pub struct ExportQuota { pub max_pages: usize }
```

后续接淘宝激活码时，新增 `KeyEntitlement`，在 `authorize` 内查密钥/额度；导出流程与前端不变。

### 9. 错误码

统一 `{ code, message, detail? }`，前后端共用：

`PARAM_INVALID`、`FONT_INVALID`、`ASSET_NOT_FOUND`、`UNSUPPORTED_TYPE`、`UPLOAD_TOO_LARGE`、`TOO_MANY_PAGES`、`PDF_ENCRYPTED`、`PDF_CORRUPT`、`DOC_CONVERT_FAILED`、`RENDER_TIMEOUT`、`QUEUE_FULL`、`RATE_LIMITED`、`ENTITLEMENT_REQUIRED`、`STORAGE_ERROR`、`INTERNAL`。

## 三、模块设计与数据流

### 1. 模块职责与依赖

```
crates/shared  ──依赖──> crates/core        （UiParams → HandwritingParams、DTO、错误码）
crates/wasm    ──依赖──> crates/core + shared
crates/server  ──依赖──> crates/core + shared
src-tauri      ──依赖──> crates/core + shared
src/           ──依赖──> PlatformApi（不直接依赖 Tauri / WASM）
```

依赖单向，无环。`crates/core` 不感知 UI、HTTP、文件系统布局。

#### `crates/core`（改造）

- **职责**：排版、扰动、区域、角色、形状、docx 解析、PDF 导入/导出、页面计划。
- **新增**：`ResourceProvider`、`PagePlan`、`plan_pages`、`render_planned_page`、`export_pdf_bytes_with`、`export_png_pages_with`、`docx_io::load_paragraphs_from_bytes`。
- **feature**：
  - `native`（默认）：`pdfium` + `parallel` + 文件系统资源。
  - `wasm`：关闭 pdfium、rayon、`std::thread::scope`；使用 `MemoryProvider` 与 `web-time`。
- **关键改造**：所有 `std::fs::read`、`image::open`、`FontFace::load(path)` 改为经 `ResourceProvider`；`doc_render` 模块整体在 `feature = "pdfium"` 下编译。

#### `crates/shared`

- **职责**：`UiParams`、`DocxImportOutput`、`ImportJob`、`ExportJob`、`AssetManifest`、`ApiError`、错误码。
- **接口**：`UiParams::to_engine()` / `from_engine()`，与现有 `src-tauri/params.rs` 行为一致。
- **TS 生成**：`ts-rs` 输出 `src/generated/api.ts`；CI 校验生成文件无 diff。

#### `crates/wasm`

- **职责**：wasm-bindgen 外壳、`MemoryProvider`、预览渲染、docx 解析。
- **接口**：`Renderer::{put_asset, clear_assets, render_preview, render_page_preview, parse_docx}`。
- **不负责**：PDF 导入、PDF 导出、文件系统、账号。

#### `crates/server`

- **职责**：上传、导入任务、导出任务、存储、限额、授权、清理、指标。
- **模块**：
  - `routes/`：assets、uploads、imports、exports、health。
  - `middleware/`：匿名会话、请求 ID、限流、错误映射。
  - `services/upload`：类型/大小/哈希校验，临时存储。
  - `services/import`：docx→PDF（LibreOffice）、PDF 栅格化（pdfium）、高亮/表格区域提取。
  - `services/export`：页面计划、逐页渲染、PDF/ZIP 组装、上传产物。
  - `services/storage`：OpenDAL 抽象，本地 fs / OSS。
  - `services/entitlement`：`AllowAll`，预留 `KeyEntitlement`。
  - `jobs/queue`：tokio 信号量 + SQLite 状态；启动时把 Running 标记为 Failed。
  - `services/cleanup`：定时删除过期上传、导入页图、导出文件。

#### `src/platform`（前端适配）

- **职责**：把现有 store/components 与桌面/Web 解耦。
- **接口**：`PlatformApi`（见第二节）。
- **实现**：
  - `desktop.ts`：包装现有 Tauri `api.ts`。
  - `web/`：REST 客户端 + Worker RPC + 资产缓存 + 导出轮询。
- **组件改动**：只替换文件选择、预览图 URL、导出进度来源；编辑器/框选/角色/形状 UI 不变。

#### `xtask`

- **职责**：扫描 `backgrounds/`、`presets/`、字体清单，生成 `assets-manifest.json`、缩略图、SHA256、许可证元数据；调用 `ts-rs` 生成 TS 类型。
- **产物**：`web-assets/` 与 `src/generated/api.ts`。

### 2. 预览数据流（浏览器本地）

1. 应用启动，`PlatformApi.listAssets()` 取 manifest；字体画廊只加载缩略样张。
2. 用户选字体/背景；`assets.ts` 按 `sha256` 从 Cache Storage 取文件，未命中则下载。
3. 把字体/背景字节 `putAsset("asset://font/<id>", bytes)`、`putAsset("asset://image/<id>", bytes)` 传入 Worker。
4. `buildParams()` 生成 `UiParams`，字体/背景字段使用 `asset://` URI。
5. Worker 调 `plan_pages` 得到页数与 `PagePlan`，只渲染当前页 ±1；返回 PNG 字节。
6. 主线程生成 Blob URL，store 更新预览页；旧 URL 撤销。
7. 用户连续调参：300ms debounce + 请求序号，只采纳最新结果；过期结果丢弃。

**一致性关键**：`PagePlan` 内携带 `page_seed = mix(seed, page_index)`；逐页渲染与全量导出都用同一派生规则，保证“第 3 页预览”和“导出 PDF 第 3 页”逐像素一致。

### 3. docx 段落导入（本地，不上传）

1. 用户选择 docx，前端读取为 `ArrayBuffer`。
2. 发送 `parseDocx` 给 Worker。
3. Worker 调 `docx_io::load_paragraphs_from_bytes`，返回 `DocxImportOutput`。
4. 前端弹出“全文手写 / 打印手写混排”选择，合并到编辑器段落与角色。
5. 若文档含高亮，按现有规则映射角色 1/2。

隐私优势：docx 段落解析完全在浏览器内完成。

### 4. 文档底图导入（服务端）

1. 前端 `POST /api/uploads` 上传 PDF/docx，得到 `upload_id`。
2. `POST /api/imports { kind, uploadId, extractRegions, mode }`，返回 `jobId`。
3. 服务端任务：
   - docx：LibreOffice headless 转 PDF（进程隔离、超时、无网络）。
   - PDF/docx→PDF：pdfium 逐页栅格化（200 DPI）。
   - 调 core 的 `detect_highlight_boxes`、`extract_pdf_page_chars`、`combine_page_regions_with_role_map` 提取区域与表格。
   - 页图上传对象存储，返回 `PageRef { url, width, height }` 与 `UiRegion[]`。
4. 前端轮询 `GET /api/imports/{id}`，拿到页图 URL 与区域。
5. 前端下载页图字节，`putAsset("asset://page/<job>/<i>", bytes)`；`backgroundPages` 填这些 URI。
6. 后续预览完全本地（WASM），不再依赖服务端；导出时服务端复用同一导入任务的页图，或由前端重新上传原始文档。

**删除策略**：导入页图与上传文件 1 小时后清理；导出任务若引用已过期导入，提示重新导入。

### 5. 导出数据流（服务端）

1. 前端确保所有非内置资源已有 `upload_id`（字体、背景、原始文档）。
2. `POST /api/exports { format, params, seed, assets }`。
3. 服务端：
   - 匿名会话校验 + 限流。
   - `Entitlement::authorize`（v1 `AllowAll`；后续校验密钥/额度）。
   - 创建 `ExportJob`，入队。
4. Worker：
   - 解析 `AssetBinding`：内置资源读服务器资产目录，上传资源读临时存储。
   - `plan_pages` → 逐页 `render_planned_page`。
   - PDF：每页图像写入 `printpdf` 后立即释放；ZIP：每页 PNG 写入 zip 流后释放。
   - 产物上传对象存储，更新任务状态与签名下载 URL。
5. 前端轮询 `GET /api/exports/{id}`；成功后自动触发下载，失败显示错误码与重试。

**内存策略**：全程逐页处理，内存上限约等于“单页 300 DPI 图像 + 压缩缓冲”，不随页数线性增长。

### 6. 预设与资产

- 内置预设由 `xtask` 生成 manifest；Web 直接下拉选择。
- 用户预设：浏览器下载 JSON / 上传 JSON；与桌面 v2 格式一致。
- 字体/背景：内置资源走 OSS/CDN；用户上传资源只在会话内有效，不进入公共缓存。
- 形状不写入预设（与桌面一致）。

### 7. 桌面端兼容路径

- `src-tauri` 改为依赖 `crates/shared`，`UiParams` 定义不再重复。
- 桌面 `PlatformApi` 仍调用现有 Tauri 命令；导出仍写本地文件。
- 新增的 `PagePlan` / 逐页渲染在桌面内部生效，用户行为不变。
- CI 继续跑现有桌面测试；新增“桌面 vs Web 同一 fixture”一致性测试。

### 8. 失败与恢复

| 场景 | 行为 |
|---|---|
| WASM 渲染失败 | Worker 返回错误码；前端错误横幅；保留上一张预览 |
| 字体损坏 | `FONT_INVALID`；提示更换字体 |
| 服务端不可用 | 本地预览可用；导出提示“服务暂不可用，可重试” |
| 导出超时/队列满 | `RENDER_TIMEOUT` / `QUEUE_FULL`；任务可重试 |
| 导入转换失败 | `DOC_CONVERT_FAILED`；建议另存 PDF 后重试 |
| 下载链接过期 | 重新请求任务状态，换取新签名 URL |
| 页面刷新 | 匿名会话 Cookie 保留任务归属；未完成任务可继续查询 |

## 四、文件组织、技术决策与风险

### 1. 文件组织

```
Handwriting-sim-rs/
├── Cargo.toml                       # workspace 增加 shared / wasm / server / xtask
├── crates/
│   ├── core/                        # 现有渲染核心（改造）
│   │   ├── Cargo.toml               # feature: native / wasm / pdfium / parallel
│   │   ├── build.rs                 # wasm 目标跳过 pdfium 嵌入
│   │   └── src/core/
│   │       ├── resource.rs          # 新增：ResourceProvider / FsProvider
│   │       ├── plan.rs              # 新增：PagePlan / plan_pages / page_seed
│   │       ├── engine.rs            # 改造：provider、逐页渲染、流式导出
│   │       ├── font.rs              # 改造：load_with(provider, uri, size)
│   │       ├── doc_render.rs        # 仅在 feature = "pdfium" 下编译
│   │       ├── docx_io.rs           # 新增 load_paragraphs_from_bytes
│   │       └── presets.rs           # 桌面保留；Web 走 shared/manifest
│   ├── shared/                      # 新增：跨端契约
│   │   └── src/{lib,params,api,assets,error}.rs
│   ├── wasm/                        # 新增：wasm-bindgen 外壳
│   │   └── src/lib.rs
│   ├── server/                      # 新增：axum 渲染服务
│   │   └── src/
│   │       ├── main.rs
│   │       ├── config.rs
│   │       ├── routes/{assets,uploads,imports,exports,health}.rs
│   │       ├── middleware/{session,request_id,rate_limit}.rs
│   │       ├── services/{upload,import,export,storage,entitlement,cleanup}.rs
│   │       ├── jobs/{queue,worker}.rs
│   │       └── models/{job,api_error}.rs
│   └── xtask/                       # 新增：资产清单/缩略图/TS 类型
│       └── src/main.rs
├── src/                             # 现有 Vue 前端（改造）
│   ├── platform/
│   │   ├── types.ts                 # PlatformApi 接口
│   │   ├── index.ts                 # 按 VITE_TARGET 选择实现
│   │   ├── desktop.ts               # 包装现有 Tauri api
│   │   └── web/{api,renderClient,assets,session,exports}.ts
│   ├── workers/render.worker.ts     # 新增：WASM 预览 worker
│   ├── generated/api.ts             # ts-rs 生成，勿手改
│   ├── api.ts                       # 改为 re-export platform
│   ├── types.ts                     # 改为 re-export generated + UI 专有类型
│   ├── store.ts                     # 路径 → asset URI；增加 pageCount/导入导出状态
│   └── components/
│       ├── FontGallery.vue          # 新增：字体画廊与样张
│       ├── ExportProgress.vue       # 新增：导出阶段/进度
│       ├── ImportProgress.vue       # 新增：文档转换/栅格化进度
│       └── ...                      # 其余组件基本不动
├── src-tauri/                       # 现有桌面壳
│   └── src/params.rs                # 删除；改用 crates/shared
├── web-assets/                      # 生成物，不提交字体原文件
│   ├── backgrounds/                 # 从 backgrounds/ 复制并压缩缩略图
│   ├── presets/
│   ├── fonts/                       # OFL 字体（gitignore，脚本下载）
│   └── manifest.json
├── scripts/
│   ├── fetch-fonts.mjs              # 下载 OFL 字体并校验 SHA256
│   └── build-web.mjs                # wasm + vite + 资产清单
├── deploy/
│   ├── Dockerfile.web               # Nginx + dist-web + web-assets
│   ├── Dockerfile.api               # Rust + pdfium + LibreOffice
│   ├── nginx.conf
│   └── docker-compose.yml
└── docs/specs/web-mvp/
    ├── spec.md
    ├── plan.md
    ├── task.md
    └── checklist.md
```

**前端不拆成独立 Web 工程**：继续使用根目录 Vue 应用，用 `VITE_TARGET=desktop|web` 选择平台适配器，避免复制 3200 行 store 和全部组件。Web 构建输出 `dist-web/`，不把 17MB 背景塞进 Tauri 产物。

### 2. 技术决策

| 决策点 | 选择 | 放弃的方案与理由 |
|---|---|---|
| 前端组织 | 单 Vue 应用 + `PlatformApi` 适配 | 拆成两个前端会复制 store/组件，双端行为易漂移 |
| 本地预览 | WASM + Web Worker | 主线程渲染会卡 UI；纯服务端预览延迟高、成本高 |
| PDF 导出 | 服务端逐页流式渲染 | 浏览器多页 300 DPI 内存不可控；服务端可控密钥/额度 |
| 资源访问 | `ResourceProvider` trait | 直接给 WASM 做虚拟文件系统会侵入引擎；trait 更小 |
| 页面一致性 | `PagePlan` + `page_seed = mix(seed, page)` | 现有顺序 RNG 无法单独渲染第 N 页；必须改成每页独立种子 |
| 任务状态 | SQLite + 进程内队列 | 首版上 Redis/Postgres 运维过重；接口保留替换空间 |
| 对象存储 | OpenDAL（fs / OSS） | 直接绑 OSS SDK 会让本地开发依赖云账号 |
| docx 底图 | LibreOffice headless | 自研 docx 排版无法覆盖表格/浮动对象；Word COM 仅 Windows |
| 参数契约 | `crates/shared` + ts-rs | 手写两份 Rust/TS 类型必然漂移 |
| 授权 | `Entitlement` trait，v1 AllowAll | 首版不收费；后续接密钥不改导出链路 |
| 会话 | 匿名 HttpOnly Cookie | 首版不做账号；仍需绑定上传/任务归属 |
| 资产 | 内置 manifest + 用户上传 | 只内置字体无法满足“用自己的字”；只上传则首次体验差 |
| 导出格式 | PDF + PNG ZIP | 首版不做 SVG/DOCX 回写，避免范围膨胀 |

### 3. 关键风险与缓解

| 风险 | 影响 | 缓解 |
|---|---|---|
| WASM 运行时限制（`Instant`、rayon 线程、随机熵） | 预览崩溃或结果不一致 | wasm feature 关闭 rayon；用 `web-time`；种子由 JS `crypto.getRandomValues` 传入 |
| 中文字体体积 10–20MB | 首屏慢、移动端内存高 | 字体懒加载 + Cache Storage + 最多缓存 2–3 款；画廊只加载样张 |
| 百页 300 DPI 内存 | 服务端 OOM | `PagePlan` + 逐页渲染/写入/释放；限制单次 100 页；并发信号量 |
| LibreOffice 转换质量/安全 | 版式差异、恶意文档 | 进程隔离、非 root、超时、无网络；产品提示优先上传 PDF |
| 桌面/Web 输出不一致 | 用户信任下降 | 同一 core、同一 `page_seed`；golden fixture 对比（坐标 ≤1px） |
| 预设/类型漂移 | 双端导入失败 | ts-rs 生成 + JSON v2 契约测试 + CI diff |
| 匿名会话被滥用 | 服务器成本 | IP/会话限流、单日页数限额、签名下载 URL、过期清理 |
| ICP 备案周期 | 上线延迟 | 提前准备域名/主体资料；开发期用香港或本地环境 |
| 字体/背景版权 | 下架/索赔 | 只收 OFL/明确可商用；manifest 记录 SPDX 与来源；用户上传免责声明 |
| Tauri 回归 | 桌面用户受影响 | `crates/shared` 迁移后跑全量桌面测试；CI 三平台 |
| 部署镜像过大 | 构建慢、发布重 | 多阶段构建；LibreOffice 独立层；静态资源走 OSS/CDN |

### 4. 测试与 CI

- **core**：现有单元/集成测试 + 新增 `plan_pages`、逐页渲染、流式 PDF、`load_paragraphs_from_bytes`。
- **一致性**：固定参数/种子/字体的 golden fixture，对比桌面原生与 WASM 输出（页数、坐标、像素差异阈值）。
- **server**：上传校验、任务状态机、限额、签名 URL、清理任务；用本地 fs 存储；LibreOffice 用可选 CI job。
- **web**：`vue-tsc` + Vitest（worker RPC、store 适配）+ Playwright 冒烟（预览、docx 段落导入、导出 PDF、预设导入导出）。
- **CI**：桌面三平台测试、`wasm32` check/build、Web 构建、server 测试；ts-rs 生成文件 diff 检查。

### 5. 前置条件

- 当前工作区有未提交的公式（math）WIP（`models.rs`、`core/math/`）。Web 首版不包含公式，实施前先确保主干可编译，并把 math 代码与 Web 构建隔离，避免把未稳定依赖带进 WASM。
- 准备国内云账号、域名、ICP 备案主体资料；准备 OSS Bucket 与 HTTPS 证书。
- 确认首批 OFL 字体清单与许可证文件；字体文件不直接提交仓库，由脚本下载并校验。



