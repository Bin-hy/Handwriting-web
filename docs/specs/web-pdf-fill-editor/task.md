# Web PDF 填空编辑器（PDF Edit）Tasks

> 对应规格：`docs/specs/web-pdf-fill-editor/spec.md`。先完成 PoC（T0.x）再进入实现；PoC 结论（依赖包与版本、底图 DPI、高亮检测实现方式、是否启用备选方案）记录到 `docs/specs/web-pdf-fill-editor/poc.md`，未通过项不得进入对应实现任务。

## 文件清单

| 操作 | 文件 | 职责 |
|------|------|------|
| 新建 | `docs/specs/web-pdf-fill-editor/poc.md` | PoC 验证记录与选型结论（P1–P7） |
| 新建 | `web/src/modules/handwriting/pdf-fill/types.ts` | `PdfFillPageBox` / `PdfFillRegion` / `PdfFillSession` 等编辑会话类型 |
| 新建 | `web/src/modules/handwriting/pdf-fill/coords.ts` | 查看器视口 ↔ PDF 点 ↔ 底图像素换算；页面显示框与旋转归一；纯函数 |
| 新建 | `web/src/modules/handwriting/pdf-fill/pickPdf.ts` | 本地 PDF 选择/拖拽、类型/大小/页数校验、错误文案 |
| 新建 | `web/src/modules/handwriting/pdf-fill/highlightDetect.ts` | 前端高亮像素检测（建议框生成） |
| 新建 | `web/src/modules/handwriting/pdf-fill/rasterize.ts` | 逐页栅格化为 PNG、进度回调、取消与资源释放 |
| 新建 | `web/src/modules/handwriting/pdf-fill/usePdfFillSession.ts` | 编辑器会话状态、区域增删改、角色映射草稿、打开/应用/重开 |
| 新建 | `web/src/modules/handwriting/pdf-fill/PdfViewer.vue` | EmbedPDF 查看器集成（渲染/缩放/翻页/文本选择/视口坐标），按需懒加载 |
| 新建 | `web/src/modules/handwriting/pdf-fill/OverlayLayer.vue` | 页面 overlay：拖框创建、选区转换、移动、8 向缩放、选中态、文本输入入口 |
| 新建 | `web/src/modules/handwriting/pdf-fill/PdfFillEditor.vue` | 全屏编辑器：查看器 + 工具栏 + 区域/角色侧栏 + 进度 + 应用/取消；含空状态与错误提示 |
| 新建 | `web/src/modules/handwriting/pdf-fill/applyToStore.ts` | 会话结果换算为像素坐标并写回 `docPages/regions/roles`；重开时反算回填；维护会话 PDF 快照 |
| 修改 | `web/src/modules/handwriting/store.ts` | 移除 `importDocument` / `askDocumentImportMode` / `importStage` / `importStageText` 及导入文案；新增 PDF 编辑器开关状态与“应用结果 / 重开编辑”动作；复用 `confirmReplaceContent`、预览触发语义 |
| 修改 | `web/src/modules/handwriting/api.web.ts` | 移除 `importDocument`；新增 `registerBackgroundPage(bytes, name)` 之类的底图 PNG 注册方法；`pickDocument` 移除或改为仅 `.pdf` 供新编辑器使用（按实现择一） |
| 修改 | `web/src/modules/handwriting/platform/web/jobs.ts` | 移除 `createImport` / `getImport` / `waitImport` / `ImportJob` / `ImportPageURL` / `CreateImportResponse` / `ImportStage` / `IMPORT_TIMEOUT_MS` 及 `poll` 的导入用法；保留导出任务 |
| 修改 | `web/src/modules/handwriting/platform/types.ts` | 移除 `ImportOptions` / `ImportHandle` / `DocumentImportResult` 与 `PlatformApi.importDocument`（待核实 `PlatformApi` 其他使用处） |
| 修改 | `web/src/modules/handwriting/types.ts` | 若 `DocumentImportResult` 仅为旧导入存在则移除（待核实引用） |
| 修改 | `web/src/modules/handwriting/platform/web/session.ts` | 更新注释（不再提“导入”），保留匿名会话建立供导出使用 |
| 修改 | `web/src/modules/handwriting/components/ParamsPanel.vue` | 入口改为「打开 PDF 填空（PDF Edit）」调新编辑器；更新说明与状态/提示文案；应用后增加「编辑 PDF 框选」重开入口 |
| 修改 | `web/src/modules/handwriting/components/QuickStart.vue` | 「导入试卷 / 表格底图」改调新编辑器 |
| 修改 | `web/src/modules/handwriting/components/HelpModal.vue` | 重写「📑 试卷/表格高亮填空」Tab 为 PDF Edit 流程，移除旧导入/另存 PDF/Word 底图指引 |
| 修改 | `web/src/modules/handwriting/components/AboutModal.vue` | 文案更新（若含旧底图/导入描述） |
| 修改 | `web/src/generated/UiParams.ts` | 更新 `docPages` 等注释（若由生成脚本维护则同步生成源） |
| 修改 | `web/package.json`、`web/pnpm-lock.yaml` | 按 PoC 结论锁定 EmbedPDF 所需包；不新增 pdf-lib 等无关依赖 |
| 删除 | `backend/internal/handwriting/api/imports.go`、`imports_test.go` | 删除 `/api/v1/imports` 处理器与测试 |
| 修改 | `backend/internal/handwriting/api/handlers.go`、`router.go`、`backend/cmd/handwriting-api/main.go` | 移除 `ImportService` 字段/参数、导入路由与 `importjob.New` 装配 |
| 删除 | `backend/internal/handwriting/importjob/`（`service.go`、`publisher.go`、`service_test.go`） | 删除导入任务服务 |
| 修改 | `backend/internal/handwriting/domain/`（待核实 `ImportJob` 等类型引用） | 移除仅服务于导入页面的类型与常量 |
| 修改 | `backend/internal/platform/config/config.go` | 移除 `ImportMaxBytes` / `ImportMaxPages` 字段与 `IMPORT_MAX_*` 读取（待核实无其他引用） |
| 删除 | `render-worker/src/import.rs` | 删除导入任务处理 |
| 修改 | `render-worker/src/lib.rs`、`render-worker/src/bin/render-worker.rs`、`render-worker/src/protocol.rs` | 移除 `import` 模块、导入消费者启动与导入协议结构；保留导出渲染 |
| 修改 | `render-worker/src/ui_params.rs` | 待核实仅导入使用的 `From<TextRegion> for UiRegion` 等可清理项（导出使用的 `UiParams` 保留） |
| 删除 | `deploy/import-rasterizer.Dockerfile` | 删除导入栅格化器部署镜像（待核实无其他引用） |
| 修改 | `deploy/env.example`、相关 `deploy/*` 与运维文档 | 移除 `IMPORT_JOB_STREAM` / `IMPORT_MAX_BYTES` / `IMPORT_MAX_PAGES` 与 LibreOffice 导入依赖说明 |
| 修改 | `docs/specs/web-mvp/spec.md`、`docs/specs/web-import-export/spec.md`、其他提及旧导入的文档 | 标注被 `web-pdf-fill-editor` 取代并更新描述 |

