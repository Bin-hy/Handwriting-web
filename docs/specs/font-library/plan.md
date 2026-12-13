# 手写字体生态 Plan

> 基于已批准的 [spec.md](spec.md)。技术栈：Vue 3 + Naive UI（Web）、Go 1.23（API）、Rust/WASM（预览渲染）。
> 2026-12-13 调整：字体文件改为随 Web 前端静态资源内嵌部署，不引入 OSS/CDN/环境变量。
> 2026-12-13 二调：Cloudflare Pages 单文件上限 25 MiB 无法容纳 26.8 MiB 芊柔体，字体包改为腾讯云 COS + CDN 分发；Web 构建不再包含字体，清单保留 `/fonts/` 相对路径，由 Go API 按 `FONT_CDN_BASE` 重写为绝对 URL。

## 1. 架构概览

| 组件 | 职责 | 本期改动 |
|---|---|---|
| 字体分发（COS + CDN） | 10 款字体上传 COS，经 CDN 域名按需下载；Referer 白名单 + IP 限频 + 流量封顶 | 本地 `web-assets/fonts/`（不入库）+ `deploy/font-cdn.md` |
| 内容打包（builtin pack） | 字体清单、样张图、精选方案 JSON | manifest +10 字体 +10 方案；新增 14 张样张图 |
| Go API | 下发 manifest；`/api/` → `PUBLIC_API_BASE`，`/fonts/` → `FONT_CDN_BASE`（未配置则透传） | 新增 `FONT_CDN_BASE` 重写 |
| Web 素材库 | 字体卡片用样张图；字体按需下载（进度/超时/校验） | 去掉 FontFace 全量加载；加下载态 |
| Web 默认字体 | 无字体时用 04 吴嘉睿 | 兜底逻辑加显式默认项 |
| Web 精选方案 | 首页 4 个推荐位 + 「全部方案」弹窗（18 套） | PresetStrip 入口 + 素材库新增 preset 模式 |
| 内容工具 | 样张生成、清单校验 | 新增 `scripts/fonts/gen-previews.swift`、`scripts/fonts/verify.py` |

数据流（选字体）：素材库卡片显示 `previewUrl` 小图 → 用户点选 → `asset://font/<id>` 写入参数 → 渲染前 `ensureAssets` 查 manifest → CDN 绝对 URL 带进度下载（`FONT_CDN_BASE + /fonts/...`）→ SHA-256 校验 → 入 CacheStorage/内存 → 交给 WASM。

## 2. 核心数据结构

**manifest 字体条目（示例，新增 10 条）**
```json
{
  "id": "zhongqi-wujiarui",
  "name": "钟齐吴嘉睿手写",
  "tags": ["硬笔", "行楷", "日常", "商业授权"],
  "fileUrl": "/fonts/zhongqi-wujiarui/WuJiaRui.ttf?v=484976ba",
  "previewUrl": "/api/assets/files/fonts/zhongqi-wujiarui/preview.png",
  "license": { "name": "已获 Web 嵌入授权（商业）", "url": "", "spdx": "" },
  "sha256": "484976ba…",
  "size": 4625060,
  "family": "WuJiaRui"
}
```

**10 款字体条目与静态文件**

| ID | 名称 | 字体族 | 静态文件 |
|---|---|---|---|
| tian-yingzhang-kai | 田英章硬笔楷书 | TYZyingbikai | fonts/tian-yingzhang-kai/TYZyingbikai.ttf |
| pang-zhonghua-xingshu | 庞中华硬笔行书 | AMCSongGBK-Light | fonts/pang-zhonghua-xingshu/AMCSongGBK-Light.ttf |
| fangzheng-zhutao | 方正朱涛行书 | FZZJ-ZTGBXSJW | fonts/fangzheng-zhutao/FZZJ-ZTGBXSJW.ttf |
| zhongqi-wujiarui | 钟齐吴嘉睿手写 | WuJiaRui | fonts/zhongqi-wujiarui/WuJiaRui.ttf |
| qianrou | 芊柔体 | Ev - QianRou | fonts/qianrou/Ev-QianRou.ttf |
| yunyou | 云游体 | Ev - YunYou | fonts/yunyou/Ev-YunYou.ttf |
| huakang-yafeng | 华康雅风体 | DFYaW3-B5 | fonts/huakang-yafeng/DFYaW3-B5.ttf |
| zhulang-xiaoxue | 逐浪小雪钢笔 | Zoomlaxiaoxue-A020 | fonts/zhulang-xiaoxue/Zoomlaxiaoxue-A020.otf |
| hanyi-jiashu | 汉仪家书简 | HYJiaShuJ | fonts/hanyi-jiashu/HYJiaShuJ.ttf |
| momo-xinjian | 默陌信笺 | momo_xinjian | fonts/momo-xinjian/momo_xinjian.ttf |

