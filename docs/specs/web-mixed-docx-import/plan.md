# Web 混合填空模式 DOCX 导入修复 Plan

## 架构概览

本次修复只调整 Web 应用链路，分为四层：

1. **解析层（WASM / 服务端共用核心）**
   - 将 `Handwriting-sim-rs` 中已完成的 `docx_io` 解析修复同步到 Web WASM 的工作树 `crates/core`，重新构建 WASM 包并替换 `web/src/wasm/pkg`。
   - 修复覆盖：`styles.xml` 与 `docDefaults` 字体继承、`w:shd` 底纹/段落底纹识别、近黑正文颜色不分配手写角色、白色底纹忽略、灰色底纹归打印体。
   - 解析输出 `DocxImportOutput { paragraphs, docFontFamily }` 的接口形状不变；混合模式下的分类结果通过现有 `UiTextRunStyle.roleId / printed / highlight / fill / fontFamily` 表达。
   - 服务端 `render-worker` 直接依赖 `Handwriting-sim-rs/crates/core`，不新增解析逻辑，只需保证构建使用的是修复后的核心代码。

2. **印刷字体解析层（Web 新增）**
   - 新增本机字体适配器和印刷字体解析器：
     - 仅当用户选择“混合填空模式”且文档确有打印体 run 时，才检测并调用 `window.queryLocalFonts()` 申请权限。
     - 按 run 字体族、文档默认字体族的顺序匹配本机字体；命中后读取字体字节，校验 sfnt 格式与体积，注册为受控的 `local-font://` 资源 URI。
     - 未支持、被拒绝、无匹配、字节不可用或超限时，回退到内置印刷字体 `asset://font/noto-serif-sc`，不阻塞导入。
   - 本机字体元数据、授权结果与字节全部保存在模块内存中，不写入 manifest、不进入手写字体列表、不用于公共资产库。

3. **内置印刷字体资产层（前后端清单）**
   - 在 `backend/internal/handwriting/assets/builtin` 中新增 Noto Serif SC（OFL）字体文件、预览图和许可证文本。
   - 背景清单增加独立的 `printFonts` 数组，不复用会被数据库字体源整体替换的 `fonts` 数组；前端手写字体列表仍只读取 `fonts`。
   - 后端清单接口对 `printFonts` 执行与 `fonts` 相同的公开地址改写；文件通过现有 `/api/assets/files/...` 嵌入资源服务提供。
   - 前端资产读取逻辑同时支持 `fonts` 与 `printFonts` 的 `asset://font/<id>` 查找；导出时沿用现有资产上传绑定链路，把实际使用的字体字节随任务上传。

4. **导入与导出绑定层**
   - `store.ts` 的 `importDocx` 与 `importDocxToDraft` 共用新的混合模式印刷字体绑定逻辑：为每个打印体 run 写入明确的 `fontPath`，为 Role 1 写入明确的 `fontPath`，不再让打印体回落到主手写字体。
   - 纯手写模式、未标记文档、手写角色与既有导出流程保持不变。
   - 导出时 `collectAssetUris` 已覆盖 Role 1 与 run 的 `fontPath`；只需要让 `readBytes`、`assetKind`、`assetLabel`、`assetFileName` 识别 `local-font://` 和 `printFonts` 即可。预览与导出读取同一份内存/缓存字节，保证 PDF/PNG 与预览一致。

## 核心数据结构

### AssetManifest（扩展）

`crates/shared/src/assets.rs` 与 `web/src/generated/AssetManifest.ts` 保持同步：

```ts
type AssetManifest = {
  version: number;
  fonts: Array<FontAsset>;          // 仅手写字体/现有字体资产
  backgrounds: Array<BackgroundAsset>;
  presets: Array<PresetAsset>;
  printFonts?: Array<FontAsset>;    // 印刷体兜底字体，不进入手写字体选择器
};
```

后端 `manifest.json` 增加 `printFonts: [ { id: "noto-serif-sc", name: "思源宋体", family?: "Noto Serif SC", fileUrl: "/api/assets/files/fonts/noto-serif-sc/NotoSerifSC-Regular.otf", previewUrl: "/api/assets/files/fonts/noto-serif-sc/preview.png", tags: ["print", "OFL"], license: { name, url, spdx: "OFL-1.1" }, sha256, size } ]`。

Rust 侧 `AssetManifest` 使用 `#[serde(default)] pub print_fonts: Vec<FontAsset>`，兼容旧清单；ts-rs 重新导出类型。

