# Word 编辑器导出 PDF 替代 DOCX Plan

## 1. 架构概览

整体只改 Web 端 Word 编辑器模块（`web/src/modules/word-editor/`），不新增依赖、不改后端、不改第三方包。

- **方案选择：同文档打印面 + 浏览器原生打印管线（另存为 PDF）**
  - 点击「导出 PDF」时，从编辑器当前 DOM 克隆出一份只含文档页面的「打印面」`<div class="we-print-root">`，追加到当前 `document.body`，通过 `@media print` 规则隐藏原应用界面，只输出打印面，再调用 `window.print()`，由用户在浏览器打印窗口选择「另存为 PDF」保存。
  - 打印面与编辑器处在同一个文档中，直接复用已经加载到 `document.fonts` 的 `FontFace`（内置字体、素材库手写字体、会话上传字体）以及现有 CSS 变量与布局结果，不需要重新注册字体、不需要复制样式表、不产生额外网络请求。
  - 浏览器打印会输出矢量文字并把实际使用的字体以子集形式嵌入 PDF，接收方无需安装字体；页面按克隆的固定尺寸页面容器分页，不发生重排。
- **为什么不采用其他方案**
  - 服务端 `@docx-editor.dev/docx-to-pdf`：仅支持 Node.js 且属于 EigenPal Pro License（现有规格约束只使用 Apache-2.0 包）；会话上传的本机字体只存在浏览器内存中，上传到服务端违背隐私边界，且要新增后端服务与依赖。
  - 前端 html2canvas / html-to-image + pdf-lib / jsPDF 直接下载：整页栅格化为图片后 PDF 文字不可选中、放大发虚、文件更大，且对复杂编辑器 DOM（表格、图片、叠层）栅格化脆弱；直接客户端矢量重排 + 中文字体子集化工程量与风险过高。
  - 克隆 iframe 打印：iframe 内需要重复注册所有字体与样式，会话字体（FontFace 对象）不能直接跨文档复用，需要重新构造字体源，复杂且易丢字体。
- **编辑器 DOM 实测结构（2.45.1）**
  - `.we-stage > .docx-editor` → `.docx-editor-one-surface` → ... → `.docx-content-mount` → `.docx-paginated-surface`。
  - `.docx-paginated-surface` 下：`.docx-pages[contenteditable]`（正文页面容器）与一组同级浮层 `.docx-table-furniture`、`.docx-table-select-layer`、`.docx-comment-overlay`、`.docx-bookmark-overlay`、`.docx-text-highlight-overlay`、`.docx-remote-selection-overlay`、`.docx-selection-overlay`、`.docx-drop-overlay`、`.docx-text-form-status`。
  - `.docx-pages` 内每页为 `.docx-page[data-page-index]`，行内固定像素尺寸（空白 Letter 文档为 `816px × 1056px`，即 96dpi 下 8.5in × 11in），`position: absolute`；页内包含 `.docx-page-content` 与页眉页脚节点 `.docx-hf`（空时为 `.docx-hf--placeholder`）。
  - 字体通过 `document.fonts` 注册（实测含 `docx-embedded-*` 等 `FontFace`，状态 `loaded`）；CSS 通过 `<style>` / `<link>` 注入。
  - 编辑器外壳包含 `.docx-menubar`、`.docx-toolbar`、`.docx-ruler-frame`、`.docx-horizontal-ruler`、`.docx-vertical-ruler`、`.docx-nav`、`.docx-dialog-mount`、`.docx-contextmenu-host`、`.docx-image-insert__input` 等界面节点，打印面需要剔除。
