# Web PDF 填空编辑器（PDF Edit）替换「导入 PDF / Word 打印底图」Spec

## 背景

- 手写主站现有的「导入 PDF / Word 打印底图」是一条**服务端重链路**：前端上传 PDF/DOCX → 后端 `importjob` → 对象存储 → `render-worker`/栅格化器（PDFium；DOCX 先由 LibreOffice 转 PDF）→ 回传逐页 PNG 与识别区域 → 主站进入文档模式。它承载了“试卷/表格原样保留底图、高亮文字转手写填空”的核心场景，但存在以下问题：
  1. **自动识别是唯一入口，且没有任何纠错策略**：高亮识别错了只能逐个区域拖动/修改/删除，不能一键清空识别结果改为手动框选，也不能重新识别；DOCX 路径还出现未高亮单元格整表被提取为手写区域的缺陷（表格高亮 bug）。
  2. **服务端依赖重**：需要导入接口、对象存储临时对象、导入任务轮询、render-worker 导入分支、服务器 LibreOffice（DOCX→PDF）与 PDFium，部署和运维成本高。
  3. **隐私面大**：用户文档需要先上传到服务端对象存储再下载底图，与“本地预览/本地导出”的定位不一致。
  4. **易与 Word 编辑器混淆**：Word 编辑器（`/word-editor`，docx-editor）是流式 DOCX 编辑与手写字体导出工具，与“在固定版面上手写填空”是两种文档模型；在 Word 编辑器上补 PDF 编辑来替代，会把两套引擎硬塞进一个页面，成本高且破坏其纯本地、零后端的定位。
- 前端现有 `handwrite_wasm` 已具备 `put_asset`（注册字体/背景字节）、`render_preview` / `render_page` / `export_pdf`（手写渲染与 300 DPI PDF 组装）、`parse_docx`；主站下游的区域列表、8 向微调、角色与多笔迹、笔画扰动、错字涂改、图形标注、导出与授权配额均已就绪且经过验证。
- 结论：**用「PDF 填空编辑器（PDF Edit）」整体替换「导入 PDF / Word 打印底图」**——只替换“入料”链路（服务端导入 → 浏览器本地 PDF 查看/框选），下游渲染、导出、授权全部复用现有实现；同时彻底退役 Web 服务端导入链路。

## 目标

- 用纯浏览器本地的 PDF 填空编辑器替换手写主站的「导入 PDF / Word 打印底图」：用户打开本地 PDF，在页面视图上框选或选择文本创建手写填空区域（可选辅助高亮识别），应用后进入原主站文档模式预览、微调、导出。
- 查看器层继承成熟开源前端 —— **EmbedPDF**：使用其渲染、缩放、翻页、文本选择与视口坐标能力（仅渲染内核/必要插件，不引入完整 UI 与 annotation/form 编辑器）；**导出层不依赖 EmbedPDF 的导出**，继续使用现有 `handwrite_wasm`（`render_page` / `render_preview` / `export_pdf`），保持手写模拟效果与 300 DPI 导出一致。
- 自动高亮识别降级为**可选的辅助建议**：主路径是手动框选 / 文本选择；识别结果可批量接受、批量清空、逐框删除，不再作为强制导入结果。
- 移除 Web 服务端导入链路及 DOCX 当底图路径；不再依赖服务器 LibreOffice。**所有 PDF 内容与手写数据不出浏览器**（仅保留导出授权/配额等元数据请求）。
- 保持主站既有文字模式、`导入 Word 正文 (.docx)`、Word 编辑器、导出与授权体系不受影响。

## 总体架构

```
PDF 填空编辑器（主站内全屏弹层 / 新模块 web/src/modules/handwriting/pdf-fill/）
  ├─ 查看器层：EmbedPDF（PDFium WASM）：打开 PDF、连续滚动、缩放、翻页、文本选择、视口坐标
  ├─ 编辑层（自建 overlay）：手动框选 / 文本选择建区域 / 高亮建议框 / 移动缩放 / 文字与角色编辑
  ├─ 辅助识别（可选）：前端高亮像素检测（PDF 页渲染 canvas 上连通域）→ 建议框
  ├─ 应用/栅格化：按页渲染页面 PNG 注册为背景资源，区域由 PDF 点换算为背景像素
  └─ 写回原主站状态：store.docPages + store.regions + store.roles
         ↓
现有主站下游（零改动）：预览 / 区域面板 / 角色与多笔迹 / wasm 渲染 / 本地 300 DPI 导出 / 授权配额
```

