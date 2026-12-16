# Web 混合填空模式 DOCX 导入修复 Tasks

> 约束：不要修改 `Handwriting-sim-web` 工作区中既有的无关脏文件（`deploy/caddy/hw-sites.caddy`、`deploy/cloudbase.md`、`deploy/import-rasterizer.Dockerfile`、`docs/runbook.md`、未跟踪的 `.qoder/`），也不要修改 `Handwriting-sim-rs/crates/core/examples/docx_answer_handwriting.rs`。所有新增/修改保持在 Web 修复范围内。

## 文件清单

| 操作 | 文件 | 职责 |
|------|------|------|
| 修改 | `/Users/binhy/Binhy-Projects/Handwriting-sim-rs/.worktrees/web-mvp/crates/core/src/core/docx_io.rs` | 同步 DOCX 解析修复（字体继承、底纹、近黑颜色） |
| 重建 | `/Users/binhy/Binhy-Projects/Handwriting-sim-rs/.worktrees/web-mvp/crates/wasm/pkg/*` | WASM 解析器产物 |
| 替换 | `web/src/wasm/pkg/*` | Web 实际加载的 WASM 产物 |
| 修改 | `/Users/binhy/Binhy-Projects/Handwriting-sim-rs/.worktrees/web-mvp/crates/shared/src/assets.rs` | `AssetManifest` 增加 `print_fonts` |
| 修改 | `web/src/generated/AssetManifest.ts` | 前端 `AssetManifest` 增加 `printFonts` |
| 新建 | `web/src/platform/web/fontMatch.ts` | 提取共享字体别名与规范化匹配 |
| 新建 | `web/src/platform/web/localFonts.ts` | Local Font Access 封装、本机字体匹配与字节注册 |
| 新建 | `web/src/platform/web/printFonts.ts` | 混合模式打印字体解析与回退绑定 |
| 修改 | `web/src/platform/web/assets.ts` | `fonts + printFonts` 字体查找 |
| 修改 | `web/src/api.web.ts` | `local-font://` 读取、标签、类型识别；`printFonts` 查找 |
| 修改 | `web/src/store.ts` | 两个导入入口接入打印字体绑定，保留纯手写路径 |
| 新增 | `backend/internal/handwriting/assets/builtin/fonts/noto-serif-sc/NotoSerifSC-Regular.otf` | Noto Serif SC 印刷字体（OFL-1.1） |
| 新增 | `backend/internal/handwriting/assets/builtin/fonts/noto-serif-sc/preview.png` | 印刷字体预览图 |
| 新增 | `backend/internal/handwriting/assets/builtin/fonts/noto-serif-sc/OFL.txt` | 字体许可证文本 |
| 修改 | `backend/internal/handwriting/assets/builtin/manifest.json` | 增加 `printFonts` 条目 |
| 修改 | `backend/internal/handwriting/api/builtin_assets.go` | `printFonts` URL 改写 |
| 修改 | `backend/internal/handwriting/api/builtin_assets_test.go` | 清单与文件服务回归测试 |

## T1: 同步 DOCX 解析修复到 Web WASM 工作树

**文件：** `/Users/binhy/Binhy-Projects/Handwriting-sim-rs/.worktrees/web-mvp/crates/core/src/core/docx_io.rs`
**依赖：** 无

**步骤：**
1. 对比 `Handwriting-sim-rs/crates/core/src/core/docx_io.rs`（含未提交修复）与 web-mvp 工作树中的同名文件，确认差异仅为本次解析修复（`ParaFmt.shd_fill`、`StyleDef.font_family`、`resolve_paragraph_font`、`RawRunProps.shd_fill`、`shd_fill_to_highlight`、`read_rfonts`、`parse_styles` 字体解析、近黑色判断及对应 6 个测试）。
2. 将修复同步到 web-mvp 工作树的 `docx_io.rs`；不要带入无关示例文件。

**验证：** 在 `.worktrees/web-mvp` 执行 `cargo test -p handwrite-sim --lib docx`，所有 DOCX 解析测试通过，包含新增的字色/底纹/字体继承测试。

## T2: 重新构建 WASM 并替换 Web 产物

**文件：** `.worktrees/web-mvp/crates/wasm/pkg/*`、`web/src/wasm/pkg/*`
**依赖：** T1

