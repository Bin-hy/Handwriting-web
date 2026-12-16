# Word 编辑器独立路由与本地文档库 Plan

## 架构概览

- **应用壳层**：引入 `vue-router@4`（history 模式），`App.vue` 精简为 `<RouterView />`，只负责按 URL 装载页面组件。路由表使用 `/:pathMatch(.*)*` 将未知路径重定向到 `/`，两个页面组件均通过动态 `import()` 懒加载。
- **手写主站页面**：原 `App.vue` 的全部脚本、模板与样式迁入 `modules/handwriting/HandwritingPage.vue`，原有外观与交互不变；入口按钮改为 `router.push("/word-editor")`。删除 `shellBridge.ts`，手写模块不再向壳层暴露桥接接口。
- **Word 编辑器页面**：以 `modules/word-editor/WordEditorPage.vue` 取代原全屏弹层。页面自带 naive-ui Provider（依据 `usePreferredDark()` 选择明暗主题）与页面级样式变量，内部由左侧 `DocumentList` 与右侧编辑区组成；移除「用于手写」按钮、模态框包装与手写导入回调。
- **本地存储层**：`modules/word-editor/storage.ts` 封装 IndexedDB（DB `handwrite-word-editor` v1，双对象仓库 `documents` 存元数据、`contents` 存 DOCX 字节），提供错误码化的增删改查；`documentRules.ts` 提供命名与删除后选中等纯函数规则。
- **会话与自动保存**：`useWordDocumentSession.ts` 管理当前文档、文档列表、打开/新建/导入/重命名/删除/下载等操作；`autosave.ts` 提供与 Vue 解耦的防抖、串行、可作废的自动保存控制器，二者共同对接编辑器 `@change`/`@ready` 事件。
- **共享字体与其余能力**：`modules/fonts` 不变，继续由两个模块共同依赖；Word 编辑器保留字体工具栏与格式工具栏（`HandwritingToolbar.vue`、`editorFonts.ts`、`useHandwritingFormatting.ts`）及原有格式、下载能力。会话字体仅保存在内存，刷新清空。
- **部署**：新增 `web/public/_redirects` 使静态托管对未知路径回退到 `index.html`，并更新 `deploy/cloudflare-pages.md` 与 `deploy/cloudbase.md` 的 SPA 回退说明。

## 核心数据结构

### 路由表（`src/router.ts`）

```ts
const routes: RouteRecordRaw[] = [
  { path: "/", name: "handwriting", component: () => import("./modules/handwriting/HandwritingPage.vue") },
  { path: "/word-editor", name: "word-editor", component: () => import("./modules/word-editor/WordEditorPage.vue") },
  { path: "/:pathMatch(.*)*", redirect: "/" },
];
```

### 文档元数据与记录（`modules/word-editor/storage.ts`）

```ts
export interface WordDocumentMeta {
  id: string;            // crypto.randomUUID()
  name: string;          // 始终带 .docx 后缀
  createdAt: number;
  updatedAt: number;
  byteLength: number;
}

export interface WordDocumentRecord extends WordDocumentMeta {
  bytes: ArrayBuffer;    // .docx 文件内容
}
```

- 对象仓库 `documents`：`keyPath: "id"`，存储 `WordDocumentMeta`。
- 对象仓库 `contents`：`keyPath: "id"`，存储 `{ id: string; bytes: ArrayBuffer }`。
- 列表读取只读 `documents`，不加载大体积 `contents`。

### 存储错误与接口（`modules/word-editor/storage.ts`）

```ts
export type WordStorageErrorCode = "unavailable" | "openFailed" | "readFailed" | "writeFailed" | "quota" | "unknown";

export class WordStorageError extends Error {
  readonly code: WordStorageErrorCode;
}

export function listWordDocuments(): Promise<WordDocumentMeta[]>;
export function getWordDocument(id: string): Promise<WordDocumentRecord | null>;
export function createWordDocument(input: { name: string; bytes: ArrayBuffer }): Promise<WordDocumentMeta>;
export function saveWordDocument(id: string, bytes: ArrayBuffer): Promise<WordDocumentMeta>;
export function renameWordDocument(id: string, name: string): Promise<WordDocumentMeta>;
export function deleteWordDocument(id: string): Promise<void>;
export function getLastActiveDocumentId(): string | null;
export function setLastActiveDocumentId(id: string | null): void;
```