- **模块职责**
  - `pdfExport.ts`（新建）：`toPdfFileName` 之外的打印面构建、页面尺寸 `@page` 规则生成、字体等待与失败确认、打印编排、`afterprint` 清理。
  - `print.css`（新建，全局规则）：屏幕隐藏打印面；`body.we-printing` 下的打印媒体规则：只显示 `.we-print-root`、解除编辑器内部滚动容器与绝对定位、逐页分页、隐藏占位与浮层、强制白底浅色与背景色输出。
  - `editorFonts.ts`（修改）：追踪字体加载中的 Promise 与失败族名，暴露 `waitForSettled()`，供导出前等待和失败提示。
  - `WordEditorPage.vue`（修改）：按钮改为「导出 PDF」，接入导出组合式函数与忙碌态，传入舞台元素引用，卸载时清理；删除原 `download` 调用。
  - `useWordDocumentSession.ts`（修改）：移除仅用于 DOCX 下载的 `downloadActive()` 及其 Blob/链接代码；文档库、自动保存、导入等逻辑不变。
  - `documentRules.ts`（修改）：新增 `toPdfFileName(docName)` 纯函数，将 `.docx`（忽略大小写）替换为 `.pdf`，无 `.docx` 后缀则直接追加 `.pdf`。

## 2. 核心数据结构与接口

### `documentRules.ts`

```ts
/** "未命名.docx" -> "未命名.pdf"；"report.DOCX" -> "report.pdf"；"notes" -> "notes.pdf" */
export function toPdfFileName(docName: string): string;
```

- 去除首尾空白；若以 `.docx`（忽略大小写）结尾则去掉该后缀；结果为空时基名回退 `未命名`；统一追加 `.pdf`。
- `withDocxExt`、`uniqueDocumentName`、`nextActiveIdAfterDelete`、`toArrayBuffer` 保持现有行为，本地文档库名称仍为 `.docx`。

### `editorFonts.ts` 新增字体就绪接口

```ts
export interface FontSettlement {
  /** 当前文档加载失败（已触发回退）的手写字体族名，去重 */
  failedFamilies: string[];
}

export interface EditorFontsState {
  // 既有字段不变：options / fonts / assetError / notifyFailure / refresh
  /** 等待进行中的手写字体加载与 document.fonts 全部就绪后返回失败族名 */
  waitForSettled(): Promise<FontSettlement>;
}
```

- 在 `loadSource()` 中对每个真实的 `option.load()` 维护 `inFlight: Map<string, Promise<FontSource | null>>`（已有 `sourceCache` 复用）与 `failedFamilies: Set<string>`；加载成功清除失败记录，失败/`failure` 返回记入集合并沿用现有 `reportFailure` 提示。
- `waitForSettled()`：循环等待所有 `inFlight` Promise `allSettled`，直到没有新增进行中加载；再 `await document.fonts.ready`；返回当前代 `failedFamilies` 的快照（按 `generation` 隔离，字体配置刷新后旧代失败不影响新代）。
- 内置 `packagedFonts()` / `cjkFonts()` 的字体由 `useFonts` 注入 `document.fonts`，由 `document.fonts.ready` 覆盖等待；未成功加载时编辑器本身已按回退字体显示，导出按当前显示输出。

### `pdfExport.ts`

```ts
export type PdfExportErrorCode = "no-pages" | "print-unavailable" | "unknown";

export class PdfExportError extends Error {
  readonly code: PdfExportErrorCode;
}

/** 克隆并挂载打印面；调用方负责在打印结束后 cleanup */
export interface PrintSurface {
  readonly root: HTMLElement;       // .we-print-root
  readonly pageCount: number;
  readonly styleEl: HTMLStyleElement; // 含 @page 尺寸规则，media="print"
  cleanup(): void;
}

export interface BuildPrintSurfaceOptions {
  stageEl: HTMLElement;            // 包含 .docx-editor 的舞台元素（.we-stage）
}

/** 从舞台克隆 .docx-editor，保留外壳链上的 CSS 变量，剔除全部界面节点与浮层，重排页面为静态流 */
export function buildPrintSurface(options: BuildPrintSurfaceOptions): PrintSurface;

export interface PdfExportOptions {
  stageEl: () => HTMLElement | null;
  documentName: () => string;
  fontState: Pick<EditorFontsState, "waitForSettled">;
  confirmFontFallback: (families: string[]) => Promise<boolean>; // 「继续导出 / 取消」
  confirmPrintHint: (fileName: string) => Promise<boolean>;      // 说明「另存为 PDF」
  reportError: (message: string) => void;
}

export interface PdfExportController {
  exporting: Ref<boolean>;
  exportActive(): Promise<void>;
  dispose(): void; // 卸载/离开时清理未结束的打印面与监听
}

export function usePdfExport(options: PdfExportOptions): PdfExportController;
```