## T0.1: PoC —— EmbedPDF 集成与边界验证（P1/P2/P4/P6）

**文件：** `docs/specs/web-pdf-fill-editor/poc.md`（新建）、临时验证页（不入主干）
**依赖：** 无
**步骤：**
1. 在 `web/` 安装 EmbedPDF 候选包，做一个只用于验证的最小页面：加载本地 PDF、连续滚动、缩放、页码跳转、文本拖选。
2. 用测试 PDF 覆盖：中文试卷、带表格文档、扫描件（无文本层）、带旋转页 PDF、加密 PDF、损坏文件、100 页文档、超过限额文件。
3. 记录：精确包名与版本、许可清单、WASM 体积、首屏/懒加载拆分情况、Worker 使用方式、打开耗时与内存峰值、异常 PDF 表现。
4. 验证文本选择结果（字符框/选区框）→ PDF 点换算在缩放、DPR、页面旋转下的误差。
5. 若任一关键项不达标，按 P7 执行备选评估（`pdf.js` + 自建 overlay）并在 `poc.md` 给出结论与依赖清单。

**验证：** `poc.md` 记录 P1/P2/P4/P6 全部结论与测试素材、命令；明确最终选型与锁定版本；许可均可商用

## T0.2: PoC —— 页面栅格化 → 现有 wasm 渲染/导出闭环（P3）

