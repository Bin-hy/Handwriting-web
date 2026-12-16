# Word 编辑器手写字体应用 Tasks

## 文件清单

| 操作 | 文件 | 职责 |
|---|---|---|
| 修改 | `web/src/platform/web/localFonts.ts` | 会话上传字体注册表：校验、族名、列表、订阅、登记现有内存表 |
| 新建 | `web/src/components/wordEditor/editorFonts.ts` | 素材库 + 会话字体清单、按需解析器、字体配置组合 |
| 新建 | `web/src/components/wordEditor/useHandwritingFormatting.ts` | 选区状态读取与字体/字号/加粗命令控制 |
| 新建 | `web/src/components/wordEditor/HandwritingToolbar.vue` | 顶部“手写字体”工具组 UI |
| 修改 | `web/src/components/WordEditorModal.vue` | 接入字体配置、工具组、上传与错误提示 |
| 修改 | `web/src/api.web.ts` | `pickFont` 走共享注册表、`pathExists` 支持 `local-font://` |
| 修改 | `web/src/components/FontPicker.vue` | 主界面字体选择器合并会话上传字体 |
| 修改 | `web/src/store.ts` | 字体展示名支持 `local-font://` |
| 新建 | `web/patches/@docx-editor.dev__core@2.45.1.patch` | 方案 B 已批准最小补丁：`applyFormatting` 写入 `eastAsia` + `getSelectionFormatting` 透传 `boldMixed`（ESM/CJS） |
| 修改 | `web/pnpm-workspace.yaml` | 注册 `@docx-editor.dev/core@2.45.1` 的 `patchedDependencies` |
| 修改 | `web/pnpm-lock.yaml` | `pnpm patch-commit` 生成的补丁锁定与 hash 更新 |

不改动：`web/src/platform/web/printFonts.ts`、`web/package.json` 依赖声明、后端与部署配置、`AssetGalleryModal.vue`（经 `dialogs.pickFont` 自动共享）；除方案 B 最小补丁外不改动其他第三方包源码。

## T1: 扩展会话本地字体注册表

**文件：** `web/src/platform/web/localFonts.ts`
**依赖：** 无
**步骤：**
1. 导出 `SESSION_FONT_MAX_BYTES`（30MB，沿用现有常量值）、`SessionFont`、`SessionFontErrorCode`、`SessionFontError`。
2. 新增模块内状态：会话上传记录表（按 `uri`）、顺序列表、订阅者集合；保留现有 `entries` 内存表与 `printFonts.ts` 使用的函数不变。
3. 导出规范族名工具函数：去扩展名、仅保留字母数字空格及 `- . + _ , ;`、压缩空白、截断 64 字符、空值回退 `LocalFont`；提供大小写不敏感的重名检测（可在已有族名集合上追加 `-2`、`-3`…）。
4. 实现 `addSessionFontFromFile(file, options?: { reservedFamilies?: Iterable<string> })`：校验扩展名 `.ttf/.ttc/.otf`、非空、≤30MB、读取字节并用现有 `sniffFontExt` 校验魔数；失败抛出对应 `SessionFontError`。成功时生成 `uri = local-font://uploads/<family>.<ext>`、`displayName`（文件名去扩展名）、`label = "本机字体 · <displayName>"`；同 `displayName` 重传覆盖原记录并沿用原 `uri` 与族名，其他重名追加序号。
5. 把字节与元数据写入现有 `entries` 表（使 `getLocalFontEntry(uri)` 可用），随后同步通知订阅者。
6. 实现 `listSessionFonts()`、`getSessionFont(uri)`、`subscribeSessionFonts(listener)`（返回取消订阅函数）。

**验证：** `cd web && pnpm typecheck` 通过；现有 `printFonts.ts`、`api.web.ts` 对 `getLocalFontEntry` 的调用无类型错误。

## T2: 编辑器字体清单与响应状态