### 打印面 DOM 结构

```html
<div class="we-print-root" aria-hidden="true">
  <div class="docx-editor we-print-shell" style="...保留/覆盖必要的CSS变量...">
    <!-- 仅保留 .docx-editor-one-surface 链，并为打印面建立最简容器 -->
    <div class="we-print-pages">
      <div class="docx-pages" data-print-pages="true">
        <div class="docx-page we-print-page" data-print-size="0" style="width:816px;height:1056px;...">
          <div class="docx-page-content">…克隆的页面内容…</div>
          <!-- .docx-hf--placeholder 在打印 CSS 中隐藏 -->
        </div>
        <!-- 其余页面按序 -->
      </div>
    </div>
  </div>
</div>
```

克隆步骤（`buildPrintSurface`）：
1. 在 `stageEl` 中查找 `.docx-editor`；没有或找不到 `.docx-page` 时抛 `PdfExportError("no-pages")`。
2. `const shell = editorEl.cloneNode(true) as HTMLElement`。
3. 删除界面节点：`.docx-menubar, .docx-toolbar, .docx-ruler-frame, .docx-horizontal-ruler, .docx-vertical-ruler, .docx-nav, .docx-dialog-mount, .docx-contextmenu-host, .docx-image-insert__input, [class*="overlay"], .docx-table-furniture, .docx-table-select-layer, .docx-text-form-status`。
4. 只保留页面容器：在克隆中取 `.docx-paginated-surface`，清空其子节点后放回克隆自原 `.docx-pages` 的节点；移除其 `contenteditable`、`spellcheck`、`role`、`aria-*`、`tabindex`、`id` 与行内 `width/height` 限制（打印 CSS 也会覆盖）；保留各 `.docx-page` 的行内样式（含 `width` / `height` 与页内排版所需的定位）。
5. 递归清除克隆内所有 `id`、`contenteditable`、`tabindex`、`autofocus`、`role`、`aria-*` 与事件属性（克隆节点本身不带监听器，清除属性防止辅助技术/交互语义残留）。
6. 从原始 `.docx-page`（未克隆的 `getBoundingClientRect()` 或行内 `style.width/height`）读取各页像素尺寸；按 `${w}x${h}` 分组，给每个 `.we-print-page` 写 `data-print-size="<组号>"`。
7. 生成 `<style media="print">`：对每个尺寸组生成命名页规则 `@page we-print-<i> { size: <w*0.75>pt <h*0.75>pt; margin: 0; }` 与 `.we-print-page[data-print-size="<i>"] { page: we-print-<i>; }`；仅一种尺寸时同时写入无命名 `@page { size: <w*0.75>pt <h*0.75>pt; margin: 0; }` 作为不支持命名页浏览器的回退。
8. 创建 `div.we-print-root` 追加到 `document.body`，组装后追加 `styleEl`；返回 `{ root, pageCount, styleEl, cleanup }`，`cleanup()` 幂等移除 root 与 styleEl。

### 打印 CSS（`print.css` 要点）