**文件：** `docs/specs/web-pdf-fill-editor/poc.md`
**依赖：** T0.1
**步骤：**
1. 用选定的查看器内核把指定页渲染为 PNG 字节（分别验证 200 DPI 与 300 DPI），通过 `put_asset("asset://image/<id>", bytes)` 注册为背景。
2. 以少量手工构造的 `UiParams`（一页背景 + 1~2 个 region）调用 `render_preview`、`render_page`、`export_pdf`。
3. 用同一份 PDF 走旧服务端导入链路（若本地无后端，则用 Rust core `document_to_page_images_opt` 产出参照），对比：页数、预览观感、区域位置、导出 300 DPI PDF/PNG 的清晰度与页尺寸。
4. 确定底图 DPI 取值（默认 200 与旧路径一致，还是 300）并记录依据、耗时与内存。

**验证：** `poc.md` 记录闭环是否成功、选定 DPI、与旧路径对比结论（位置误差 ≤ 2 预览像素）

## T0.3: PoC —— 高亮建议识别方案（P5）

**文件：** `docs/specs/web-pdf-fill-editor/poc.md`
**依赖：** T0.1
**步骤：**
1. 准备含多色高亮、表格高亮、无高亮的测试 PDF。
2. 分别评估：将 Rust core `detect_highlight_boxes` 算法移植/编译到 wasm，或前端在渲染 canvas 上做像素颜色聚类 + 连通域检测。
3. 对比旧服务端 PDF 识别结果（区域数量、包围盒、颜色归类），记录误检/漏检情况与耗时。
4. 确定算法实现路径与建议框数据结构（含 `highlight` 颜色归类与角色归并规则）。

**验证：** `poc.md` 记录选定方案、对比数据与降级说明；确认建议框可在前端独立完成且不依赖后端

## T0.4: PoC 结论与依赖锁定（P7）

**文件：** `docs/specs/web-pdf-fill-editor/poc.md`、`web/package.json`、`web/pnpm-lock.yaml`
**依赖：** T0.1、T0.2、T0.3
**步骤：**
1. 汇总 P1–P7 结论：查看器选型、精确依赖与版本、底图 DPI、高亮检测实现、已知限制。
2. 在 `web/` 安装并锁定最终依赖；确认无 pdf-lib / 商业 SDK / 遥测依赖。

**验证：** `cd web && pnpm install --frozen-lockfile && pnpm typecheck` 通过；`poc.md` 结论完整

## T1: 坐标换算与区域模型纯函数

**文件：** `web/src/modules/handwriting/pdf-fill/types.ts`、`coords.ts`
**依赖：** T0.4
**步骤：**
1. 按 spec 定义 `PdfFillPageBox`、`PdfFillRegion`、`PdfFillSession`。
2. 实现 `viewportToPdfPoints` / `pdfPointsToPixels` / `pixelsToPdfPoints`（含 DPI 换算、页面显示框与旋转归一、按页取 `PdfFillPageBox`）。
3. 实现区域矩形规范化（最小尺寸、边界裁剪到页内、负宽高归一）。
4. 实现角色归并辅助：按高亮颜色映射到 `roleId ≥ 2`，保留打印体 `roleId = 1` 语义（与现有颜色语义对齐）。

