# Word 编辑器手写字体应用 Plan

## 1. 架构概览

整体分四层，全部位于 Web 前端，不改第三方包源码；方案 B 已获用户批准，例外是仅通过 pnpm 补丁修补 `@docx-editor.dev/core@2.45.1` 的两处运行时行为（见第 7 节）：

- **会话本地字体注册表**：扩展 `web/src/platform/web/localFonts.ts`，把用户本地上传字体纳入现有 `local-font://` 内存字体表，作为唯一的会话级数据源。负责文件校验（大小、扩展名、魔数）、生成稳定的字体族名与展示名、维护上传列表并通知订阅者。主界面与 Word 编辑器共用；刷新即丢。
- **编辑器字体解析层**（新增 `web/src/components/wordEditor/editorFonts.ts`）：汇总素材库清单字体（后端 manifest）与会话上传字体，生成编辑器字体清单与按需解析器。解析器只针对文档或选区实际用到的字体族加载字节：素材库走现有 `fontBytes`（同源、校验、缓存），上传字体直接读内存字节，再封装为编辑器字体源；与现有内置打包字体、CJK 字体组合后传入 `DocxEditor` 的 `fonts`。上传或清单变化时生成新的字体配置值，触发编辑器原地更新字体（保留编辑内容与撤销历史）。
- **手写字体工具组**（新增 `HandwritingToolbar.vue` + 组合式状态控制器 `useHandwritingFormatting.ts`）：位于编辑器顶部操作栏，紧凑包含字体下拉（素材库 / 已上传 + 上传入口）、字号、加粗。控制器监听编辑器选区变化，读取并同步选区当前的字体、字号、加粗及混合状态；用户操作时向编辑器提交作用于选区的格式命令，无选区时禁用并提示。
- **集成点**：`WordEditorModal.vue` 接入解析层与工具组，复用现有未保存修改、下载、用于手写逻辑；`api.web.ts`、`FontPicker.vue`、`store.ts` 做最小对接，让主界面选择字体也走共享上传注册表，并实时显示编辑器内上传的字体。

**核心数据流**

1. 打开编辑器 → 加载素材库清单 → 组合字体配置 → 文档打开时解析器只收到文档用到的字体族 → 按需加载字节 → 编辑器排版渲染。
2. 选中文字 → 选区事件刷新工具组状态 → 选择字体/字号/加粗 → 对选区应用标准格式 → 编辑器重排并按需请求新字体字节 → 标记未保存修改。
3. 工具组上传字体 → 校验并写入共享注册表 → 通知订阅者 → 工具组下拉与主界面字体列表立即出现；编辑器字体配置更新并原地生效。
4. 保存/下载/用于手写 → 沿用现有流程，DOCX 内仅写入标准字体名、字号、加粗等属性。

## 2. 核心数据结构

### SessionFont（会话上传字体记录）

```ts
type LocalFontExt = "ttf" | "otf" | "ttc";

interface SessionFont {
  uri: string;          // local-font://uploads/<family>.<ext>，同时登记到现有 local-font 内存表
  family: string;       // 写入 DOCX 的规范字体族名：ASCII 安全、≤64 字符、会话内唯一
  displayName: string;  // 原始文件名去扩展名，用于界面展示
  label: string;        // "本机字体 · <displayName>"，与现有主界面标签格式一致
  bytes: Uint8Array;    // 字体文件字节，仅驻留内存
  ext: LocalFontExt;
  size: number;         // 字节数
}

type SessionFontErrorCode =
  | "empty"        // 空文件
  | "tooLarge"     // 超过 30MB
  | "unsupported"  // 非 .ttf/.ttc/.otf 或魔数不是字体
  | "readFailed";  // 浏览器读取失败

class SessionFontError extends Error {
  code: SessionFontErrorCode;
}
```

- `family` 生成规则：取文件名去扩展名 → 仅保留字体族名字符合法字符（字母、数字、空格及 `- . + _ , ;`），压缩空白并截断至 64 字符；结果为空时用 `LocalFont`；与已有上传或素材库字体族重名时追加 `-2`、`-3`…。同一字体重复上传（同族名）时覆盖原记录并沿用原 `uri`，保证引用不失效。
- `SessionFont.bytes` 同时写入现有 `localFonts.ts` 的 `entries` 表（key 为 `uri`），因此现有主界面导出管线通过 `getLocalFontEntry(uri)` 读取字节的路径无需改变。