### LocalFontDescriptor / LocalFontEntry

新增于 `web/src/platform/web/localFonts.ts`：

```ts
interface LocalFontDescriptor {
  family: string;
  fullName: string;
  postscriptName: string;
  style?: string;
}

interface LocalFontEntry extends LocalFontDescriptor {
  uri: string;      // 例：local-font://NotoSerifSC-Regular.otf
  bytes: Uint8Array;
  ext: "ttf" | "otf" | "ttc";
}
```

`LocalFontEntry` 注册在模块级 `Map<uri, LocalFontEntry>`，仅当前页面会话有效。后端上传大小上限为 `30 << 20`，解析层使用同一上限拒绝过大的本机字体并回退内置字体。

### PrintFontBinding

新增于 `web/src/platform/web/printFonts.ts`：

```ts
interface MixedPrintFontBinding {
  rows: UiParagraph[];              // 仅更新打印体 run 的 fontPath
  roleDefaultUri: string;           // Role 1 使用的印刷字体 URI
  hasPrintedRuns: boolean;
  usedLocalFont: boolean;
}
```

`roleDefaultUri` 默认是 `asset://font/noto-serif-sc`；若文档默认字体在本机匹配成功则为对应的 `local-font://` URI。

### 关键函数接口

```ts
// localFonts.ts
function isLocalFontAccessSupported(): boolean;
async function loadLocalFontDescriptors(): Promise<LocalFontDescriptor[] | null>;
function matchLocalFontDescriptor(candidates: string[], descriptors: LocalFontDescriptor[]): LocalFontDescriptor | undefined;
async function readLocalFontBytes(desc: LocalFontDescriptor): Promise<{ bytes: Uint8Array; ext: "ttf" | "otf" | "ttc" } | null>;
function registerLocalFont(desc: LocalFontDescriptor, bytes: Uint8Array, ext: "ttf" | "otf" | "ttc"): string;
function getLocalFontEntry(uri: string): LocalFontEntry | undefined;

// printFonts.ts
const BUILTIN_PRINT_FONT_URI = "asset://font/noto-serif-sc";
async function bindMixedPrintFonts(rows: UiParagraph[], docFontFamily: string | null): Promise<MixedPrintFontBinding>;

// assets.ts
function findManifestFont(manifest: AssetManifest, id: string): FontAsset | undefined; // fonts + printFonts
```

## 模块设计

### 1. 解析核心同步与 WASM 重构建

**职责：** 使 Web WASM 解析器具备与 `Handwriting-sim-rs` 相同的 DOCX 混合模式识别能力。

**改动：**
- 将 `Handwriting-sim-rs/crates/core/src/core/docx_io.rs` 中解析相关改动同步到 `.worktrees/web-mvp/crates/core/src/core/docx_io.rs`（字体继承、`w:shd`、段落底纹、近黑色判断、白色底纹忽略）。
- 不改 `crates/wasm/src/lib.rs` 的 `parse_docx` 导出签名。
- 使用 `wasm-pack build --target web` 重新生成 WASM 包，复制生成物到 `web/src/wasm/pkg/`。
- 服务端 `render-worker` 继续通过路径依赖使用 `Handwriting-sim-rs/crates/core`，确保构建时包含同一份修复。

**依赖：** 无前端依赖。

### 2. 本机字体适配器 `localFonts.ts`

**职责：** 封装 Local Font Access API、权限结果缓存、字体匹配与字节注册。

**对外接口：**
- `isLocalFontAccessSupported()`：检查 `window.queryLocalFonts` 是否存在。
- `loadLocalFontDescriptors()`：模块级缓存首次查询结果；不支持返回 `null`，用户拒绝或 API 异常捕获后返回 `null`，不抛错。查询到的 `FontData` 元数据转换为 `LocalFontDescriptor`，并保留原对象以按需调用 `blob()`。
- `matchLocalFontDescriptor(candidates, descriptors)`：使用与现有手写字体匹配一致的别名组和规范化策略（中文/英文别名、去空格与常见后缀、包含关系），优先精确匹配 `family/fullName/postscriptName`，再做别名组匹配。
- `readLocalFontBytes(desc)`：读取 `blob()`，拒绝空数据、超过 `30 MiB`、以及非 sfnt 格式（`ttf`/`otf`/`ttc` 魔数；`woff`/`woff2` 不接收）。返回字节与扩展名，失败返回 `null`。
- `registerLocalFont()`：根据 `postscriptName || fullName || family` 生成稳定、URL 安全的 `local-font://<名称>.<ext>` URI，登记到内存表。
- `getLocalFontEntry(uri)`：供 `api.web.ts` 的 `readBytes` 使用。

