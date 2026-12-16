# Word 编辑器独立路由与本地文档库 Tasks

## 文件清单

| 操作 | 文件 | 职责 |
|------|------|------|
| 修改 | `web/package.json` | 新增 `vue-router@4` 依赖 |
| 修改 | `web/pnpm-lock.yaml` | 锁文件同步 |
| 新建 | `web/src/router.ts` | 路由表：`/`、`/word-editor`、catch-all 重定向 |
| 修改 | `web/src/main.ts` | 挂载应用时安装路由 |
| 修改 | `web/src/App.vue` | 精简为 `<RouterView />` |
| 新建 | `web/src/modules/handwriting/HandwritingPage.vue` | 手写主站完整页面（承接原 App.vue） |
| 修改 | `web/src/modules/handwriting/index.ts` | 仅导出 `HandwritingPage` |
| 删除 | `web/src/modules/handwriting/shellBridge.ts` | 移除跨模块桥接 |
| 修改 | `web/src/modules/handwriting/components/QuickStart.vue` | 「Word 编辑器」入口改为 `router.push` |
| 修改 | `web/src/modules/handwriting/components/ParamsPanel.vue` | 「Word 编辑器」入口改为 `router.push` |
| 新建 | `web/src/modules/word-editor/WordEditorPage.vue` | Word 编辑器独立页面（Provider/主题/布局/生命周期） |
| 新建 | `web/src/modules/word-editor/DocumentList.vue` | 文档库侧栏（列表与操作入口） |
| 新建 | `web/src/modules/word-editor/storage.ts` | IndexedDB 文档库封装与错误码 |
| 新建 | `web/src/modules/word-editor/documentRules.ts` | 命名/唯一名/删除后选中纯函数 |
| 新建 | `web/src/modules/word-editor/autosave.ts` | 防抖 + 串行 + 作废的自动保存控制器 |
| 新建 | `web/src/modules/word-editor/useWordDocumentSession.ts` | 文档会话编排 |
| 删除 | `web/src/modules/word-editor/WordEditorModal.vue` | 旧弹层与「用于手写」链路 |
| 修改 | `web/src/modules/word-editor/types.ts` | 仅保留 `WordEditorColorMode` |
| 修改 | `web/src/modules/word-editor/index.ts` | 导出页面组件与类型 |
| 新建 | `web/public/_redirects` | SPA 静态托管回退 `/* /index.html 200` |
| 修改 | `deploy/cloudflare-pages.md` | 更新 SPA 回退说明 |
| 修改 | `deploy/cloudbase.md` | 补充 SPA 回退配置说明 |

## T1: 安装 `vue-router@4`

**文件：** `web/package.json`、`web/pnpm-lock.yaml`
**依赖：** 无
**步骤：**
1. 在 `web/` 目录执行 `pnpm add vue-router@4`
2. 确认 `dependencies` 中出现 `vue-router`，锁文件已更新

**验证：** `cd web && pnpm typecheck` 退出码为 0

## T2: 文档规则纯函数 `documentRules.ts`

**文件：** `web/src/modules/word-editor/documentRules.ts`
**依赖：** 无
**步骤：**
1. 实现 `withDocxExt(raw)`：去除首尾空白；为空返回空串；大小写不敏感地判断是否已以 `.docx` 结尾，不是则追加 `.docx`
2. 实现 `uniqueDocumentName(raw, existingNames)`：经 `withDocxExt` 规范化，空名回落为 `未命名.docx`；与现有名称大小写不敏感比较，重复时按 `名称 (2).docx`、`名称 (3).docx` 递增至唯一
3. 实现 `nextActiveIdAfterDelete(docs, deletedId)`：按传入列表顺序优先取被删项后一项，否则前一项，无其他文档返回 `null`
4. 实现 `toArrayBuffer(bytes: Uint8Array)`：返回独立 `ArrayBuffer` 副本（避免共享底层 buffer）
5. 导出以上全部函数

**验证：** `cd web && pnpm typecheck` 通过