### SessionFontRegistry 对外接口

```ts
function addSessionFontFromFile(file: File): Promise<SessionFont>;
function listSessionFonts(): readonly SessionFont[];
function getSessionFont(uri: string): SessionFont | undefined;
function subscribeSessionFonts(listener: () => void): () => void;
const SESSION_FONT_MAX_BYTES = 30 * 1024 * 1024;
```

所有校验失败抛出 `SessionFontError`；成功时写入内存表并同步通知订阅者。

### EditorFontOption（编辑器字体清单项）

```ts
interface EditorFontOption {
  family: string;        // 规范字体族名（与 SessionFont.family 或素材库族名一致），作为下拉值与 DOCX 字体名
  label: string;         // 下拉展示名
  group: "asset" | "session";
  load: () => Promise<Uint8Array>; // 素材库：fontBytes(font)；会话字体：返回当前 bytes
  generation: number;    // 字体配置代数，用于字节缓存失效
}
```

- 素材库项：`family = font.family?.trim() || font.id`（经同一规范化规则处理，避免非法字符），`label = font.name`，`group = "asset"`。
- 会话字体项：`family = SessionFont.family`，`label = SessionFont.label`，`group = "session"`。
- 清单按 `family`（忽略大小写）去重：素材库优先；会话字体与之重名时已在上传阶段改名避免冲突。

### EditorFontsState（编辑器字体组合状态）

```ts
interface EditorFontsState {
  options: ComputedRef<EditorFontOption[]>; // 分组后的下拉选项
  fonts: ComputedRef<MarkedFontResolver>;   // 传给 DocxEditor 的 fonts 值，随代数变化生成新值
  assetError: Ref<string | null>;           // 素材库清单加载失败原因（非阻塞）
  notifyFailure: (family: string) => void;  // 字体字节加载失败的非阻塞提示出口
  refresh: () => void;                      // 清单或会话字体变化后递增代数
}
```

### HandwritingSelectionState（工具组选区状态）

```ts
interface HandwritingSelectionState {
  hasSelection: boolean;     // 存在非折叠选区；false 时工具组禁用并提示先选中文字
  fontFamily: string | null; // 选区统一字体族；null 表示混合或无法确定
  fontMixed: boolean;        // 选区含多种字体
  fontSizePt: number | null; // 选区统一字号（pt）；null 表示混合或无法确定
  sizeMixed: boolean;        // 选区含多种字号
  bold: boolean | null;      // 选区统一加粗状态；null 表示混合或无法确定
  boldMixed: boolean;        // 选区部分加粗
}
```

- 数据来源：编辑器选区快照中的选区折叠标志与选区格式（字体、字号 pt、加粗）；字段缺失但存在选区时判定为混合/不确定，不伪造成某个具体值。
- 所有字体、字号来自 `EditorFontOption` 或用户输入；写入文档的只有 `fontFamily`（规范族名）、`fontSizePt`（1–1638，0.5 步进）、`bold`（布尔）。

## 3. 模块设计

### 模块 A：会话本地字体注册表（`web/src/platform/web/localFonts.ts` 扩展）

**职责**

- 维护当前页面会话内的本地上传字体列表；校验文件（非空、≤30MB、扩展名与文件头魔数一致）、生成规范族名与展示名、覆盖同族重传、维护订阅通知。
- 与现有 `local-font://` 内存表兼容：上传字体的字节同时登记到现有 `LocalFontEntry` 表，保证主界面 `getLocalFontEntry` / 导出管线可直接读取。
- 不改动现有 `queryLocalFonts` 系统字体匹配逻辑（`printFonts.ts` 仍按原方式注册系统字体，不进入上传列表）。

**对外接口**

- `addSessionFontFromFile(file)`、`listSessionFonts()`、`getSessionFont(uri)`、`subscribeSessionFonts(listener)`、`SESSION_FONT_MAX_BYTES`、`SessionFontError`。
- 依赖：无外部模块（仅浏览器 File / Uint8Array API）。

### 模块 B：编辑器字体解析层（新建 `web/src/components/wordEditor/editorFonts.ts`）

**职责**

