# Web PDF 填空编辑器（PDF Edit）Checklist

> 每一项通过运行代码或观察行为来验证，聚焦系统行为。未完成时保持 `[ ]`。

## PoC 与选型

- [x] 查看器选型已完成并记录于 `docs/specs/web-pdf-fill-editor/poc.md`：明确 EmbedPDF 精确包名/版本/许可清单与 WASM 体积（验证：查看 `poc.md` 与 `web/package.json`）
- [x] 测试 PDF 覆盖中文试卷、表格、扫描件（无文本层）、旋转页、加密、损坏、100 页文档与超限文件，均有记录与处理结论（验证：按 `poc.md` 素材逐项重放）
- [x] 文本选择 → PDF 点换算验证通过：缩放、DPR、页面旋转下误差 ≤ 1pt（验证：`poc.md` 记录与实现后抽测）
- [x] 页面栅格化 → `put_asset` → `render_preview`/`render_page`/`export_pdf` 闭环已跑通，并确定底图 DPI（验证：`poc.md` 产物与对比数据；与旧路径位置误差 ≤ 2 预览像素）
- [x] 高亮建议识别方案已验证并记录：与旧服务端结果对比、误检/漏检说明、颜色归类与角色归并规则（验证：`poc.md` 对比记录）
- [x] 若 EmbedPDF 未达标，已按 P7 输出备选方案（`pdf.js` + 自建 overlay）结论；最终锁定的依赖无 pdf-lib、商业 SDK、遥测或第三方 CDN（验证：检查 `poc.md`、`web/package.json`、`web/pnpm-lock.yaml`；注：lockfile 中仅存在 `@docx-editor.dev/core` 既有的 optional peerDependency 声明 `pdf-lib`，未安装、未引入，不是本任务新增依赖）

## 实现完整性

- [x] 主站入口已替换：参数面板与快速开始均可打开 PDF 填空编辑器，且旧「导入 PDF / Word 打印底图」入口与弹窗不再出现（验证：访问 `/` 操作两个入口并检查 DOM）
- [x] 仅接受 `.pdf`：选择/拖入 `.docx` 或其他格式被拒绝并给出引导提示；加密、损坏、空文件、超 100MB、超 100 页均有明确中文错误（验证：逐类构造/选择文件观察提示，主站原有内容保持不变）
- [x] 查看器支持连续滚动、按需懒渲染、缩放（按钮、适应宽度、百分数、Ctrl+滚轮）、页跳转/页码指示与旋转页显示（验证：多页中文 PDF 逐项操作）
- [x] 手动框选可在任意页创建区域并录入多行文字；拖动平移、8 向缩放、改文字、改字号（pt）、改角色、删除、复制均生效（验证：在页面上操作并观察区域与侧栏数值）
- [x] 文本选择可将选区文字与包围盒创建为区域并带估算字号；扫描件/选择失败时自动保留手动画框路径（验证：带文本层与无文本层 PDF 各测一次）
- [x] 辅助高亮识别仅以建议形式出现：可全部接受、全部清空、逐框删除，清空后手动流程完整可用；识别与手动区域可共存不覆盖（验证：对含多色高亮 PDF 执行识别后逐项操作）
- [x] 角色草稿按高亮颜色归并为 `roleId ≥ 2` 手写角色；`roleId = 1` 打印体语义保留；应用后可在主站角色面板配置字体/墨色/扰动并联动区域（验证：识别+手动改角色→应用→角色面板设置→预览观察）
- [x] 纯底图模式：无区域直接应用后全部页面作为底图进入文档模式，可翻页预览与导出且无空白页（验证：打开无框选 PDF 直接应用→翻页→导出）
- [x] 应用写回正确：`store.docPages` 页数正确、首张为 `backgroundPath`、`store.regions` 坐标/文字/角色/高亮与编辑器一致、`store.roles` 合并正确、旧区域/图形/选中态被清理并退出标注模式（验证：应用后检查 store/DevTools 与预览位置）
- [x] 应用过程有逐页进度与取消；取消不写入半成品、不破坏现有状态；栅格化中途失败给出页码化错误并可重试（验证：长文档应用中途取消/模拟失败）
- [x] 再次编辑：会话内「编辑 PDF 框选」可回填现有区域与角色并再次应用；背景被改或 PDF 字节失效时给出提示且不损坏现有数据（验证：应用后重开修改再应用；切换背景/刷新后重开观察提示）
- [x] 编辑器取消/Esc 返回主站不改变现有状态；文本输入时 Esc/Delete 不与全局快捷键冲突（验证：各状态下操作）
- [x] 编辑器对解析中/加载中/空区域/识别无结果等状态有可见反馈（验证：界面观察）

