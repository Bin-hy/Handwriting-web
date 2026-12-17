# Web PDF 填空编辑器（PDF Edit）PoC 验证记录

> 对应任务：`task.md` T0.1–T0.4；对应规格：`spec.md` P1–P7。
> 结论：**EmbedPDF 2.15.1 选型通过，不启用 P7 备选方案（pdf.js）**；底图 DPI 锁定 **300**，高亮建议识别采用 **前端 TypeScript 移植 Rust `detect_highlight_boxes`（200 DPI 检测画布）**。
> 验证环境：macOS arm64、Node 22.23.4、pnpm 12.23.0、Vite 8、Chromium 1255（Chrome for Testing）、WebKit 2388（Playwright）；Rust 参照程序由 `handwrite-sim 0.6.2` release 编译。测试日期 2026-12-17。

## 1. 测试 PDF 素材

临时素材位于 `web/public/__poc_pdfs__/`（T14 清理），生成方式：

| 素材 | 内容 | 用途 | 构造方式 |
|---|---|---|---|
| `exam.pdf` | 2 页中文数学试卷，含黄/绿/青/红高亮、表格内黄/绿/青高亮、跨行黄色高亮、姓名学号 | 主样例 | `/tmp/pdf_fill_poc/exam.html` 经 Chrome 打印为 PDF |
| `table.pdf` | 1 页实验数据记录表，含黄/绿/黄三个高亮单元格 | 表格高亮 | `/tmp/pdf_fill_poc/table.html` 打印 |
| `scan.pdf` | 2 页纯图像无文本层 | 降级手动画框 | `/tmp/pdf_fill_poc/scan.html` 打印 |
| `rotated.pdf` | `exam.pdf` 第 1 页 `/Rotate 90` | 旋转页 | `pypdf.PdfWriter` 设置 `page.rotate(90)` |
| `encrypted.pdf` | 密码 `secret` | 加密边界 | `pypdf` 加密输出 |
| `corrupt.pdf` | 非 PDF 字节 | 损坏边界 | 写入非法内容 |
| `empty.pdf` | 0 字节 | 空文件 | `touch` |
| `pages100.pdf` | 100 页（exam 页复制） | 性能/内存 | `pypdf` 合并 100 页 |
| `/tmp/pdf_fill_poc/over100mb.pdf` | 101 MB | 超限边界 | 复制 PDF 后填充空白 |

临时验证页：`web/poc.html`、`web/src/poc/*`（独立入口，未加入生产构建 inputs；验证脚本位于 `/tmp/pw/`，参照程序位于 `/tmp/hw_ref_hl` 与 `render-worker/target/release/hw-ref-hl`，均不入库）。

## 2. P1 查看器选型与许可

### 2.1 最终依赖（`web/package.json`，全部锁定 `2.15.1`）

| 包 | 版本 | 许可 | `dist` 体积（含 d.ts/source map） |
|---|---|---|---|
| `@embedpdf/core` | 2.15.1 | MIT | 1.1 MB |
| `@embedpdf/engines` | 2.15.1 | MIT | 4.2 MB |
| `@embedpdf/models` | 2.15.1 | MIT | 764 KB |
| `@embedpdf/pdfium` | 2.15.1 | MIT | 7.2 MB |
| `@embedpdf/plugin-document-manager` | 2.15.1 | MIT | 448 KB |
| `@embedpdf/plugin-interaction-manager` | 2.15.1 | MIT | 692 KB |
| `@embedpdf/plugin-render` | 2.15.1 | MIT | 276 KB |
| `@embedpdf/plugin-scroll` | 2.15.1 | MIT | 568 KB |
| `@embedpdf/plugin-selection` | 2.15.1 | MIT | 828 KB |
| `@embedpdf/plugin-viewport` | 2.15.1 | MIT | 476 KB |
| `@embedpdf/plugin-zoom` | 2.15.1 | MIT | 700 KB |