- 读取素材库清单（现有 `loadManifest()`）与会话上传字体，构建 `EditorFontOption[]` 与解析器。
- 按需加载：解析器只处理请求中出现的字体族（忽略大小写匹配）；素材库字体通过现有 `fontBytes()` 获取（沿用同源缓存、sha256 校验、并发去重），上传字体直接读取会话字节。
- 封装字体源：用 `createFontSource(bytes, { family, weight: 400, style: "normal" })` 注册常规字面；粗体/倾斜由编辑器引擎对现有字面做替代/合成，不为单一字体文件伪造粗体字面，确保加粗视觉生效且可撤销。
- 缓存：同一代内按字体族缓存已构建的字体源，重复解析不重复读取/哈希；代数变化（新上传或同族重传）时清空受影响缓存。
- 组合：用 `useFonts(手写解析器, packagedFonts(), cjkFonts())` 生成 `fonts` 值；手写解析器排在最前，已有内置字体作为未匹配族名的回退。
- 失败降级：单个字体族加载失败不影响其他族与编辑器；通过回调报告失败族名（同一代同一族只报告一次），解析器自身不抛出未捕获异常。
- 兼容处理：素材库族名/上传族名可能含编辑器族名规则不接受的字符，统一走模块 A 同款规范化；`supportedFamilies` 返回当前全部可用字族名（不触发下载），便于编辑器识别。

**对外接口**

- `useEditorHandwritingFonts(): EditorFontsState`（组合式函数，负责初始化清单、监听会话字体变化并递增代数）。
- 依赖：`loadManifest`、`fontBytes`、模块 A、`@docx-editor.dev/core/editor` 的 `defineFontResolver` / `createFontSource`、`@docx-editor.dev/vue` 的 `useFonts`、`packagedFonts`、`cjkFonts`。

### 模块 C：工具组状态控制器（新建 `web/src/components/wordEditor/useHandwritingFormatting.ts`）

**职责**

- 绑定编辑器实例，订阅 `selectionChange`，生成 `HandwritingSelectionState`；提供 `refresh()` 主动刷新。
- 提交格式命令：
  - 应用字体：对选区应用字体族（规范族名）。
  - 应用字号：校验有限数值、1–1638 且按 0.5 步进取整，对选区应用字号。
  - 切换加粗：选区全部加粗则关闭，否则（未加粗、混合、不确定）开启。
- 所有命令通过编辑器的选区格式命令提交（作用于当前选区，不传目标地址），并检查命令返回结果；失败时返回明确原因供弹层提示，不把界面状态修改为成功。
- 命令提交后重新读取选区状态；保留编辑器焦点与选区，不产生多余撤销步骤（同一操作一次提交）。

**对外接口**

- `useHandwritingFormatting(editor: Ref<Editor | null>)` 返回 `{ state, refresh, applyFont, applyFontSize, toggleBold }`。
- 依赖：编辑器公开的选区快照 / 选区事件与格式命令接口；不依赖模块 A/B。

### 模块 D：手写字体工具组 UI（新建 `web/src/components/wordEditor/HandwritingToolbar.vue`）

**职责**

- 字体下拉：分组展示“素材库 / 本机字体（会话上传）”，末尾提供“上传本地字体…”选项；选中字体发出应用事件；当前选区字体不在清单时显示原族名，不丢失状态；混合字体显示占位提示。
- 字号控件：常用字号预设（如 10.5、12、14、16、18、22、24、26、28、36）与自定义数值（0.5 步进）；显示选区当前值，混合时显示占位提示；在值提交时（失焦/确认）应用，避免输入过程产生大量撤销步骤。
- 加粗开关：显示开启 / 关闭 / 混合三态视觉，点击切换。
- 无选区时三个控件禁用，并在工具组内或悬停提示“先在文档中选中文字”。
- 上传入口：触发隐藏文件选择（`.ttf,.ttc,.otf`），把文件交给弹层处理；展示上传中状态，防止重复触发。
- 点击下拉/按钮不抢走编辑器选区（控件阻止鼠标按下默认行为），保证操作始终作用于原选区。

**对外接口**

- Props：`options`（分组字体选项）、`state`（选区状态）、`disabled`、`uploading`。
- Emits：`applyFont(family)`、`applyFontSize(pt)`、`toggleBold`、`upload(file)`、`invalidSize(message)`。
- 依赖：Naive UI 控件；不直接依赖模块 A/B（通过弹层传递）。