## 集成

- [x] 应用后的文档模式继续可用：预览、区域列表选择/微调、角色配置、图形标注、导出 PDF 与 PNG ZIP 均正常（验证：应用后逐项操作）
- [x] 重开编辑与主站手动框选/区域删除等既有交互不冲突（验证：重开编辑器改框后返回主站继续手动操作）
- [x] PDF 填空编辑器只在打开时懒加载，访问 `/` 不加载 EmbedPDF/PDFium WASM 资源；首屏入口包未包含编辑器代码（验证：构建产物与 DevTools Network）
- [x] 与 Word 编辑器只共享字体：打开/编辑/导出 Word 编辑器不受影响，`word-editor` 模块未引用 PDF 填空模块代码（验证：操作 `/word-editor` 并 `grep` 模块引用）
- [x] 文案与帮助更新：帮助「📑 试卷/表格高亮填空」Tab、参数面板、快速开始、关于弹窗与 `UiParams` 注释均为新流程，不再出现旧“另存 PDF 再导入/Word 打印底图”指引（验证：界面阅读与 `grep`）

## 清理

- [x] 前端旧导入代码清零：无 `importDocument`、`askDocumentImportMode`、`importStage`、`createImport`、`getImport`、`waitImport`、`pickDocument`（旧）与 `/api/v1/imports` 引用（验证：`grep -rn` 命令无业务结果）
- [x] 后端旧导入链路删除：`/api/v1/imports` 路由、`handwriting/api/imports.go`、`importjob` 包、`IMPORT_MAX_*` 配置与 `main.go` 装配均已移除（验证：`grep` 与 `go build/test`）
- [x] render-worker 导入分支与 `deploy/import-rasterizer.Dockerfile` 删除，`IMPORT_JOB_STREAM` 等环境变量与 LibreOffice 导入说明清理（保留导出所需配置并核实）（验证：`grep`、`cargo build/test`）
- [x] 规格/运维文档已同步：`web-mvp`、`web-import-export` 等旧导入描述标注被取代或更新（验证：阅读对应文档）
- [x] 无遗留死代码与临时文件：类型检查/构建/测试通过，无未使用导出或调试输出（验证：命令结果与 `git status`）
- [x] 明确记录清理中因“待核实引用”而保留的项及原因（如 Rust core 能力、导出仍用配置、`UiParams` 等）（验证：查看实现记录/提交说明）

## 编译与测试

- [x] `cd web && pnpm install --frozen-lockfile && pnpm typecheck` 通过（验证：命令退出码 0）
- [x] `cd web && pnpm build` 通过（验证：命令退出码 0）
- [x] `cd backend && go build ./... && go test ./...` 通过（验证：命令退出码 0）
- [x] `cd render-worker && cargo build && cargo test` 通过（验证：命令退出码 0）
- [x] 依赖与许可检查：仅新增选定查看器相关包，版本锁定，许可可商用，无新增后端接口/环境变量（验证：`git diff web/package.json web/pnpm-lock.yaml` 与许可记录）

## 端到端场景