**文件：** `web/src/components/wordEditor/editorFonts.ts`
**依赖：** T1
**步骤：**
1. 定义并导出 `EditorFontOption`、`EditorFontsState`。
2. 实现 `useEditorHandwritingFonts(onFailure?: (family: string) => void): EditorFontsState`：
   - 初始化时调用现有 `loadManifest()`，把 `manifest.fonts` 映射为素材库选项：`family` 用 `font.family?.trim() || font.id` 经 T1 规范化函数处理，`label = font.name`，`group = "asset"`，`load = () => fontBytes(font)`；加载失败记录 `assetError`，不抛出。
   - 订阅 `subscribeSessionFonts`，把 `listSessionFonts()` 映射为 `group = "session"` 选项（`family`、`label`、`load` 返回当前字节）；初始化时先读一次当前列表。
   - `options` 按 `family` 忽略大小写去重，素材库优先；维护 `generation` 计数器与 `refresh()`（清单就绪、会话字体增加/重传时递增）。
   - `notifyFailure(family)` 按“代数 + 族名”去重后调用传入的 `onFailure`。
   - 组件作用域销毁时取消会话字体订阅。
3. 提供 `options`、`fonts`（T3 实现）、`assetError`、`notifyFailure`、`refresh` 返回值结构。

**验证：** `cd web && pnpm typecheck` 通过；导出的类型与 plan.md 数据结构一致。

## T3: 按需字体解析器与字体配置组合

**文件：** `web/src/components/wordEditor/editorFonts.ts`
**依赖：** T2
**步骤：**
1. 用 `defineFontResolver` 创建手写字体解析器：仅处理 `request.families` 中能在当前选项里匹配到的族（忽略大小写）；未命中直接忽略。
2. 对命中族按需加载字节：素材库项调用其 `load()`（即 `fontBytes`，复用同源缓存/校验/并发去重），会话项读取内存字节；用 `createFontSource(bytes, { family, weight: 400, style: "normal" })` 生成字体源；单个失败（加载失败或 `failure` 返回）记录并 `notifyFailure`，跳过该族，解析器整体不抛异常。
3. 缓存：按“代数 + 族名”缓存已构建字体源与进行中的加载 promise，重复解析不重复取字节/构建；代数变化时清理旧代缓存。
4. 返回值包含已加载的 `sources` 与当前全部可用族名 `supportedFamilies`（仅列名，不触发加载）。
5. `fonts` 用 `computed` 依赖 `generation`：每次代数变化生成新的 `useFonts(手写解析器, packagedFonts(), cjkFonts())` 值；`packagedFonts()`、`cjkFonts()` 结果在闭包外只创建一次并始终排在自定义解析器之后。

**验证：** `cd web && pnpm typecheck` 通过；构建后打开空文档时 Network 不出现任何手写字体请求（T8/T9 运行时核对）。

## T4: 选区状态与格式命令控制器

**文件：** `web/src/components/wordEditor/useHandwritingFormatting.ts`
**依赖：** 无（仅依赖编辑器公开接口）
**步骤：**
1. 实现 `useHandwritingFormatting(editor)`：监听 `editor` 引用变化、`editor.on("selectionChange", …)` 与 `editor.on("change", …)`（撤销/重做及自带工具栏改格式后可能只触发后者），并暴露 `refresh()`；销毁时取消全部订阅。
2. 读取选区快照：`selectionCollapsed` 决定 `hasSelection`；读取选区格式快照（字体族、字号 pt、加粗）；存在选区但字段缺失视为混合（`fontMixed`/`sizeMixed`/`boldMixed`，对应值为 `null`），字段存在时读取统一值；加粗混合态使用方案 B 补丁提供的 `boldMixed` 字段区分“全不加粗”与“部分加粗”。
3. 实现 `applyFont(family)`、`applyFontSize(pt)`、`toggleBold()`：
   - 全部通过编辑器的选区格式命令提交（构造命令对象时不带 `target`，运行时该命令拒绝目标地址；按项目类型断言处理）。
   - 字号先校验有限数值、范围 1–1638、按 0.5 步进取整，非法返回错误信息不提交。
   - 加粗切换规则：统一已加粗则设 `false`，其余（未加粗/混合/不确定）设 `true`。
4. 检查命令返回结果：失败时返回可展示原因并 `refresh()` 回读真实状态；成功后 `refresh()` 并返回成功。