## T3: 本地存储封装 `storage.ts`

**文件：** `web/src/modules/word-editor/storage.ts`
**依赖：** 无
**步骤：**
1. 定义常量：DB 名 `handwrite-word-editor`、版本 `1`、仓库 `documents` / `contents`、lastActive localStorage 键
2. 定义 `WordStorageErrorCode` 与 `WordStorageError`，消息含可读中文描述
3. 实现按需打开数据库：无 `indexedDB` → `unavailable`；打开失败 → `openFailed`；监听 `blocked`/`versionchange` 并在需要时释放连接；创建两个对象仓库（均 `keyPath: "id"`）
4. 实现 `requestToPromise` 与事务完成/失败/中止封装，统一映射异常（`QuotaExceededError` → `quota`，其余按读写场景映射 `readFailed`/`writeFailed`/`unknown`）
5. 实现 `listWordDocuments`（只读 `documents`）、`getWordDocument`（分别读元数据与 `contents` 合并为 `WordDocumentRecord`，无记录返回 `null`）、`createWordDocument`（单事务写两仓库，返回元数据）、`saveWordDocument`（单事务同时更新 `contents` 与 `documents` 的 `updatedAt/byteLength`，返回最新元数据）、`renameWordDocument`（更新 `name` 与 `updatedAt`）、`deleteWordDocument`（单事务删两仓库）
6. 实现 `getLastActiveDocumentId` / `setLastActiveDocumentId`，`localStorage` 异常时读返回 `null`、写静默忽略
7. 记录 `byteLength` 使用 `bytes.byteLength`

**验证：** `cd web && pnpm typecheck` 通过

## T4: 自动保存控制器 `autosave.ts`

**文件：** `web/src/modules/word-editor/autosave.ts`
**依赖：** 无
**步骤：**
1. 定义 `SaveStatus`、`AutosaveSnapshot`、`AutosaveController` 类型（与 plan 一致）
2. 实现 `createAutosaveController({ getSnapshot, writeSnapshot, debounceMs = 600 })`
3. 实现 `markDirty()`：取消旧计时器，状态置 `dirty`，递增修订号；`debounceMs` 后调用 `requestSave()`
4. 实现串行队列：同一时刻仅一个保存在执行；执行中再次触发则标记待续跑，完成后若修订号变化再次保存最新快照
5. 每次保存：调用 `getSnapshot()`，为 `null` 则跳过；保存前记录当前代际与修订号，`writeSnapshot` 成功后仅在代际未作废时置 `{ state: "saved", at: Date.now() }`；失败时仅在代际未作废时置 `{ state: "error", message }`，并保留可再次触发重试的能力
6. 实现 `requestSave()`（立即触发排队保存并返回 promise）、`flush()`（取消防抖并等待所有进行中/待续跑保存结束）、`invalidate()`（取消防抖、清空待续跑、递增代际，使旧保存结果不更新状态）
7. 暴露只读 `status` Ref

**验证：** `cd web && pnpm typecheck` 通过

## T5: 文档会话 `useWordDocumentSession.ts`

**文件：** `web/src/modules/word-editor/useWordDocumentSession.ts`
**依赖：** T2、T3、T4
**步骤：**
1. 定义 `WordDocumentSession` 接口并创建工厂/组合函数，内部持有 `documents`、`activeId`、`activeDocument`、`editorReady`、`loadingDocument`、`importing`、`saveStatus`、`storageError` 及编辑器实例引用、当前加载文档字节
2. 集成 `createAutosaveController`：
   - `getSnapshot()`：需已有 `editor` 与 `activeId`，调用 `editor.save()` 得到 `Uint8Array` 并转为独立 `ArrayBuffer`，返回 `{ docId: activeId, bytes }`
   - `writeSnapshot({ docId, bytes })`：调用 `saveWordDocument(docId, bytes)`；成功后原地更新 `documents` 中对应项 `updatedAt/byteLength`（不重新排序）；失败写入 `storageError` 并抛出以供状态机进入 `error`