- 未引入完整 UI/annotation/form/signature 插件；未引入 `pdf-lib`；无遥测依赖。
- PDFium WASM：`@embedpdf/pdfium/dist/pdfium.wasm` = **4,646,932 字节（4.43 MiB）**，经 Vite `import pdfiumWasmUrl from "@embedpdf/pdfium/pdfium.wasm?url"` 自托管，无任何 CDN 请求。
- 版本原因：npm 官方源可见 `2.15.1` 与 `3.8.0`，但当前镜像（npmmirror）缺 `@embedpdf/engine-core@3.8.0`，v3 无法稳定安装；v2.15.1 全套版本一致、Vue 3 + Vite 8 通过。`pnpm install --frozen-lockfile` 与 `pnpm typecheck` 通过（`git diff`：package.json +11 行、lockfile +458 行）。
- 许可结论：全部 MIT，可商用，无 copyleft 传染项。

### 2.2 集成要点（已写入 PoC，供 T5 复用）

1. `EmbedPDF` 组件从 `@embedpdf/core/vue` 导入；插件以 `createPluginRegistration(XxxPluginPackage, config)` 传入。
2. 引擎：`usePdfiumEngine({ wasmUrl: new URL(pdfiumWasmUrl, window.location.href).href, worker: true, fontFallback: null })`。
   - **必须传绝对 URL**：Vite `?url` 返回根相对路径，在 blob Worker 内 `fetch` 失败；`worker: true` 正常。
   - `fontFallback: null` 禁止字体 CDN 回退；全程网络仅本地 dev 资源，无第三方 CDN 请求。
3. 打开文档：`openDocumentBuffer({ buffer, name, documentId, autoActivate: true }).toPromise()` 只返回 `{ documentId, task }`，**还须 `await res.task.toPromise()`** 才等到真正加载完成（否则 0 页）。
4. **文档加载完成（文档状态可用）后再挂载 `Viewport`/`Scroller`**，否则报 `Scroll state not found for document`。
5. `RenderLayer` 不向 `renderPage` 透传页面旋转，旋转页会横向压扁；改为自建页面图组件显式传 `rotation: (page.rotation + doc.rotation) % 4`，旋转页显示正确。
6. `renderPage` 默认不应用页面自带旋转；需要旋转后的底图时显式传 `options.rotation`（0/1/2/3 分别 0/90/180/270°）。
7. 文本选择：页面内容与 `<SelectionLayer>` 必须在 `PagePointerProvider` 内、外层 `GlobalPointerProvider`，并调用 `cap.enableForMode("pointerMode", { enableSelection: true }, documentId)`，否则拖选无响应。
8. 禁止旧文档状态残留：每次打开前 `closeDocument`，用递增序号丢弃过期打开结果；`docReady` 后才渲染阶段组件。

## 3. 打开与异常 PDF 表现（P1/P6）

| 素材 | 结果 | 打开耗时（含引擎） | 备注 |
|---|---|---|---|
| `exam.pdf`（2 页） | 正常，连续滚动显示 2 页 | 约 28–29 ms | 中文、表格线、多色高亮渲染正常 |
| `table.pdf`（1 页） | 正常 | 约 42–58 ms | — |
| `scan.pdf`（2 页） | 正常 | 约 39 ms | 无文本层（拖选 `count=0`，不报错） |
| `rotated.pdf`（1 页，`/Rotate 90`） | 正常，页面 959×678 横向显示 | 约 42 ms | 需显式传 rotation 渲染 |
| `pages100.pdf`（100 页） | 正常；滚到第 100 页并渲染末页 51 ms | 101 ms（含页面加载） | JS heap：打开后 59.5 MB → 翻到末页并渲染后 100.6 MB |
| `encrypted.pdf` | 失败：`{code:4,"FPDF_LoadMemDocument failed"}` | — | 可捕获、可重试，不进入编辑态 |
| `corrupt.pdf` | 失败：`{code:3,"FPDF_LoadMemDocument failed"}` | — | 同上 |
| `empty.pdf` | 失败：`{code:3,"FPDF_LoadMemDocument failed"}` | — | 同上 |
| `over100mb.pdf`（101 MB） | 前置校验拒绝：“文件过大（101.0 MB），上限 100MB” | — | 不上传、不解析 |
| `.docx` | 前置校验拒绝：“仅支持 .pdf 文件” | — | 引导提示由实现文案完善 |