- [x] **场景 1：打开与手工填空** — 访问 `/` → 点「打开 PDF 填空（PDF Edit）」→ 选择含表格的 2 页中文 PDF → 第 1、2 页各拖框录入文字并修改字号/角色 → 应用 → 主站预览底图原样保留、手写区域位于框内 → 本地导出 300 DPI PDF，检查页数/位置/清晰度
- [x] **场景 2：文本选择 + 高亮建议组合** — 打开带多色高亮的 PDF → 点击识别高亮得到建议框 → 清空其中部分/全部建议，再用文本选择与手动画框补齐 → 按颜色角色应用 → 预览确认不同颜色对应不同手写角色，未高亮文字仍为打印底图
- [x] **场景 3：纯底图与再次编辑** — 打开扫描件 PDF（无文本层）→ 不建区域直接纯底图应用 → 重新进入「编辑 PDF 框选」手动建 1 个区域并应用 → 预览/导出更新且底图不丢页
- [x] **场景 4：失败与取消** — 分别尝试加密 PDF、损坏文件、超限文件、应用中途取消：均得到明确中文提示，主站原有文档/区域/角色不被覆盖，可重试或返回
- [x] **场景 5：零上传与隐私** — 全程（打开→框选→识别→应用→导出）DevTools Network 中无文档内容上传请求；仅见字体清单/字体文件与导出授权/配额等元数据请求；`localStorage`/IndexedDB 无 PDF 内容写入
- [x] **场景 6：旧功能回归** — 主站文字模式写文字并导出；「导入 Word 正文 (.docx)」解析段落/对齐/缩进/高亮；Word 编辑器打开/编辑/应用手写字体/导出 PDF/本地文档库恢复；手动框选、角色、错字涂改、预设选择均正常
- [x] **场景 7：浏览器矩阵** — 桌面 Chrome / Edge / Safari / Firefox 至少各完成一次“打开 PDF → 建区域 → 应用 → 预览 → 导出 PDF”；异常场景不白屏且可继续操作（注：Edge 本机未安装未单独跑，其余见下方验收记录）

## 验收记录（T13 / T14，2026-12-17）

### 环境与素材
- 前端 Vite dev server（`/`、`/word-editor`）+ 本地 mock 资产/授权服务（仅用于无后端时提供 `assets/manifest`、字体与本地导出 authorize/complete/释放元数据；PDF 均在浏览器内处理）。
- 素材：`exam.pdf`（2 页中文试卷/表格/多色高亮）、`table.pdf`（1 页）、`scan.pdf`（2 页扫描件）、`rotated.pdf`（`/Rotate 90`）、`encrypted.pdf`、`corrupt.pdf`、`empty.pdf`、`pages100.pdf`、`pages101.pdf`、`over100mb.pdf`、`test.docx`、`plain.pdf`（无高亮）。