- `saveWordDocument` 在单个 `readwrite` 事务内同时更新 `contents` 与 `documents` 元数据，事务失败整体回滚。
- `deleteWordDocument` 在单个 `readwrite` 事务内删除两个仓库的记录。
- `getLastActiveDocumentId` / `setLastActiveDocumentId` 使用 localStorage；读写异常时静默降级（前者返回 `null`）。

### 文档规则纯函数（`modules/word-editor/documentRules.ts`）

```ts
export function withDocxExt(raw: string): string;                       // 去空白、自动补 .docx（忽略大小写）
export function uniqueDocumentName(raw: string, existingNames: readonly string[]): string; // "名称 (2).docx"…
export function nextActiveIdAfterDelete(docs: readonly WordDocumentMeta[], deletedId: string): string | null; // 优先下一个，否则上一个
export function toArrayBuffer(bytes: Uint8Array): ArrayBuffer;
```

### 自动保存控制器（`modules/word-editor/autosave.ts`）

```ts
export type SaveStatus =
  | { state: "idle" }
  | { state: "dirty" }
  | { state: "saving" }
  | { state: "saved"; at: number }
  | { state: "error"; message: string };

export interface AutosaveSnapshot {
  bytes: ArrayBuffer;
  docId: string;
}

export interface AutosaveController {
  readonly status: Ref<SaveStatus>;
  markDirty(): void;
  requestSave(): Promise<void>;
  flush(): Promise<void>;
  invalidate(): void;
}

export function createAutosaveController(options: {
  getSnapshot: () => Promise<AutosaveSnapshot | null>;
  writeSnapshot: (snapshot: AutosaveSnapshot) => Promise<void>;
  debounceMs?: number; // 默认 600
}): AutosaveController;
```

- 仅依赖 `vue` 的 `ref`，不直接接触 IndexedDB 或编辑器实例。
- `markDirty()` 置为 `dirty` 并重置防抖计时；计时或 `requestSave()` 触发串行保存。
- 每次保存携带当前修订号与 `docId` 快照；保存完成前后若 `invalidate()` 或新修订出现，则丢弃旧结果状态且不覆盖更新的状态。
- `flush()` 取消防抖并等待进行中及待执行的保存完成；`invalidate()` 清空计时、作废当前代际（用于切换/删除文档）。

### 文档会话（`modules/word-editor/useWordDocumentSession.ts`）

```ts
export interface WordDocumentSession {
  documents: Ref<WordDocumentMeta[]>;
  activeId: Ref<string | null>;
  activeDocument: ComputedRef<WordDocumentMeta | null>;
  editorReady: Ref<boolean>;
  loadingDocument: Ref<boolean>;
  importing: Ref<boolean>;
  saveStatus: Ref<SaveStatus>;
  storageError: Ref<string | null>;

  attachEditor(editor: Editor): void;
  onEditorChange(change: { source?: string } | undefined): void;

  init(): Promise<void>;
  newBlankDocument(): Promise<void>;
  importDocxFile(file: File): Promise<void>;
  openDocument(id: string): Promise<void>;
  renameDocument(id: string, name: string): Promise<boolean>;
  deleteDocument(id: string): Promise<void>;
  downloadActive(): Promise<void>;
  flushSave(): Promise<void>;
  dispose(): void;
}
```

### 页面级类型（`modules/word-editor/types.ts`）

```ts
export type WordEditorColorMode = "light" | "dark";
```

- 删除 `WordEditorApplyResult` / `WordEditorApplyHandler`；删除 `modules/word-editor/shellBridge` 相关的桥接导出。

## 模块设计

### 应用壳层 / 路由

