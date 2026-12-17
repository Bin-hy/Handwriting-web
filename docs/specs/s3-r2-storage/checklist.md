# COS → S3/R2 对象存储兼容 Checklist

> 每一项通过运行代码或观察行为来验证，聚焦系统行为。

## 实现完整性

- [ ] 仅配置 `FONT_S3_*` 与 `S3_*`、不提供 `COS_*` 时，所有服务可构建并启动；缺少任一必填存储变量时启动失败且错误文本包含变量名（验证：运行 `go run ./cmd/license-service`、`go run ./cmd/handwriting-api`、`go run ./cmd/font-seed` 对应单元测试/本地启动观察错误）。
- [ ] 构建产物不再依赖腾讯云 COS SDK（验证：`grep -n "tencentyun" backend/go.mod backend/go.sum` 无输出，且 `go build ./...` 通过）。
- [ ] 后端 Go 代码不再读取或定义 `COS_*` 环境变量（验证：`grep -rn "COS_\|COSRegion\|COSBucket\|COSSecret" backend --include="*.go"` 无输出）。
- [ ] 字体预签名 PUT 指向配置的 endpoint，使用 AWS Signature V4，签名头包含 `content-type`，有效期不超过 15 分钟（验证：`go test ./internal/license/fontcat/... ./internal/platform/s3/...` 中断言 URL scheme/host/path、`X-Amz-Algorithm=AWS4-HMAC-SHA256`、`X-Amz-SignedHeaders` 含 `content-type`、`X-Amz-Expires=900`；另外设置 `FONT_S3_PRESIGN_TTL_SECONDS=901` 或 `0` 时启动配置校验报错）。
- [ ] 配置项默认值与解析正确：`FONT_S3_REGION`/`S3_REGION` 默认 `us-east-1`；`FONT_S3_USE_SSL` 默认 `true`；`S3_USE_SSL` 默认 `false`；`*_FORCE_PATH_STYLE` 默认 `false`；`FONT_S3_PRESIGN_TTL_SECONDS` 默认 `900`；显式覆盖 `region=auto` 与 path-style 生效（验证：`go test ./internal/platform/config/...`）。
- [ ] 字体对象存储操作在 S3 兼容服务上行为正确：写入、HEAD 读取大小、流式 SHA-256/大小校验、同桶复制、删除、对象缺失映射（验证：`go test ./internal/license/fontcat/...` 中假 S3 集成用例；错误大小返回 `ErrObjectSize`、错误摘要返回 `ErrObjectSHA256`、缺失返回 `ErrObjectNotFound`）。
- [ ] 字体删除与清理语义保持：删除缺失对象幂等成功；草稿删除清理字体与预览对象；复制缺失源映射为对象不存在（验证：假 S3 集成用例与现有字体 service 测试通过）。
- [ ] 字体写入对象保留缓存头 `public, max-age=31536000, immutable`（验证：假 S3 测试或对象元数据观察；`Put` 写入后对象响应头/元数据包含该 `Cache-Control`）。
- [ ] `font-seed --dry-run` 不访问数据库与存储，且不要求存储配置；正常执行时对托管字体执行 HEAD 大小校验并上传内置预览；对象缺失或大小不符时报错退出；`--skip-object-check` 跳过对象检查（验证：本地/测试用假 S3 与 `go run ./cmd/font-seed --dry-run` 观察）。
- [ ] 私有资产客户端支持新选项并保持原有操作：启动连通性检查、预签名 PUT/GET、对象写入、删除与缺失映射（验证：`go test ./internal/platform/s3/...` 中假 S3 集成用例通过）。
- [ ] `platform/s3` 预签名与路径风格：`ForcePathStyle=true` 生成 `/<bucket>/<key>` 路径；`Region=auto` 出现在签名凭证中（验证：`go test ./internal/platform/s3/...` URL 断言）。
- [ ] 私有资产各业务接口（资产、导入、导出、回收）签名未变且现有单元测试通过（验证：`go test ./internal/handwriting/...`）。

## 集成