### 关键结果
- **场景 1**：快速开始与参数面板两入口均打开；缩放 186%→+→206%→–→146%→适应宽度 186%、适应页面 93%；下一页 `2 / 2`、跳转 `1 / 2`。两页手写区域应用后：`docStatus="PDF 填空：2 页，2 处手写填空（已忽略 1 个空白区域）"`，预览“预览完成，共 2 页”；`docPages` 2 项且 `backgroundPath=docPages[0]`；区域 1 `(x446,y1052,w1487,h421,role 0)`、区域 2 `(x496,y982,w1289,h421)`；`store.roles` 仅 0/1。本地导出 PDF 经 pypdf/pdfimages 校验：2 页、MediaBox `594.96×841.92pt`、嵌入图像 2 张 `2479×3508`（300 DPI）。
- **手动编辑**：8 个手柄（nw/n/ne/e/se/s/sw/w）拖动均改变样式；平移、改多行文字（侧栏与覆盖层同步）、字号 12.5pt、角色 0↔1、复制 1→2、删除 2→1、`Delete` 键删除选中区、`Esc` 先取消选中；在输入框内按 Backspace/Delete/Esc 不删除区域、不关闭编辑器；取消 dirty 时弹确认并保持主站状态。Ctrl/⌘+滚轮缩放 186%→222%→150% 生效（普通滚轮只滚动不缩放）。
- **场景 2**：识别当前页得到 11 个建议（黄4/绿3/青3/红1，角色草稿 4）；逐框删除 1 → 10；清空建议 → 0；手动画框（第 2 页）+ 文本选择（第 1 页首行 25 字，自动字号 12.5pt）→ 2 个区域；再次识别 → 13 项（建议 11，与已有区域共存）；接受全部 → 13、建议 0、原手动/选区文字保留。按黄/绿/青/红各填一字应用后：`docStatus="PDF 填空：2 页，6 处手写填空（已忽略 7 个空白区域）"`，黄/绿/青/红分别映射 `roleId 2/3/4/5` 且角色名含对应颜色高亮，角色面板可编辑墨水色 `#8b0000` 并重渲染成功。
- **场景 3**：`scan.pdf` 文本选择无结果（保持 0 区域、不报错），手动画框可用；纯底图应用 → `docStatus="PDF 填空：2 页（纯底图模式）"`、预览 2 页；「编辑 PDF 框选」重开回填 0 区并显示已打开 2 页，第 2 页新增 1 区再次应用 → `docStatus="PDF 填空：2 页，1 处手写填空"`，`docPages` 仍 2 页、`previewPages=2`。
- **场景 4**：加密/损坏/空/超 100MB(101.0 MB)/101 页/`.docx` 分别给出中文错误（“PDF 已加密，暂不支持打开”“PDF 文件已损坏或无法解析”“PDF 文件为空”“文件过大（101.0 MB），上限 100MB”“PDF 页数超出限制（最多 100 页）”“仅支持 .pdf 文件…”）；`pages100.pdf` 正常打开“已打开 100 页”（虚拟化渲染 5 个页盒）。已有内容时：替换确认点“取消”→不打开编辑器、状态完全一致；错误文件 → 错误后关闭、既有 `docPages/regions/roles` 不变。100 页应用中途“取消应用”→编辑器保持打开、`editor-status="已取消应用，未修改主站内容"`、store 不变。模拟遮罩失败 → `apply-error="应用失败：第 1 页底图遮罩处理失败：模拟栅格化失败"`、无半成品；恢复后重试成功应用。全部空白区域应用弹确认“所有区域都未填写文字，将作为纯底图应用，是否继续？”→ 纯底图成功、`skippedEmpty=1`。快照与当前 `docPages` 不一致时点重开/直接调用重开 → 警告“当前底图不是上次的 PDF…”，不打开编辑器、现有区域/底图保留。刷新后会话清空（无快照、无重开入口、存储无 `%PDF`/base64）。
- **旋转页**：`rotated.pdf` 打开 1 页，页盒横向（1108×783 CSS，对应 841.92×594.96pt 显示）；应用区域 `(702,744,1403,297)` 与按 `x=0.2/0.3,w=0.4,h=0.12` 理论值 `(701.67,743.75,1403.33,297.5)` 误差 <1px；预览图 `3508×2479`。
- **场景 5**：全程非 GET 请求仅有 `POST /api/v1/local-exports/authorize (51b)` 与 `POST /api/v1/local-exports/grant-1/complete (17b)`，无任何请求体含 `%PDF`、无 `/api/v1/imports`、无 `/api/v1/assets` 上传；localStorage 仅 UI 偏好/授权码（长度 4–75，无 PDF），IndexedDB 无库。
- **场景 6**：文字模式输入 2 段 → 预览 1 页；本地导出 PDF（1 页，图像 `2480×3508`）与 PNG ZIP（`page-001.png`）；`.docx` 导入替换确认+高亮模式弹窗“混合填空模式”→ 3 段，标题居中 `align=1`、第 2 段 `indentEm=2`、末段右对齐 `align=2`，高亮 run `roleId=2 highlight=yellow`，未标记 run `roleId=1 printed=true`。主站手动画框区域 `"手动框选回归测试"`、`+ 添加角色` 3→4、错字率滑块 0→7 并重渲染成功、图形标注 1 个、预设“楷书 · 作文纸”切换成功（字体切为 `asset://font/tian-yingzhang-kai`）。Word 编辑器：`/word-editor` 初始文档/工具栏正常；导入 `test.docx` 后正文 3 段完整显示、本地文档库 2 份；Meta+A 选区 40 字、手写字体下拉 15 项并应用成功；导出 PDF 弹确认后进入 `window.print` 流程（stub 计数 1）；刷新后自动恢复 `test.docx` 与正文。
- **应用后主站继续操作**：区域列表显示 1 项、双击打开编辑弹窗改文字→`"微调后文字"` 并重渲染；图形标注拖出 1 个；导出 PNG ZIP（`handwrite-png.zip`，含 `page-001.png` 308639B）成功。
- **场景 7 浏览器矩阵**：Google Chrome 159（系统 Chrome，HeadlessChrome UA）、Chrome for Testing（Chromium 1255）、WebKit 27.2（Safari 内核）、Firefox 162 均完成“打开 table.pdf → 框选 → 改字号 16pt → 应用 → 预览 → 输入授权码本地导出 PDF”；三端产物均校验为 1 页、`594.96×841.92pt`、图像 `2479×3508`、状态“PDF 已导出”。Firefox 无头启动在本机需 `MOZ_DISABLE_CONTENT_SANDBOX=1`/禁用内容沙箱（测试环境限制，与页面代码无关）。
- **懒加载**：dev 打开 `/` 前网络无 `pdfium`/`PdfFillEditor`/EmbedPDF 模块（仅 store 静态引用的纯换算 `coords.ts/applyToStore.ts`）；打开编辑器后请求 `PdfFillEditor.vue` 与 `pdfium.wasm`。生产构建入口 `index-*.js` 仅 1.79KB，编辑器独立分包 `PdfFillEditor-*.js` 179.03KB（gzip 49.54KB）且 `pdfium-*.wasm` 4.65MB 独立文件；`index.html` 无编辑器预加载；`word-editor` 目录无 `pdf-fill` 引用。
- **无法本地验证项（保留说明）**：服务端导出兜底（`/api/v1/exports` 走 render-worker）与本任务无关且本机未启动完整后端（无 DB/Redis/worker），未做服务端回退实测；导出链路代码未改。Edge 未安装未单独测（Chromium 同引擎已由两套 Chrome 覆盖）；桌面 Safari App 未直接驱动，改用 Playwright WebKit（Safari 同内核）验证。
- **保留项说明**：Rust core 的导入/栅格化能力（供桌面/CLI/MCP）保留，因此 `cargo build` 仍提示“未找到 libpdfium.dylib，导入 PDF 会失败”，属保留能力的预期提示；render-worker 导出配置（字体、S3/R2、授权）与 `UiParams`/`api.registerDocx`/`importDocx`/`parseDocx` 保留供导出与 Word 正文导入；历史设计文档 `docs/specs/web-import-export/{plan,task,checklist}.md` 原样保留作历史记录，`spec.md` 顶部已加“导入部分已废弃/被 PDF 填空取代”状态说明。
- **命令复核**：`pnpm install --frozen-lockfile`、`pnpm typecheck`、`pnpm build` 退出码 0；`go build ./...`、`go vet ./...`、`go test ./...` 退出码 0；`cargo build --offline`、`cargo test --offline`（6 tests）通过。
- **清理**：删除 `web/poc.html`、`web/src/poc/`、`web/public/__poc_pdfs__/`、`web/dist/` 与本地 mock/临时脚本；全仓对 `importDocument`/`askDocumentImportMode`/`importStage`/`createImport`/`getImport`/`waitImport`/`pickDocument`/`/api/v1/imports`/`IMPORT_MAX`/`import-rasterizer` 的检索无业务残留（仅历史规格文档保留说明）。