- **职责**：URL 与页面映射、初始挂载。
- **文件**：`src/router.ts`、`src/App.vue`（模板仅 `<RouterView />`）、`src/main.ts`。
- **对外接口**：路由实例与路由表；壳层不 import 业务模块（仅路由记录内的动态 `import()`）。
- **依赖**：`vue`、`vue-router`。

### handwriting 模块

- **职责**：手写主站完整页面。
- **新增/修改**：
  - `HandwritingPage.vue`：承接原 `App.vue` 全部逻辑与样式，并移除 Word 编辑器弹层的局部状态与渲染。
  - `components/QuickStart.vue`、`components/ParamsPanel.vue`：移除 `inject(HANDWRITING_SHELL_BRIDGE)` 与 `v-if="openWordEditor"`，按钮点击改为 `useRouter().push("/word-editor")`。
  - `shellBridge.ts`：删除。
  - `index.ts`：仅导出 `HandwritingPage`。
- **对外接口**：页面组件。
- **依赖**：`vue-router`、`modules/fonts` 及模块内部代码；不依赖 `word-editor`。

### word-editor 模块

- **职责**：独立 Word 编辑器页面与本地文档库。
- **页面**：`WordEditorPage.vue`
  - 外层自带 `NConfigProvider`（含 `darkTheme` 条件应用）、`NDialogProvider`、`NMessageProvider`；根元素按 `usePreferredDark()` 切换自有 CSS 变量。
  - 布局：左侧 `DocumentList`；顶栏含返回手写入口（`router.push("/")`）、当前文档名、`HandwritingToolbar`、保存状态、下载 DOCX；右侧编辑区；空库时显示空状态引导新建或导入。
  - 生命周期：`onMounted` 调 `session.init()`；编辑器 `@ready` 调 `attachEditor`，`@change` 调 `onEditorChange`；`onBeforeRouteLeave` 等待 `flushSave()`；`visibilitychange`（隐藏）与 `pagehide` 触发尽力 flush；`beforeunload` 在 `dirty`/`saving`/`error` 时调用 `preventDefault()`；`onBeforeUnmount` 调 `dispose()`。
- **组件**：`DocumentList.vue`
  - Props：`documents`、`activeId`、`disabled`、`importing`。
  - Emits：`select(id)`、`create()`、`import(file)`、`rename(id, name)`、`delete(id)`。
  - 删除二次确认使用页面级 dialog（`dialog.warning`），重命名空名/重名提示由页面或会话返回失败并展示。
- **清理**：删除 `WordEditorModal.vue` 与「用于手写」相关代码；`HandwritingToolbar.vue`、`editorFonts.ts`、`useHandwritingFormatting.ts` 保持不变。
- **依赖**：`vue-router`、`naive-ui`、`@vueuse/core`、`@docx-editor.dev/*`、`modules/fonts`、模块内工具；不依赖 `handwriting`。

### storage.ts

- **职责**：唯一接触 IndexedDB 与 lastActive localStorage 键的模块。
- **实现要点**：
  - 按需打开数据库；监听 `blocked` / `versionchange` 并在需要时释放连接。
  - 封装 `requestToPromise` 与事务 `oncomplete/onerror/onabort`，将失败映射为 `WordStorageError`（`QuotaExceededError` → `quota`，无 IndexedDB → `unavailable`，打开失败 → `openFailed` 等）。
  - 元数据读写与字节读写分离；`saveWordDocument` 单事务双仓库写入。
- **依赖**：浏览器 IndexedDB API、localStorage。

### documentRules.ts

- **职责**：可单测的纯函数规则（命名、去重、删除后选中、类型转换）。
- **依赖**：无。

### autosave.ts

- **职责**：防抖 + 串行保存 + 代际作废 + 失败重试状态。
- **实现要点**：
  - 600ms 防抖；保存进行中再次标脏则排队，完成后若仍有新修订继续落盘。
  - 每次保存只写入 `getSnapshot()` 当时返回的 `{ docId, bytes }`，不跨文档混写。
  - 保存成败仅在代际仍有效时更新 `status`；失败进入 `error` 并保留重试入口（再次编辑或 `requestSave`）。