**验证：** `cd web && pnpm typecheck` 通过；运行时选区变化与三态显示在 T8 验证。

## T5: 手写字体工具组组件

**文件：** `web/src/components/wordEditor/HandwritingToolbar.vue`
**依赖：** T2、T4
**步骤：**
1. 定义 props：`options: EditorFontOption[]`、`state: HandwritingSelectionState`、`disabled`、`uploading`；emits：`applyFont`、`applyFontSize`、`toggleBold`、`upload`、`invalidSize`。
2. 字体下拉（Naive UI `NSelect`）：按 `asset` / `session` 分组；末尾加入“上传本地字体…”选项，选中时触发隐藏文件输入（`accept=".ttf,.ttc,.otf"`）且不改写当前字体值；当前选区字体不在选项时保留展示该族名；混合字体显示占位文案；`disabled` 时禁用。
3. 字号控件：使用可自由输入并带预设选项的控件（如 `NAutoComplete`，预设 10.5/12/14/16/18/22/24/26/28/36 等）；显示选区当前字号，混合显示占位；输入提交（失焦/确认/选择）时解析数值并发出 `applyFontSize`，非法值发出 `invalidSize`；避免每次击键提交。在控件外层捕获阶段拦截 Enter 并用输入框当前值提交，防止自动补全预设覆盖自定义字号。
4. 加粗按钮：显示开启/关闭/混合三态视觉（如 `aria-pressed`/高亮样式），点击发出 `toggleBold`。
5. 无选区（`!state.hasSelection`）时禁用三项控件并展示“先在文档中选中文字”的提示（内联文案或悬停提示）。
6. 工具组控件阻止鼠标按下默认行为（按钮/下拉/加粗），避免抢走编辑器选区；样式紧凑、允许顶部栏换行。
7. 隐藏文件输入在选文件后发出 `upload(file)` 并清空 value，同一文件可再次选择。

**验证：** `cd web && pnpm typecheck` 与 `pnpm build` 通过（SFC 编译无错误）。

## T6: WordEditorModal 集成

**文件：** `web/src/components/WordEditorModal.vue`
**依赖：** T3、T4、T5
**步骤：**
1. 用 `useEditorHandwritingFonts` 替换现有固定 `useFonts(...)`，把 `fonts` 传给 `<DocxEditor :fonts="fonts">`；移除不再使用的直接 `useFonts`/字体来源导入。
2. 在 `@ready` 中保存编辑器实例并交给 `useHandwritingFormatting`，初始化选区状态；组件卸载时释放。
3. 顶部操作栏加入 `HandwritingToolbar`，传入分组选项与选区状态，接入 `applyFont`、`applyFontSize`、`toggleBold`；命令失败时用非阻塞提示展示原因；`invalidSize` 给出明确提示。
4. 处理上传事件：调用 `addSessionFontFromFile(file, { reservedFamilies: 素材库规范族名 })`；成功后调用字体状态 `refresh()` 并给出成功提示（可提示“已添加，可选择应用”）；失败按错误码给出中文原因的非阻塞错误提示（过大/非字体/空文件/读取失败），不改变编辑器状态。
5. 通过字体状态回调处理字体字节加载失败：按族去重后非阻塞提示“字体「X」加载失败，已回退显示”。
6. 调整顶部栏样式：窄桌面宽度下允许工具组换行、隐藏或收缩 `.word-editor-hint`，保证不重叠不遮挡编辑区。
7. 保持现有 `onChange` 仅无 `source` 置脏、打开/新建/下载/用于手写/关闭确认逻辑不变。

**验证：** `cd web && pnpm typecheck` 与 `pnpm build` 通过；编辑器仍为独立懒加载 chunk。

## T7: 主界面与会话字体共享对接

**文件：** `web/src/api.web.ts`、`web/src/components/FontPicker.vue`、`web/src/store.ts`
**依赖：** T1
**步骤：**
1. `api.web.ts`：
   - 抽出选择原始文件的小工具；`dialogs.pickFont()` 选到文件后读取素材库清单族名（失败忽略）作为保留族名，调用 `addSessionFontFromFile` 注册并返回其 `uri`；校验失败返回 `null`（不崩溃）；取消返回 `null`。
   - `pathExists()` 增加 `local-font://` 分支（`getLocalFontEntry` 存在即 true）。
   - 其余图片/文档选择逻辑保持原样。