```css
/* 屏幕态完全不可见，不参与布局 */
.we-print-root { display: none; }

@media print {
  /* 仅在导出期间接管整页打印；普通页面打印不受影响 */
  body.we-printing { margin: 0 !important; background: #fff !important; }
  body.we-printing > :not(.we-print-root) { display: none !important; }

  .we-print-root { display: block !important; }
  .we-print-root .docx-editor {
    height: auto !important;
    min-height: 0 !important;
    width: auto !important;
    display: block !important;
    overflow: visible !important;
    color-scheme: light !important;
    background: #fff !important;
    /* 强制浅色主题关键变量，避免暗色主题下纸张/文字反色（具体变量以现有浅色主题值为准） */
    --doc-bg: #ffffff;
    --doc-surface: #ffffff;
    --doc-text: #1f2328;
  }
  .we-print-root .docx-paginated-surface,
  .we-print-root .docx-content-mount,
  .we-print-root .docx-editor-one-surface__viewport,
  .we-print-root .docx-editor__scroll-container,
  .we-print-root .we-print-pages {
    position: static !important;
    display: block !important;
    width: auto !important;
    height: auto !important;
    max-height: none !important;
    overflow: visible !important;
    transform: none !important;
  }
  .we-print-root .docx-pages {
    position: static !important;
    display: block !important;
    width: auto !important;
    height: auto !important;
    overflow: visible !important;
    transform: none !important;
    outline: none !important;
  }
  .we-print-root .docx-page {
    position: relative !important;
    top: auto !important;
    left: auto !important;
    transform: none !important;
    zoom: 1 !important;
    margin: 0 !important;
    border: 0 !important;
    border-radius: 0 !important;
    box-shadow: none !important;
    overflow: hidden !important;
    break-inside: avoid;
    page-break-inside: avoid;
    break-after: page;
    page-break-after: always;
    background: #fff;
    -webkit-print-color-adjust: exact;
    print-color-adjust: exact;
  }
  .we-print-root .docx-page:last-child { break-after: auto; page-break-after: auto; }
  .we-print-root .docx-page-content { -webkit-print-color-adjust: exact; print-color-adjust: exact; }
  .we-print-root .docx-hf--placeholder,
  .we-print-root [class*="overlay"],
  .we-print-root .docx-table-select-layer,
  .we-print-root .docx-drop-overlay { display: none !important; }
}
```

- 页面保持原有固定像素尺寸（1px = 0.75pt），`@page` 尺寸取同一数值换算，保证一页编辑器页面恰好对应一页 PDF，不缩放、不重排。
- `.docx-page` 从 `position:absolute` 改为 `relative` 顺序流 + `break-after: page`，使浏览器按页分页而不是把绝对定位堆叠当一页内容。
- 背景色/底纹：`print-color-adjust: exact` 强制输出页面背景，不依赖用户勾选「背景图形」。
- 暗色主题：打印外壳强制浅色变量与 `color-scheme: light`，页面强制白底；文档内显式字色/底纹来自行内样式，保持不变。

### 导出编排（`usePdfExport`）

```ts
async function exportActive(): Promise<void> {
  if (exporting.value) return;
  exporting.value = true;
  try {
    // 1. 等字体：手写解析器进行中的加载 + document.fonts
    const settled = await options.fontState.waitForSettled();
    if (settled.failedFamilies.length > 0) {
      const cont = await options.confirmFontFallback(settled.failedFamilies);
      if (!cont) return;
    }
    // 2. 打印说明（另存为 PDF）
    const fileName = toPdfFileName(options.documentName());
    if (!(await options.confirmPrintHint(fileName))) return;
    // 3. 构建打印面
    const stage = options.stageEl();
    if (!stage || typeof window.print !== "function") {
      throw new PdfExportError("print-unavailable", "当前浏览器不支持打印导出 PDF");
    }
    const surface = buildPrintSurface({ stageEl: stage });
    activeSurface = surface;
    // 4. 临时改名与打印态
    previousTitle = document.title;
    document.title = fileName;
    document.body.classList.add("we-printing");
    // 5. 等克隆面完成布局与字体（两帧 + fonts.ready）
    await nextPaint();
    await document.fonts.ready;
    // 6. 打印，清理交给 afterprint；另设兜底清理（dispose/下次导出/超时）
    printWindow.addEventListener("afterprint", handleAfterPrint, { once: true });
    window.print();
  } catch (err) {
    cleanup();
    options.reportError(pdfErrorMessage(err));
  } finally {
    exporting.value = false;
  }
}
```