**验证：** `cd web && pnpm typecheck` 通过；用控制台/临时脚本验证 200/300 DPI、缩放多档、旋转 0/90/180/270 往返换算误差 ≤ 1pt

## T2: 会话状态与文件打开校验

**文件：** `web/src/modules/handwriting/pdf-fill/usePdfFillSession.ts`、`pickPdf.ts`
**依赖：** T1
**步骤：**
1. 实现 `pickPdfFile()`：仅接受 `.pdf`，校验大小（≤ 100MB）与扩展名，支持拖拽入口复用同一校验；错误给出明确中文文案。
2. 在会话中保存 `fileName`、`fileBytes`（内存）、`pageCount`、`pages`、`regions`、`roles` 草稿与基础操作：`addRegion`、`updateRegion`、`removeRegion`、`clearRegions`、`clearSuggestions`、`acceptAllSuggestions`、`setRegionText`、`setRegionRole`。
3. 实现页数解析与上限校验（≤ 100 页）、加密/损坏/空文件的错误归一。
4. 会话销毁时清空字节引用与临时对象 URL。

**验证：** `pnpm typecheck` 通过；在临时测试页中验证各类非法 PDF 的提示文案与状态不脏

## T3: 高亮建议识别（前端）

**文件：** `web/src/modules/handwriting/pdf-fill/highlightDetect.ts`
**依赖：** T0.3、T2
**步骤：**
1. 按 `poc.md` 选定方案实现按页高亮检测（固定 200 DPI 检测画布、移植 raw BFS + 合并 + 防跨色合并守卫），输入页面像素数据，输出建议矩形 + 文字（如可提取）+ 颜色归类；框坐标按 ×72/200 换算为 PDF 点。
2. 生成 `source: "highlight"` 的建议区域并合并到会话；不覆盖已有手动区域。
3. 支持对指定页或全部页执行；无高亮时返回空并提示；异常不抛到界面外。
4. 与角色草稿联动：按颜色生成/复用 `roleId ≥ 2` 的角色项。

**验证：** `pnpm typecheck` 通过；对 `poc.md` 集内 PDF 可生成建议框，且支持一键清空/逐框删除后手动流程不受影响

## T4: 逐页栅格化与背景资源注册

**文件：** `web/src/modules/handwriting/pdf-fill/rasterize.ts`、`web/src/modules/handwriting/api.web.ts`
**依赖：** T0.2、T0.4
**步骤：**
1. 在 `api.web.ts` 新增背景页注册方法（把 PNG 字节/Blob 登记到内部文件表并返回可供 `backgroundPath`/`docPages` 使用的路径）；确认 `ensureAssets`/预览能读取该路径。
2. 用选定查看器内核按页渲染为 PNG（DPI 取 `poc.md` 结论 300，旋转页显式传 `rotation`），逐页产出并注册；注册前对已应用区域矩形做白色遮罩擦除（避免原文字/高亮与手写双影），按 300 DPI 像素坐标取整；页面渲染完成后释放 canvas/临时资源。
3. 提供进度回调（当前页/总页数）、取消能力与失败信息（含页码）。
4. 实现多页顺序执行，避免同时持有所有页面位图。

**验证：** `pnpm typecheck` 通过；在临时测试页中对 3 页中文 PDF 生成 3 个注册路径并被现有预览成功显示

## T5: 查看器与编辑 overlay 组件