### 关键设计决策

1. **替换口径：只换入料，下游全留。** 新编辑器产出的页面背景与区域仍写入现有 `store.docPages`、`store.regions`、`store.roles`，后续预览、微调、角色配置、图形标注、导出与授权沿用当前代码；不重写渲染与导出界面。
2. **模块归属与入口形态：** 编辑器归属手写主站模块（需读写主站 store，不新建独立路由；`/word-editor` 的 docx-editor 不承载 PDF）。以全屏弹层/覆盖层形式打开，应用后回到主站文档模式预览。与 Word 编辑器只共享字体模块。
3. **坐标唯一真源为 PDF 点（1/72 inch）：** 编辑会话内区域统一以 PDF 页面坐标（点，左上角为原点、x 向右、y 向下，已按页面显示框 CropBox 与页面旋转归一）存储；查看缩放、预览 DPI、导出 DPI 只做换算，不改变区域数据。写回主站 store 时再换算为底图像素坐标以复用现有 Region 结构。
4. **导出层复用现有 wasm，不引入 pdf-lib：** 最终 PDF 仍为“底图 + 手写渲染”的 300 DPI 位图层 PDF（与现有打印底图产物一致），由 `handwrite_wasm.export_pdf` 组装；不新增矢量文字嵌入导出（后续如需要另立项）。现有本地导出（`web-local-export`）的授权扣次与服务端兜底逻辑不变。
5. **高亮识别仅作建议：** 编辑器可一键对当前页做高亮检测，产出带来源标记的建议区域（`source: "highlight"`）；建议区域可批量接受 / 一键清空 / 逐框删除，与手动区域一并编辑；任何识别失败都不阻止手动完成填空。
6. **纯底图模式保留：** 可不创建任何区域直接应用，PDF 原样作为纸张底图（等价旧「仅作为纯底图」）。
7. **DOCX 不再作为底图：** 编辑器只接受 `.pdf`；Word 模板用户引导至 Word 编辑器导出 PDF 后再打开，或使用主站「导入 Word 正文 (.docx)」。

### 核心数据结构

#### 编辑会话（`pdf-fill/types.ts`）

```ts
export interface PdfFillPageBox {
  page: number;            // 0-based
  widthPt: number;         // 显示页宽（PDF 点，已考虑旋转）
  heightPt: number;        // 显示页高
  rotation: 0 | 90 | 180 | 270;
}

export interface PdfFillRegion {
  id: string;
  page: number;            // 0-based
  x: number; y: number;    // PDF 点，页面左上原点
  w: number; h: number;    // PDF 点
  text: string;
  roleId: number;          // 0=主手写体（未指定）；>=2 手写角色；1 打印体
  fontSizePt: number;      // 区域字号（可由框高/文本行数推导，可编辑）
  lineSpacing?: number;    // 可选，缺省沿用全局
  source: "manual" | "selection" | "highlight";
  highlight?: string | null; // 建议来源色（如 yellow / green / #ff9900）
}

export interface PdfFillSession {
  fileName: string;
  fileBytes: ArrayBuffer;  // 仅保留在当前页面内存，用于会话内再次编辑与重新栅格化
  pageCount: number;
  pages: PdfFillPageBox[];
  regions: PdfFillRegion[]; // PDF 点坐标，会话真源
  roles: Array<{ roleId: number; highlight: string | null }>; // 角色色映射草稿
}
```

#### 写回主站的边界

- 主站现有 `Region` 仍使用**底图像素坐标**；应用时按 `像素 = PDF点 × DPI / 72` 换算。底图默认按 **200 DPI** 栅格化（与旧服务端导入默认 DPI 一致；如 PoC 证明 300 DPI 底图在现有导出链路中更清晰且性能可接受，可统一提高，但区域换算与导出结果必须保持一致）。
- 角色沿用现有约定：`roleId = 1` 为打印体角色，`roleId >= 2` 为手写角色；同一高亮颜色归并到同一手写角色（沿用现有 `classify_highlight_color` / `getHighlightInfo` 的颜色语义，具体映射规则在实现时对齐现有代码）。