- **依赖**：`vue`。

### useWordDocumentSession.ts

- **职责**：把 storage、documentRules、autosave 与编辑器实例编排为页面可用会话。
- **实现要点**：
  - `init()`：读取列表（按 `updatedAt` 倒序）；尝试 `getLastActiveDocumentId()`，存在则恢复打开；否则打开列表首项；列表为空则自动创建并打开空白文档；**editor ready 后再加载文档**，加载期间抑制 `@change` 标脏。
  - 新建/导入：用 `uniqueDocumentName` 规避重名，写入记录后切换；导入/新建若后续加载失败则删除刚创建记录并恢复原当前文档，错误写入 `storageError`。
  - `openDocument`：先 `flushSave()`，再作废当前保存代际、加载目标文档到编辑器并抑制 change；成功后更新 lastActive。
  - 重命名：空名拒绝并恢复原名；重名拒绝并提示；自动补 `.docx`；成功更新列表与当前元数据。
  - 删除：先 `invalidate()` 与等待无进行中保存，再删除记录；按 `nextActiveIdAfterDelete` 选择下一文档或空状态；列表为空时清空当前编辑区状态并展示空状态。
  - 自动保存写入：`writeSnapshot` 调 `saveWordDocument`，成功后原地更新列表中对应项 `updatedAt/byteLength` 而不重排列表。
  - 下载：调用编辑器 `save` 产出字节并触发浏览器下载 `.docx`，不写回文档库（除非编辑已触发自动保存）。
  - `storageError` 承载不可用/配额/写入失败等可见提示。
- **依赖**：`storage.ts`、`documentRules.ts`、`autosave.ts`、`@docx-editor.dev/core`。

### 字体与部署

- **字体**：`modules/fonts` 代码不变；`editorFonts.ts` 继续通过其接口列出素材库字体与会话字体。
- **部署**：新增 `web/public/_redirects`，内容为 `/* /index.html 200`；更新 `deploy/cloudflare-pages.md`（说明已有 SPA 回退规则）与 `deploy/cloudbase.md`（静态托管回退到 `index.html` 的配置说明）。

## 模块交互

1. **冷启动与路由按需加载**
   - 访问 `/`：壳层仅加载 `HandwritingPage` 及其依赖；不加载 `WordEditorPage` 与 `@docx-editor.dev/*` chunk。
   - 访问 `/word-editor`：仅加载 `WordEditorPage` chunk 与编辑器依赖；不加载手写主站 chunk。
   - 未知路径：路由重定向到 `/`。

2. **编辑 → 自动保存**
   - 用户在编辑器输入 → 编辑器 `@change` 且无 `source` → `session.onEditorChange` → `autosave.markDirty()`。
   - 600ms 防抖后触发保存：`getSnapshot()` 调 `editor.save()` 生成字节并取当前 `activeId` → `writeSnapshot` 调 `saveWordDocument` 单事务写入。
   - 状态流转：`dirty` → `saving` → `saved(at)`；再次编辑回 `dirty`；失败 → `error(message)`。
   - 编辑过程中连续触发时，保存串行执行，只保证最终最新快照落盘；期间列表仅原地更新 `updatedAt`。

3. **新建 / 导入 / 打开 / 切换**
   - 任何切换动作前先 `flushSave()`（保存当前未落盘内容）。
   - 新建：`createWordDocument({ name: uniqueDocumentName("未命名.docx", names), bytes: 空白 docx 字节 })` → 更新列表并选中 → 加载到编辑器（suppressChange）。
   - 导入：读取 `File.arrayBuffer()` → `uniqueDocumentName(file.name, names)` → 写入新记录 → 加载；解析失败则删除新记录、恢复原当前文档并提示。
   - 打开：`getWordDocument(id)` → 替换编辑器文档并更新 lastActive；加载期间不标脏。

