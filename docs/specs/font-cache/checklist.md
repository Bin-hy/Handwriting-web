# Web 客户端字体多级缓存 Checklist

> 状态：已批准（2026-12-15）
> 每一项通过运行代码或观察系统行为验证。

## 实现完整性

- [x] 资源读取遵循多级顺序：内存 → CacheStorage → 网络（验证：清除站点数据首次加载出现 1 次 CDN 请求；随后同会话再次读取无网络请求）
- [x] 同 URL 并发读取只发起一次网络请求（验证：dev 环境页面控制台对同一字体 URL 并发调用两次 `fetchAssetBytes`，Network 仅 1 条字体请求，两调用均成功）
- [x] 持久缓存损坏自愈：篡改 CacheStorage 中某字体条目字节后触发读取 → 该条目被删除并重新下载 1 次，渲染/读取成功（验证：页面控制台改写缓存条目后调用 `fontBytes`，观察 Network 与最终 sha 校验）
- [x] 网络返回内容与清单 SHA-256 不一致时报错且不写入持久缓存、不进入内存缓存（验证：拦截字体响应改为错误字节，调用失败且 `caches` 中无该 URL 条目）
- [x] 清单加载成功后清理过期条目：`?v=` 变化的旧 URL 与下架资源从 `handwrite-assets-v1` 移除，当前清单字体/背景 URL 保留（验证：页面控制台 `caches.open("handwrite-assets-v1").keys()` 对比清单）
- [x] 缓存只包含字体/背景文件，不包含 manifest 与预设 JSON（验证：`caches.open("handwrite-assets-v1").keys()` 无 `/api/assets/manifest` 与 preset URL）
- [x] CacheStorage 不可用或写入抛错时仍能下载并返回字节，且不向用户报缓存错误（验证：页面控制台 `caches.open` 被替换为抛错或 `window.caches` 置空后调用 `fontBytes`，读取成功且仅 1 次网络请求）
- [x] 主线程资源字节内存缓存总量 ≤ 64 MiB 且单资源单副本，无按 uri 的第二份全量缓存（验证：连续加载多款字体后 DevTools Memory 堆快照中字体 ArrayBuffer 总量受控；仓库中不再有 `byteCache`）
- [x] 进度、30 秒空闲超时、错误文案与重试行为保持（验证：断网/中断响应时提示可读错误；恢复后重试成功）
- [x] 缓存命中路径仍正常上报 start/done 进度事件（验证：预览加载界面不出现卡死或错误提示）

## 集成

- [x] 渲染 worker 正常接收字体/背景字节并完成预览（验证：选择字体后预览图正常渲染）
- [x] 自动标定与预览共用同一缓存读取入口（验证：自动标定触发后 Network 不产生额外重复字体请求）
- [x] 预设 JSON 继续每次 `no-cache` 获取，不受持久缓存影响（验证：刷新后列表中预设可正常加载）

## 编译与测试

- [x] `pnpm --dir web typecheck` 通过
- [x] `pnpm --dir web build` 通过
- [x] 改动文件仅限 `web/src/platform/web/assets.ts`、`web/src/api.web.ts` 与 `docs/specs/font-cache/`（验证：`git diff --stat`）

## 端到端场景

- [x] 场景 1（首次与刷新复用）：清除站点数据 → 打开应用选择一款 CDN 字体 → 仅 1 次字体请求并出现进度，预览正常 → 调整版式不再请求字体 → 刷新页面再预览，Network 无字体请求、渲染正常
- [x] 场景 2（版本变更）：模拟清单中某字体 `?v=` 变化 → 加载清单后旧 URL 条目被清理 → 选择该字体触发 1 次新 URL 请求并缓存 → 再次使用零网络请求
- [x] 场景 3（损坏自愈）：向 `handwrite-assets-v1` 写入某字体的错误字节条目 → 触发读取 → 自动删除旧条目并重新下载 1 次后渲染成功
- [x] 场景 4（存储降级）：模拟 CacheStorage 不可用/写满 → 选择字体仍可下载并预览，同会话再次使用命中内存层且无第二次网络请求
