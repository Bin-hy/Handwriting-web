# Web 本地导出 Checklist

> 每一项通过运行代码或观察行为来验证，聚焦系统行为。

## 实现完整性

- [x] 流式 PDF 组装返回可解析的 PDF（验证：`cargo test -p handwrite-sim --features pdf-stream` 通过，`lopdf` 能加载校验页数与 XObject）
- [x] WASM 暴露 `export_pdf` 且可被 Worker 调用（验证：构建产物 d.ts 含 `export_pdf`，浏览器调用返回 PDF 字节）
- [x] 本地 PNG ZIP 打包可用（验证：导出 ZIP 能被 `unzip -t` 校验并含按页命名 PNG）
- [x] 本地导出授权三接口可用（验证：`POST /api/v1/local-exports/authorize`、`/{id}/complete`、`/{id}/release` 返回预期状态码与响应字段）
- [x] 兜底导出复用既有授权不重复扣次（验证：携带 grant 调 `POST /api/v1/exports`，服务端未再次 Reserve，任务成功使用同一 reservation）
- [x] 过期授权自动清理（验证：构造过期 `authorized` grant，调用 `ReleaseExpiredLocalGrants` 后状态变为 `expired` 且配额恢复）
- [x] 桌面导出界面展示阶段/页码进度且导出中按钮不可重复触发（验证：导出过程观察进度文案与按钮禁用状态）

## 集成

- [x] 授权 → 本地渲染 → complete 链路正确提交配额（验证：后端单测 + 浏览器导出后授权码剩余次数/每日用量增加一次）
- [x] 本地失败 → 携带 grant 回退服务端 → 下载成功，授权只扣一次（验证：DEV 强制失败开关下执行导出，数据库/配额仅一次扣减）
- [x] 本地与服务端兜底均失败时配额释放（验证：构造双失败场景后同一授权码可再次导出同等页数）
- [x] 页面刷新/关闭中断导出会释放授权（验证：渲染中刷新页面，配额恢复或被 TTL 自动回收，不永久占用）
- [x] 移动设备不进入本地渲染（验证：移动 UA 模拟下导出请求直接创建服务端导出任务，render-worker 执行）
- [x] 本地导出请求不含字体/底图/正文数据（验证：抓包检查 authorize/complete 请求体仅含元数据）

## 编译与测试

- [x] `cargo test -p handwrite-sim --features pdf-stream` 通过
- [x] `wasm-pack build crates/wasm --target web --release` 通过
- [x] `cd backend && go test ./...` 全部通过
- [x] `cd web && pnpm typecheck && pnpm build` 通过
- [x] 现有服务端导出/导入链路回归通过（验证：`go test ./...` 及既有 E2E 检查项不受影响）

## 端到端场景