- PoC 页面本身是独立入口，**生产构建 `pnpm build` 产物中不存在 `poc.html`，也不含任何 pdfium/embedpdf 代码**（`dist/assets` 无相关 chunk，`grep pdfium dist/assets/*.js` 无结果）；主入口 `index-*.js` 1.63 kB。实现阶段（T5/T6）用动态 `import()` 懒加载编辑器并将其作为验收项再次确认。
- 主线程：WASM 渲染在 Worker 中；100 页文档翻页/缩放未出现长任务卡顿（页面切换由滚动驱动懒渲染）。

## 4. P2 文本选择与坐标换算

结论：**`SelectionLayer` 返回的选区矩形就是「显示归一化 PDF 点」**——单位为 72 DPI 的 PDF 点，左上角为原点、y 向下，已应用页面自带旋转；与缩放倍率、DPR 无关，可直接作为会话区域真源，无需额外旋转/缩放换算。

验证数据（Chromium）：

| 场景 | 选区 `bounding`（origin + size） | 核对 |
|---|---|---|
| `exam.pdf` 第 1 行姓名（缩放适应宽度 161%，DPR 1） | `{x:51,y:104,w:280,h:14}`；分段 `51..235`、`256..331` | 与 PDF 文本矩阵算出 `x = 45 + 8×0.75 = 51pt` 一致；文字“姓名：张三 学号：20260001 班级：数应 1” |
| 同上（DPI/缩放变化） | 缩放至 121% 后同一行仍为 `{51,104,280,14}`；DPR 1 与 DPR 2 结果逐位相同 | 缩放/DPR 不漂移 |
| `rotated.pdf`（`/Rotate 90`，显示为 842×595 横向） | `{x:103,y:179,w:157,h:14}`，文字“x)=x² 在 x=2 处的导数为 4” | 选区高亮 DOM：`left:117.317px; top:203.881px; width:178.823px; height:15.946px`，页面 CSS 宽 958.947px → `zoom=958.947/841.92=1.139`，`117.317/1.139=103.0`、`203.881/1.139=179.0`、宽高同理，证明选区坐标 = 显示归一化 PDF 点（旋转已应用） |
| `scan.pdf`（无文本层） | `count=0`，无异常 | 自动降级为手动画框 |
| WebKit（exam.pdf） | 文本“姓名：张三 学号：20260001 班级：数应 1”，`{x:51,y:104,w:280,h:14}`，与 Chromium 一致 | 渲染 200 DPI PNG 正常 |

估算公式（T1 实现）：
- 视口 → PDF 点：`pt = (client - pageRect.topLeft) / zoom`（`zoom` 为 CSS px/PDF pt，可从 `ScrollState.currentZoomLevel` 或 `pageRect.width / pageBox.widthPt` 取得）。
- PDF 点 → 底图像素：`px = pt × DPI / 72`（DPI 取 300，见 §5）。
- 字号估算：`fontSizePt ≈ bounding.height × 0.9`（上下留白修正后取 1 位小数，允许用户改）。

残留风险：WebKit 下按与 Chromium 相同的拖拽路径在 `rotated.pdf` 上未产生选区（普通页正常）；Firefox 本机 Playwright 版本启动崩溃（`firefox-1572` Target crashed、`firefox-1538` 协议不匹配，系统未装 Firefox），未完成实测。两者列入 T13 浏览器矩阵复测；若 WebKit 旋转页选区确有缺陷，F4 仍可手动画框兜底。

## 5. P3 渲染 → wasm 闭环与底图 DPI

### 5.1 栅格化性能（EmbedPDF `renderPage`，PNG）

| DPI | 页面尺寸（exam.pdf A4） | 耗时/页 | PNG 体积 | 旋转页（rotation=1）尺寸 |
|---|---|---|---|---|
| 200 | 1653×2339 | 40–63 ms | 277 KB（p0）/149 KB（p1） | 2339×1653 |
| 300 | 2479×3508 | 77–108 ms | 474 KB（p0）/281 KB（p1） | 3508×2479 |

- `renderPage({ pageIndex, options: { scaleFactor: dpi/72, rotation, imageType: "image/png" } })` 返回 PNG `Blob`；`rotation` 传 0–3 生效，输出方向与查看器显示一致（旋转页底图横向）。
- 200 DPI 输出与 Poppler `pdftoppm -r 200` 输出尺寸一致（均 1653×2339）。