### 主流程

1. 主站「① 内容 → 打开 PDF 填空（PDF Edit）」或快速开始「导入试卷 / 表格底图」→ 选择（或拖入）本地 `.pdf`。
2. 新编辑器全屏打开：EmbedPDF 渲染页面；工具栏提供：选择/手型、框选区域、高亮识别（建议）、角色/字号面板、区域列表、纯底图、应用、取消。
3. 用户通过以下任一方式创建区域：
   - 在页面上拖出矩形框，输入或确认文字（弹窗/侧栏输入，支持多行）；
   - 拖选页面文本：以选区包围盒与选中文字创建区域（自动估算字号），无文本层页面（扫描件）自动降级为手动框选；
   - 点击「识别高亮」：对当前页生成建议框列表，可批量接受或清空。
4. 用户移动/缩放/删除区域，修改文字、字号、所属角色；区域每次变更仅更新会话数据，不触发布局重算。
5. 点「应用」：逐页栅格化生成 PNG 底图并注册到主站文件系统，写入 `store.docPages` / `store.regions` / `store.roles`，关闭编辑器并触发预览；状态栏提示页数与区域数。
6. 失败（PDF 损坏/加密/超限/栅格化失败）给出明确中文错误，不覆盖主站已有内容；编辑器保持打开可重试或取消。
7. 会话内可再次点击「编辑 PDF 框选」重新打开编辑器，回填当前区域（由主站像素坐标反算为 PDF 点）；若当前底图不是本次会话的 PDF（如切换过背景/预设），则提示需重新选择 PDF。

## 功能需求

- **F1 打开本地 PDF：** 入口替换原「导入 PDF / Word 打印底图」，只接受 `.pdf`；支持按钮选择与拖拽；校验文件类型、大小（沿用上限 ≤ 100MB）、页数（≤ 100 页）与可解析性；加密/损坏/超限/空文件给出明确中文错误，不进入编辑态。若主站已有正文/底图/区域/图形，沿用现有覆盖前确认语义（成功后替换，失败保留旧内容）。
- **F2 查看器基础能力：** 打开后按文档页序连续滚动显示全部页面（按需懒渲染）；支持缩放（适应宽度/百分比/按钮与 Ctrl+滚轮）、页跳转与当前页指示、显示页自带的旋转方向；不要求旋转编辑、文本重排或页面增删。
- **F3 手动框选创建区域：** 在查看器中拖拽拉出选框（PDF 点坐标），松开后创建区域并录入文字；支持在任意页创建多个区域；空白文字也允许暂存但应用时给出提示或忽略（与现有区域行为对齐）。
- **F4 文本选择创建区域：** 支持在带文本层的页面上拖选文本，将选区范围与文字（含换行整理）创建为区域，并按选区框高/行数估算 `fontSizePt`；用户可再改字号；无文本层的页面或选择失败时不阻断，只用手动框选。
- **F5 辅助高亮识别：** 当前工具栏提供「识别高亮（建议）」；点击后对当前页（可选全部页）前端检测高亮底色并生成建议区域（继承自动分组为不同手写角色），结果以明显“建议”样式呈现，支持：全部接受、清空全部建议、逐框删除/编辑；识别过程中不锁定手动操作；未检测到高亮时给出明确提示。识别算法优先复用 Rust core `detect_highlight_boxes` 算法思想/编译到 wasm，或前端等价像素连通域实现，由 PoC 决定。
- **F6 区域编辑与微调：** 选中区域后可拖动平移、8 向缩放手柄缩放；可修改文字（多行）、字号（pt）、角色、删除、复制；显示当前页区域列表并可点击定位；操作具备键盘支持（Delete 删除、Esc 取消选中/退出子模式）；所有编辑即时反映在会话数据中。
- **F7 角色与高亮颜色映射：** 沿用主站角色体系：建议/选中的多色高亮按颜色归并生成对应手写角色（roleId ≥ 2），并记录 `highlight` 供角色面板显示；用户可在编辑器内为区域切换角色或新建角色；打印体（roleId=1）区域可作为纯印刷保留区（不手写）。应用后角色写入 `store.roles`，与现有角色面板/多笔迹配置联动。
- **F8 纯底图模式：** 不创建任何区域时可直接应用，所有页面作为底图进入主站文档模式（等价旧「仅作为纯底图」）。
- **F9 应用与写回：** 「应用」后按页栅格化 PDF 页面为 PNG（异步、带进度与可取消），注册为背景资源并写入 `store.docPages`、`store.backgroundPath`（第一页）、`store.regions`（换算为像素坐标）、`store.roles`；清空旧区域/图形/选中态并退出标注模式（与旧 `importDocument` 成功后的清理行为一致）；保持首屏/多页预览与既有导出链路可用。
- **F10 再次编辑：** 应用后在主站文档模式提供「编辑 PDF 框选」入口，会话内可重开编辑器回填当前会话的区域与角色（按 PDF 点反算）；PDF 原始字节仅保存在当前页面内存，刷新/离开后失效；无法恢复时提示重新选择同一 PDF，不破坏现有数据。
- **F11 多页与限额：** 超过页数/大小限制在打开阶段拒绝并提示；单页栅格化失败给出页码化错误；大量页面时按页处理并释放资源，不整篇一次性占用内存。
- **F12 失败与取消：** 编辑器内取消/关闭/按 Esc 返回主站且不改动现有状态；应用失败保留原编辑会话供重试；栅格化中断（取消）不写入半成品。
- **F13 文案与帮助更新：**
  - `ParamsPanel.vue` 入口改为「打开 PDF 填空（PDF Edit）」（或等价名称），说明改为“打开本地 PDF，框选/选字或识别高亮标出手写填空，原版面保留为底图”；
  - `QuickStart.vue` 的「导入试卷 / 表格底图」走新入口；
  - `HelpModal.vue`「📑 试卷/表格高亮填空」Tab 重写为 PDF Edit 工作流（打开 PDF → 框选/选字/可选高亮建议 → 调角色 → 应用 → 导出），删除“另存 PDF 再导入”“Word 打印底图”旧指引，改为“Word 模板请先在 Word 中另存为 PDF，或用 Word 编辑器/导入 Word 正文”；
  - `AboutModal.vue`、`web/src/generated/UiParams.ts` 相关注释与 `store.ts` 状态文案中不再出现“导入 PDF / Word 打印底图”“DOCX 底图”旧描述。