**文件：** `web/src/modules/handwriting/pdf-fill/PdfViewer.vue`、`OverlayLayer.vue`
**依赖：** T1、T2
**步骤：**
1. `PdfViewer.vue`：集成选定的 EmbedPDF 查看器内核（仅渲染/视口/缩放/翻页/文本选择），对外 emit `viewport-change`、`page-change`、`text-selection`；运行在 Worker/懒加载中，组件卸载时释放资源。
2. `OverlayLayer.vue`：按页叠加 overlay，绘制全部区域矩形与选中手柄；实现拖框创建（拖拽预览矩形，松开 emit 新建）、8 向缩放（emit resize）、拖动平移（emit move）、点击选中、点击空白取消选中、Delete 删除、Esc 取消；缩放/滚动/换页时随视口同步变换。
3. 实现文本选择 → 区域创建的数据回调（选区框 + 文字 + 估算字号）；无文本层/选择失败时保持手动画框可用。
4. 显示建议区域与手动区域区分样式（如虚线/角标）。

**验证：** `pnpm typecheck` 通过；临时页中完成“翻页—缩放—拖框—拖动—8 向缩放—文本选择建框—删除”全交互，区域坐标换算正确

## T6: 编辑器整体装配与工具栏

**文件：** `web/src/modules/handwriting/pdf-fill/PdfFillEditor.vue`（可拆子组件）
**依赖：** T2、T3、T4、T5
**步骤：**
1. 全屏编辑器布局：顶部栏（文件名、页码/总页、缩放控制、工具切换：选择/框选、识别高亮（建议）、清空建议、纯底图应用、取消、应用）；主视区（`PdfViewer` + `OverlayLayer`）；右侧栏（区域列表、当前区域文字 textarea、字号、角色选择、删除、角色草稿列表）。
2. 区域编辑弹层/侧栏输入：新建区域后自动聚焦文字输入；支持多行文字、字号（pt，可输入并做合理范围校验）、角色下拉。
3. 应用流程状态机：校验（无区域时按纯底图处理并提示确认）→ 栅格化进度条与取消 → 写回 → 成功回调；失败显示错误与重试/取消，保持会话可继续编辑。
4. 取消/关闭：确认是否放弃未应用的修改；Esc 处理不与文本框输入冲突。
5. 空状态/错误提示/加载态：解析中、渲染失败、超限、密码保护等有明确中文提示。

**验证：** `pnpm typecheck`、`pnpm build` 通过；页面可完整走通“打开单页/多页 PDF → 建区域 → 修改 → 应用”；在 Chrome 与 Safari 各验证一次基本流程

## T7: 写回主站状态与再次编辑

**文件：** `web/src/modules/handwriting/pdf-fill/applyToStore.ts`、`web/src/modules/handwriting/store.ts`
**依赖：** T6
**步骤：**
1. 在 `store.ts` 增加编辑器状态（如 `pdfFillOpen`、错误/阶段）与动作：打开编辑器、应用结果、关闭、重开；移除 `importDocument`、`askDocumentImportMode`、`importStage`/`importStageText` 与相关旧文案；保留 `confirmReplaceContent` 语义。
2. 实现 `applyToStore`：成功后按现有 `importDocument` 成功分支的清理顺序写入：清空旧 `regions`/选中态/`shapes` 并退出标注模式 → 写 `docPages`、`backgroundPath`（第一页）、加载背景尺寸 → 写入换算后的 `regions`（像素坐标、`roleId`、`highlight`、文字/字号等字段对齐现有 `Region`）→ 合并 `store.roles` → 写 `docStatus`/`status` 提示页数与区域数 → 触发预览。
3. 失败/取消时不触碰现有 store 数据；成功后才收起正文（替换旧 `setParagraphs` 行为需与现有语义一致）。
4. 重开编辑：会话内保存 PDF 原字节与 PDF 点区域快照；`编辑 PDF 框选` 打开时回填；若当前底图不是该 PDF（背景被改/页面变化）给出提示且不覆盖现有状态。

**验证：** `pnpm typecheck` 通过；在 `/` 实测：应用后预览/区域列表/角色面板与旧导入路径一致可用；重开可回填并再次应用；刷新后重开提示合理

## T8: 入口替换与帮助文案更新