**依赖：** 无；不依赖 store。浏览器类型声明放在同文件，不污染全局。

### 3. 印刷字体解析器 `printFonts.ts`

**职责：** 根据解析结果判断是否需要本机字体、完成回退并批量绑定打印体 run。

**`bindMixedPrintFonts` 流程：**
1. 找出打印体 run：`run.style?.printed === true || run.style?.roleId === 1`。
2. 若不存在打印体 run：不调用 `queryLocalFonts`，返回原 rows、`roleDefaultUri = BUILTIN_PRINT_FONT_URI`、`hasPrintedRuns: false`。
3. 若存在打印体 run 且 `isLocalFontAccessSupported()` 为真，调用 `loadLocalFontDescriptors()`（仅一次）；返回 `null` 时直接走内置兜底。
4. 收集候选字体族：所有打印体 run 的 `fontFamily` 与 `docFontFamily`。每个族按 `[runFamily, docFontFamily]` 的顺序尝试匹配本机描述符；读取字节失败则尝试下一候选。
5. 命中本机字体则注册并得到 URI；无命中或读取失败使用 `BUILTIN_PRINT_FONT_URI`。`roleDefaultUri` 优先取 `docFontFamily` 的本机匹配，否则内置兜底。
6. 为每个打印体 run 写入 `style.fontPath`（匹配到的本机 URI，或 `roleDefaultUri`/内置兜底），并保持其 `roleId`、`printed`、`highlight`、`fill` 等其他字段不变；非打印体 run 不动。
7. 整个流程异常捕获后仍返回全部绑定内置兜底的 rows，保证导入不中断。

**依赖：** `localFonts.ts`、生成的 `UiParagraph` 类型。

### 4. 字体匹配公用逻辑

**职责：** 避免现有 `store.ts` 的 `matchSystemFont` 与本地字体匹配各维护一份别名表。

**改动：**
- 将 `FONT_ALIAS_GROUPS`、`normalizeFontStr` 提取到 `web/src/platform/web/fontMatch.ts`。
- `store.ts` 的 `matchSystemFont` 改为使用提取出的别名匹配函数，行为保持不变，仅用于现有字体资产匹配。
- 本地字体匹配使用同一别名组，但匹配对象变为 `LocalFontDescriptor`。

### 5. 导入流程接入 `store.ts`

**职责：** 在 `importDocx` 与 `importDocxToDraft` 中接入打印字体绑定。

**改动要点：**
- 去掉现有混合模式下用 `matchSystemFont` 匹配打印体 run 和 `res.docFontFamily` 的逻辑（该匹配只面向手写字体资产，且常无结果导致回落主字体）。
- 在用户确认混合模式后，调用 `bindMixedPrintFonts(rows, res.docFontFamily)`：
  - 用返回的 `rows` 生成段落；
  - `role1.fontPath = binding.roleDefaultUri`；
  - 动态角色提取与合并逻辑保持不变。
- 用户选择纯手写模式时完全不调用 `bindMixedPrintFonts`，也不触发本机字体权限或读取。
- `importDocxToDraft` 按同样规则处理。

**依赖：** `printFonts.ts`。

### 6. 资产与导出接入 `api.web.ts` / `assets.ts`

**职责：** 让新 URI 在预览与导出中可读取、可标注、可上传绑定。

**改动要点：**
- `platform/web/assets.ts`
  - `findManifestFont(manifest, id)` 同时查找 `fonts` 与 `printFonts`（`printFonts ?? []`）。
  - 现有 `fontBytes` 直接复用。
- `api.web.ts`
  - `readBytes`：
    - `local-font://` 从 `getLocalFontEntry` 取字节，不进入网络 `fetchAssetBytes`；找不到时抛出明确错误（正常情况下不会发生）。
    - `asset://font/<id>` 改用 `findManifestFont`，从 `printFonts` 也能加载。
  - `assetKind`：`local-font://` 明确判定为 `"font"`。
  - `assetLabel`：`asset://font/<id>` 使用 `findManifestFont` 查名称；`local-font://` 显示注册时记录的名称（如 `本机字体 · 宋体`）。
  - `assetFileName`：`local-font://` 生成的 URI 自带扩展名，保留现有文件名清洗逻辑即可。
  - `listSystemFonts` 仍只遍历 `manifest.fonts`，不暴露 `printFonts`。
