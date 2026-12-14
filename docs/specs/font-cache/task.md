# Web 客户端字体多级缓存 Tasks

> 状态：已批准（2026-12-15）
> 前置：在 worktree 的 `web/` 下执行 `pnpm install --frozen-lockfile`（仅首次验证需要）。

## 文件清单

| 操作 | 文件 | 职责 |
|---|---|---|
| 修改 | `web/src/platform/web/assets.ts` | 内存 LRU、inflight 去重、持久层读写删/自愈、清单清理 |
| 修改 | `web/src/api.web.ts` | 删除 `byteCache`，`readBytes` 统一走 assets 缓存 |
| 新建 | `docs/specs/font-cache/task.md`、`checklist.md` | 任务与验收文档 |

## T0: 准备依赖

**文件：** 无（环境）
**依赖：** 无
**步骤：**
1. 在 `Handwriting-sim-web/.worktrees/font-cache/web` 执行 `pnpm install --frozen-lockfile`。

**验证：** `pnpm --dir web typecheck` 在改动前基线通过。

## T1: 内存 LRU 与校验辅助

**文件：** `web/src/platform/web/assets.ts`
**依赖：** T0
**步骤：**
1. 顶部新增常量 `const MEMORY_BUDGET_BYTES = 64 * 1024 * 1024;`。
2. 保留 `const memoryCache = new Map<string, Uint8Array>();`，新增 `let memoryBytes = 0;`。
3. 新增 `memoryGet(url)`：命中时先 `memoryCache.delete(url)` 再 `memoryCache.set(url, bytes)` 刷新 LRU 顺序后返回。
4. 新增 `memoryPut(url, bytes)`：若 `bytes.byteLength > MEMORY_BUDGET_BYTES` 直接返回；若同 key 已存在先减去旧长度；循环淘汰 `memoryCache` 最早插入的条目直到 `memoryBytes + bytes.byteLength <= MEMORY_BUDGET_BYTES`；写入并累加 `memoryBytes`。
5. 新增 `verifySha256(bytes, expectedSha256, url)`：未提供 `expectedSha256` 直接返回；用现有 `sha256Hex` 比较小写值，不一致抛出 `new Error(\`资源校验失败：${url}\`)`。
6. 现有 `fetchAssetBytes` 中内存读取/写入改为调用 `memoryGet` / `memoryPut`（T2 会继续重写该函数）。

**验证：** `pnpm --dir web typecheck` 通过。

## T2: 单飞去重、持久层读写与损坏自愈

**文件：** `web/src/platform/web/assets.ts`
**依赖：** T1
**步骤：**
1. 新增 `const inflight = new Map<string, Promise<Uint8Array>>();`。
2. 新增持久层辅助函数（`typeof caches === "undefined"` 时直接降级，所有异常吞掉）：
   - `readPersistent(url)`：打开 `CACHE_NAME`，`cache.match(url)` 命中则返回 `new Uint8Array(await res.arrayBuffer())`，否则 null。
   - `writePersistent(url, bytes)`：`cache.put(url, new Response(bytes.slice().buffer, { headers: { "Content-Type": "application/octet-stream" } }))`。
   - `deletePersistent(url)`：`cache.delete(url)`。
3. 新增 `loadResource(url, expectedSha256, label)`：
   - 先 `readPersistent(url)`；命中则 `verifySha256`，通过后 `memoryPut` 并返回；校验失败则 `await deletePersistent(url)` 并继续。
   - 调用现有 `fetchStreaming(url, label)` 下载。
   - `await verifySha256(bytes, expectedSha256, url)`；失败直接抛错，不写内存与持久层。
   - 通过后 `memoryPut(url, bytes)`、`await writePersistent(url, bytes)`、返回 bytes。
4. 重写 `fetchAssetBytes(url, expectedSha256?, options?)`：
   - `memoryGet(url)` 命中返回。
   - `inflight.get(url)` 存在则直接返回该 Promise。
   - 否则创建 `loadResource(url, expectedSha256, options.label ?? url)`，用 `.finally(() => inflight.delete(url))` 清理，存入 `inflight` 后返回。
   - 删除原函数内直接操作 CacheStorage、下载后校验与写缓存的旧逻辑。
5. 保持 `fetchStreaming`、进度事件、错误文案不变。

**验证：** `pnpm --dir web typecheck` 通过；通读 `fetchAssetBytes` 确认无残留旧缓存分支。

## T3: 清单驱动清理过期缓存

**文件：** `web/src/platform/web/assets.ts`
**依赖：** T2
**步骤：**
1. 新增 `pruneStaleEntries(activeUrls: Set<string>)`：`typeof caches === "undefined"` 时返回；打开 `CACHE_NAME`，遍历 `cache.keys()`，删除 `req.url` 不在集合内的条目；整体 try/catch 忽略失败。
2. 新增 `schedulePrune(manifest: AssetManifest)`：从 `manifest.fonts[].fileUrl` 与 `manifest.backgrounds[].fileUrl` 构造活跃 URL 集合，调用 `void pruneStaleEntries(activeUrls)`，不阻塞调用方。
3. 在 `loadManifest` 的 `.then` 中解析出 `manifest` 后调用 `schedulePrune(manifest)` 再返回。

**验证：** `pnpm --dir web typecheck` 通过。

## T4: 移除 api 层重复字节缓存

**文件：** `web/src/api.web.ts`
**依赖：** T2
**步骤：**
1. 删除模块级 `const byteCache = new Map<string, Uint8Array>();`。
2. 修改 `readBytes(uri)`：删除 `cacheable`、内存查缓存与末尾 `byteCache.set`，各分支直接返回字节；保留 `asset://preset/` 不缓存的 `cache: "no-cache"` 逻辑与所有错误文案。
3. 确认 `fontBytes(font)`、`backgroundBytes(background)` 仍委托 `fetchAssetBytes`。

**验证：** `pnpm --dir web typecheck` 通过；`grep -rn "byteCache" web/src` 无输出。

## T5: 构建验证

**文件：** 无（验证）
**依赖：** T3、T4
**步骤：**
1. 执行 `pnpm --dir web build`。
2. 检查 `git diff --stat` 仅包含预期文件。

**验证：** 构建成功（`vue-tsc --noEmit && vite build` 无报错）。

## 执行顺序

```
T0 → T1 → T2 → T3 → T5
              ↘ T4 → T5
```