- **F14 DOCX 走既有路径：** `.docx` 不再进入底图编辑器；主站保留「导入 Word 正文 (.docx)」与「Word 编辑器」两个入口且文案说明各自用途。

## 非功能需求

- **N1 隐私与数据边界：** 打开、解析、渲染、框选、识别、栅格化全程在浏览器本地完成；PDF 文件字节与页面内容不上传服务器、不写 localStorage/IndexedDB、不进入日志；唯一网络请求为字体素材清单/字体文件、导出授权/配额与（移动端或本地失败时的）服务端导出兜底元数据；不新增后端接口。
- **N2 模块边界与按需加载：** PDF 编辑器、EmbedPDF 与 PDFium WASM 只在打开 PDF 编辑器时懒加载（动态 import），不进入 `/` 首屏入口包；与 `/word-editor` 仅共享字体模块，不互相引用；不把 PDF 逻辑塞进 `word-editor` 模块。
- **N3 依赖与许可：** 新增依赖仅限 EmbedPDF 查看器渲染所需包（锁定版本，Apache-2.0/MIT 兼容许可）；不引入其完整 UI / annotation / form / signature 插件，不接入任何商业 SDK、遥测或第三方 CDN；不引入 pdf-lib（除非后续单独立项矢量导出）；PDFium WASM 资源随构建自托管。
- **N4 性能：** 查看器按页懒渲染；打开 100 页以内 PDF 的主要操作（翻页、缩放、框选）不卡顿主线程（查看器/解析在 Worker 中运行）；应用时逐页栅格化并释放 canvas，100 页内不崩溃；栅格化/预览不重复下载同一字体资源。
- **N5 坐标与输出一致性：** 区域以 PDF 点存储，缩放/DPR/窗口变化不改变区域位置；应用后的底图与区域在主站预览、导出的位置误差应在 1~2 个预览像素内（与旧导入路径观感一致）；本地导出仍与预览同随机种子，产物为 300 DPI PDF/PNG，授权扣次逻辑保持既有语义。
- **N6 兼容性：** 支持桌面版 Chrome / Edge / Safari / Firefox 近期版本；移动端/触屏仅保证可打开查看与基本操作，不承诺框选编辑；WASM 不可用或内存不足时给出明确中文提示并不破坏主站状态。
- **N7 失败可恢复：** 打开/渲染/识别/栅格化任一阶段失败均有明确中文提示与可重试路径；失败不覆盖已有 `docPages/regions/roles`；取消应用不留下临时资源或脏状态。
- **N8 清理彻底：** 替换完成后，Web 前端与后端不再存在死代码/死接口/死配置（导入接口、导入任务、worker 导入分支、LibreOffice 依赖说明等）；文档与帮助无旧入口描述；导出、字体、授权、Word 编辑器、正文导入功能无回归。