- [ ] `license-service` 字体上传请求返回的 `upload_url` 主机指向配置的 S3 endpoint，浏览器直传后服务端完成校验并登记（验证：以本地假 S3 为后端启动 `license-service`，走「申请上传 → PUT → 完成上传」API，观察对象出现在目标桶 `pending/` 前缀）。
- [ ] 字体发布把对象复制到 `fonts/<id>/`，管理端预览通过短时效预签名 GET 可访问；草稿删除后对象消失；下线和被引用拒绝逻辑不变（验证：同上 API 流程或现有 service 测试 + 观察桶内对象）。
- [ ] `handwriting-api` 使用新 `S3_*` 选项启动并通过桶连通性检查，`/readyz` 包含存储检查（验证：本地启动观察日志与 `/readyz` 返回 200；指向不存在桶时启动失败/readyz 异常）。
- [ ] 公共字体清单仍为 v2 结构：内置字体 URL 不变，托管字体 URL 继续按 `FONT_CDN_BASE` 重写并带 `?v=<sha8>`（验证：运行现有清单相关测试；或启动服务 `curl -s http://127.0.0.1:8082/api/assets/manifest` 对比字段）。
- [ ] 数据库对象 key 语义不变：`pending/<font-id>/...`、`fonts/<font-id>/...`、私有资产 `assets/`、`imports/`、`pdf/` 等前缀未被改动，按原 key 迁移到新桶即可直接访问（验证：检查新 flow 写入/读取的 key 与迁移后对象 key 一致；现有 store/service 测试通过）。
- [ ] 环境变量示例与文档一致：`deploy/env.example` 中 `FONT_S3_*`、`S3_*` 与代码读取的变量名完全一致，包含 R2 endpoint、`region=auto`、CORS 说明与双桶分离（验证：逐项比对 `env.example` 与 `config` 解析变量名 + `grep` 检查无 `COS_*` 配置残留）。
- [ ] 文档更新覆盖 R2 配置、桶 CORS（Origin/Methods/Headers/Expose `ETag`）、令牌最小权限、手动迁移对象保留 key、切换与回滚顺序（验证：审阅 `deploy/font-admin.md`、`deploy/font-cdn.md`、`docs/runbook.md` 对应章节）。

## 编译与测试

- [ ] 项目编译无错误（验证：`cd backend && go build ./...`）。
- [ ] 静态检查通过（验证：`cd backend && go vet ./...`）。
- [ ] 全部单元测试通过（验证：`cd backend && go test ./...`）。
- [ ] 测试不依赖真实 R2 凭据，使用本地假 S3 服务完成签名/操作验证（验证：断网环境下运行 `go test ./internal/platform/s3/... ./internal/license/fontcat/...` 通过）。
- [ ] 依赖清理完成（验证：`cd backend && go mod tidy` 后 `git diff go.mod go.sum` 仅移除 COS 及其专用间接依赖，无新增第三方依赖）。

## 端到端场景

- [ ] 场景 1（字体管理全流程）：以 S3 兼容存储启动 `license-service` 与 `handwriting-api` → 管理端创建字体草稿 → 申请预签名 → 使用返回 URL 以匹配的 `Content-Type` 直传 → 完成上传校验 → 上传预览 → 发布 → 60 秒内公共清单出现该字体且 URL 指向 `FONT_CDN_BASE` 并带 `?v=` → 管理端预览预签名 GET 可打开图片 → 下线后清单移除但桶内对象保留 → 再次发布复用对象 → 删除草稿后桶内对应字体与预览对象被清理。
- [ ] 场景 2（私有资产全流程）：以 S3 兼容存储启动 `handwriting-api` → 发起导出/导入请求获得预签名上传 URL，URL 主机指向配置 endpoint → 客户端 PUT 上传成功 → 预签名 GET 下载内容一致 → 完成/回收流程调用删除后对象消失。
- [ ] 场景 3（配置失败与边界）：仅设置旧 `COS_*` 不设置 `FONT_S3_*` 时 `license-service` 启动失败且指出缺失变量；`S3_ENDPOINT` 缺失时 `handwriting-api` 启动失败并指出变量；设置非法 `FONT_S3_PRESIGN_TTL_SECONDS` 被拒绝；对不存在的对象执行 HEAD/复制返回可辨识的「对象不存在」错误。
- [ ] 场景 4（真实 R2 部署验收，人工）：在 Cloudflare R2 创建字体私有桶与私有资产桶及对应令牌，配置字体桶 CORS（管理端 Origin、`PUT/GET/HEAD`、`Content-Type`、暴露 `ETag`），按文档迁移存量对象后配置 `FONT_S3_*`/`S3_*` 启动服务 → 浏览器管理端直传字体与预览成功、无 CORS 错误 → 私有资产上传下载成功 → 公共清单字体 URL 按 `FONT_CDN_BASE` 可访问；若故意不配置 CORS，浏览器上传可观察到跨域失败。
- [ ] 场景 5（范围边界回归）：`render-worker` 源码无变更（`import-rasterizer` 后续已随服务端导入链路删除）；未引入迁移命令或 COS 兼容开关；数据库 schema 未改（验证：检查变更文件清单与 diff）。

## 安全与资源限制

- [ ] 上传超限与非法类型被拒：字体 >50MB、非 `.ttf/.otf`、预览非 `.png`、大小或 SHA-256 不符时不登记为可发布文件（验证：现有 service 测试 + 假 S3 校验用例）。
- [ ] 字体预签名地址有效期 ≤15 分钟且只用于单对象写入；存储密钥不出现在 API 响应、日志或前端配置中（验证：检查预签名 URL TTL 断言、响应 JSON 与日志输出无密钥字段）。
- [ ] 存储桶保持私有假设：两个桶分离，文档明确字体桶与私有桶独立、令牌按桶最小权限（验证：审阅 `env.example` 与部署文档）。