- 导出链路不改协议：
  - `collectAssetUris` 已收集 `roles[].fontPath`、段落/区域 run 的 `style.fontPath`；绑定后打印字体 URI 会被收集。
  - `runExport` → `ensureAssets` → `readBytes` 拿到字体字节 → `uploadAsset(..., "font", ...)` → `createExport` 绑定 `assets: [{asset_id, uri}]`。
  - `render-worker/src/assets.rs` 按 `uri` 精确重写 `fontPath`，`local-font://` 与 `asset://font/noto-serif-sc` 均可工作，无需修改 worker。

### 7. 后端内置资产与清单

**职责：** 提供可离线/跨浏览器使用的印刷体兜底字体，并保持 manifest 兼容。

**改动：**
- 新增 `backend/internal/handwriting/assets/builtin/fonts/noto-serif-sc/`：
  - `NotoSerifSC-Regular.otf`（OFL 1.1）
  - `preview.png`
  - `OFL.txt`
- `backend/internal/handwriting/assets/builtin/manifest.json` 增加 `printFonts` 数组条目（含 sha256 与 size）。
- `backend/internal/handwriting/api/builtin_assets.go`
  - URL 重写循环加入 `"printFonts"`，与 `fonts` 一致处理 `/api/` 前缀。
  - 字体源替换只影响 `manifest["fonts"]`，不覆盖 `manifest["printFonts"]`。
  - `AssetFile` 已通过嵌入 FS 自动服务新目录，无需额外路由。
- `backend/cmd/font-seed` 不修改：它只读取 `fonts`，印刷字体不进入后台字体库。
- 后端测试 `builtin_assets_test.go` 增加：
  - 未配置公共地址/字体源时原样返回 `printFonts`；
  - 配置 `publicBase` 时 `printFonts` 的 `fileUrl/previewUrl` 被改写；
  - 配置字体 provider 时 `fonts` 被替换但 `printFonts` 保留；
  - `/api/assets/files/fonts/noto-serif-sc/NotoSerifSC-Regular.otf` 可访问。

## 模块交互

### 混合模式导入（支持 Local Font Access）

```
用户选择 docx
  → api.importDocx → wasm parseDocx（修复后的 docx_io）
  → 返回 paragraphs + docFontFamily（roleId/printed/highlight/fill/fontFamily 已分类）
  → 检测到高亮 → 弹出模式选择
  → 用户选“混合填空模式”
  → store: bindMixedPrintFonts(rows, docFontFamily)
      → 存在打印体 run → isLocalFontAccessSupported()
      → queryLocalFonts（首次授权，元数据缓存）
      → 匹配 runFamily/docFamily → blob() → 校验格式/大小 → registerLocalFont
      → 未命中/失败 → BUILTIN_PRINT_FONT_URI
      → 写 run.style.fontPath + 返回 roleDefaultUri
  → store 生成段落与 roles[1].fontPath
  → 预览：render worker putAsset(uri, bytes) → 渲染
  → 导出：collectAssetUris → readBytes(uri) → uploadAsset → render-worker 重写 fontPath
```

### 回退路径

```
不支持 Local Font Access / 权限被拒绝 / API 异常
  → loadLocalFontDescriptors() 返回 null
  → 所有打印体 run 与 Role 1 绑定 asset://font/noto-serif-sc
  → 预览/导出时按需从清单加载内置字体字节，走现有缓存与上传链路
```

### 纯手写路径

```
未检测到高亮/角色标记，或用户选择纯手写
  → 不调用本地字体 API，不读取本机字体字节
  → run 清理与段落/Role 生成沿用现有逻辑
```

## 文件组织