**步骤：**
1. 在 `.worktrees/web-mvp` 执行 `wasm-pack build crates/wasm --target web --release`。
2. 检查生成的 `crates/wasm/pkg/handwrite_wasm_bg.wasm`、`handwrite_wasm.js`、`handwrite_wasm.d.ts`、`handwrite_wasm_bg.wasm.d.ts`、`package.json`。
3. 将生成的这 5 个文件复制覆盖到 `Handwriting-sim-web/web/src/wasm/pkg/`。

**验证：** `cmp` 对比两处产物一致；在 `Handwriting-sim-web/web` 执行 `pnpm typecheck`，WASM API 调用无类型错误。

## T3: 扩展共享 AssetManifest 类型

**文件：** `.worktrees/web-mvp/crates/shared/src/assets.rs`、`web/src/generated/AssetManifest.ts`
**依赖：** 无

**步骤：**
1. 在 Rust `AssetManifest` 结构体中增加 `#[serde(default)] pub print_fonts: Vec<FontAsset>`（camelCase 序列化为 `printFonts`）。
2. 在 `.worktrees/web-mvp` 执行 `cargo run -p xtask -- gen-types` 重新导出类型。
3. 将生成的 `AssetManifest.ts` 同步到 `Handwriting-sim-web/web/src/generated/AssetManifest.ts`；保持 `printFonts` 为可选字段（`printFonts?: Array<FontAsset>`），兼容旧服务端清单。

**验证：** `cargo test -p handwrite-shared` 通过；`web/src/generated/AssetManifest.ts` 包含 `printFonts` 字段且 `pnpm typecheck` 通过。

## T4: 资产模块支持 printFonts 查找

**文件：** `web/src/platform/web/assets.ts`
**依赖：** T3

**步骤：**
1. 新增 `findManifestFont(manifest: AssetManifest, id: string): FontAsset | undefined`，依次在 `manifest.fonts` 与 `manifest.printFonts ?? []` 中按 `id` 查找。
2. 保持现有 `fontBytes`、`loadManifest` 缓存逻辑不变。

**验证：** `pnpm typecheck` 通过；`findManifestFont` 对仅存在于 `printFonts` 的 `noto-serif-sc` 能返回条目（后续接入 `readBytes` 后一并验证）。

## T5: 提取共享字体别名匹配

**文件：** `web/src/platform/web/fontMatch.ts`、`web/src/store.ts`
**依赖：** 无

**步骤：**
1. 新建 `fontMatch.ts`，移入 `FONT_ALIAS_GROUPS`、`normalizeFontStr`，并提供 `fontAliasesFor(input: string): string[]` 或等价的规范化匹配辅助，保持现有匹配语义。
2. 修改 `store.ts` 的 `matchSystemFont`，改为从 `fontMatch.ts` 导入这些常量/函数；不要改变其对外行为与签名。

**验证：** `pnpm typecheck` 通过；`store.ts` 中不再重复定义 `FONT_ALIAS_GROUPS`/`normalizeFontStr`。

## T6: 实现本机字体适配器 localFonts.ts

**文件：** `web/src/platform/web/localFonts.ts`
**依赖：** T5

**步骤：**
1. 声明本机字体 API 类型（`queryLocalFonts` 返回项的 `family/fullName/postscriptName/style/blob()`），避免使用 `any`。
2. 实现 `isLocalFontAccessSupported()`、`loadLocalFontDescriptors()`：模块级缓存查询结果；不支持、权限拒绝（`NotAllowedError`/`SecurityError`）或其它异常均返回 `null`，不抛错、不重复弹窗。
3. 实现 `matchLocalFontDescriptor(candidates, descriptors)`：先按 `family/fullName/postscriptName` 精确/规范化匹配，再复用 `fontMatch.ts` 的别名组和包含关系匹配。
4. 实现 `readLocalFontBytes(desc)`：读取 `blob()`，拒绝空数据、大于 `30 * 1024 * 1024` 字节、以及非 `ttf/otf/ttc` sfnt 魔数（`woff/woff2` 拒绝）；失败返回 `null`。
5. 实现 `registerLocalFont`（生成 `local-font://<encodeURIComponent(name)>.<ext>` 并写入模块内存表，附带名称标签）与 `getLocalFontEntry(uri)`。

**验证：** `pnpm typecheck` 通过；代码中不存在将本机字体元数据/字节写入 `localStorage`、manifest 或公共资产库的路径。

## T7: 实现印刷字体解析器 printFonts.ts