**文件：** `web/src/modules/handwriting/components/ParamsPanel.vue`、`QuickStart.vue`、`HelpModal.vue`、`AboutModal.vue`、`web/src/generated/UiParams.ts`
**依赖：** T7
**步骤：**
1. `ParamsPanel.vue`：「导入 PDF / Word 打印底图」按钮与说明改为「打开 PDF 填空（PDF Edit）」并调用新编辑器；文档模式状态条/提示不再出现旧导入文案；增加应用后重开入口。
2. `QuickStart.vue`：「导入试卷 / 表格底图」改调新编辑器，文案指向 PDF。
3. `HelpModal.vue`：重写「📑 试卷/表格高亮填空」Tab（准备 PDF → 打开 → 框选/选字/可选高亮建议 → 角色与微调 → 应用 → 预览导出），删除旧“另存 PDF 再导入/Word 打印底图”，补充 DOCX 引导（Word 编辑器导出 PDF，或「导入 Word 正文 (.docx)」）；其他 Tab 中提及旧入口处一并更新。
4. `AboutModal.vue` 与 `web/src/generated/UiParams.ts` 注释同步更新（若 `UiParams.ts` 由脚本生成，改生成源并重新生成）。

**验证：** 全仓 `grep -rn "导入 PDF / Word 打印底图\|打印底图\|askDocumentImportMode\|importDocument" web/src` 无旧入口/旧流程残留；界面逐项检查新文案

## T9: 前端旧导入 API 与类型清理

**文件：** `web/src/modules/handwriting/api.web.ts`、`platform/types.ts`、`platform/web/jobs.ts`、`platform/web/session.ts`、`types.ts`
**依赖：** T8
**步骤：**
1. 移除 `api.web.ts` 的 `importDocument`、`pickDocument` 的旧定义及仅导入使用的 `licenseErrorText`/错误码映射（待核实是否导出仍引用）；确认导出/本地导出路径无断链。
2. `platform/web/jobs.ts` 删除 `createImport`/`getImport`/`waitImport`/`ImportJob`/`ImportPageURL`/`CreateImportResponse`/`ImportStage`/`IMPORT_TIMEOUT_MS`；保留 `ExportJob`/`waitExport`/`uploadAsset`/`downloadRemote` 等导出所需导出项；必要时简化 `poll`。
3. `platform/types.ts`、`types.ts` 移除 `ImportOptions`/`ImportHandle`/`DocumentImportResult` 与 `importDocument`（待核实 `PlatformApi`、`DocumentImportResult` 无其他引用）。
4. `session.ts` 等注释更新（不再提导入）；检查 `web/src/generated/ImportJob.ts` 是否被引用（待核实，无引用可清理）。

**验证：** `cd web && pnpm typecheck`、`pnpm build` 通过；`web/src` 无 `/api/v1/imports` 调用与 `importDocument`/`askDocumentImportMode` 引用

## T10: 后端导入接口与服务清理

**文件：** `backend/internal/handwriting/api/imports.go`、`imports_test.go`、`handlers.go`、`router.go`、`backend/cmd/handwriting-api/main.go`、`backend/internal/handwriting/importjob/`、`backend/internal/handwriting/domain/`、`backend/internal/platform/config/config.go`
**依赖：** T9
**步骤：**
1. 删除 `imports.go`/`imports_test.go`，移除 `Handlers.imports` 字段、`ImportService` 接口、`/api/v1/imports` 路由与 `main.go` 中的 `importSvc` 构造与 `NewHandlers` 传参。
2. 删除 `backend/internal/handwriting/importjob/` 目录；清理 `domain` 中仅导入使用的类型（待核实引用，如 `ImportJob`/`ImportPage` 等）。
3. 移除 `config.go` 的 `ImportMaxBytes`/`ImportMaxPages` 及 `IMPORT_MAX_*` 解析与装配。
4. 全量编译、运行现有后端测试；检查无遗留导入相关路由/字段。