3. 实现 `attachEditor(editor)`：保存实例；`editorReady.value = true`；若 `init` 已选中文档则加载
4. 实现 `onEditorChange(change)`：加载文档期间或 `loadingDocument` 为真时忽略；有 `source` 的变更不标脏（程序化加载），无 `source` 时 `autosave.markDirty()`
5. 实现空白 `.docx` 字节生成（使用 `@docx-editor.dev/core` 创建空文档并 `save`），供新建与首次空库使用
6. 实现 `init()`：
   - `listWordDocuments()` 成功；失败设置 `storageError` 并显示空状态
   - 恢复顺序：lastActive 命中且存在 → 列表首项 → 创建 `未命名.docx` 空白文档
   - 选中后更新 lastActive，等待编辑器就绪并加载内容（期间 suppress 标脏）
7. 实现 `newBlankDocument()`：先 `flushSave()` → `uniqueDocumentName("未命名.docx", 现有名)` → `createWordDocument` → 更新列表（倒序插入）→ 加载并选中；加载失败删除刚建记录并恢复原当前文档
8. 实现 `importDocxFile(file)`：`importing` 置真 → `file.arrayBuffer()` → `uniqueDocumentName(file.name, 现有名)` → `createWordDocument` → 切换并加载；解析或持久化失败则删除新记录、恢复原文档、设置 `storageError`；结束后 `importing` 置假
9. 实现 `openDocument(id)`：与当前相同则忽略；先 `flushSave()` → `autosave.invalidate()` → `getWordDocument` → 设为 loading → 加载到编辑器并抑制 change → 更新 `activeId`、lastActive、`documents` 元数据；失败设置 `storageError` 且保持原文档
10. 实现 `renameDocument(id, name)`：`withDocxExt` 规范化；空串或应用后与原名相同（无实际变更）则返回合理结果；与现有其他文档重名时设置提示并返回 `false`；调用 `renameWordDocument` 并更新列表/顶栏元数据；返回布尔值
11. 实现 `deleteDocument(id)`：`autosave.invalidate()` → 等待进行中保存结束 → `deleteWordDocument` → 从列表移除 → 若删除的是当前文档，按 `nextActiveIdAfterDelete` 选中并加载相邻文档；无剩余则清空编辑态、`activeId = null`、更新 lastActive
12. 实现 `downloadActive()`：要求有 `activeDocument` 与 `editor`，调用 `editor.save()` 产出字节，以当前文档名创建 Blob 下载
13. 实现 `flushSave()` 委托 `autosave.flush()`；`dispose()` 作废并清理计时器
14. 所有 storage 调用统一捕获 `WordStorageError`，将可读消息写入 `storageError`（操作类错误在页面用消息/toast 提示，状态类错误留常驻错误条）

**验证：** `cd web && pnpm typecheck` 通过

## T6: 文档列表组件 `DocumentList.vue`

**文件：** `web/src/modules/word-editor/DocumentList.vue`
**依赖：** T2
**步骤：**
1. 定义 Props：`documents: WordDocumentMeta[]`、`activeId: string | null`、`disabled?: boolean`、`importing?: boolean`
2. 定义 Emits：`select(id)`、`create()`、`import(file)`、`rename(id, name)`、`delete(id)`
3. 模板：顶部「新建空白」「导入 .docx」按钮与隐藏 `<input type="file" accept=".docx">`；文档列表展示名称与格式化更新时间（如 `YYYY-MM-DD HH:mm`）；当前项高亮；空列表占位文案
4. 每项操作：点击条目触发 `select`；提供重命名入口（内联输入框，回车/失焦提交，Esc 取消）；提供删除图标按钮触发 `delete`；`disabled`/`importing` 时禁用交互并展示加载态
5. 样式使用页面 CSS 变量，支持明暗两套

**验证：** `cd web && pnpm typecheck` 通过

## T7: Word 编辑器独立页面 `WordEditorPage.vue`

