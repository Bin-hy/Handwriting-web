# 手写字体生态 Tasks

> 基于已批准的 [spec.md](spec.md) 与 [plan.md](plan.md)。
> 字体采用 Web 前端静态内嵌（`web/public/fonts/`），不引入 OSS/CDN/环境变量。

## 文件清单

| 操作 | 文件 | 职责 |
|---|---|---|
| 新增 | `scripts/fonts/gen-previews.swift` | CoreText 生成 14 张样张 |
| 新增 | `scripts/fonts/verify.py` | 清单与静态文件一致性校验 |
| 新增 | `web/public/fonts/<id>/<file>` ×10 | 字体静态资源（约 100MB） |
| 新增 | `backend/internal/handwriting/assets/builtin/fonts/<id>/preview.png` ×14 | 内嵌样张 |
| 新增 | `backend/internal/handwriting/assets/builtin/presets/<id>.json` ×10 | 精选方案 |
| 修改 | `backend/internal/handwriting/assets/builtin/manifest.json` | +10 字体 / +10 方案 |
| 修改 | `backend/internal/handwriting/api/builtin_assets.go` | 只重写 `/api/` 前缀 |
| 修改 | `backend/internal/handwriting/api/builtin_assets_test.go` | 重写/透传测试 |
| 修改 | `web/src/platform/web/assets.ts` | 流式下载、超时、进度订阅 |
| 修改 | `web/src/components/AssetGalleryModal.vue` | 样张卡片、preset 模式、选中态 |
| 修改 | `web/src/components/PresetStrip.vue` | 「全部 18 套」入口 |
| 新增 | `web/src/components/AssetDownloadTip.vue` | 下载进度提示 |
| 修改 | `web/src/App.vue` | 挂载下载提示 |
| 修改 | `web/src/store.ts` | 默认字体、asset 错误重试 |
| 修改 | `web/src/components/QuickStart.vue` | 文案去「不内置商业字体」 |
| 修改 | `web/src/components/ErrorBanner.vue` | asset 类错误「重试」 |

## T1 CloudBase 承载 POC

**文件：** 无（部署验证）；测试对象 `05-芊柔体.TTF`（28MB）
**依赖：** 无
**步骤：**
1. 查 CloudBase 静态托管文档：单文件大小上限、站点总量上限。
2. 构建一个含 28MB 字体的最小 dist（或临时把字体放进现网部署目录），部署到预览环境。
3. 浏览器访问该文件 URL，记录状态码、实际字节数、耗时。
4. 若超限，记录回退决策：改用「服务端二进制内嵌」（清单 URL 改 `/api/assets/files/fonts/...`，字体移入 builtin，其余任务不变）。

**验证：** 线上 URL 返回 200 且字节数 = 28072912；或明确记录回退方案。

## T2 样张脚本与 14 张样张

**文件：** `scripts/fonts/gen-previews.swift`
**依赖：** 无
**步骤：**
1. 写 Swift 工具：参数 `--font <路径> --out <png路径>`；CTFontManager 注册字体，绘制两行文案「永字八法 春夏秋冬」「Aa 123 期末复习」。
2. 画布 1120×280（560×140@2x），浅纸底 `#FAF8F1`，墨色 `#2B2B2B`，左右留白 32px，导出 PNG。
3. 对 10 款新字体与 4 款内置 OFL 字体各生成一张，输出到 `builtin/fonts/<id>/preview.png`。
4. 检查单张体积，必要时降采样或减字号，保证 ≤60KB。

**验证：** 14 个 PNG 存在，尺寸 1120×280，单张 ≤60KB；肉眼抽查 3 张无豆腐块、无裁切。

## T3 字体入静态目录

**文件：** `web/public/fonts/<id>/<file>` ×10
**依赖：** 无
**步骤：**
1. 建目录并按 Plan 表格复制、改名为 ASCII 文件名。
2. 计算每个文件的 SHA-256 与字节数，形成临时清单（供 T4 使用）。
3. 确认总数 10、总大小约 100MB。

**验证：** `shasum -a 256` 与临时清单一致；10 个文件齐全。

## T4 manifest 字体条目

**文件：** `backend/internal/handwriting/assets/builtin/manifest.json`
**依赖：** T2、T3
**步骤：**
1. version 改为 2。
2. 增加 10 条字体：id、name、tags、fileUrl（`/fonts/<id>/<file>?v=<sha8>`）、previewUrl（`/api/assets/files/fonts/<id>/preview.png`）、license（name=「已获 Web 嵌入授权（商业）」、url/spdx 空）、sha256、size、family。
3. 现有 4 款字体补 previewUrl（其样张路径同理）。

**验证：** Python `json.load` 成功；fonts 共 14 条、ID 唯一；`?v=` 与 sha256 前 8 位一致；每个 preview 文件存在。

## T5 10 套方案 JSON 与清单

**文件：** `builtin/presets/<id>.json` ×10、`manifest.json`
**依赖：** T4
**步骤：**
1. 按 Plan 表格建 10 个 preset JSON：`fontPath`/`backgroundPath` 用 `asset://`，参数基线 fontSize 120–140、wordSpacing 16–24、lineSpacing 150、边距 220–260、σ 2/2/2/2/2/0.05。
2. manifest 增加 10 条 preset（id/name/url/description/tags/fontId/backgroundId），4 个推荐方案带 `推荐` 且排在最前。

**验证：** presets 共 18 条；`推荐` = 4；所有 fontId/backgroundId 能在 manifest 中找到。