### 模块 E：主界面与弹层集成（修改）

- **`WordEditorModal.vue`**：创建模块 B 字体状态并传给编辑器；新增工具组并放置在顶部操作栏，窄宽度下允许换行 / 隐藏提示文案避免重叠；处理 `ready` 事件取得编辑器实例交给模块 C；处理上传（调用模块 A、成功提示、失败弹窗）；字体加载失败非阻塞提示；保持现有 `dirty` 判断（仅无 `source` 的编辑事件置脏）、下载、用于手写、放弃确认逻辑。
- **`api.web.ts`**：`dialogs.pickFont()` 改为读取所选文件并调用模块 A 注册，返回 `local-font://…` 路径；校验失败返回 `null`；`pathExists()` 增加 `local-font://` 判断。现有 `readBytes`、资源登记、标签逻辑已支持 `local-font://`，无需改动。
- **`FontPicker.vue`**：系统字体弹窗与输入联想追加会话上传字体（订阅模块 A 变化），使主界面字体列表实时出现编辑器内上传的字体；选择后回填 `local-font://` 路径。
- **`store.ts`**：字体展示名查找支持 `local-font://`（取会话字体标签），保证主界面选中上传字体后状态显示正确。
- **`AssetGalleryModal.vue`**：上传按钮沿用 `dialogs.pickFont()`，自动进入共享注册表，无需额外逻辑。

**依赖方向**

```
模块 E（弹层/主界面集成）
  ├── 模块 A（会话字体注册表）
  ├── 模块 B（字体解析层） ──→ 模块 A
  └── 模块 C（选区控制器） + 模块 D（工具组 UI）
模块 D ──(props/emits)──→ 模块 C/E
```

无循环依赖：模块 A 零依赖；模块 B 仅依赖 A 与第三方编辑器公开 API；模块 C/D 相互独立，由 E 装配。

## 4. 模块交互

**场景 1：打开编辑器**

1. `WordEditorModal` 创建模块 B 状态：触发 `loadManifest()` 并在完成后就绪；同时读取模块 A 当前上传列表，生成字体选项与代数 0 的解析器配置。
2. `DocxEditor` 收到 `fonts` 并加载文档；引擎只在需要时以“文档实际使用的字体族”调用手写解析器。
3. 解析器查清单，仅对命中族按需取字节并返回字体源；未命中族返回空，由 `packagedFonts()` / `cjkFonts()` 兜底。
4. 加载失败时回调 `notifyFailure(family)`，弹层显示一次非阻塞提示；文字按回退字体显示。

**场景 2：选区格式化**

1. 用户在文档中选中文字 → 编辑器发出选区变化 → 模块 C 读取选区状态并更新模块 D 控件（字体、字号、加粗及混合状态）。
2. 用户改字体/字号或点加粗 → 模块 D 发出事件 → 弹层调用模块 C 方法 → 模块 C 以格式命令作用于当前选区。
3. 编辑器执行格式修改 → 文档变化事件触发现有 `dirty` 标记；选区状态变化回写模块 D；若新字体字节尚未加载，引擎再次调用解析器按需加载并重排。
4. 命令被拒绝（如受保护内容、无效参数）→ 模块 C 返回失败原因，弹层提示，界面状态保持 / 刷新为真实值。

**场景 3：上传本地字体**

1. 用户在字体下拉选择“上传本地字体…” → 模块 D 触发隐藏文件输入。
2. 弹层调用 `addSessionFontFromFile(file)`：校验 → 生成 `SessionFont` 写入内存表 → 通知订阅者。
3. 弹层收到成功结果后：模块 B `refresh()`（代数递增，解析器配置值更新，`DocxEditor` 原地更新字体）；工具组下拉立即出现新字体；主界面 `FontPicker` 订阅回调同步更新列表。
4. 校验失败 → 弹层弹错误提示；注册表与编辑器状态不变，仍可继续编辑。

**场景 4：主界面上传本地字体**

1. 主界面点击上传/浏览 → `api.web.ts` 的 `dialogs.pickFont()` 选择文件 → 调用模块 A 注册并返回 `local-font://…` 路径。
2. 主界面字体选择框与编辑器工具组下拉共用同一注册表数据，双方列表都出现该字体；主界面后续渲染 / 导出通过现有 `readBytes(local-font://)` 读取字节。
3. 若编辑器弹窗此刻已打开，其订阅 / 代数刷新机制同样使字体配置更新。