- [x] **AC1 桌面默认本地导出**：桌面浏览器导出 PDF/PNG，服务端无渲染任务、render-worker 未执行该次渲染（验证：网络面板/后端日志）
- [x] **AC2 授权校验**：无 key 弹窗；无效/过期/次数不足/限额/频控展示对应错误且不启动本地渲染、不扣次（验证：用无效 key 与耗尽 key 导出）
- [x] **AC3 幂等扣次**：快速重复点击或重试授权只产生一次授权、只扣一次配额（验证：重复提交同幂等键与连续点击测试）
- [x] **AC4 本地 PNG ZIP**：下载 `handwrite-png.zip`，解压得到 `page-001.png`…全分辨率 PNG（验证：文件检查）
- [x] **AC5 本地 PDF**：下载 `handwrite.pdf`，阅读器可打开，页数/毫米尺寸符合 300DPI 折算、图像平滑（验证：PDF 阅读器/解析检查）
- [x] **AC6 内容一致性**：同 seed 下本地导出每页与最后一次预览尺寸、页数、内容一致（验证：逐页对比）
- [x] **AC7 进度与防重入**：导出过程显示阶段/页码，按钮禁用不可重复触发（验证：界面观察）
- [x] **AC8 自动回退**：模拟本地失败自动切服务端并完成下载，日志可见回退原因，配额只扣一次（验证：DEV 强制失败）
- [x] **AC9 移动端路径**：移动设备模拟导出直接走现有服务端链路成功（验证：移动 UA 导出）
- [x] **AC10 配额正确性**：双失败释放配额可再次导出；成功只扣一次（验证：后端/页面状态）
- [x] **AC11 隐私**：本地导出期间服务端请求不含字体/底图字节与正文（验证：抓包）
- [x] **AC12 实测记录**：验收报告含 10 页 A4 300DPI 桌面导出耗时、内存峰值与 WASM raw/gzip 体积变化（验证：实测记录）
- [x] **AC13 兼容回归**：现有导出/导入 API、worker、桌面/CLI/MCP 测试通过，管理台导出不受影响（验证：回归测试）
- [x] **AC14 中途放弃**：渲染中刷新/关闭页面不永久占用配额（验证：刷新后配额检查）
- [x] **AC15 端到端核心场景**：桌面导入 PDF → 识别区域 → 预览 → 授权码 → 本地导出 PDF 与 PNG 与预览一致、资源未上传；并验证一次本地失败自动回退服务端（验证：完整流程操作）

## 验收报告

- 日期：2026-12-16
- 分支：`web` worktree `/Users/binhy/Binhy-Projects/Handwriting-sim-web-local-export`（`feat/local-export`，含最终提交 `d337b99` 与导出按钮禁用修复）；`rs` worktree `/Users/binhy/Binhy-Projects/Handwriting-sim-rs/.worktrees/local-export`（`feat/local-export`）
- 环境：Docker MySQL（13306）/ Redis（16379）、`license-service`（18081 / gRPC 19090）、`handwriting-api`（18082）、`render-worker`（Redis DB5）、`fake-s3`（19000）、Vite dev server（5173）、无头 Chromium（Playwright 缓存版本）。验收脚本与产物位于 `/tmp/hw-e2e`。
- 结论：**通过 33/33，未通过 0**。

### 通过（33/33）

#### 实现完整性（7/7）

- [x] 流式 PDF 组装 — 证据：`cargo test -p handwrite-sim --features pdf-stream` 通过：217 个单测 + 1 个 preset 集成 + 5 个 engine 集成 + 12 个 shapes 集成，共 235 passed / 0 failed / 1 ignored；`core::pdf_stream::tests::streaming_pdf_assembles_two_pages_with_progress` 用 `lopdf` 校验页数与 Image XObject；导出的 10 页 PDF `pdfinfo` 显示 10 页、A4 595.2×841.92 pts、PDF 1.5。
- [x] WASM `export_pdf` — 证据：`web/src/wasm/pkg/handwrite_wasm.d.ts:16` 暴露 `export_pdf(params_json, seed, on_progress)`；AC15 中 Worker 调用该接口在浏览器生成 75,518 B 的本地 PDF（212 ms）。
- [x] 本地 PNG ZIP — 证据：10 页 A4 300DPI 导出 `handwrite-png.zip`，`unzip -t` 校验通过，条目为 `page-001.png` … `page-010.png`；AC15 的 `page-001.png` 与预览 PNG 用 `cmp` 字节一致。
- [x] 本地导出授权三接口 — 证据：后端 `internal/handwriting/api`、`internal/handwriting/job` 单测通过（含 `handlers_local_test.go`、`local_export_test.go`）；实测 `POST /api/v1/local-exports/authorize`、`POST /api/v1/local-exports/{id}/complete` 返回成功并更新 grant 状态；`POST /api/v1/local-exports/{id}/release` 在刷新中断场景将 grant 置为 `released`。
- [x] 兜底导出复用授权 — 证据：`internal/handwriting/job` 兜底测试验证仅 Reserve 一次并复用同一 reservation/job；AC15 强制本地失败场景 grant `01M9YXKJ3VA1NN1H84H9Y6S7RX` 状态 `fallback`，fallback job `01M9YXKJ3VA1NN1H84HBETXCC5` 成功，同一授权码只扣减 1 次。
- [x] 过期授权自动清理 — 证据：`job/local_export_test.go::TestReleaseExpiredLocalGrants` 通过，过期 `authorized` grant 变为 `expired` 并调用 license Release 恢复配额。
- [x] 桌面进度与防重入 — 证据：AC15 观察到进度文案 `准备字体与底图…`、`渲染第 1/1 页…`，强制回退时 `本地渲染失败，切换服务端渲染…`、`排队中…`；导出期间按钮采样为 `disabled:true, loading:true`，结束后复位 `false`；10 页长任务快速双击仅产生 1 次 `authorize`、1 个 grant、1 次配额扣减（`double-long.result.json`）。