**文件：** `web/src/platform/web/printFonts.ts`
**依赖：** T6

**步骤：**
1. 定义 `BUILTIN_PRINT_FONT_URI = "asset://font/noto-serif-sc"` 与 `MixedPrintFontBinding` 类型。
2. 实现 `bindMixedPrintFonts(rows, docFontFamily)`：
   - 找出 `run.style?.printed === true || run.style?.roleId === 1` 的打印体 run；没有打印体 run 时完全不调用 `queryLocalFonts`，直接返回原 rows 与 `roleDefaultUri = BUILTIN_PRINT_FONT_URI`。
   - 有打印体 run 且支持时调用一次 `loadLocalFontDescriptors()`；为 null 则全部使用内置 URI。
   - 收集每个打印体 run 的 `fontFamily` 与 `docFontFamily`，按单 run 候选 `[runFamily, docFontFamily]` 顺序匹配本机字体；读取字节失败继续下一个候选；均失败用内置 URI。
   - `roleDefaultUri` 取 `docFontFamily` 的本机匹配结果，否则内置 URI。
   - 为每个打印体 run 写入 `style.fontPath`（显式 URI），其他字段（`roleId/printed/highlight/fill/fontFamily` 等）保持不变；非打印体 run 不改动。
   - 整个函数捕获异常并返回全部内置兜底的绑定结果。

**验证：** `pnpm typecheck` 通过；纯逻辑走查确认无打印体时不会调用本机字体接口。

## T8: 资产读取与导出接入新 URI

**文件：** `web/src/api.web.ts`
**依赖：** T4、T6

**步骤：**
1. `readBytes`：
   - `local-font://` 从 `getLocalFontEntry(uri)` 取 `bytes`，未知 URI 抛出明确错误；
   - `asset://font/<id>` 改为通过 `findManifestFont(manifest, id)` 查找，使 `printFonts` 中的 `noto-serif-sc` 可加载。
2. `assetKind`：把 `local-font://` 明确归为 `"font"`。
3. `assetLabel`：`asset://font/<id>` 使用 `findManifestFont` 查名称；`local-font://` 返回注册条目中的展示标签（如 `本机字体 · 宋体`）。
4. 确认 `assetFileName` 对 `local-font://...ttf|otf|ttc` 生成合法文件名。
5. `listSystemFonts()` 保持只遍历 `manifest.fonts`，不包含 `printFonts`。

**验证：** `pnpm typecheck` 与 `pnpm build` 通过；代码走查确认 `collectAssetUris` 已能收集绑定后的 `fontPath`（无需额外改动）。

## T9: importDocx 接入混合模式打印字体绑定

**文件：** `web/src/store.ts`
**依赖：** T7

**步骤：**
1. 在 `importDocx` 的混合模式分支中移除对打印体 run 与 `res.docFontFamily` 调用 `matchSystemFont` 的旧逻辑。
2. 用户确认选择混合模式后，调用 `bindMixedPrintFonts(rows, res.docFontFamily ?? null)`，用返回的 `rows` 构造段落；`role1.fontPath = binding.roleDefaultUri`。
3. 纯手写模式分支保持原有清理逻辑，不调用 `bindMixedPrintFonts`，不触发本机字体查询。
4. 动态角色提取（`roleId >= 2`）与已有角色合并逻辑保持不变。

**验证：** `pnpm typecheck` 通过；检查混合模式不再将打印体 run 绑定到手写字体资产，且 `role1.fontPath` 始终非空。

## T10: importDocxToDraft 接入混合模式打印字体绑定

**文件：** `web/src/store.ts`
**依赖：** T9

**步骤：**
1. 按 T9 相同规则修改 `importDocxToDraft` 的混合模式分支：移除旧 `matchSystemFont` 匹配，接入 `bindMixedPrintFonts`，同步 `role1.fontPath = binding.roleDefaultUri`。
2. 保持该入口原有草稿生成差异逻辑不变。

**验证：** `pnpm typecheck` 通过；两个导入入口均不再保留旧打印字体匹配逻辑。

## T11: 添加内置 Noto Serif SC 资产与清单

**文件：** `backend/internal/handwriting/assets/builtin/fonts/noto-serif-sc/*`、`backend/internal/handwriting/assets/builtin/manifest.json`
**依赖：** T3