```
Handwriting-sim-web/
├── web/
│   └── src/
│       ├── store.ts                         — importDocx / importDocxToDraft 接入 bindMixedPrintFonts
│       ├── api.web.ts                       — local-font URI 读取、printFonts 查找、标签与类型识别
│       ├── types.ts                         — 如需补充 UI 展示用类型
│       ├── generated/
│       │   └── AssetManifest.ts             — 增加 printFonts 字段
│       ├── platform/web/
│       │   ├── localFonts.ts                — 新增：Local Font Access 封装、匹配、字节注册
│       │   ├── printFonts.ts                — 新增：混合模式打印字体解析与绑定、内置 URI 常量
│       │   ├── fontMatch.ts                 — 新增：从 store 提取的别名组与规范化匹配
│       │   └── assets.ts                    — manifest 字体查找支持 printFonts
│       └── wasm/pkg/                        — 重新构建的 WASM 产物
├── backend/
│   └── internal/handwriting/
│       ├── assets/builtin/
│       │   ├── manifest.json                — 增加 printFonts
│       │   └── fonts/noto-serif-sc/
│       │       ├── NotoSerifSC-Regular.otf
│       │       ├── preview.png
│       │       └── OFL.txt
│       └── api/
│           ├── builtin_assets.go            — printFonts URL 改写
│           └── builtin_assets_test.go       — 清单与文件服务回归测试
└── (Handwriting-sim-rs/.worktrees/web-mvp/) — 同步 docx_io 修复并重建 wasm（产物复制到 web/src/wasm/pkg）
```

## 技术决策

| 决策点 | 选择 | 理由 |
|--------|------|------|
| 解析修复落地方式 | 同步到 Web WASM 工作树并重建 `web/src/wasm/pkg` | Web 预览直接加载预构建 WASM；服务端 worker 复用 rs core，避免两套解析逻辑漂移 |
| 印刷体兜底资产在清单中的位置 | 独立的 `printFonts` 数组 | 现有 `fonts` 可被数据库字体源整体替换，且手写字体选择器读取 `fonts`；独立数组既不丢失兜底字体，也不污染手写字体列表 |
| 内置字体托管位置 | 后端内嵌 `assets/builtin/fonts/noto-serif-sc/`，`/api/assets/files/` 提供 | 与现有内置资产机制一致，不依赖 R2/CDN 配置即可本地与部署可用；前端导出再按现有上传链路绑定到任务 |
| 本机字体 URI | `local-font://<postscriptName>.<ext>` | 与现有 `asset://`、`web-file://` 同属受控 URI；导出绑定按字符串精确匹配，渲染核心不依赖真实路径 |
| 本机字体授权时机 | 用户确认混合模式且存在打印体 run 后调用 | 满足隐私要求；纯手写导入和纯标记文档不触发权限请求 |
| 本机字体字节缓存 | 模块内存表，不持久化 | 避免将用户本机字体写入 localStorage/IndexedDB/清单或公共资产库；一次导入的预览和导出共享同一份字节 |
| 本机字体格式与大小校验 | 仅接受 `ttf/otf/ttc` sfnt 且 ≤30 MiB，否则回退 | 与核心字体加载能力及后端 `MaxUploadBytes` 对齐，避免导入成功但预览/导出失败 |
| 字体匹配策略 | 复用现有别名组与规范化匹配，匹配本机 `family/fullName/postscriptName` | 兼容 Word 中 “宋体/SimSun”“微软雅黑/Microsoft YaHei”等中英文别名，同时避免重复维护两套规则 |
| 导出协议 | 不新增资产类型或接口，沿用 `/api/v1/assets` 绑定与 `render-worker` URI 重写 | 现有文件上传、sha256 校验与 worker 重写链路已验证，新增 URI 只需让前端读出正确字节 |
| 前端测试方式 | 纯函数逻辑通过浏览器 E2E/手动验证 + 类型检查/构建；后端补充 Go 单测 | 当前 `web` 包未配置单元测试框架，不为了本次改动引入新测试基础设施 |

## Spec 覆盖映射

- F1/F2/F3：解析核心同步与 WASM 重建（模块 1）。
- F4：`store.ts` 混合模式与纯手写分流，分类结果来自解析器（模块 5）。
- F5/F6：`localFonts.ts` + `printFonts.ts` 的授权时机、匹配、校验与回退（模块 2、3）。
- F7：每个打印体 run 与 Role 1 写入显式 `fontPath`（模块 5）。
- F8：预览与导出共用 `readBytes` / 同一 URI 与字节；`printFonts` 不进入手写字体列表；导出沿用现有绑定（模块 6）。
- N1：不支持 Local Font Access 或拒绝时自动回退内置字体（模块 2、3）。
- N2/N3：授权前不查询、不读取；失败不阻塞导入（模块 2、3、5）。
- N4/N5：字节仅内存会话级缓存；内置字体清单固定 sha256，本机字节不进入公共清单（模块 2、6、7）。
- N6：`printFonts` 可选字段兼容旧服务端/旧清单，纯手写与导出兼容（模块 6、7）。
- N7：解析核心测试、后端清单测试、前端 typecheck/build 与浏览器 E2E 验证（模块 1、7 与验证任务）。