**文件：** `web/src/modules/word-editor/WordEditorPage.vue`
**依赖：** T5、T6、共享字体/工具栏（既有）
**步骤：**
1. 外层结构：`NConfigProvider`（`theme` 在 `usePreferredDark()` 为真时传 `darkTheme`，否则 `null`）→ `NDialogProvider` → `NMessageProvider`；根容器按 `usePreferredDark()` 绑定明/暗 class 并定义自带 CSS 变量
2. 创建 `session = useWordDocumentSession()`（页面实例内）与消息/dialog composable、`router`
3. 布局：左侧 `DocumentList` 绑定会话状态与事件；顶栏包含返回按钮（`router.push("/")`）、当前文档名、`HandwritingToolbar`（复用原弹层中的绑定方式与 `useHandwritingFormatting`、字体选择）、保存状态文案（dirty「未保存」/ saving「保存中…」/ saved「已保存 HH:mm」/ error「保存失败」）、下载 DOCX 按钮（`session.downloadActive()`）
4. 编辑区：复用原 `WordEditorModal` 中的 docx-editor 挂载与事件绑定（`@ready` → `session.attachEditor`，`@change` → `session.onEditorChange`）；移除弹层、关闭按钮、「用于手写」按钮与 `applyToHandwriting` 相关逻辑
5. 空状态：无文档时显示引导（新建空白 / 导入 .docx 按钮），不渲染编辑器或隐藏编辑区
6. 事件：`DocumentList.import` 调 `session.importDocxFile(file)`；`rename` 调 `session.renameDocument`，失败用 message 提示；`delete` 先 `dialog.warning` 二次确认再调 `session.deleteDocument`
7. `storageError` 非空时显示可关闭的常驻错误条
8. 生命周期：
   - `onMounted` → `await session.init()`
   - `onBeforeRouteLeave` → `await session.flushSave()` 后放行
   - `visibilitychange`（`document.hidden`）与 `pagehide` → 调 `session.flushSave()`（不阻塞事件）
   - `beforeunload`：`saveStatus.state` 为 `dirty`/`saving`/`error` 时 `event.preventDefault(); event.returnValue = ""`
   - `onBeforeUnmount` → 移除监听并 `session.dispose()`
9. 样式独立于手写主站，页面可滚动，侧栏与编辑区固定高度布局

**验证：** `cd web && pnpm typecheck` 通过

## T8: 手写主站迁移与入口路由化

**文件：** `web/src/modules/handwriting/HandwritingPage.vue`、`components/QuickStart.vue`、`components/ParamsPanel.vue`
**依赖：** T1
**步骤：**
1. 新建 `HandwritingPage.vue`：从当前 `App.vue` 复制全部 `<script setup>`（除路由相关内容）、`<template>` 与 `<style>`；删除 `WordEditorModal` 异步引入与其局部开关、`wordEditorOpen`、`openWordEditor/closeWordEditor`、`provide(HANDWRITING_SHELL_BRIDGE, …)`、`wordEditorColorMode`、`applyWordDocx` 及相关模板节点与 import；保留手写主站全部功能
2. 修改 `QuickStart.vue`：移除 `inject(HANDWRITING_SHELL_BRIDGE)` 与 `v-if="openWordEditor"`，改用 `useRouter()`，按钮点击 `router.push("/word-editor")`
3. 修改 `ParamsPanel.vue`：同上处理
4. 确认两组件其余逻辑与模板不变

**验证：** `cd web && pnpm typecheck` 通过

## T9: 应用壳层路由切换

**文件：** `web/src/router.ts`、`web/src/App.vue`、`web/src/main.ts`
**依赖：** T7、T8
**步骤：**
1. 新建 `router.ts`：`createRouter({ history: createWebHistory(), routes })`，路由表与 plan 第 2 段一致（`/` → `HandwritingPage` 动态加载，`/word-editor` → `WordEditorPage` 动态加载，`/:pathMatch(.*)*` → 重定向 `/`）
2. 将 `App.vue` 替换为仅含 `<template><RouterView /></template>` 的最小壳层，移除全部手写主站 code 与全局样式引用（样式迁至 `HandwritingPage.vue`；仅保留不含业务耦合的全局重置如需要）
3. 修改 `main.ts`：保留原有 naive-ui 注意事项注释，改为 `createApp(App).use(router).mount("#app")`
4. 确认壳层不静态 import 业务模块（仅路由记录动态 `import()`）