**场景 5：保存、下载与用于手写**

- 下载与用于手写继续调用编辑器 `save()`；文档中字体以标准 `w:rFonts` 字体名、`w:sz` 字号、`w:b` 加粗等属性保存，不写入字体字节；流程代码不变。
- 重新打开保存的 DOCX：解析器根据文档中书写的字体族名在清单中命中同名素材库 / 会话字体并还原显示；命中不到则回退。

## 5. 文件组织

```
web/src/
├── platform/web/
│   └── localFonts.ts                         — 扩展：会话上传字体注册表（校验/族名/列表/订阅）
├── components/
│   ├── wordEditor/
│   │   ├── editorFonts.ts                    — 新建：字体清单 + 按需解析器 + 字体组合状态
│   │   ├── useHandwritingFormatting.ts       — 新建：选区状态与格式命令控制
│   │   └── HandwritingToolbar.vue            — 新建：手写字体工具组 UI
│   ├── WordEditorModal.vue                   — 修改：接入字体状态、工具组、上传与错误处理
│   ├── FontPicker.vue                        — 修改：主界面字体列表合并会话上传字体
│   └── AssetGalleryModal.vue                 — 不改（上传经 dialogs.pickFont 自动共享）；如错误提示需要再小改
├── api.web.ts                                — 修改：pickFont 走共享注册表、pathExists 支持 local-font://
└── store.ts                                  — 修改：fontLabel 支持 local-font://
```

不改动：`printFonts.ts`（系统字体匹配保持原样）、`web/package.json` 与依赖声明、其他第三方包源码、后端代码、部署配置。方案 B 已批准的最小补丁新增 `web/patches/@docx-editor.dev__core@2.45.1.patch`，并在 `web/pnpm-workspace.yaml`（`patchedDependencies`）与 `web/pnpm-lock.yaml` 登记。

## 6. 技术决策

| 决策点 | 选择 | 理由 |
|---|---|---|
| 改动边界 | 优先用 `@docx-editor.dev/*` 的 Apache-2.0 公开 API；公开 API 无法覆盖的能力缺口经用户批准采用方案 B，通过 pnpm 最小补丁修补 `@docx-editor.dev/core@2.45.1`（`eastAsia` 写入 + `boldMixed` 读取） | 原选方案 A；实测公开 API 无法写 CJK `eastAsia`、无法区分混合加粗后汇报并获批方案 B；pnpm 补丁可提交复现、无 fork 维护成本、不引入新依赖与 Pro/遥测 |
| 文档内字体标识 | 规范化的 ASCII 安全字体族名；展示名与族名分离 | 字体族名会写入 DOCX 的 `w:rFonts`，需满足编辑器族名规则与其他软件兼容；素材库优先用清单 `family`，缺失时用 `id`；本地上传由文件名派生，重名追加序号 |
| 素材库字体加载 | 复用现有 `fontBytes()`（同源、sha256 校验、CacheStorage / 内存缓存、并发去重） | 不新增网络 / 缓存逻辑，遵守“不请求第三方字体 CDN”，按需且不重复下载 |
| 上传字体字节 | 仅存内存 + 登记到现有 `local-font://` 条目表 | 复用主界面既有的 `readBytes(local-font://)` 与标签能力；刷新即丢符合 N3 |
| 粗体 / 倾斜字面 | 每族只登记常规（400 / normal）字面，由引擎替代 / 合成粗体斜体 | 单个字体文件无法提供真实粗体字面，避免把常规字节冒充为 700 字面导致不适配；Word 的加粗标记仍标准保存 |
| 字体配置更新 | 用“代数”递增生成新的 `fonts` 值传入编辑器 | 组件说明新值通过原地 `setFonts` 生效，保留编辑、选区与撤销历史；不重挂载编辑器。需验证刷新触发的 `@change` 带 `source`，不会误标未保存 |
| 选区状态读取 | 同时监听 `selectionChange` 与 `change` 事件 + 读取选区格式快照 | 撤销/重做、自带工具栏改格式可能只触发 `change`；字体/字号/加粗字段缺失时视为混合，混合加粗借助方案 B 补丁的 `boldMixed` 区分“未加粗” |
| 格式命令提交 | 提交作用于当前选区的格式命令（不传目标地址） | 该命令只接受当前选区、传入目标会被拒绝；一次命令包含全部修改项，形成单一撤销步骤 |
| 选区保持 | 工具组控件阻止鼠标按下默认行为；应用后保持 / 恢复编辑器焦点 | 外部控件点击不得清空文档选区，否则格式会作用到错误位置 |
| 工具组位置 | 放在现有弹层顶部操作栏内，不修改编辑器原生工具栏 | 符合“顶部专用工具组”确认；窄宽度允许换行并隐藏提示文案避免遮挡 |
| 上传入口形态 | 字体下拉末尾“上传本地字体…”选项 + 隐藏文件选择 | 满足“字体选择器自带上传入口”；选中该项不改变当前字体值 |
| 错误处理 | 单字体族失败不影响其他族；每代每族只提示一次；上传校验失败弹窗；命令失败提示并回读真实状态 | 满足 N4 非阻塞降级与失败可感知 |
| 主界面共享 | `dialogs.pickFont` 统一走会话注册表并返回 `local-font://`；字体选择器订阅列表；`pathExists` 补充 `local-font://` | 主界面与编辑器单一数据源；现有导出管线已能读 `local-font://` 字节 |