### 5.2 wasm 闭环（`handwrite_wasm`，Node 直接加载 `handwrite_wasm_bg.wasm`）

构造 `UiParams`：`fontPath=asset://font/zhongqi-wujiarui`、`backgroundPath=asset://image/poc_exam_0`、`backgroundPages=[asset://image/poc_exam_0, asset://image/poc_exam_1]`，2 个区域（第 1 页姓名行、第 2 页文本框，字号按 `pt×DPI/72`）。

| DPI | `put_asset` | `render_preview` | `render_page` | `export_pdf` | 导出 PDF | 节点 RSS 峰值 |
|---|---|---|---|---|---|---|
| 200 | 0.7 ms | 83–102 ms（2 页） | 36–37 ms | 90–91 ms | 214 KB，2 页；Mediabox 396.72×561.36 pt；内嵌图 1653×2339 | 168 MB |
| 300 | 0.7 ms | 162–178 ms（2 页） | 80–81 ms | 166–198 ms | 341 KB，2 页；Mediabox **594.96×841.92 pt（A4）**；内嵌图 2479×3508 | 230 MB |

- 区域位置校验：`preview_0` 与底图逐像素差分，改动包围盒完全落在区域矩形内（200 DPI：区域 `x=142..920,y=289..328`，差分 `144..857,288..328`；300 DPI 同类），位置偏差 ≤ 1 像素，远优于 ≤ 2 预览像素标准。
- 参照说明：本机无法运行旧服务端/Rust `document_to_page_images_opt` 链路——`handwrite-sim` 的 `embedded_pdfium.bin` 构建产物为 0 字节且系统无 `libpdfium.dylib`，`import-rasterizer --self-check` 报 `PDFIUM_UNAVAILABLE`。参照采用：① Poppler 200 DPI 渲染尺寸核对；② 旧代码事实：`backend/internal/handwriting/importjob/service.go:267` 旧导入 `DPI: 200`；③ Rust `detect_highlight_boxes` 参照（见 §6）。页面内容以同一 PDF 同一 DPI 栅格化为等价参照。
- **发现 1（必须处理）**：直接以原版面作底图时，被框选区域内的原印刷文字/高亮会与手写渲染重叠（PoC 预览中“姓名：张三”出现原字+手写字双影）。旧链路在生成底图时擦除了高亮框。结论：**T4 栅格化时须对「已应用区域矩形」做白色遮罩擦除**（按 300 DPI 像素坐标，含边界取整；纯底图模式无区域不擦除），再注册为背景，保证与旧路径观感一致。擦除只影响底图，不影响区域坐标与导出位置。
- **DPI 决定：统一采用 300 DPI**。依据：300 DPI 下导出 PDF 页面为真实 A4（594.96×841.92 pt）且内嵌 2479×3508 满足 300 DPI 输出；200 DPI 底图导出页面会缩为 5.5×7.8 in（396.72×561.36 pt，沿用旧路径的缩放行为）。耗时仍在可接受范围（单页栅格化 ≤ 108 ms，2 页预览+导出 < 0.4 s，RSS 约 230 MB）；100 页极限场景按页顺序栅格化并释放临时对象，若 T13 实测 200 页内存压力过大，只需将 `rasterize` 的 DPI 常量改为 200（换算公式同步使用该常量）。

## 6. P5 高亮建议识别

### 6.1 方案选择