- `handleAfterPrint` / `cleanup()`：幂等移除 `afterprint` 监听、`body.we-printing`、打印面与 `styleEl`、恢复 `document.title = previousTitle`、`activeSurface = null`。
- `dispose()`：路由离开、组件卸载、下次导出前调用 `cleanup()`；`exporting` 复位。
- 清理时机：Chrome/Edge/Firefox 的 `window.print()` 阻塞至对话框关闭并触发 `afterprint`；Safari 可能提前返回，因此不在 `window.print()` 返回后立即清理，而用 `afterprint` + 兜底定时器（如 120s）+ `visibilitychange`/`pagehide`/卸载清理覆盖用户取消与异常。
- `nextPaint()`：`requestAnimationFrame` 两次，确保克隆面插入后完成样式计算与布局，再进入打印。
- 错误文案：`no-pages` →「未找到可打印的文档页面」；`print-unavailable` →「当前浏览器不支持打印导出 PDF，请使用桌面版 Chrome / Edge / Safari / Firefox」；其他 →「导出 PDF 失败：…」。

### 页面接入（`WordEditorPage.vue`）

```ts
const stageEl = ref<HTMLElement | null>(null);
const { exporting, exportActive, dispose: disposePdfExport } = usePdfExport({
  stageEl: () => stageEl.value,
  documentName: () => activeDocument.value?.name ?? "未命名.docx",
  fontState,
  confirmFontFallback: (families) => askDialog(/* warning：字体未加载，继续/取消 */),
  confirmPrintHint: (fileName) => askDialog(/* info：将打开打印窗口，目标选「另存为 PDF」，文件名 fileName */),
  reportError: (msg) => message.error(msg),
});
```

- `<main class="we-main">` 或 `.we-stage` 增加 `ref="stageEl"`；点击按钮调用 `void exportActive()`。
- 按钮替换：原 `@click="download"` 的「下载 DOCX」改为 `@click="exportActive"` 的「导出 PDF」，`:disabled="busy || !activeDocument || !editorReady || exporting"`，导出中显示「正在准备…」；删除 `download()` 与原 session `downloadActive` 调用。
- 说明/确认弹窗使用现有 naive-ui `dialog.warning` / `dialog.info` 包装成 `Promise<boolean>`（`onPositiveClick` 解析 `true`，`onNegativeClick`/`onClose`/`onCancel` 解析 `false`，避免重复 resolve）。
- `onBeforeUnmount` 调用 `disposePdfExport()`；在 `WordEditorPage.vue` 或 `pdfExport.ts` 中 `import "./print.css"`，样式随 word-editor 懒加载 chunk 加载。
- 仅按钮文案与标题相关处变化；页面标题 `docName` 仍显示本地文档名（`.docx`），导出文件名由 `toPdfFileName` 生成 `.pdf`。

## 3. 关键流程

1. 用户点击「导出 PDF」→ 按钮进入忙碌态，`exporting=true`。
2. `waitForSettled()`：等待手写解析器 `sourceCache`/`inFlight` 中所有加载与 `document.fonts.ready`；若存在失败的手写字体族 → 弹窗列出字体名，用户选「取消」则结束（不弹打印窗），选「继续导出」进入下一步。
3. 弹说明窗：标题「导出 PDF」，说明「将在浏览器打印窗口输出，请把目标打印机选为『另存为 PDF』」，显示默认文件名；取消则结束。
4. `buildPrintSurface(stageEl)`：克隆 `.docx-editor` → 剔除菜单/工具栏/标尺/导航/弹窗/浮层 → 仅保留 `.docx-pages` 与全部 `.docx-page` → 写入命名 `@page` 尺寸规则 → 挂到 `body`。
5. 记录并临时把 `document.title` 设为 `toPdfFileName(docName)`（浏览器打印窗口默认文件名取页面标题），给 `body` 加 `we-printing`，等两帧 + 字体就绪。
6. `window.print()`：打印介质下原 `#app` 隐藏，只输出 `.we-print-root`；每页 `.docx-page` 顺序流排列并强制分页，页面尺寸由 `@page` 决定；用户在打印窗口选择「另存为 PDF」保存。
7. `afterprint` 触发 `cleanup()`：移除打印面、`styleEl`、`we-printing`、恢复标题与监听；`exporting=false`，编辑器状态与导出前完全一致。