## 替换与删除清单

> 标注「待核实」的项在实现阶段按引用关系确认后再删，避免误伤其他链路。

| 范围 | 文件/位置 | 动作 | 说明 |
|---|---|---|---|
| 前端新模块 | `web/src/modules/handwriting/pdf-fill/`（`PdfFillEditor.vue`、`usePdfFillSession.ts`、`pdfRegions.ts`、`highlightDetect.ts`、`rasterizePage.ts` 等） | 新建 | PDF 查看器集成、overlay 编辑、坐标换算、建议识别、栅格化与写回 |
| 前端入口 | `web/src/modules/handwriting/components/ParamsPanel.vue` | 修改 | 「导入 PDF / Word 打印底图」改为打开 PDF 编辑器；入口说明与状态下拉文案更新；保留「导入 Word 正文」「Word 编辑器」 |
| 前端入口 | `web/src/modules/handwriting/components/QuickStart.vue` | 修改 | 「导入试卷 / 表格底图」改调新编辑器 |
| 前端 store | `web/src/modules/handwriting/store.ts` | 修改 | 移除 `importDocument()`、`askDocumentImportMode()` 及导入阶段文案；新增应用结果写回与「编辑 PDF 框选」重开能力 |
| 前端平台层 | `web/src/modules/handwriting/platform/types.ts`、`api.web.ts`、`platform/web/jobs.ts` | 修改 | 移除 `importDocument` / `pickDocument`（`.pdf,.docx`）/ `createImport` / `waitImport` 与 `ImportOptions`、`ImportHandle`、`DocumentImportResult` 导入任务类型；保留导出任务与 `registerDocx`、`parseDocx`；新增页面图片注册与资源读取接口供栅格化使用（若现有注册函数已满足则复用） |
| 前端帮助 | `web/src/modules/handwriting/components/HelpModal.vue`、`AboutModal.vue`、`web/src/generated/UiParams.ts` | 修改 | 按 F13 重写；删除旧「另存 PDF 再导入」「Word 打印底图」描述 |
| 前端依赖 | `web/package.json`、`web/pnpm-lock.yaml` | 修改 | 新增 EmbedPDF 所需包（PoC 后确定精确包名与版本）并锁定 |
| 后端 API | `backend/internal/handwriting/api/imports.go`、`imports_test.go`、`handlers.go`、`router.go` | 删除/修改 | 删除 `/api/v1/imports` 路由与处理器、ImportService 注入及装配 |
| 后端导入服务 | `backend/internal/handwriting/importjob/`（`service.go`、`publisher.go`、测试） | 删除 | 待核实 domain `ImportJob` 及其他引用后同步清理 |
| 后端配置 | `backend/internal/platform/config/config.go` | 修改 | 移除 `IMPORT_MAX_BYTES` / `IMPORT_MAX_PAGES` 及装配用法（待核实无其他引用） |
| 渲染 Worker | `render-worker/src/import.rs`、`lib.rs`、`protocol.rs` 及测试 | 删除/修改 | 移除导入任务消费分支与 `IMPORT_JOB_STREAM` 等环境变量；保留导出渲染分支 |
| 部署与配置 | `deploy/*`、`.env.example`、Dockerfile/编排、`docs/runbook.md` 等 | 修改 | 清理导入相关配置与“镜像需 LibreOffice 处理 DOCX 导入”的说明（待核实删除导入后 LibreOffice 是否仍为导出所需） |
| 文档规格 | `docs/specs/web-mvp/spec.md`（F12/F13、非功能相关条目）、`docs/specs/web-import-export/spec.md` 等 | 修改 | 标注被本 spec 取代；更新导入方式描述 |
| 保留不动 | `导入手写主站「导入 Word 正文 (.docx)」`、`word-editor` 模块、`handwriting_wasm`（parse_docx/render/export）、导出与授权/配额链路、`web-local-export` 服务端兜底、Rust core/桌面/CLI/MCP 的文档导入能力、`render-worker` 导出能力 | 保留 | 不在本次删除范围；Rust core 的 `document_to_page_images_opt` 等能力仍被其他端使用，不删 |