**前端 TypeScript 移植 Rust 算法**（`highlightDetect.ts`）：
- 检测画布固定 **200 DPI**（`DETECT_DPI = 200`，与旧服务端识别输入分辨率一致）：将页面 PNG 绘制到 OffscreenCanvas 取 `ImageData`，按 `is_highlight_pixel` 条件扫描 + 8 邻域 BFS 连通域（过滤 `w≥15 && h≥8 && count≥30`）→ 颜色分类 `classify_highlight_color` → `merge_close_boxes` 合并。
- 未选择「Rust 编译到 wasm」：现有 `handwrite_wasm` 不含该导出，需改动 core 与重新构建 wasm 产物；算法纯像素运算，TS 移植代码量小、无构建链改动。
- **改进合并规则**：在 `merge_close_boxes` 判定可合并后，增加守卫——若两框并集与任一其它「不同高亮色」框相交，则禁止合并。修复旧算法在相邻多色表格单元格上跨色吞并的缺陷（见 6.3）。
- 建议框输出（PDF 点）：`x,y,w,h = 像素 × 72 / 200`；`highlight = 颜色名`；`source: "highlight"`；颜色→角色归并按首次出现顺序分配 `roleId = 2,3,…`（与旧 `combine_page_regions_with_role_map` 的 `color_map` 一致），`roleId=1` 保留打印体；建议框文字初始值：PoC 阶段未接自动文字提取（旧链路用 PDFium 字符盒提取）；实现时可用 `@embedpdf/pdfium` 的 `FPDFText_GetBoundedText` 按矩形提取（可选增强），失败或扫描件则文字留空由用户输入。
- 接受建议框后应用时，与手动区域同样进入 §5「区域矩形擦白」流程，避免高亮底色+原文字与手写重叠。

### 6.2 与 Rust `detect_highlight_boxes` 参照对比（同图同分辨率，200 DPI）

参照程序：`/tmp/hw_ref_hl`（依赖 `handwrite-sim 0.6.2` 真实函数）；前端原型：`/tmp/pw/hl_detector.js` 在浏览器 OffscreenCanvas 上运行。

- `exam_200_0.png`：Rust 输出 11 框；JS 移植（含合并）**逐框完全一致**：
  `yellow@250,283,73x51`、`green@489,283,165x51`、`cyan@821,283,148x51`、`yellow@702,491,23x51`、`green@725,595,19x51`、`cyan@508,702,15x51`、`red@546,806,42x51`、`yellow@141,1120,1351x120`（跨行合并）、`yellow@865,1382,395x93`、`green@865,1478,395x91`、`cyan@865,1572,395x90`。
- `exam_200_1.png`：Rust 2 框；JS 一致：`yellow@214,395,424x51`、`green@215,604,817x51`。
- `table_200_0.png`：Rust 输出 2 框 `yellow@601,396,382x254`、`green@601,482,382x82`——旧算法把上下两个黄色单元格隔着中间绿色单元格合并成一个大框（高度 254 覆盖三行），属明显误并。JS 加防跨色合并守卫后输出 **3 框**：`yellow@601,396,382x83`、`green@601,482,382x82`、`yellow@601,567,382x83`，其余样例结果不变。
- 耗时（Chromium，含 OffscreenCanvas 解码后的检测段）：200 DPI 页面约 **11–27 ms/页**。
- 分辨率敏感性：同一 `exam_200_0.png` 缩到 0.72×（≈144 DPI）检出 9 框（漏单个字符高亮 `green@725`、`cyan@508`），缩到 0.48×（≈96 DPI）仅 8 框（再漏 `yellow@702`）。故检测必须在 200 DPI 固定分辨率下进行，不能直接在缩放后的视口画布上做。

### 6.3 旧链路差异说明

- 旧服务端在 `detect_highlight_boxes` 后还会 `merge_wrap_line_boxes`（基于 PDF 字符行签名补合零重叠跨行）、`erase_highlight_boxes`（擦除底图高亮）、`combine_page_regions_with_role_map`（提取文字与字号）。PoC 只对齐了核心检测/合并/颜色分类；跨行零重叠补合在样本中未出现（exam 的跨行已有水平重叠，已被 `merge_close_boxes` 合并），若 T13 样本出现可再补该规则；擦除与文字提取按 §5、§6.1 在编辑器/栅格化阶段处理。
- 与旧路径的表格对比：旧 DOCX 路径有专门表格解析，PDF 路径没有；新方案凭防跨色守卫已能在纯 PDF 表格上正确拆分三色单元格。

## 7. P4/P6 结论

- P4：`/` 首屏不加载 EmbedPDF/PDFium（PoC 独立入口未进生产构建；实现阶段动态 import + 构建分包验收）；WASM 在 Worker 运行；100 页打开 101 ms、末页渲染 51 ms、JS heap ≤ 约 101 MB；打开/翻页不阻塞主线程。
- P6：Chromium 下 9 类素材全部有明确行为（正常 / 明确错误 / 前置拒绝）；WebKit 正常页与渲染通过；Firefox 本机无法实测，留待 T13；加密/损坏/空文件统一映射为中文文案（加密：“PDF 已加密，暂不支持打开”；损坏/空：“PDF 文件已损坏或无法解析”）；主站内容在打开失败时不改动。