2. `FontPicker.vue`：`onMounted` 读取并订阅 `listSessionFonts/subscribeSessionFonts`，`onBeforeUnmount` 取消；把会话上传字体追加到“系统字体”弹窗选项与输入联想选项（值用 `uri`，标签用 `label`）；选择后正常回填 `local-font://` 路径。
3. `store.ts`：字体展示名查找对 `local-font://` 返回会话字体 `label`（或现有 `getLocalFontEntry(uri)?.label` 兜底）。

**验证：** `cd web && pnpm typecheck` 与 `pnpm build` 通过；主界面选择本地字体不再产生 `web-file://` 字体路径。

## T8: 关键技术行为验证与修正

**文件：** 按发现的问题修改 T1–T7 涉及文件及已批准的方案 B 最小补丁（`web/patches/@docx-editor.dev__core@2.45.1.patch` 等）；若再发现能力缺口，先停下请示
**依赖：** T6、T7
**步骤：**
1. 启动前端开发/预览环境（API 不可达时指向可用后端地址），用浏览器测试：
   - 新建空白或打开测试 DOCX，选中中文与英文（含原文档带 `w:eastAsia` 的中文）应用素材库手写字体：确认编辑器内实际切换字体并重排。
   - 原公开 API 仅写入 `rFonts` 的 ascii/hAnsi，无法覆盖 CJK `eastAsia`；该缺口已按方案 B 获批准：在 `@docx-editor.dev/core@2.45.1` 的 `applyFormatting` 中补充 `eastAsia` 并验证中英文统一字体与导出 XML。
2. 检查混合选区的字体、字号、加粗读取结果，确保工具组能显示混合状态且不把混合误显示为统一值；公开 API 的 `bold` 对部分加粗返回 `false`，已按方案 B 在补丁中增加 `boldMixed` 字段并在 T4 读取映射中区分三态。
3. 上传本地字体：确认工具组下拉与主界面 FontPicker 列表立即出现；编辑器字体原地刷新、已有撤销历史仍可撤销；刷新字体不产生未保存修改；工具栏点击后选区仍保留。
4. 制造字体加载失败（拦截/改写某素材库字体请求或上传伪造文件头但内容损坏的字体）：确认非阻塞提示与回退显示，编辑器不崩溃。

**验证：** 逐项记录实际观察结果（控制台、界面、保存后的 DOCX XML）写入最终验收报告；`pnpm typecheck` 通过。另已实测修复：字号自定义输入 Enter 被自动补全覆盖、撤销/重做及自带工具栏操作后工具组状态不同步。

## T9: 构建与端到端回归

**文件：** 无需新增改动（仅修复回归问题）
**依赖：** T8
**步骤：**
1. 执行 `cd web && pnpm typecheck && pnpm build`。
2. 检查构建产物：编辑器仍为独立 chunk，入口 chunk 不引入 docx-editor；许可文件仍随构建输出。
3. 浏览器回归：打开/新建/下载/用于手写、未保存提示、暗色模式、中文界面、无选区禁用、撤销/重做、上传合法/超限/非字体、刷新后本地上传列表消失。
4. 导出 DOCX 解压检查：`word/document.xml` 中字体名为规范族名、`w:sz`、`w:b` 为标准属性，包内无 `word/fonts/` 等内嵌字体文件；重新在编辑器打开能还原显示。
5. 生成用于验收报告的证据记录（命令输出、观察结果、XML 片段）。

**验证：** 全部命令成功；端到端场景观察结果满足 checklist.md（阶段四产出）要求。

## 执行顺序

```
T1 → T2 → T3 ─┐
      T1 → T7 ─┤
T4 → T5 ──────┼→ T6 → T8 → T9
              ┘
（T4 独立于 T1–T3；T7 依赖 T1，可与 T2–T5 并行）
```