**步骤：**
1. 获取官方 Noto Serif SC Regular 字体文件（OFL-1.1），保存为 `NotoSerifSC-Regular.otf`；配套保存 `OFL.txt`。
2. 生成示例预览图 `preview.png`（可用浏览器加载该字体渲染示例文字后截图），确保为有效 PNG。
3. 计算 `NotoSerifSC-Regular.otf` 的 sha256 与字节大小。
4. 在 `manifest.json` 顶层增加 `"printFonts": [ { "id": "noto-serif-sc", "name": "思源宋体", "tags": ["print", "OFL"], "fileUrl": "/api/assets/files/fonts/noto-serif-sc/NotoSerifSC-Regular.otf", "previewUrl": "/api/assets/files/fonts/noto-serif-sc/preview.png", "license": { "name": "SIL Open Font License 1.1", "url": "...", "spdx": "OFL-1.1" }, "sha256": "<计算值>", "size": <字节数> } ]`；不要修改既有 `fonts` 数组。

**验证：** `shasum -a 256` 与 manifest 中 `sha256` 一致；`file` 确认字体与预览图格式有效；JSON 解析通过。

## T12: 后端清单改写与文件服务测试

**文件：** `backend/internal/handwriting/api/builtin_assets.go`、`backend/internal/handwriting/api/builtin_assets_test.go`
**依赖：** T11

**步骤：**
1. 在 `AssetManifest` 的 URL 重写分组列表中加入 `"printFonts"`，与 `fonts` 一样处理 `/api/` 前缀改写；确认字体 provider 替换只覆盖 `manifest["fonts"]`。
2. 在 `builtin_assets_test.go` 补充断言：
   - 默认清单包含 `printFonts[0].id == "noto-serif-sc"`；
   - 配置 `publicBase` 时 `printFonts` 的 `fileUrl/previewUrl` 被改写；
   - 配置字体 provider 时 `fonts` 被替换但 `printFonts` 保留；
   - `/api/assets/files/fonts/noto-serif-sc/NotoSerifSC-Regular.otf` 返回 200 且内容长度/类型正确。

**验证：** 在 `Handwriting-sim-web/backend` 执行 `go test ./internal/handwriting/api/...`，新增与既有清单测试全部通过。

## T13: 全量构建与静态检查

**文件：** 无新增文件（修复前序任务引入的编译问题）
**依赖：** T2、T3、T4、T5、T6、T7、T8、T9、T10、T12

**步骤：**
1. 在 `Handwriting-sim-web/web` 执行 `pnpm typecheck` 与 `pnpm build`。
2. 在 `Handwriting-sim-web/backend` 执行 `go build ./...` 与 `go test ./...`。
3. 在 `Handwriting-sim-web/render-worker` 执行 `cargo check`（确认 path 依赖的 rs core 可编译）。
4. 修复上述命令暴露的问题。

**验证：** 四条命令均退出码 0。

## T14: 浏览器端到端场景验证

**文件：** 无代码改动（验证任务）
**依赖：** T13

**步骤：**
1. 准备临时测试 DOCX（不提交仓库）：包含使用 `docDefaults`/styles 设定宋体的正文、一个黄色高亮 run、一个近黑色文字 run（`#262626`）、一个灰色底纹 run、一个白色/无底纹未标记 run。
2. 启动本地后端与前端 dev server，在 Chromium 浏览器中导入该 DOCX。
3. 验证场景 A（允许本机字体）：选择混合模式 → 若本机有对应字体则打印体使用本机字体，高亮 run 保持手写；预览中打印体不回落主手写字体。
4. 验证场景 B（拒绝权限/模拟不支持）：再次导入 → 打印体使用内置思源宋体，导入不阻塞。
5. 验证场景 C（纯手写）：选择纯手写或导入无标记 DOCX → 全部手写，且不出现本地字体权限请求。
6. 验证场景 D（导出）：执行 PDF 导出，确认导出任务成功且打印体字体被包含在上传资产绑定中。
7. 检查手写字体选择器不包含“思源宋体/Noto Serif SC”。

**验证：** 四个场景观察结果符合预期，无控制台报错；记录实际观察结果供验收报告使用。

## 执行顺序

```
T1 → T2 ─┐
T3 ─┐    │
T4 ─┼────┼→ T8 ─┐
T5 → T6 → T7 ───┼→ T9 → T10 ─┐
T11 → T12 ──────┼───────────┼→ T13 → T14
                │           │
                └───────────┘
```