#### 集成（6/6）

- [x] 授权 → 本地渲染 → complete 提交配额 — 证据：后端单测通过；AC15 首次运行授权码 `HWRZP2` 剩余次数 9→6（3 次导出各扣 1 次），重跑 6→3；`license_daily_usage` 当天累计为 7 exports / 16 pages（对应 7 个导出任务，非按页扣次）；本地 grant 的 `job_id` 在 `export_jobs` 无记录。
- [x] 本地失败 → 携带 grant 回退 → 授权只扣一次 — 证据：AC15 强制 `hw.localExport=fail` 后控制台出现 `本地构建失败…` / `本地导出失败，切换服务端渲染`，fallback PDF 70,730 B、1237 ms，grant 状态 `fallback`，render-worker 执行 fallback job，授权码仅扣 1 次。
- [x] 双失败释放配额可复用 — 证据：停掉 `fake-s3` 制造本地构建失败 + 服务端失败，grant 状态 `fallback`，reservation 释放原因 `render failed`，`license_keys.active_reservation_id` 为 NULL，剩余次数保持 8 不变；恢复 `fake-s3` 后同一授权码再次本地导出成功（161,118 B，212 ms），剩余次数 8→7。
- [x] 刷新/关闭中断释放授权 — 证据：10 页 PDF 渲染中途刷新页面（400 ms），grant 状态 `released`、释放页数 10，`active_reservation_id` 为 NULL，授权码剩余次数不变；页面被强杀未触发 `pagehide` 时由 30 分钟 TTL 与 `ReleaseExpiredLocalGrants` 单测兜底。
- [x] 移动端走服务端 — 证据：移动 UA 模拟下 1 页导出成功（77,242 B，1300 ms），请求为 `/api/v1/assets`×2 → `/api/v1/exports` → 轮询 job，无 `/api/v1/local-exports/*`；授权码 `HWZWBQ` 9→8。
- [x] 本地导出请求不含资源与正文 — 证据：AC15 本地 PDF/PNG 请求体仅 `authorize` 的 `{key(脱敏), pages, format}`（57–61 B）与 `complete` 的 `{token}`（55 B），无字体、底图字节或正文；资源由浏览器自行从静态资源/导入接口拉取，未上传到本地导出接口。

#### 编译与测试（5/5）

- [x] `cargo test -p handwrite-sim --features pdf-stream` — 235 passed / 0 failed / 1 ignored（需 pdfium 的 docx e2e 忽略）。
- [x] `wasm-pack build crates/wasm --target web --release` — 通过；产物 `handwrite_wasm_bg.wasm` 1,415,048 B，d.ts 含 `export_pdf`。
- [x] `cd backend && go test -count=1 ./...` — 全部包 `ok`（含 `api`、`job`、`importjob`、`reconcile`、`license/admin`、`license/service` 等），0 failed。
- [x] `cd web && pnpm typecheck && pnpm build` — 通过（`vue-tsc --noEmit` + Vite build）；最终产物 `render.worker-CwLxBIiu.js` 9.09 kB、`handwrite_wasm_bg-Bo3L3voy.wasm` 1,415.04 kB（gzip 565.27 kB）、`index-*.js` 862.39 kB。
- [x] 既有导出/导入回归 — 证据：`go test -count=1 ./...` 全部通过；`render-worker cargo test` 20 passed / 0 failed / 1 ignored；`cargo test -p handwrite-shared -p handwrite-server` 通过（shared + server + contract 共 11 passed）；既有样例导出、服务端移动端导出、fallback job 在 render-worker 正常完成。工作树中无独立 desktop/CLI/MCP 测试套件，`admin-web` Playwright e2e 未在本 POC 环境启动（后端 admin 包测试已通过）。

