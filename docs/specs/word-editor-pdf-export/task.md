# Word 编辑器导出 PDF 替代 DOCX Tasks

## 文件清单

| 操作 | 文件 | 职责 |
|---|---|---|
| 修改 | `web/src/modules/word-editor/documentRules.ts` | 新增 `toPdfFileName`：本地文档名 → `.pdf` 导出文件名 |
| 新建 | `web/src/modules/word-editor/pdfExport.ts` | 导出编排 `usePdfExport`、打印面构建 `buildPrintSurface`、错误类型与清理逻辑 |
| 新建 | `web/src/modules/word-editor/print.css` | 打印面屏幕隐藏与 `@media print` 规则：只输出打印面、解除滚动/绝对定位、逐页分页、隐藏占位与浮层、白底浅色与背景输出 |
| 修改 | `web/src/modules/word-editor/editorFonts.ts` | 追踪进行中手写字体加载与失败族名，暴露 `waitForSettled()` |
| 修改 | `web/src/modules/word-editor/WordEditorPage.vue` | 「下载 DOCX」换为「导出 PDF」，接入导出状态与确认弹窗，传入舞台引用，卸载清理，移除旧下载入口 |
| 修改 | `web/src/modules/word-editor/useWordDocumentSession.ts` | 移除 `downloadActive()`（DOCX 下载）及无用导入/类型，其余会话能力不变 |

不改动：`web/package.json`、`web/pnpm-lock.yaml`、`web/patches/`、第三方包源码、后端/部署配置、`web/src/modules/fonts/*`（字体字节来源与注册不变）、`web/src/modules/word-editor/storage.ts`（本地文档库仍存 `.docx`）、`autosave.ts`、`DocumentList.vue`、`HandwritingToolbar.vue`、手写主站模块与路由。旧规格文档 `docs/specs/word-editor-*` 不修改，本规格取代其 DOCX 下载相关要求。

## T1: 导出文件名规则

**文件：** `web/src/modules/word-editor/documentRules.ts`
**依赖：** 无
**步骤：**
1. 新增并导出 `toPdfFileName(docName: string): string`：`trim` → 去掉大小写不敏感的尾部 `.docx` → 基名为空回退 `未命名` → 追加 `.pdf`。
2. 保持 `withDocxExt`、`uniqueDocumentName`、`nextActiveIdAfterDelete`、`toArrayBuffer` 行为不变，本地文档库命名仍以 `.docx` 结尾。
3. 确保函数为纯函数、不依赖 DOM。

**验证：** `cd web && pnpm typecheck` 通过；人工核对 `"未命名.docx" -> "未命名.pdf"`、`"report.DOCX" -> "report.pdf"`、`"notes" -> "notes.pdf"`、`"  " -> "未命名.pdf"`。

## T2: 字体就绪等待与失败族名追踪

**文件：** `web/src/modules/word-editor/editorFonts.ts`
**依赖：** 无（可并行 T1）
**步骤：**
1. 导出 `FontSettlement { failedFamilies: string[] }`；在 `EditorFontsState` 增加 `waitForSettled(): Promise<FontSettlement>`。
2. 在 `useEditorHandwritingFonts` 内部按当前 `generation` 维护失败族名集合 `failedFamiliesByGen`（或清理策略明确的结构）：`loadSource` 捕获到异常或 `createFontSource` 返回 `failure` 时记录族名并沿用 `reportFailure` 提示；加载成功时移除该族失败记录。
3. 实现 `waitForSettled()`：收集并 `await Promise.allSettled` 当前所有进行中的 `sourceCache` 加载（若在等待期间新增加载，循环直到集合稳定）；随后 `await document.fonts.ready`；返回当前代的失败族名去重数组。
4. 失败集合按代隔离：`refresh()`/字体清单或会话字体变化导致 `fonts` 重建后，上一代的失败记录不污染新代结果；组件作用域销毁后调用 `waitForSettled()` 不抛出。
5. 不改变 `options`/`fonts`/`assetError`/`notifyFailure`/`refresh` 的既有行为与返回结构（只做向后兼容扩展）。

**验证：** `cd web && pnpm typecheck` 通过；打开编辑器并正常使用素材库/会话字体后调用 `waitForSettled()` 返回空失败列表；阻断某字体请求触发失败后返回对应族名。

