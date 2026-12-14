# Web 客户端字体多级缓存 Plan

> 状态：已批准（2026-12-14）
> 对应 Spec：`docs/specs/font-cache/spec.md`

## 架构概览

缓存逻辑收敛在现有 `web/src/platform/web/assets.ts` 单模块内，不新增源文件、不引入 Service Worker：

- **assets.ts**：负责 manifest 加载与清理触发、多级缓存读取（内存 LRU → CacheStorage → 浏览器 HTTP 缓存/CDN → COS）、同 URL 并发去重、流式下载与进度、SHA-256 校验与损坏自愈、过期条目清理。
- **api.web.ts**：`readBytes` 统一委托 `fontBytes` / `backgroundBytes` / `fetchAssetBytes`，删除自己的 `byteCache`，不再维护第二份全量字节缓存。
- **render.worker.ts / renderClient.ts**：不改动，worker 内部 `registered` 资源注册机制保持原样。

## 核心数据结构

```ts
const CACHE_NAME = "handwrite-assets-v1";          // 沿用既有缓存名
const MEMORY_BUDGET_BYTES = 64 * 1024 * 1024;      // 64 MiB 内存预算

const memoryCache = new Map<string, Uint8Array>(); // key: 资源 URL；插入序即 LRU 序
let memoryBytes = 0;                               // 当前内存缓存总字节数

const inflight = new Map<string, Promise<Uint8Array>>(); // 同 URL 进行中加载
```

保留现有 `manifestPromise`、`progressListeners`、`AssetProgressEvent` 不变。

## 内部函数与签名

| 函数 | 说明 |
|---|---|
| `fetchAssetBytes(url, expectedSha256?, options?): Promise<Uint8Array>` | 对外签名不变，作为缓存统一入口 |
| `loadResource(url, expectedSha256, label): Promise<Uint8Array>` | 单次加载主流程：持久层 → 网络 → 校验 → 写入 |
| `fetchStreaming(url, label): Promise<Uint8Array>` | 现有流式下载、进度上报、30s 空闲超时保持不变 |
| `memoryGet(url): Uint8Array \| undefined` | 命中时刷新 LRU 顺序 |
| `memoryPut(url, bytes): void` | 超预算时淘汰最旧条目；单条 > 预算则跳过 |
| `readPersistent(url): Promise<Uint8Array \| null>` | CacheStorage 读取，异常降级返回 null |
| `writePersistent(url, bytes): Promise<void>` | CacheStorage 写入，异常吞掉 |
| `deletePersistent(url): Promise<void>` | 删除损坏/失败条目，异常吞掉 |
| `verifySha256(bytes, expectedSha256, url): Promise<void>` | 不一致抛 `资源校验失败：${url}` |
| `pruneStaleEntries(activeUrls: Set<string>): Promise<void>` | 删除当前 cache 中不在活跃集合的条目 |
| `schedulePrune(manifest): void` | manifest 解析成功后异步触发清理，异常吞掉 |

## 模块设计

### assets.ts

**职责：** manifest 加载与清理触发、缓存读取顺序、并发去重、内存 LRU、网络流式下载、SHA-256 校验与自愈、清理过期条目。

**对外接口：** `subscribeAssetProgress`、`reportAssetProgress`、`loadManifest`、`fetchAssetBytes`、`fontBytes`、`backgroundBytes`、`findFont`、`findBackground`（签名全部不变）。

**依赖：** 浏览器 `fetch`、`caches`（可缺失）、`crypto.subtle`。

### api.web.ts

**职责：** 平台 API 适配。`readBytes` 委托 assets 模块读取字节；删除 `byteCache` 及其读写；`ensureAsset` 的 worker 注册与进度 start/done 语义不变。

**对外接口：** `api` 对象、`dialogs` 等导出不变。

**依赖：** `assets.ts`、`renderClient.ts`。

## 模块交互

读取一个资源：

1. `fetchAssetBytes` → `memoryGet(url)`：命中直接返回（内存仅存已校验字节）。
2. 未命中 → `inflight` 有同 URL 任务则复用同一 Promise。
3. 否则创建 `loadResource(...)`，存入 `inflight`，`finally` 中移除。
4. `loadResource`：
   - `readPersistent(url)` 命中：按 `expectedSha256` 校验；通过则 `memoryPut` 返回；不通过则 `deletePersistent(url)` 并继续走网络。
   - `fetchStreaming(url, label)` 下载（进度上报、30s 空闲超时不变）。
   - `verifySha256` 校验：失败直接抛错，不写任何缓存。
   - 通过后 `memoryPut` → `writePersistent`（异常忽略）→ 返回。
5. `loadManifest` 成功解析 JSON 后调用 `schedulePrune(manifest)`：活跃集合 = `manifest.fonts[].fileUrl` ∪ `manifest.backgrounds[].fileUrl`，后台清理其余条目，不阻塞清单返回，清单失败不清理。

## 文件组织

```
web/src/platform/web/assets.ts   修改：内存 LRU、inflight 去重、持久层读写删/自愈、清单清理
web/src/api.web.ts               修改：删除 byteCache，readBytes 统一委托 assets 缓存
docs/specs/font-cache/            spec.md / plan.md / task.md / checklist.md
```

## 技术决策

| 决策点 | 选择 | 理由 |
|---|---|---|
| 持久缓存名 | 沿用 `handwrite-assets-v1`，不升版本 | 老用户已缓存字体升级后继续命中，避免重下反而增加 COS 流量 |
| 持久层方案 | 显式 CacheStorage，不用 Service Worker | 所有资源读取都经 `fetchAssetBytes`，SW 增加复杂度且无额外收益 |
| 内存层 | 64 MiB LRU 单副本 | 控制主线程内存；单条超过预算不入内存 |
| 去重范围 | 同页 `inflight` Map | 满足并发合并；跨标签页合并列入不做 |
| 校验时机 | 网络写入缓存前 + 持久层读取时校验 | 损坏字节不落盘、不渲染；内存只存已校验字节，命中不重复哈希 |
| 损坏处理 | 删除条目 + 网络重试一次 | 自愈，防止损坏条目永久失败或反复刷流量 |
| 写缓存顺序 | 先校验，再内存，再持久化（失败忽略） | 不缓存坏字节，同时满足存储降级 |
| 清单清理 | 加载成功后异步清理 | 不阻塞首屏；清单失败不误删 |
| api 层缓存 | 删除 `byteCache` | 消除按 uri 的第二份全量内存副本 |