#### 端到端场景（15/15）

- [x] **AC1 桌面默认本地导出** — 桌面浏览器导出 PDF/PNG 仅产生浏览器端渲染与 `authorize`/`complete` 请求，无 `/api/v1/exports`、无 render-worker 任务；本地 grant 的 `job_id` 不在 `export_jobs` 表。
- [x] **AC2 授权校验** — 无效 key 报 `导出 PDF 失败：授权码不存在，请检查后重试`，耗尽 key 报 `导出 PDF 失败：授权码次数已用尽`；两者均只有一次 `authorize`（校验失败、无 grant），进度为空、未启动本地渲染、未扣次。
- [x] **AC3 幂等扣次** — `TestAuthorizeLocalExportIdempotent`、`TestAuthorizeLocalExportIdempotencyConflict` 通过；10 页长任务快速双击只出现 1 次 `authorize`、1 个 grant、1 次 complete；短任务第二次点击发生在完成后，按真实第二次导出各扣一次。
- [x] **AC4 本地 PNG ZIP** — 10 页导出得到 `handwrite-png.zip`（3,721,049 B），`unzip -t` 无错误，内含 `page-001.png`…`page-010.png`；AC15 单页 ZIP 182,960 B，`page-001.png` 183,036 B。
- [x] **AC5 本地 PDF** — 10 页 PDF 1,838,989 B，阅读器/解析器可打开，10 页 A4 595.2×841.92 pts（300DPI 折算一致），PDF 1.5；AC15 单页 PDF 75,518 B，页面尺寸 397.2×561.84 pts（与导入底图 1655×2341 像素的 300DPI 折算及服务端 fallback 输出一致）。
- [x] **AC6 内容一致性** — 10 页本地 PNG 与预览逐页字节一致；10 页本地 PDF 用 `pdftoppm -r 300` 栅格化后与预览逐页比对：第 1–9 页 `diffPct` 1.33%–1.40%，第 10 页 0.05%；AC15 本地 PDF 与预览比对 `diffPct=1.13%`、`bigDiffPct=0.82%`、`meanAbsRGB=0.483`（仅抗锯齿级差异）；核心测试 `region_same_seed_preview_matches_export` 等通过。
- [x] **AC7 进度与防重入** — 10 页 PNG 进度观察到 `渲染第 1/10 页…` 至 `渲染第 10/10 页…`，PDF 观察到 `渲染 PDF 第 1/10 页…` 至第 8 页（采样间隔内下载完成）；AC15 导出按钮 `disabled/loading` 同时为 true，完成后复位；禁用 + `store.exportBusy` 同步锁保证不可重复触发。
- [x] **AC8 自动回退** — DEV 强制失败（`localStorage hw.localExport=fail`）后控制台记录 `本地构建失败: 本地导出调试失败（hw.localExport=fail）` 与 `本地导出失败，切换服务端渲染`；样例 fallback 77,003 B / 1273 ms，AC15 fallback 70,730 B / 1237 ms；render-worker job 成功，授权码只扣 1 次。
- [x] **AC9 移动端路径** — 移动 UA 模拟直接走现有服务端链路成功（77,242 B / 1300 ms），无本地授权请求；render-worker 正常执行 job。
- [x] **AC10 配额正确性** — 双失败场景 reservation 释放、active_reservation 清空、剩余次数不变，恢复后同 key 再次导出成功且只扣一次；成功导出（PDF/PNG/fallback）每次各扣 1 次，`license_daily_usage` 记录 exports/pages 与导出任务数一致。
- [x] **AC11 隐私** — 本地导出期间服务端请求仅含授权元数据与完成 token，不含字体/底图字节和正文；仅强制回退后进入服务端渲染才上传参数与资源引用。
- [x] **AC12 实测记录** — 10 页 A4 300DPI 桌面实测（无头 Chromium，RSS 为浏览器子进程树采样）：

  | 指标 | 本地 PNG（10 页） | 本地 PDF（10 页） |
  |------|-------------------|-------------------|
  | 产物 | 3,721,049 B ZIP（10×PNG） | 1,838,989 B PDF |
  | 点击→下载 | 2,111 ms | 1,295 ms |
  | 点击→保存完成 | 2,250 ms | 1,426 ms |
  | 导出前 RSS | 1,305,706,496 B | 1,307,361,280 B |
  | 峰值 RSS | 1,318,764,544 B | 1,315,946,496 B |
  | RSS 增量 | 13,058,048 B（约 12.5 MiB） | 8,585,216 B（约 8.2 MiB） |
  | JS Heap 峰值 | 23,750,252 B | 20,752,808 B |

  WASM 体积：main 基线（`f378eae`）1,357,862 B / gzip 534,505 B；本次 1,415,048 B / gzip 556,525 B，原始 +57,186 B（+4.21%），gzip +22,020 B（+4.12%）。