## PoC 验证项（先验证，后全面实现）

| 编号 | 验证内容 | 通过标准 / 决策产出 |
|---|---|---|
| P1 | EmbedPDF Vue 集成与许可：锁定具体包与版本、许可清单、WASM 体积；打开中文试卷/表格/扫描件/加密 PDF/100 页 PDF | Vue 3 + Vite 可无报错集成；按需加载可行；许可为 Apache-2.0/MIT 等可商用；异常 PDF 有可控错误处理；确定最终包清单 |
| P2 | 文本选择与坐标：拖选文本取得选区/字符框，换算为 PDF 点；缩放、DPR、页面自带旋转下复核 | 选择→PDF 点换算误差 ≤ 1pt；缩放/旋转后不漂移；扫描件（无文本层）可降级为手动画框 |
| P3 | 渲染→wasm 闭环：将 EmbedPDF/PDFium 渲染的页面 PNG（200/300 DPI）经 `put_asset` 注册为背景，构造 `UiParams`，调用 `render_preview` / `render_page` / `export_pdf` | 与旧服务端导入同一 PDF 的产物对比：页数、界面预览、区域位置/字号观感一致（位置误差 ≤ 2 预览像素）；300 DPI PDF/PNG 导出正常；确定底图 DPI 取值 |
| P4 | 性能与加载：PDFium/EmbedPDF 在 Worker 运行、路由/入口懒加载、首屏包体检查、100 页/100MB 文件内存峰值 | `/` 首屏包不包含 PDF 编辑器代码；打开与翻页不阻塞主线程；100 页内应用栅格化不崩溃（记录耗时与内存） |
| P5 | 高亮建议识别：在渲染 canvas 上复用/移植 `detect_highlight_boxes` 或前端像素连通域实现，与旧服务端识别结果对比；验证建议框批量接受/清空 | 对测试 PDF 识别结果与旧路径基本一致（允许合理差异）；识别结果可一键清空不影响手动框选；确定算法实现方式 |
| P6 | 浏览器兼容与边界：Safari/Firefox WASM 与内存、加密 PDF、损坏 PDF、超 100 页、超 100MB、无文本层扫描件 | 全部有明确中文提示或降级路径；主站已有内容不被破坏；可重试 |
| P7 | 备选评估门槛：若 EmbedPDF 在 Vue 集成、文本层精度、Worker、许可任一不达标 | 触发备选方案：改用 `pdf.js` 做渲染与文本层 + 自建 overlay；导出仍走现有 wasm，其余架构与本 spec 不变，需输出评估结论并更新实现选型 |

## 不做的事

- 不做通用 PDF 编辑：不改 PDF 既有正文/字体/排版，不做页面增删排序、表单填写、电子签名、批注协作、PDF 合并拆分、加密解密、OCR。
- 不接受 `.docx`/图片作为底图；不保留旧「导入 PDF / Word 打印底图」入口与弹窗；不再支持手动改走背景路径时保留文档模式等旧耦合（保持现有“改背景则退出文档模式”的既有行为，不做扩展）。
- 不做矢量文字嵌入导出（不引入 pdf-lib/fontkit 文本合成）；不改变现有位图 300 DPI 导出的实现与视觉算法。
- 不改 Word 编辑器（`/word-editor`）的功能与文档模型；不把 PDF 编辑塞进 docx-editor；不新增路由或本地文档库。
- 不新增后端接口、服务端存储、跨设备同步或云端文档库；不改变授权/配额/计费语义。
- 不删除 Rust core、桌面端、CLI、MCP 的文档导入/渲染能力与服务端导出兜底链路。
- 不做移动端/触屏框选编辑适配，不做多标签页并发编辑同一 PDF 会话。
- 不改动文字模式、`导入 Word 正文 (.docx)`、手动框选、多笔迹角色、错字涂改、图形标注、预设等既有功能。