**验证：** `cd backend && go build ./... && go test ./...` 通过；`grep -rn "api/v1/imports\|importjob" backend` 无业务引用（测试除外）

## T11: render-worker 与部署清理

**文件：** `render-worker/src/import.rs`、`lib.rs`、`bin/render-worker.rs`、`protocol.rs`、`ui_params.rs`、`deploy/import-rasterizer.Dockerfile`、`deploy/env.example`、其他 `deploy/*`、运维文档
**依赖：** T10
**步骤：**
1. 删除 `import.rs`；移除 `lib.rs` 的 `pub mod import` 与 `import_from_env`；`bin/render-worker.rs` 移除导入消费者启动与相关分支/依赖；清理 `protocol.rs` 导入专用类型/函数、`ui_params.rs` 中仅导入使用的 `From<TextRegion>`（待核实导出仍需要的部分保留）。
2. 删除 `deploy/import-rasterizer.Dockerfile`；清理 `deploy/env.example` 与部署文档中的导入环境变量、导入服务容器与 LibreOffice 导入说明（待核实导出/其他服务是否仍需要 LibreOffice）。
3. 编译与测试 render-worker（导出相关测试保持通过）。

**验证：** `cd render-worker && cargo build && cargo test` 通过；`deploy` 与文档无 `IMPORT_JOB_STREAM`/`IMPORT_MAX_*`/`import-rasterizer` 残留（待核实项以说明记录）

## T12: 规格文档同步

**文件：** `docs/specs/web-mvp/spec.md`、`docs/specs/web-import-export/spec.md`、其他提及旧导入流程的文档
**依赖：** T8、T10、T11
**步骤：**
1. 在 `web-mvp/spec.md` 的 F12/F13 与相关表述处标注“已由 `docs/specs/web-pdf-fill-editor/spec.md` 取代（PDF 底图导入改为浏览器本地 PDF 填空编辑器）”。
2. 更新 `web-import-export/spec.md` 中“服务端 LibreOffice / pdfium 完成导入”的描述。
3. 检查 `docs/`、`README` 与 `deploy` 文档中不再指导旧入口。

**验证：** `grep -rn "导入 PDF / Word 打印底图\|打印底图\|IMPORT_MAX" docs deploy README.md` 结果均为历史/废弃说明且不误导新用户

## T13: 端到端验收与回归

**文件：** 无代码改动（验证与记录）；必要时修复缺陷
**依赖：** T1–T12
**步骤：**
1. 按 `docs/specs/web-pdf-fill-editor/checklist.md` 与 spec 的 AC1–AC15 逐项验证，记录证据（截图/命令/产物）。
2. 浏览器矩阵：桌面 Chrome / Edge / Safari / Firefox 至少各完成一次“打开 PDF → 框选/选字 → 应用 → 预览 → 本地导出 300 DPI PDF”流程。
3. 回归：主站文字模式、`导入 Word 正文 (.docx)`、手动框选/图形标注/多角色/错字涂改/预设、Word 编辑器（打开/编辑/手写字体/导出 PDF/文档库）、服务端导出兜底与授权配额。
4. 网络检查：打开/编辑/识别/应用全程无文档上传；仅字体清单/字体文件与导出授权元数据请求。

**验证：** checklist 全部勾选；typecheck/build/go test/cargo test 全通过；验收结论写入任务记录

## T14: 清理收尾

**文件：** 全仓
**依赖：** T13
**步骤：**
1. 全局检索死代码、未使用导出、残留注释与文档引用（`importDocument`、`askDocumentImportMode`、`/api/v1/imports`、`IMPORT_MAX`、`import-rasterizer`、`打印底图` 等）。
2. 确认 `git status` 无临时探针文件/调试代码。
3. 记录最终验收结论与遗留事项到 `docs/specs/web-pdf-fill-editor/checklist.md`。

**验证：** 检索结果清零或有明确保留说明；验收记录完整