## T3: 打印 CSS

**文件：** `web/src/modules/word-editor/print.css`
**依赖：** 无（可并行 T1/T2）
**步骤：**
1. 屏幕态：`.we-print-root { display: none; }`，确保打印面不参与屏幕布局与可见区域。
2. 打印态仅在 `body.we-printing` 下生效：
   - `body.we-printing > :not(.we-print-root) { display: none !important; }`；`body.we-printing { margin: 0 !important; background: #fff !important; }`。
   - `.we-print-root` 显示；`.we-print-root .docx-editor` 解除固定高度/滚动/宽度限制，`color-scheme: light`、白底，并覆盖暗色主题下影响纸张/默认文字颜色的关键 `--doc-*` 变量为现有浅色主题值（实现时从编辑器浅色主题变量表核对具体变量名）。
   - 解除 `.docx-paginated-surface`、`.docx-content-mount`、滚动容器、`.docx-pages` 的定位/滚动/固定尺寸约束，改为静态块流，`transform: none`。
   - `.we-print-root .docx-page`：改为 `position: relative` 顺序流，清除 `top/left/transform/zoom/边距/圆角/阴影`，保持行内宽高不变，`break-inside: avoid`、`break-after: page`（最后一页 `auto`），`overflow: hidden`，`-webkit-print-color-adjust: exact; print-color-adjust: exact`。
   - 隐藏 `.docx-hf--placeholder` 及残留浮层（`[class*="overlay"]`、`.docx-table-select-layer`、`.docx-drop-overlay` 等）。
   - `.docx-page-content` 同样应用 `print-color-adjust: exact`。
3. 所有选择器限定在 `.we-print-root` / `body.we-printing` 下，不影响普通页面打印与主站打印行为。

**验证：** `cd web && pnpm build` 通过；临时插入打印面并在浏览器打印预览查看：仅页面可见、逐页分页、无占位提示文字、表格底纹/高亮保留。

## T4: 打印面构建

**文件：** `web/src/modules/word-editor/pdfExport.ts`
**依赖：** T1、T3
**步骤：**
1. 定义并导出 `PdfExportErrorCode`、`PdfExportError`、`PrintSurface`、`BuildPrintSurfaceOptions`。
2. 实现 `buildPrintSurface({ stageEl })`：
   - 查找 `stageEl.querySelector<HTMLElement>(".docx-editor")`，找不到或其中无 `.docx-page` 抛 `PdfExportError("no-pages", ...)`。
   - 克隆 `.docx-editor` 外壳；删除 `.docx-menubar`、`.docx-toolbar`、`.docx-ruler-frame`、`.docx-horizontal-ruler`、`.docx-vertical-ruler`、`.docx-nav`、`.docx-dialog-mount`、`.docx-contextmenu-host`、`.docx-image-insert__input`、`[class*="overlay"]`、`.docx-table-furniture`、`.docx-table-select-layer`、`.docx-text-form-status`。
   - 克隆原 `.docx-pages`，清空克隆外壳内 `.docx-paginated-surface` 的全部子节点后只放回克隆的 `.docx-pages`（从而剔除所有浮层兄弟节点）。
   - 递归清除克隆内所有元素的 `id`、`contenteditable`、`spellcheck`、`tabindex`、`role`、`aria-*`、`autofocus`；不复制任何运行时事件监听。
   - 读取原始页面尺寸：优先各原 `.docx-page` 的行内 `style.width/height`，缺失时用 `getBoundingClientRect()`；按尺寸分组，给克隆页写入 `we-print-page` 与 `data-print-size`。
   - 生成 `<style media="print">`：每组 `@page we-print-<i> { size: <w*0.75>pt <h*0.75>pt; margin: 0 }` 与 `.we-print-page[data-print-size="<i>"] { page: we-print-<i>; }`；单一尺寸时额外写无命名 `@page` 回退。
   - 创建 `div.we-print-root`（`aria-hidden="true"`）包裹克隆外壳，追加 `document.body`，再追加 `styleEl`；返回 `{ root, pageCount, styleEl, cleanup }`，`cleanup` 幂等移除 root/styleEl。