4. **重命名 / 删除 / 下载**
   - 重命名：`withDocxExt` 规范化 → 空名/重名拒绝 → `renameWordDocument` → 更新列表与顶栏名。
   - 删除：页面 `dialog.warning` 二次确认 → `session.deleteDocument(id)`：`autosave.invalidate()` → `deleteWordDocument` → 按规则选中相邻文档加载，或清空到空状态。
   - 下载：顶栏按钮 → `editor.save()` → 浏览器下载当前文档名 `.docx`。

5. **离开与刷新保护**
   - 路由离开（返回 `/` 或浏览器后退）：`onBeforeRouteLeave` 中 `await flushSave()` 后再放行。
   - 标签页隐藏/关闭：`visibilitychange`（`hidden`）与 `pagehide` 触发尽力 flush；`beforeunload` 若状态为 `dirty`/`saving`/`error` 则触发浏览器原生确认。
   - 回到 `/word-editor`：`init()` 恢复上次文档；会话字体已随刷新清空（仅内存），素材库字体重新按清单加载。

6. **手写主站跳转与返回**
   - 手写主站按钮：`router.push("/word-editor")`，不共享任何 store 状态。
   - Word 编辑器返回：`router.push("/")`。

## 文件组织

```
Handwriting-sim-web/
├── web/
│   ├── package.json                                 修改（新增 vue-router@4）
│   ├── pnpm-lock.yaml                               修改（锁文件同步）
│   ├── public/
│   │   └── _redirects                               新增（SPA 回退 /* /index.html 200）
│   └── src/
│       ├── main.ts                                  修改（挂载路由）
│       ├── App.vue                                  修改（仅 <RouterView />）
│       ├── router.ts                                新增（路由表）
│       └── modules/
│           ├── handwriting/
│           │   ├── HandwritingPage.vue              新增（由原 App.vue 迁入）
│           │   ├── index.ts                         修改（仅导出 HandwritingPage）
│           │   ├── shellBridge.ts                   删除
│           │   └── components/
│           │       ├── QuickStart.vue               修改（router.push 跳转）
│           │       └── ParamsPanel.vue              修改（router.push 跳转）
│           └── word-editor/
│               ├── WordEditorPage.vue               新增（独立页面）
│               ├── DocumentList.vue                 新增（文档库侧栏）
│               ├── storage.ts                       新增（IndexedDB 封装）
│               ├── documentRules.ts                 新增（命名/选中规则纯函数）
│               ├── autosave.ts                      新增（自动保存控制器）
│               ├── useWordDocumentSession.ts        新增（文档会话）
│               ├── WordEditorModal.vue              删除
│               ├── types.ts                         修改（仅 WordEditorColorMode）
│               ├── index.ts                         修改（导出页面与类型）
│               ├── editorFonts.ts                   不变
│               ├── HandwritingToolbar.vue           不变
│               └── useHandwritingFormatting.ts      不变
└── deploy/
    ├── cloudflare-pages.md                          修改（SPA 回退说明）
    └── cloudbase.md                                 修改（SPA 回退说明）
```

## 技术决策