**验证：** `cd web && pnpm typecheck` 通过；`grep -n "modules/" web/src/App.vue web/src/main.ts` 无静态业务模块引用

## T10: 移除旧弹层与跨模块桥接

**文件：** `web/src/modules/word-editor/types.ts`、`web/src/modules/word-editor/index.ts`、`web/src/modules/word-editor/WordEditorModal.vue`、`web/src/modules/handwriting/shellBridge.ts`、`web/src/modules/handwriting/index.ts`
**依赖：** T9
**步骤：**
1. 删除 `web/src/modules/word-editor/WordEditorModal.vue`
2. 删除 `web/src/modules/handwriting/shellBridge.ts`
3. 修改 `word-editor/types.ts`：仅保留 `export type WordEditorColorMode = "light" | "dark";`
4. 修改 `word-editor/index.ts`：导出 `WordEditorPage.vue` 与 `./types`；移除 `WordEditorModal` 与 apply 类型导出
5. 修改 `handwriting/index.ts`：仅导出 `HandwritingPage.vue`（移除 shellBridge 导出）
6. 检查 `editorFonts.ts`、`HandwritingToolbar.vue`、`useHandwritingFormatting.ts` 未被改动

**验证：**
- `cd web && pnpm typecheck` 通过
- `grep -rn "WordEditorModal\|shellBridge\|applyToHandwriting\|用于手写" web/src` 无匹配

## T11: SPA 回退与部署文档

**文件：** `web/public/_redirects`、`deploy/cloudflare-pages.md`、`deploy/cloudbase.md`
**依赖：** 无
**步骤：**
1. 新建 `web/public/_redirects`，内容：`/*    /index.html   200`
2. 更新 `deploy/cloudflare-pages.md`：删除/修正「无前端路由不需要 SPA 回退」的旧说明，注明由 `web/public/_redirects` 提供 SPA 回退，`/` 与 `/word-editor` 可直接访问刷新
3. 更新 `deploy/cloudbase.md`：补充静态托管需将未匹配路径回退到 `index.html`（或等效配置）的说明，与 `_redirects` 对应

**验证：** `cat web/public/_redirects` 内容正确；两份文档均无旧的「无需 SPA 回退」表述

## T12: 整体构建与模块边界验证

**文件：** 无新增（验证任务）
**依赖：** T1–T11
**步骤：**
1. 运行类型检查与生产构建
2. 检查 `word-editor` 源码不 import `handwriting`/`store`
3. 检查构建产物拆分：手写入口 chunk 不包含 docx-editor 依赖；存在独立的 `WordEditorPage` chunk
4. 检查 `handwriting` 入口页不残留 `用于手写`、旧弹层引用

**验证：**
- `cd web && pnpm typecheck` 退出码 0
- `cd web && pnpm build` 退出码 0
- `grep -rn "handwriting" web/src/modules/word-editor` 无匹配
- 构建输出中存在独立的 word-editor 页面 chunk（检查 `web/dist/assets` 文件名/大小）

## 执行顺序

```
T1 ─┬─→ T2 ─→ T5 ─→ T7 ─┐
    ├─→ T3 ─→ T5         ├─→ T9 ─→ T10 ─┐
    ├─→ T4 ─→ T5         │               ├─→ T12
    ├─→ T6 ─→ T7         │               │
    └─→ T8 ──────────────┘               │
    T11（独立，可并行）──────────────────┘
```

（T2/T3/T4/T6/T8/T11 可并行；T5 依赖 T2–T4；T7 依赖 T5、T6；T9 依赖 T7、T8；T10、T12 顺序收尾）