3. 为打印外壳建立最简页面容器：将 `.docx-pages` 包在 `.we-print-pages` 中（或沿用原容器链并确保 T3 选择器覆盖到），保留 `.docx-editor` 类以命中现有 CSS 变量；清除 `.docx-pages` 行内 `width/height` 对多页流的影响由 T3 规则保证。
4. 导出辅助 `nextPaint(): Promise<void>`（两次 `requestAnimationFrame`）。

**验证：** `cd web && pnpm typecheck` 通过；在浏览器控制台手工调用后检查 `document.querySelectorAll(".we-print-root .docx-page").length` 等于文档页数、根节点下无工具栏/浮层节点、`cleanup()` 后 DOM 无残留；10+ 页长文档全部页面均在打印面中（若编辑器存在页面虚拟化，记录并改为按页触发渲染后再克隆）。

## T5: 导出编排控制器

**文件：** `web/src/modules/word-editor/pdfExport.ts`
**依赖：** T2、T4
**步骤：**
1. 定义并导出 `PdfExportOptions`、`PdfExportController` 与 `usePdfExport(options)`，返回 `{ exporting: Ref<boolean>, exportActive(): Promise<void>, dispose(): void }`。
2. `exportActive()` 流程：
   - 防重入：`exporting.value` 为真直接返回；进入后置 `true`，`finally` 复位。
   - `const settled = await options.fontState.waitForSettled()`；若 `failedFamilies` 非空，调用 `confirmFontFallback(families)`，返回 `false` 则直接结束（不创建打印面、不弹打印）。
   - 生成 `fileName = toPdfFileName(options.documentName())`；调用 `confirmPrintHint(fileName)`，返回 `false` 则结束。
   - 取 `stageEl()`，不存在或 `typeof window.print !== "function"` 抛 `PdfExportError("print-unavailable", ...)`。
   - `buildPrintSurface`；记录 `previousTitle = document.title`、设置 `document.title = fileName`、`document.body.classList.add("we-printing")`、注册 `window.addEventListener("afterprint", cleanup, { once: true })`、启动兜底超时清理（如 120s）。
   - `await nextPaint(); await document.fonts.ready;` 后调用 `window.print()`。
3. 实现幂等 `cleanup()`：移除 `afterprint` 监听与兜底定时器、调用打印面 `cleanup()`、移除 `body.we-printing`、恢复 `document.title = previousTitle`、清空 `activeSurface`；任何阶段异常都先 `cleanup()` 再调用 `reportError(中文错误文案)`。
4. `dispose()`：调用 `cleanup()`（若存在），并确保 `exporting` 不会永久卡住。
5. 错误文案映射：`no-pages`「未找到可打印的文档页面」、`print-unavailable`「当前浏览器不支持打印导出 PDF，请使用桌面版 Chrome / Edge / Safari / Firefox」、其他「导出 PDF 失败：<消息>」。

**验证：** `cd web && pnpm typecheck` 通过；在浏览器中模拟取消（关闭打印窗口触发 `afterprint`）后 `document.querySelector(".we-print-root") === null`、`document.body.classList.contains("we-printing") === false`、`document.title` 恢复；连续触发两次导出期间第二次被忽略。

## T6: 页面接入与移除 DOCX 下载

**文件：** `web/src/modules/word-editor/WordEditorPage.vue`、`web/src/modules/word-editor/useWordDocumentSession.ts`
**依赖：** T1、T5
**步骤：**
1. `WordEditorPage.vue`：
   - `import { usePdfExport } from "./pdfExport";`（`pdfExport.ts` 内 `import "./print.css"`，确保样式随模块加载）。
   - 给 `<main class="we-main">` 或 `.we-stage` 增加 `ref="stageEl"`；声明 `const stageEl = ref<HTMLElement | null>(null)`。
   - 基于现有 `fontState` 创建 `usePdfExport`：`confirmFontFallback` 使用 `dialog.warning` 展示失败字体名与「继续导出 / 取消」并返回 `Promise<boolean>`；`confirmPrintHint` 使用 `dialog.info` 说明「请在接下来的浏览器打印窗口中将目标选为『另存为 PDF』」并显示默认文件名，返回 `Promise<boolean>`；`reportError` 使用 `message.error`。
   - 头部按钮 `下载 DOCX` 改为 `导出 PDF`：`:disabled="busy || !activeDocument || !editorReady || exporting"`，点击 `@click="exportActive"`，`exporting` 时文案显示「正在准备…」并可加 `:loading="exporting"`；删除原 `download()` 函数。
   - 导出期间避免文档切换/新建/导入等破坏性操作：在既有 `busy` 计算中纳入 `exporting`（或确保相关入口都读取含 `exporting` 的禁用态）。
   - `onBeforeUnmount` 调用 `disposePdfExport()`，与现有 `session.dispose()` 并列。
   - 弹窗 Promise 包装需处理 `onPositiveClick` 返回 `true`、`onNegativeClick`/`onClose`/`onCancel` 返回 `false`，保证只 resolve 一次且关闭后不悬挂。