| 决策点 | 选择 | 理由 |
|---|---|---|
| 前端路由 | 引入 `vue-router@4`，history 模式，兜底 `/:pathMatch(.*)*` 重定向 `/` | 标准方案，原生支持前进/后退、懒加载与未知路径兜底；避免手写 history/popstate 逻辑 |
| 页面装配 | `App.vue` 精简为 `<RouterView />`，各页面自带 Provider 与主题 | 避免 `/word-editor` 因根组件依赖手写 store 被拖入主站包；满足模块解耦与独立主题 |
| 手写主站迁移 | 原 `App.vue` 内容整体迁入 `HandwritingPage.vue` | 保持手写主站行为与样式完全不变，同时让 `/` 成为可懒加载路由组件 |
| 本地存储 | IndexedDB 双对象仓库（元数据 + 字节），不用 localStorage 存正文 | DOCX 为二进制且可能较大；localStorage 仅约 5MB 且同步字符串；IndexedDB 支持事务、异步与较大容量 |
| IndexedDB 封装 | 薄原生封装 `storage.ts`，不引入 `idb` 等依赖 | 所需 API 面很小，自封装即可统一错误码与事务语义 |
| 保存原子性 | 单 `readwrite` 事务同时写 `contents` 与 `documents` 元数据 | 事务失败整体回滚，保证旧版本完整，满足 N3/AC4 |
| 上次打开文档 | localStorage 记录 `id`，读写失败静默降级 | 同步读取简单；失效时回退列表首项或自动新建空白 |
| 自动保存机制 | 600ms 防抖 + 串行保存队列 + 修订号/docId 代际校验 | 避免频繁 `editor.save()` 阻塞输入；保证连续编辑最新内容最终落盘；切换/删除时可作废旧请求防止写回错误文档 |
| 离开保护 | 路由离开 `await flushSave()`；`visibilitychange/pagehide` 尽力落盘；`beforeunload` 在待保存或失败时触发浏览器确认 | 异步 IndexedDB 在刷新瞬间无法保证写完，用浏览器原生确认兜底防止静默丢失 |
| 重命名冲突 | 拒绝并提示，保留原名；导入重名自动生成唯一名称 | 导入是批量新增语义适合自动改名；重命名是用户明确意图，直接报错更可控 |
| 删除当前文档 | 先 `invalidate()` 取消自动保存与计时器，再删除并按「下一个优先、否则上一个」切换或进入空状态 | 防止删除后挂起的自动保存把文档重新写回或污染其他文档 |
| 导入失败回滚 | 先写入新记录并加载；加载解析失败则删除该记录并提示，原当前文档不受影响 | 避免文档库里留下打不开的损坏文档 |
| 列表排序 | 初始化/新建/导入/重命名/删除时按 `updatedAt` 倒序；自动保存只原地更新时间不重排 | 避免编辑过程中侧栏条目跳动 |
| 主题 | Word 编辑器页面用 `usePreferredDark()` 独立决定明暗，自建页面样式变量与 `darkTheme` | 不读取手写主站 store/主题键，满足 N6 与模块边界 |
| 字体共享 | 保持 `modules/fonts` 不变，会话字体仅内存 | 满足 F5/AC7；刷新清空是既有语义，无需新增持久化 |
| 部署回退 | 新增 `web/public/_redirects`（`/* /index.html 200`），更新 Cloudflare Pages / CloudBase 文档 | `/word-editor` 直达/刷新需要静态托管回退到 `index.html` |
| 移除跨模块桥接 | 删除 `shellBridge.ts` 与「用于手写」导入链路；入口按钮直接 `router.push("/word-editor")` | 落实「两个模块只共用字体」，入口跳转只依赖框架路由而非另一业务模块 |

## Spec 覆盖对照

| Spec 需求 | 架构归属 |
|---|---|
| F1 路径与导航 | `router.ts` 路由表、`HandwritingPage.vue`、`WordEditorPage.vue` 返回入口 |
| F2 本地文档库 | `storage.ts`、`useWordDocumentSession.init()`、`DocumentList.vue` |
| F3 自动保存 | `autosave.ts`、离页/离开保护、保存状态展示 |
| F4 文档操作 | `useWordDocumentSession` 全套操作、`DocumentList.vue`、导入回滚与删除确认 |
| F5 与手写解耦 | 删除 `shellBridge.ts` 与「用于手写」链路；`modules/fonts` 不变 |
| F6 本地边界 | 纯客户端 IndexedDB + 下载；无后端接口 |
| N1 模块边界 | 模块依赖方向单向；页面组件经路由懒加载 |
| N2 按需加载 | 双路由动态 `import()`，壳层不静态引用业务模块 |
| N3 保存可靠性 | 单事务原子写、串行队列、代际作废、失败保留状态 |
| N4 交互性能 | 600ms 防抖、异步存储、列表原地更新 |
| N5 存储异常 | `WordStorageError` 错误码、`storageError` 可见提示 |
| N6 页面形态与主题 | 独立页面布局与 PROVIDER、`usePreferredDark()` |
| N7 数据隐私 | 无文档相关网络请求；仅本地文件读写 |