## 8. P7 结论与锁定清单

- EmbedPDF 关键项全部通过，**不触发备选方案**。
- 锁定依赖：`web/package.json` 中上表 11 个 `@embedpdf/*@2.15.1`（精确版本，无 `^`）；`pnpm-lock.yaml` 已更新；无 `pdf-lib`、无商业 SDK、无遥测/CDN。
- 安装验证：`cd web && pnpm install --frozen-lockfile && pnpm typecheck` 通过。

## 9. 对实现任务的补充约束（由 PoC 新增）

1. T3（高亮识别）：检测画布固定 200 DPI；移植 raw BFS + 合并 + 防跨色合并守卫；框坐标 ×72/200 转 PDF 点；颜色→`roleId≥2` 按首次出现顺序归并。
2. T4（栅格化）：底图 DPI 取 300；逐页 `renderPage` 时必须传 `rotation`；注册底图前对应用区域矩形做白色遮罩擦除（避免双影）；逐页释放 canvas/Blob。
3. T5（查看器）：按 §2.2 的集成要点封装；选区坐标直接视为显示归一化 PDF 点（旋转已应用），无需再变换；旋转页渲染显式传 rotation。
4. 文案错误码：加密 code=4、损坏/空 code=3、超 100MB/非 PDF/超 100 页在前置校验拦截。
5. T13 必须补测 Firefox 与 WebKit 旋转页文本选择。

## 10. 复现命令（摘要）

```bash
# dev server（PoC 页面）
cd web && pnpm dev --host 127.0.0.1
# 打开样例并采集状态/日志
cd /tmp/pw && node poc1.mjs exam.pdf
# 文本选择（缩放/DPR/旋转）
node sel_verify.mjs            # DPR 1/2、缩放不变性
node poc_select2.mjs exam.pdf  # 普通页
node poc_select2.mjs rotated.pdf
node sel_dom.mjs               # 旋转页选区 DOM 几何核对
# 栅格化 200/300 DPI
node render_pages.mjs exam.pdf 200
node render_pages.mjs exam.pdf 300
node render_rot.mjs            # 旋转页 rotation 参数
# wasm 闭环（Node）
node /tmp/pdf_fill_poc/wasm_loop.mjs 200   # 200 / 300
# 高亮检测对比
/tmp/hw_ref_hl/target/release/hw-ref-hl <png>   # 实际路径 render-worker/target/release/hw-ref-hl
node /tmp/pw/hl_js2.mjs <png...>
# 异常/超限校验
node poc_files2.mjs
```

## 11. T13 实现后实测补充（2026-12-17）

- 查看器缩放：除工具栏按钮/适应宽度/适应页面对外，`PdfViewerStage.vue` 在 `.pdf-stage` 上监听 `wheel`，仅当 `ctrlKey || metaKey` 时调用 `useZoom().provides.requestZoomBy(delta)`（`delta` 为比例值，约 ±0.36；未挂载 `ZoomGestureWrapper`，因此不依赖其未连接的 `useZoomGesture`）。实测 186% → Ctrl+滚轮上滚 222% → 下滚两格 150%，普通滚轮只滚动不缩放。
- 旋转页 `/Rotate 90`：查看器显示页盒 841.92×594.96pt（CSS 1108×783），应用后区域坐标与拖框分数理论值误差 <1px；导出底图 3508×2479。
- 本地导出在 Chrome / WebKit / Firefox 三端均校验：PDF 为 `594.96×841.92pt`、每页 1 张 `2479×3508` 图像（300 DPI）；PNG ZIP 为 `page-001.png`。
- 100 页文档可打开（分页懒挂载，DOM 内约 5 个页盒）；101 页在前置校验被拒并提示“最多 100 页”。
- 失败重试：对应用区域做白色遮罩阶段注入异常时得到“第 1 页底图遮罩处理失败：…”且不写入主站；恢复后同会话重试应用成功。
- 所有验收证据与遗留事项（Edge 未安装、服务端导出兜底未在本机启动后端实测）记录于 `checklist.md` 底部“验收记录”。