**精选方案**：沿用 `PresetAsset`（id/name/url/tags/fontId/backgroundId）；方案 JSON 沿用现有 `UiParams` 结构（`fontPath: "asset://font/<id>"`）。10 套方案复用现有纸张：

| 方案 ID | 名称 | 字体 | 纸张 | 推荐 |
|---|---|---|---|---|
| tian-zuowen | 楷书 · 作文纸 | 01 | composition | 是 |
| pang-letter | 行书 · 实线信纸 | 02 | letter | 是 |
| zhutao-grid | 行书 · 方格纸 | 03 | a4-grid | |
| wujiarui-a4 | 行楷 · A4 白纸 | 04 | a4-white | 是 |
| qianrou-letter | 圆体 · 信纸 | 05 | letter | 是 |
| yunyou-vintage | 随性 · 复古信纸 | 06 | vintage-lined | |
| yafeng-cornell | 雅风 · 康奈尔笔记 | 07 | cornell | |
| xiaoxue-tianzige | 钢笔 · 田字格 | 08 | tianzige | |
| jiashu-solid | 家书 · 简约信纸 | 09 | core-solid-letter | |
| momo-a4 | 信笺 · A4 白纸 | 10 | a4-white | |

参数基线：fontSize 120–140、wordSpacing 16–24、lineSpacing 150、边距 220–260、σ 2/2/2/2/2/0.05，逐款按预览微调。

**下载状态（前端 store 新增）**
```ts
assetDownload: { uri: string; label: string; loaded: number; total: number } | null
```

## 3. 模块设计

### 3.1 样张脚本 `scripts/fonts/gen-previews.swift`

CoreText 加载 TTF/OTF，统一文案两行（「永字八法 春夏秋冬」+「Aa 123 期末复习」），560×140@2x、浅纸底、深墨字，输出 PNG 到 `builtin/fonts/<id>/preview.png`。为 14 款字体（10 新 + 4 现有）各生成一张；单张 ≤60KB。macOS 专用构建期工具，不参与线上运行。

### 3.2 内容打包 `backend/internal/handwriting/assets/builtin/`

- `manifest.json`：version 升到 2；fonts 4→14，presets 8→18；新条目 `fileUrl` 指向 `/fonts/...`，`previewUrl` 指向 `/api/assets/files/...`。
- 新增 `fonts/<id>/preview.png` ×14；现有 4 款补 `previewUrl`。
- 新增 `presets/<id>.json` ×10；4 个推荐方案带 `推荐` 标签并在 manifest 中排最前。

### 3.3 Web 静态字体 `web/public/fonts/`

10 款字体按表中路径放入（ASCII 文件名）。Vite 开发与构建自动把 `public/` 复制到产物根，线上由 CloudBase 静态托管同源下发；无需改代理或 CORS。

### 3.4 Go API `builtin_assets.go`

重写规则由「所有 `/` 开头」收紧为「所有 `/api/` 开头」：`PUBLIC_API_BASE` 配置时把 `/api/...` 重写为绝对地址；`/fonts/...` 原样保留，浏览器按页面同源解析。现有背景/预设 URL 都已是 `/api/...`，行为不变。

### 3.5 Web 素材库 `AssetGalleryModal.vue`

- 删除 `loadFontPreviews()`/FontFace 全量加载。
- 字体卡片改为 `<img :src="previewUrl">`，展示名称、许可名、大小（MB）、标签。
- 新增 `kind="preset"`：卡片用纸张缩略图 + 方案名 + 字体名 + 标签。
- 新增 `current` prop 做选中态；footer 文案改为「内置字体已获授权，选中后按需下载」。

### 3.6 下载链路 `platform/web/assets.ts`

- `fetchAssetBytes` 改为流式读取：每块回调进度；30 秒无新数据即超时 abort；错误区分网络/校验失败。
- 新增 `subscribeAssetProgress(fn)` 事件订阅，避免与 store 循环依赖；`ensureAssets` 前后上报开始/结束。
- 新增 `AssetDownloadTip.vue`（固定底部小条：字体名 + 进度/不确定态），挂载于 App.vue。

### 3.7 默认字体与文案 `store.ts` / `QuickStart.vue` / `ErrorBanner.vue`

- `ensureUsableFont` 在候选名匹配失败后、正则兜底前，优先取 `asset://font/zhongqi-wujiarui`（存在才生效）。
- QuickStart 去掉「软件不内置商业字体」提示，改为「内置字体可直接使用」。
- ErrorBanner 增加 `asset` 类错误：「重试」按钮重新触发渲染。

### 3.8 精选方案入口 `PresetStrip.vue`

