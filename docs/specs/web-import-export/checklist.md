# Web 文档导入与导出 Checklist

> 每项通过运行代码或观察行为验证，聚焦系统行为。前置条件：本地 compose（MySQL/Redis/MinIO + api + worker + rasterizer）、mock license 服务、测试 key（含 200 页配额）、fixtures（高亮/表格/标签 PDF、含 OMML 的 DOCX、损坏文件、>100 页 PDF、>30MB 文件）。线上项在 `hw-app.gataccay.com` 执行。

## 导入（AC1–AC7）

- [ ] **AC1 页序与页数**：导入 12 页 fixture PDF，预览恰好 12 页且顺序与原文档一致；随机抽查 3 页页图长边接近 2339px（200DPI A4，±5%）。（验证：数页数、看第 1/6/12 页内容、读取页图尺寸）
- [ ] **AC2 区域识别一致**：同一 fixture 分别经桌面 CLI 与 Web「智能识别」导入，区域数量相同、每个区域坐标差 ≤1px；「保留原版」模式下高亮仍可见且返回区域为空。（验证：导出两边区域 JSON 对比，切模式重导一次）
- [ ] **AC3 错误与进度**：导入 20 页 DOCX 时状态区依次出现「转换中 → 栅格化 → 识别区域」；损坏 PDF、31MB 文件、101 页 PDF、队列打满（压测）分别显示可读错误；四次失败后原编辑器内容不变。（验证：逐场景操作，检查提示文案与内容）
- [ ] **AC4 替换语义**：已有底图+区域+图形时导入新文件，先弹确认；确认后旧区域/图形清空、新页与区域生效；取消则页数、区域、图形均不变。（验证：前后截图/状态对比）
- [ ] **AC5 公式提示**：导入含 OMML 的 DOCX，状态区显示公式数量且与桌面端导入同一文件的提示数量一致；底图公式为印刷体。（验证：观察提示数字与页图）
- [ ] **AC6 临时数据清理**：任务成功或失败后，`imports/<product>/<job>/input.*` 在 S3/MinIO 立即不存在；将 `IMPORT_PAGE_TTL_HOURS=0` 后触发 reconcile，页图 GET 签名 URL 返回 404。（验证：`mc ls`/MinIO 控制台 + 旧签名 URL 请求）
- [ ] **AC7 刷新行为**：导入成功后刷新浏览器，编辑器为空、无历史导入记录，需重新导入。（验证：刷新后观察页面）

## 导出（AC8–AC14）

- [ ] **AC8 密钥校验**：未配置 key 点导出弹出输入框；填写无效/过期/零配额 key，分别显示对应中文错误；查 `export_jobs` 无新行、license 服务无扣减。（验证：UI 提示 + 数据库/配额查询）
- [ ] **AC9 PDF 一致性**：同参数同 seed 导出 PDF，用 pdfium 按预览 DPI 栅格化后与最后一次预览 PNG 逐页 diff，无缺页、缺字、底图错位或笔画位置差异（仅允许抗锯齿噪声）。（验证：像素 diff 脚本，记录差异页）
- [ ] **AC10 PNG 一致性**：PNG ZIP 解压页数与预览一致，文件为全分辨率；ZIP 内每页与 PDF 对应页视觉一致（结构相同、无缩放）。（验证：解压计数、并排对比）
- [ ] **AC11 资源覆盖**：使用本地选择的字体 + 3 页底图 + 导入生成页图 + 多角色字体导出，任务成功；worker 日志无 `ASSETS_NOT_FOUND`，渲染结果字体/底图正确。（验证：UI 导出 + worker 日志 + 成品目检）
- [ ] **AC12 幂等与扣减**：快速双击导出，`export_jobs` 仅 1 行、配额只扣 1 次；人为让任务失败（停 worker 超时）后配额释放，可再次导出同等页数。（验证：DB 行数、配额前后值、重试成功）
- [ ] **AC13 配额与上限**：预览 101 页时提交前即提示超限、不发请求；配额不足时服务端拒绝且显示「配额不足」类文案。（验证：构造参数 + 网络面板无 202）
- [ ] **AC14 断线恢复**：导出进入「渲染中」后刷新页面，重开后自动恢复该任务轮询并在成功后触发下载；超过有效期后恢复提示已过期且不重复扣次。（验证：刷新观察 + localStorage `hw.pendingExport`）

## 安全与运维（N1–N8）