## 4. 兼容性与风险

| 风险 | 应对 |
|---|---|
| 多页 `.docx-page` 在 `.docx-pages` 内是绝对定位 | 打印 CSS 覆盖为 `position: relative` 顺序流 + `break-after: page`；逐页固定行内宽高，不依赖原始 `top` 偏移 |
| 长文档页面是否全部在 DOM（虚拟化） | 实现时用 10+ 页文档实测 `document.querySelectorAll(".we-stage .docx-page").length` 与编辑器页数；若存在虚拟化只渲染可视页，则在建打印面时临时滚动/请求全部页面，或改用编辑器显示的页数循环触发渲染，确保 `pageCount` 等于文档总页数（列入验收） |
| 暗色主题变量继承到克隆面 | 在打印 CSS 对 `.we-print-root .docx-editor` 强制浅色关键变量与 `color-scheme: light`，`.docx-page` 强制白底；实测暗色模式下文字颜色不被反转为白色 |
| 命名 `@page` 兼容性 | 单尺寸文档同时输出无命名 `@page` 规则作为回退；混合纸张尺寸依赖 Chromium/Edge/Firefox 的命名页支持，Safari 若不支持则回退首个尺寸并在计划中标注已知限制 |
| 浏览器打印文件名取 `document.title` | 打印前临时设置标题为 `<基名>.pdf`，`afterprint`/`dispose` 恢复原 `document.title` |
| `window.print()` 在 Safari 可能不阻塞 | 不依赖返回值清理，统一走 `afterprint` + 超时/卸载兜底清理；`cleanup()` 幂等 |
| 打印背景被浏览器默认忽略 | `print-color-adjust: exact` 应用于打印面页面与内容节点 |
| 打印面克隆节点携带 `id`/`contenteditable` | 递归清除交互属性，避免重复 id 与可编辑语义；克隆不带事件监听器 |
| 导出过程误改文档/保存状态 | 只读 DOM 克隆，不调用编辑器修改命令、不写 IndexedDB；导出前后对比 `saveStatus`、内容与撤销栈 |
| 导出中用户切换文档/路由离开 | 导出弹窗与打印期间按钮禁用、导出中禁用文档切换（沿用 `busy` 门控或并入 `exporting`）；`dispose()` 兜底清理 |
| 第三方许可 | 不引入新依赖、不新增补丁；`package.json`、`pnpm-lock.yaml`、`web/patches/` 不变 |
| 打印面样式选择器命中不到 | 打印规则全部限定 `.we-print-root` 前缀；克隆保留 `.docx-editor` 外壳链以匹配 `@docx-editor.dev` 的 CSS 变量与后代选择器 |

## 5. 验证方式

- 构建验证：`cd web && pnpm typecheck`、`cd web && pnpm build`；确认主入口 bundle 不含导出模块、word-editor chunk 仅增加少量代码与 `print.css`。
- 浏览器实测：使用内置无头/桌面浏览器 CDP `Page.printToPDF` 或真实浏览器打印「另存为 PDF」验证：
  - 多页文档（手写字体 + 表格 + 图片 + 底纹 + 多字号加粗）导出 PDF 页数、页面尺寸、内容无缺失。
  - 会话上传本机字体（不刷新页面）与素材库手写字体分别验证；用 `pdffonts`（或 PDF 查看器字体属性）检查字体已嵌入为子集，`pdftotext`/选中复制确认文字可提取。
  - 暗色主题下导出白底正常。
  - 取消打印/取消弹窗后 DOM 无 `.we-print-root`、`body` 无 `we-printing`、标题恢复；连续导出无残留。
- 回归验证：本地文档库新建/打开/重命名/删除/导入、自动保存刷新恢复、手写字体与格式工具组、返回手写；Network 面板确认导出生效期间无文档/字体请求。