保持 4 个推荐位；标题右侧加「全部 18 套 →」，打开 `AssetGalleryModal kind="preset"`，选中后 `selectPreset(asset://preset/<id>)`。

### 3.9 清单校验 `scripts/fonts/verify.py`

Python 标准库：读 manifest 与 `web/public/fonts/`，逐条比对 SHA-256 与 size，缺失/不一致打印明细并以非零码退出。作为发版前检查与验收证据。

## 4. 模块交互

1. **浏览**：打开素材库 → `loadManifest`（相对 `/api/...`）→ 仅加载 14 张 preview PNG，无字体请求。
2. **选字体**：点卡片 → `asset://font/<id>` 写入参数 → 自动渲染 → `ensureAssets` 查 manifest → 同源下载（进度）→ SHA-256 校验 → CacheStorage/内存 → WASM 渲染。
3. **套方案**：精选条/全部方案 → 读 preset JSON → `sanitizePresetAssets` 校验 `asset://` 存在 → 应用 → 同一渲染链路。
4. **默认字体**：首次进入无字体 → `ensureUsableFont` → systemFonts 命中默认 URI → 写入 `fontPath` 与 `autoFontPath`。

## 5. 文件组织

```
docs/specs/font-library/{spec,plan,task,checklist}.md
web/public/fonts/<id>/<file>                                   新增 ×10（约 100MB）
backend/internal/handwriting/assets/builtin/manifest.json      修改
backend/internal/handwriting/assets/builtin/fonts/<id>/preview.png  新增 ×14
backend/internal/handwriting/assets/builtin/presets/<id>.json       新增 ×10
backend/internal/handwriting/api/builtin_assets.go             修改（/api 前缀重写）
backend/internal/handwriting/api/builtin_assets_test.go        修改（/fonts 透传测试）
scripts/fonts/gen-previews.swift                               新增
scripts/fonts/verify.py                                        新增
web/src/platform/web/assets.ts                                 修改（进度/超时/订阅）
web/src/components/AssetGalleryModal.vue                       修改（样张/预设模式）
web/src/components/PresetStrip.vue                             修改（全部方案入口）
web/src/components/AssetDownloadTip.vue                        新增
web/src/components/QuickStart.vue / ErrorBanner.vue            修改（文案/重试）
web/src/store.ts                                               修改（默认字体）
web/src/App.vue                                                修改（挂载下载提示）
```

## 6. 技术决策

| 决策点 | 选择 | 理由 |
|---|---|---|
| 字体 URL | 同源相对路径 `/fonts/...?v=<sha8>` | 免 OSS/CORS/环境变量；换文件即绕过旧缓存 |
| 清单重写 | Go 只重写 `/api/` 前缀 | `/fonts/` 必须留给页面同源解析 |
| 预览图 | 构建期 Swift/CoreText 生成 PNG，随服务端包内嵌 | 素材库零字体下载；不依赖静态托管可用性 |
| 默认字体 | 前端常量 `asset://font/zhongqi-wujiarui`，仅当 systemFonts 含它时生效 | 不改 Rust 生成类型，桌面端不受影响 |
| 下载体验 | fetch 流式读取 + 30s 无进度超时 + 错误横幅「重试」 | 28MB 大字体必须有反馈与恢复路径 |
| OTF | 直接分发 08 逐浪小雪 .OTF | ab_glyph 经 ttf-parser 支持 CFF；加冒烟测试 |
| 全部方案 | 复用素材库弹窗新增 `kind="preset"` | 不新建复杂组件 |
| 清单校验 | Python 标准库脚本，不引依赖 | 本机无 fontTools/mc；CI 与本地都能跑 |

## 7. 风险与前置条件

| 风险 | 应对 |
|---|---|
| CloudBase 静态托管对单文件（最大 28MB）或总产物体积有限制 | **先行 POC**：用 05 芊柔体上传一次确认；若失败回退「服务端二进制内嵌」方案（改清单 URL + 移文件，前端代码不变） |
| 100MB 字体进 git 与前端产物，克隆/构建变慢 | 接受；verify.py 保证清单一致；不引 Git LFS |
| 28MB 首下慢/弱网 | 进度条、30s 无进度超时、缓存复用、重试 |
| OTF（逐浪小雪）渲染异常 | 上线前冒烟测试该字体；备选 otf2ttf 转换 |
| 清单与静态文件不一致 | 发版前跑 `verify.py`，不一致阻断 |
| 预览图超 1MB | 14 张 PNG 预计 ~400KB，脚本限制单张 ≤60KB |
| 版权文件随前端公开可下载 | 用户已确认 10 款均有 Web 嵌入授权；授权凭证内部归档 |

前置条件：仅需用户确认 CloudBase 静态托管可接受 100MB 产物与 28MB 单文件（POC 验证）；无需 OSS/CORS/环境变量。