## T6 Go 重写规则收紧

**文件：** `backend/internal/handwriting/api/builtin_assets.go` + `builtin_assets_test.go`
**依赖：** 无
**步骤：**
1. 把「以 `/` 开头即重写」改为「以 `/api/` 开头才重写」，追加 `PUBLIC_API_BASE`。
2. 测试：`/api/...` 被重写；`/fonts/...` 保持相对；`PUBLIC_API_BASE` 为空时原样。

**验证：** `cd backend && go test ./internal/handwriting/api/...` 全绿。

## T7 下载链路（进度/超时/订阅）

**文件：** `web/src/platform/web/assets.ts`
**依赖：** T4（联调）
**步骤：**
1. `fetchAssetBytes` 用 `response.body.getReader()` 流式读取，按块回调 `(loaded, total)`。
2. 30 秒无新数据触发 `AbortController.abort()`，错误信息标记超时。
3. 导出 `subscribeAssetProgress(fn)`；`ensureAssets` 在每项开始/结束/失败时上报。
4. 保持 SHA-256、CacheStorage 与内存缓存逻辑不变。

**验证：** `cd web && pnpm typecheck` 通过；DevTools 网络限速下进度回调持续更新。

## T8 下载提示组件

**文件：** `web/src/components/AssetDownloadTip.vue`、`web/src/App.vue`
**依赖：** T7
**步骤：**
1. 组件订阅进度：显示「正在准备字体：<名称> 45%」；无总长时显示不确定态。
2. 完成或失败后 800ms 自动隐藏；失败文案提示可重试。
3. App.vue 在预览区附近挂载。

**验证：** 限速选 28MB 字体时可见进度并自动消失；typecheck 通过。

## T9 字体卡片改样张

**文件：** `web/src/components/AssetGalleryModal.vue`
**依赖：** T4
**步骤：**
1. 删除 `loadFontPreviews()`、`fontReady`、`fontStyle()`。
2. 字体卡片改 `<img :src="previewUrl" loading="lazy">`，保留名称/标签，增加许可名与大小（MB）。
3. 新增 `current` prop，命中 `asset://font/<id>` 的卡片显示选中态。
4. footer 改为「内置字体已获授权，选中后按需下载；也可导入本地字体」。

**验证：** 打开素材库 Network 无 `.ttf/.otf`；14 张卡片显示各自样张；选中态正确。

## T10 预设模式与全部方案入口

**文件：** `AssetGalleryModal.vue`、`PresetStrip.vue`
**依赖：** T5
**步骤：**
1. 弹窗支持 `kind="preset"`：卡片用背景缩略图 + 方案名 + 字体名 + 标签；搜索覆盖方案名/字体名/纸张名。
2. 选中返回 `asset://preset/<id>`；`pick()` 对 preset 不走本地文件上传。
3. PresetStrip 标题右侧加「全部 18 套 →」，打开该弹窗，选中后 `selectPreset`。

**验证：** 弹窗显示 18 套；套用任一新方案后字体/纸张/版式立即生效。

## T11 默认字体与错误恢复

**文件：** `web/src/store.ts`、`QuickStart.vue`、`ErrorBanner.vue`
**依赖：** T6、T9
**步骤：**
1. `ensureUsableFont`：候选名匹配失败后、正则兜底前，若 `systemFonts` 含 `asset://font/zhongqi-wujiarui` 则选用并记录 `autoFontPath`。
2. QuickStart 删除「软件不内置商业字体」；自动字体提示改为显示字体名。
3. ErrorBanner 增加 `asset` 类：按钮「重试」→ `doRender()`。

**验证：** 清 localStorage 首开自动选 04；手选 05 后刷新仍为 05；断网选字体出现错误与重试。

## T12 方案参数校准

**文件：** `builtin/presets/*.json`
**依赖：** T11
**步骤：**
1. 在浏览器逐套套用，100% 缩放截图。
2. 按墨迹密度调整 fontSize（±10）、wordSpacing、lineSpacing、边距。
3. 记录最终参数；确保默认方案（04）在 A4 白纸上排满且不溢出。

**验证：** 10 套截图文字密度合理，无挤压、溢出、明显空洞。

## T13 校验脚本

**文件：** `scripts/fonts/verify.py`
**依赖：** T4
**步骤：**
1. 读 manifest 与 `web/public/fonts/`，逐条比对 size 与 SHA-256。
2. 输出缺文件/不一致明细，非零退出。

**验证：** 正常跑退出 0；复制一份到临时目录篡改 1 字节后退出非 0。

## T14 全量验证

**文件：** 无
**依赖：** 全部
**步骤：**
1. `cd web && pnpm typecheck && pnpm build`。
2. `cd backend && go test ./internal/handwriting/api/...`。
3. 浏览器巡检 AC1–AC10：素材库 14 款、无字体请求、选中下载与缓存、默认字体、18 套方案、错误恢复、导出 PDF 抽查。
4. 记录证据（Network 截图、构建输出）。

**验证：** 命令全绿；AC 逐条有证据。

## T15 分批提交（需用户确认）

**依赖：** T14
**步骤：** 按「内容打包 / 后端 / Web / 文档脚本」分组提交；不推送远端。

**验证：** `git status` 干净；提交内容与分组一致。

## 执行顺序

```
T1 → (T2 ∥ T3 ∥ T6) → T4 → T5 → (T7 → T8 ∥ T9 ∥ T10 ∥ T11) → T12 → T13 → T14 → T15
```