## 验收标准

- **AC1（F1）入口与替换：** 主站不再存在「导入 PDF / Word 打印底图」入口；新入口仅接受 `.pdf`（按钮与拖拽）；选择 `.docx` 被拒绝并给出引导提示；有旧内容时先确认，成功后替换、失败保留原内容。
- **AC2（F1/F11）打开校验：** 加密、损坏、超 100MB、超 100 页、空文件分别在打开阶段给出明确中文错误，不进入编辑态且不破坏现有状态。
- **AC3（F2）查看器：** 多页 PDF 连续滚动按页懒渲染；缩放、页码跳转、旋转页显示正常；100 页文档翻页/缩放无明显卡顿（主线程不长时间阻塞）。
- **AC4（F3/F5）手动为主：** 可在任意页拖框创建区域并输入多行文字；自动高亮识别结果只以建议形式出现，可全部接受、全部清空、逐框删除；清空后手动框选仍可完整完成填空流程。
- **AC5（F4）文本选择：** 带文本层的 PDF 拖选文字可生成区域，文字正确、字号合理；缩放与页面旋转后区域位置不漂移；无文本层扫描件能自动降级为手动框选且不报错。
- **AC6（F6）区域编辑：** 区域可拖动、8 向缩放、改文字、改字号、改角色、删除、复制；撤销/取消选中与 Esc/Delete 键盘操作正常；侧栏区域列表可定位到对应页与区域。
- **AC7（F7）角色体系：** 多色高亮建议生成对应手写角色并写入 `store.roles`；应用后可在主站角色面板为各角色设置字体/墨水/扰动，对应区域正确联动；`roleId=1` 打印体行为符合现有规则。
- **AC8（F8）纯底图：** 不创建任何区域直接应用，所有页作为底图进入文档模式，现有预览/翻页/导出可用，不出现空白页或错页。
- **AC9（F9）应用与写回：** 应用后 `store.docPages` 页数正确、每页 PNG 可渲染；`store.regions` 坐标/文字/角色/高亮与编辑器内一致（定位误差 ≤ 2 预览像素）；旧区域、图形、选中态被正确清理；应用过程有进度显示，取消不写入半成品。
- **AC10（F10）再次编辑：** 应用后「编辑 PDF 框选」可在会话内回填所有区域与角色并继续修改再应用，结果与第二次修改一致；刷新/离开后原 PDF 字节不可用时有明确提示且不损坏现有数据。
- **AC11（N1）零上传：** 打开、编辑、识别、应用全过程 Network 中无文档内容上传请求（仅字体清单/字体文件与导出授权/配额等元数据请求）；PDF 字节不写入 localStorage/IndexedDB。
- **AC12（N2）按需加载与边界：** 访问 `/` 不加载 PDF 编辑器/EmbedPDF/PDFium WASM 资源；仅打开 PDF 编辑器时加载；首次打开大 PDF 有明显加载提示；恢复 Word 编辑器与主站无回归。
- **AC13（N5/N6）导出与兼容：** 对同一 PDF 与同一参数/种子，新路径的预览与导出的 300 DPI PDF/PNG 与旧路径观感一致、位置对齐、无空白页；本地导出授权扣次与失败回退语义不变；桌面 Chrome/Edge/Safari/Firefox 至少各完成一次“打开→框选→应用→导出”全流程。
- **AC14（N8）旧链路清理：** 前端无 `importDocument` / `askDocumentImportMode` / `/api/v1/imports` 调用与旧入口文案；后端无导入路由、`importjob` 服务与配置；render-worker 无导入分支且导出正常；仓库内帮助/文档不再指导“导入 PDF / Word 打印底图”旧流程；类型检查、构建与相关测试通过。
- **AC15（边界保留）既有能力无回归：** 「导入 Word 正文 (.docx)」仍可解析段落/对齐/缩进/高亮；Word 编辑器打开/编辑/应用手写字体/导出 PDF/本地文档库正常；主站文字模式、手动框选、图形标注、多角色、错字涂改、预设与导出均正常。