- [ ] **N1 确定性**：同参数、同 seed、同资源连续导出两次 PDF，逐页像素 diff 为 0；同 seed 下 PNG ZIP 对应页与 PDF 栅格化结果一致。（验证：两次产物 diff + 跨格式对比）
- [ ] **N2 性能**：20 页 PDF 导入 ≤60s、20 页 DOCX 导入 ≤120s、20 页导出 ≤60s；轮询间隔约 1s。（验证：记录端到端耗时，写入 runbook）
- [ ] **N3 容量**：31MB 上传被拒（413/可读错误）；101 页任务被拒；队列积压超阈值时新任务返回「服务繁忙」而非无限排队。（验证：逐项构造）
- [ ] **N4 隔离**：rasterizer 容器内 `id` 非 root，`curl`/`getent` 无法出网，恶意 docx（宏/外链）不产生网络请求；文件名 `../evil.pdf` 上传后对象键只含 job id；转换超时在 120s 内收敛为 `CONVERT_TIMEOUT`。（验证：`docker exec` + 构造上传）
- [ ] **N5 隐私**：完成/失败后输入对象被删；日志中 grep 测试 key 明文与文档正文均为 0 命中，仅有 job id/错误码/耗时。（验证：对象列表 + 日志检索）
- [ ] **N6 服务端强制**：绕过前端直接 `POST /api/v1/exports` 无 key/伪造 key 均 4xx；直接高频 `POST /api/v1/imports` 触发 429。（验证：curl 直打接口）
- [ ] **N7 故障恢复**：任务 running 时 kill worker，reconcile 重排后任务完成；结果重复投递不重复 Commit 配额；不存在永久「渲染中」。（验证：杀进程 + 查状态/配额）
- [ ] **N8 可观测性**：按 job id 可在日志串起 queued→converting/rasterizing→succeeded 及阶段耗时；healthz 正常。（验证：日志检索 + `GET /healthz`）
- [ ] **N9 兼容性**：不带新字段的旧导出请求仍返回 PDF；迁移前创建的导出任务查询正常（format=pdf）；管理台导出 smoke 通过。（验证：旧请求 curl + 存量行查询 + 管理台操作）
- [ ] **N10 部署**：rasterizer 镜像含 LibreOffice 与 Noto CJK（转换中文 DOCX 无豆腐块）；Web 构建为静态文件；CORS 白名单含 `https://hw-app.gataccay.com`。（验证：中文 fixture 页图 + 构建产物 + 预检）
- [ ] **N11 同源算法**：Web 导入区域输出与桌面同一 fixture 一致（同 AC2），Go/前端无第二套区域识别实现。（验证：AC2 结果 + 代码检索无重复实现）

## 编译与测试

- [x] **Go**：`cd backend && go build ./... && go vet ./... && go test ./...` 全部通过。（2026-12-14：全包 ok，含新增 `importjob`、api imports 测试）
- [x] **Go 格式**：`gofmt -l .` 输出为空（忽略 vendor）。（2026-12-14：无输出）
- [x] **Rust worker**：`cd render-worker && cargo fmt --check && cargo test && cargo build --release --bins` 通过。（2026-12-14：20 通过，1 ignored 为需 pdfium 的 self-check；release 二进制已产出）
- [x] **Web**：`cd web && npm run build` 通过（含 vue-tsc），产物可静态托管。（2026-12-14：dist 生成成功）
- [ ] **容器**：`docker build -f deploy/import-rasterizer.Dockerfile .` 成功；`docker run --rm --network none <img> --self-check` 输出 OK。（阻塞：本机 Docker daemon 不可用，未执行）
- [x] **部署配置**：`docker compose -f deploy/docker-compose.prod.yml config` 解析成功；workflow YAML 通过 actionlint 或解析；`CORE_REF` 行无变化。（2026-12-14：compose config 通过、YAML 解析通过、`CORE_REF` 未改动）

## 端到端场景

- [ ] **场景 1（AC15）**：hw-app 导入含高亮 PDF → 智能识别 → 逐页预览 → 输入有效 key → 导出 PDF → 再导出 PNG ZIP。预期：区域/底图/手写文字与预览一致，两份产物页数相同，任务均显示完成并自动下载。
- [ ] **场景 2（AC16）**：上传中文 DOCX（含表格与 OMML）→ 观察三阶段 → 预览翻页 → 导出 PDF。预期：中文无乱码/豆腐块，公式印刷体且提示数量，导出成功。
- [ ] **场景 3（异常路径）**：未配 key 导出 → 取消弹窗；再导出输入错误 key；导入 31MB 文件；导出中刷新页面并恢复。预期：每步给可读提示、不扣配额、不破坏现有内容，刷新后任务可恢复下载。
- [ ] **场景 4（线上 AC18）**：从 `https://hw-app.gataccay.com` 发起导入与导出。预期：CORS 预检 204/200，真实任务完成，原 T5/T6 报错不再出现。
- [ ] **场景 5（回归 AC17）**：桌面端导入/导出、CLI、MCP 测试全绿；管理台解密导出流程可用。预期：与改动前行为一致。

## 验收记录

| 类别 | 通过/总数 | 证据 |
|------|-----------|------|
| 导入 | /7 | |
| 导出 | /7 | |
| 安全与运维 | /11 | |
| 编译与测试 | 5/6 | 2026-12-14 本地执行；容器项因 Docker daemon 不可用未跑 |
| 端到端 | /5 | |

验证状态（2026-12-14）：可本地执行的编译/测试项已通过。AC1–AC18、N1–N11 与端到端场景依赖 Docker Compose 环境（MySQL/Redis/MinIO + api/worker/rasterizer + mock license），本机 Docker daemon 不可用，尚未执行；线上场景需先发布新镜像与 Web 构建。

未通过项需记录：预期行为、实际行为、修复方案与复测结果。