**关键验证点（实现阶段先验证，必要时停下请示）**

1. **中文文字换字体后的实际渲染**：格式命令把字体写入 `rFonts` 的 ascii / hAnsi 槽，需实测对纯中文及原文档带 `w:eastAsia` 的中文文字是否真正切换字体并正确保存；若公开 API 无法覆盖，先查其他公开命令 / 属性，仍无法满足则停下申请是否启用方案 B，不擅自 patch 或 fork 编辑器。
2. **混合选区状态可读性**：实测选区内多种字体 / 字号 / 加粗时公开格式读取的返回值形态，确保工具组能区分“统一值”与“混合”。（第 1、2 项实测结论与方案 B 补丁见第 7 节）
3. **字体热更新**：上传新字体后编辑器的 `setFonts` 原地刷新保留撤销历史、选区，且不触发未保存标记。
4. **内嵌字体检查**：保存后的 DOCX 解压无字体二进制文件，字体名 / 字号 / 加粗为标准 OOXML 属性。


## 7. 变更记录：方案 B（已获用户批准）

方案 A 实测发现两处公开 API 无法覆盖的能力缺口，已停下汇报，用户回复选择方案 B，允许对第三方编辑器做最小可复现补丁：

- **CJK `eastAsia` 写入**：`applyFormatting` 的 `fontFamily` 分支原仅写 `rFonts` 的 `ascii` / `hAnsi`，中文无法实际换字体。补丁在写入成功后同步设置 `eastAsia`，使中英文统一应用目标字体，导出的 DOCX 写出 `w:ascii` / `w:hAnsi` / `w:eastAsia`。
- **混合加粗状态可读**：`getSelectionFormatting()` 的 `bold` 对“部分加粗”选区返回 `false`，与“全部未加粗”不可区分。补丁在格式化结果中增加 `boldMixed`（选区同时包含加粗与未加粗 run），并在选区快照与 `getSelectionFormatting()` 返回值中透传；集成层据此显示混合态并执行加粗切换。

补丁落地方式与范围：

- 通过 `pnpm patch @docx-editor.dev/core@2.45.1` 在临时目录修改 ESM 与 CJS 两个运行时文件，再 `pnpm patch-commit` 生成 `web/patches/@docx-editor.dev__core@2.45.1.patch` 并更新 `web/pnpm-lock.yaml`；`web/pnpm-workspace.yaml` 增加：
  ```yaml
  patchedDependencies:
    '@docx-editor.dev/core@2.45.1': patches/@docx-editor.dev__core@2.45.1.patch
  ```
- 未修改 `web/package.json`、未引入新依赖、未修改其他第三方包、未改动 Pro/遥测/字体 CDN；许可声明仍随构建输出。
- 集成层配套修正：`useHandwritingFormatting` 同时订阅 `selectionChange` 与 `change`；`readSelectionState` 读取 `boldMixed` 并映射为 `bold: null / boldMixed: true`；字号输入在外层捕获 Enter 时直接提交输入框当前值，避免 `NAutoComplete` 自动补全覆盖自定义字号。