2. `useWordDocumentSession.ts`：
   - 从 `WordDocumentSession` 接口移除 `downloadActive(): Promise<void>`，删除 `downloadActive` 函数实现及不再使用的导入；保留 `flushSave`、`dispose` 等。
   - 不改动文档库 CRUD、自动保存、导入、`withDocxExt` 命名逻辑。
3. 检查并清理 `WordEditorPage.vue` 中仅服务于 `download` 的变量/样式（如无则不动），保留导入 `.docx` 的隐藏 input 与入口。

**验证：** `cd web && pnpm typecheck` 与 `pnpm build` 通过；页面头部只有「导出 PDF」；`busy`/无文档/未就绪时按钮禁用；`grep -rn "下载 DOCX\|downloadActive" web/src` 无导出入口残留。

## T7: 跨浏览器与异常细节打磨

**文件：** `web/src/modules/word-editor/pdfExport.ts`、`web/src/modules/word-editor/print.css`
**依赖：** T5、T6
**步骤：**
1. 处理 Safari `window.print()` 提前返回：仅由 `afterprint` 清理，保留兜底超时与 `pagehide`/卸载清理；`afterprint` 在 Chrome/Edge/Firefox/Safari 行为实测并记录。
2. 验证命名 `@page` 与无命名回退在 Chromium/Firefox/Safari 下页面尺寸、方向是否生效；Safari 不支持混合页面尺寸时按计划记录已知限制，保证单尺寸文档四浏览器正确。
3. 核对暗色主题下打印变量覆盖是否充分：暗色模式下导出 PDF 白底、正文颜色正常、显式字色/底纹保留；按实测结果补充 `print.css` 中需要覆盖的变量（不要改动浅色主题下正常文档颜色）。
4. 核对导出期间与清理后的状态：`exporting` 反馈、`afterprint` 清理、重复导出、路由离开 `dispose()`、打印 API 不可用或页面缺失时按钮恢复可用。
5. 确认导出不产生网络请求、不写 IndexedDB、不触发 `onEditorChange`/自动保存变更。

**验证：** 桌面 Chrome/Edge/Safari/Firefox 各完成一次真实「导出 PDF → 另存为 PDF」；暗色与浅色主题各验证一次；导出前后 `saveStatus` 与内容一致。

## T8: 构建、权限与回归检查

**文件：** 无新增改动（仅验证）
**依赖：** T1–T7
**步骤：**
1. 运行 `cd web && pnpm typecheck` 与 `cd web && pnpm build`，确认无类型错误与构建错误。
2. 检查构建输出：`word-editor` 仍为独立懒加载 chunk，主站入口 chunk 不包含 `pdfExport`/`print.css` 代码；`web/package.json`、`web/pnpm-lock.yaml`、`web/patches/` 无变更；第三方包源码无改动。
3. 检查 `git diff --stat` 改动仅限本任务文件清单。
4. 按 `checklist.md` 逐项执行浏览器实测与 PDF 检查（`pdffonts`/PDF 属性确认手写字体嵌入；`pdftotext` 或手动选中确认文本可选；页数与页面尺寸检查）。
5. 回归验证本地文档库、自动保存、手写字体与格式工具组、导入 `.docx`、暗色模式、返回手写。

**验证：** typecheck/build 通过；构建产物检查与回归结果记录在 checklist 勾选项。