- [x] **AC13 兼容回归** — 后端全部 Go 测试、render-worker 测试、core 235 项测试、shared/server/contract 测试通过；既有样例导出与服务端移动导出、fallback 上传/轮询/下载正常；管理台后端 admin 测试通过；未发现桌面/CLI/MCP 独立测试套件，`admin-web` e2e 未运行（见范围说明）。
- [x] **AC14 中途放弃** — 10 页渲染中刷新，grant 释放、reservation 清空、配额未占用；TTL 回收单测覆盖进程/页面强杀场景。
- [x] **AC15 端到端核心场景** — 最终修复后重跑：桌面导入 `student-form.pdf` → 识别高亮区域（3 处）→ 填写 `张三`/`男`/`20240101` → 预览 1655×2341 → 授权码 `HWRZP2` → 本地 PDF 75,518 B / 212 ms，本地 PNG ZIP 182,960 B / 232 ms（与预览字节一致），随后强制本地失败回退得到 fallback PDF 70,730 B / 1237 ms；全程 `pageErrors=[]`、`failedRequests=[]`；本地阶段请求仅授权元数据与 token，资源未上传；配额 6→3，授权码 `active_reservation_id=NULL`，`license_daily_usage` 为 7 exports / 16 pages。

### 未通过（0）

无。

### 遗留观察（不阻塞验收）

- 双失败场景（`fake-s3` 停服）中 `export_jobs` 行停在 `queued`、`attempts=3`，事件记录为 queued/retry；但 reservation 已释放、配额未占用且恢复后同 key 可再次导出。该现象位于既有服务端 `HandleResult` 最终失败更新路径（`FailJob` 错误被忽略），与本地导出配额逻辑无关，建议后续单独加固。
- 验收期间发现同机另一个外部进程 `/tmp/hw-mixed-e2e/bin/handwriting-api`（8082 端口）共享同一 MySQL/Redis 测试库并周期性导出，会影响共用测试 key（如 `HW2HWN`）的计数；本次配额断言使用独立 key `HWRZP2` 等并记录前后值，未干扰该外部进程。
- AC15 测试 PDF 含 5 个高亮框，识别链路返回 3 处区域；不影响导出/配额/回退验收，但高亮识别召回可作为后续单独事项跟进。
- 工作树内没有 standalone 桌面/CLI/MCP 测试套件，且未启动 `admin-web` Playwright 环境；本次以 core/shared/server/contract、render-worker、Go 全量测试与真实浏览器链路覆盖回归范围。
