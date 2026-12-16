# COS → S3/R2 对象存储兼容 Tasks

## 文件清单

| 操作 | 文件 | 职责 |
|------|------|------|
| 修改 | `backend/internal/platform/s3/client.go` | `Options`、新增 Head/Get/Copy/PresignPutWithContentType/PutWithCacheControl、404 映射 |
| 修改 | `backend/internal/platform/s3/client_test.go` | 参数校验、SigV4 预签名、fake S3 操作测试 |
| 修改 | `backend/internal/platform/config/config.go` | `S3Config`、`FONT_S3_*`/`S3_*` 解析、`LoadFontStorage`、删除 COS 字段 |
| 修改 | `backend/internal/platform/config/config_test.go` | 新变量必填/默认值/TTL 范围/LoadFontStorage 测试 |
| 新建 | `backend/internal/license/fontcat/s3.go` | `S3Store` 实现 `FontStore` |
| 新建 | `backend/internal/license/fontcat/s3_test.go` | 字体存储预签名/校验/复制/删除/错误映射测试 |
| 删除 | `backend/internal/license/fontcat/cos.go` | 旧 COS 实现 |
| 删除 | `backend/internal/license/fontcat/cos_test.go` | 旧 COS 测试 |
| 修改 | `backend/cmd/handwriting-api/main.go` | 使用 `s3.Open(s3.Options{...})` |
| 修改 | `backend/cmd/license-service/main.go` | 使用 `cfg.FontS3` 初始化 `fontcat.NewS3Store` |
| 修改 | `backend/cmd/font-seed/main.go` | 使用 `config.LoadFontStorage()` + `fontcat.NewS3Store` |
| 修改 | `backend/go.mod` / `backend/go.sum` | `go mod tidy` 移除腾讯云 COS SDK |
| 修改 | `deploy/env.example` | `FONT_S3_*` R2 示例、`S3_*` region/path-style |
| 修改 | `deploy/font-admin.md` | R2/S3 配置、CORS、令牌权限、迁移说明 |
| 修改 | `deploy/font-cdn.md` | 存储变更说明、路径/缓存约束保持 |
| 修改 | `docs/runbook.md` | 本地 fake-s3 双桶、新环境变量、R2 配置与迁移切换步骤 |

## T1: platform/s3 客户端扩展

**文件：** `backend/internal/platform/s3/client.go`
**依赖：** 无
**步骤：**
1. 定义 `var ErrObjectNotFound = errors.New("object not found")` 与 `type Options struct { Endpoint, Region, Bucket, AccessKey, SecretKey string; UseSSL, ForcePathStyle bool }`。
2. 将 `Open(endpoint, accessKey, secretKey, bucket string, useSSL bool)` 改为 `Open(opts Options) (*Client, error)`：校验 `Endpoint`、`Bucket`、`AccessKey`、`SecretKey` 非空；`Region` 为空时回退 `"us-east-1"`；`minio.New(opts.Endpoint, &minio.Options{Creds: credentials.NewStaticV4(...), Secure: opts.UseSSL, Region: region, BucketLookup: lookup})`，其中 `ForcePathStyle=true` 时 `lookup = minio.BucketLookupPath`。
3. 添加内部 `isNotFound(err error) bool`：用 `minio.ToErrorResponse(err)` 检查 `StatusCode == 404` 或 `Code` 为 `NoSuchKey`/`NoSuchObject`/`NotFound`；再添加 `notFound(key string) error` 返回 `fmt.Errorf("%w: %s", ErrObjectNotFound, key)`。
4. 保留现有 `Ping`、`PresignPut`、`PresignGet`、`Delete` 的签名与行为；新增：
   - `PresignPutWithContentType(ctx, key, contentType string, ttl time.Duration) (string, error)`：`contentType` 为空时调用 `PresignedPutObject`，否则用 `c.mc.PresignHeader(ctx, http.MethodPut, c.bucket, key, ttl, nil, http.Header{"Content-Type": {contentType}})`。
   - `PutWithCacheControl(ctx, key string, r io.Reader, size int64, contentType, cacheControl string) error`：`PutObject` 传 `ContentType` 与 `CacheControl`；现有 `Put` 改为以空 `cacheControl` 调用它。
   - `Head(ctx, key string) (int64, error)`：`StatObject`，404 映射 `ErrObjectNotFound`，返回 `info.Size`。
   - `Get(ctx, key string) (io.ReadCloser, error)`：`GetObject` 后调用 `obj.Stat()`，若出错先 `obj.Close()` 再映射 404；成功返回 reader。
   - `Copy(ctx, srcKey, dstKey string) error`：`CopyObject(ctx, minio.CopyDestOptions{Bucket: c.bucket, Object: dstKey}, minio.CopySrcOptions{Bucket: c.bucket, Object: srcKey})`，源缺失映射 `ErrObjectNotFound`。

**验证：** `cd backend && go build ./internal/platform/s3` 编译通过。

## T2: platform/s3 客户端测试

**文件：** `backend/internal/platform/s3/client_test.go`
**依赖：** T1
**步骤：**
1. 更新已有 `TestOpenValid` 为 `Open(Options{...})`；补充缺失 endpoint/bucket/accessKey/secretKey 各自报错的用例（`strings.Contains(err.Error(), 变量语义)`）。
2. 新增预签名测试：`Open(Options{Endpoint: "fake.example.com", Region: "auto", Bucket: "fonts", AccessKey: "id", SecretKey: "key", UseSSL: true, ForcePathStyle: true})`，调用 `PresignPutWithContentType(ctx, "pending/demo/Font.ttf", "font/ttf", 15*time.Minute)`；解析 URL 断言 scheme `https`、host `fake.example.com`、path `/fonts/pending/demo/Font.ttf`，query 中 `X-Amz-Algorithm` 为 `AWS4-HMAC-SHA256`、`X-Amz-Expires` 为 `900`、`X-Amz-SignedHeaders` 包含 `content-type`、`X-Amz-Credential` 包含 `/auto/s3/aws4_request`。
3. 新增假 S3 集成测试：用 `github.com/johannesboyne/gofakes3` + `github.com/johannesboyne/gofakes3/backend/s3mem` 与 `httptest.NewServer(faker.Server())` 启动服务，创建桶 `test-bucket`，`endpoint = strings.TrimPrefix(srv.URL, "http://")`，`Open(Options{Endpoint: endpoint, Region: "us-east-1", Bucket: "test-bucket", AccessKey: "test", SecretKey: "test", UseSSL: false, ForcePathStyle: true})`。依次验证：`PutWithCacheControl` 写入 `pending/a.bin` → `Head` 返回长度 → `Get` 读出相同内容 → `Copy` 到 `fonts/a.bin` → `Head` 目标存在 → `Delete` 源后再 `Head` 源返回 `errors.Is(err, ErrObjectNotFound)` → `Delete` 缺失对象返回 nil → `Copy` 缺失源返回 `errors.Is(err, ErrObjectNotFound)`。
4. 保留/补充 `PresignPut`、`PresignGet` 可生成包含 `X-Amz-Signature` 的 URL 的断言。

**验证：** `cd backend && go test ./internal/platform/s3/...` 全部通过。

## T3: 配置层引入 S3Config 与 FONT_S3_*/S3_*

**文件：** `backend/internal/platform/config/config.go`
**依赖：** 无
**步骤：**
1. 删除 `Config` 中 `COSRegion`、`COSBucket`、`COSSecretID`、`COSSecretKey`、`COSPresignTTLSec`；新增 `FontS3 S3Config`、`FontPresignTTLSec int`、`S3 S3Config`。
2. 定义 `S3Config`（`Endpoint`、`Region`、`Bucket`、`AccessKey`、`SecretKey`、`UseSSL`、`ForcePathStyle`）与 `FontStorage{S3 S3Config; PresignTTL time.Duration}`。
3. 实现内部 `parseS3(lookup, prefix string, required bool, defaultUseSSL bool) (S3Config, []error)`：按 `prefix+"ENDPOINT"`、`prefix+"BUCKET"`、`prefix+"ACCESS_KEY"`、`prefix+"SECRET_KEY"` 必填读取；`prefix+"REGION"` 默认 `us-east-1`；`prefix+"USE_SSL"` 默认 `defaultUseSSL`；`prefix+"FORCE_PATH_STYLE"` 默认 false；错误信息包含完整环境变量名。
4. 实现 `parseFontStorage(lookup) (FontStorage, []error)`：调用 `parseS3(lookup, "FONT_S3_", true, true)`；`FONT_S3_PRESIGN_TTL_SECONDS` 默认 900，校验 `1 <= v <= 900`，非法时报错并包含变量名；返回 `PresignTTL = time.Duration(v)*time.Second`。导出 `func LoadFontStorage() (FontStorage, error)` 使用 `os.LookupEnv` 并 `errors.Join`。
5. 在 `loadFrom`：`RoleLicense` 设置 `cfg.FontS3` 与 `cfg.FontPresignTTLSec`（同时保留 `PUBLIC_API_BASE`、`FONT_CDN_BASE`）；`RoleHandwriting` 调用 `parseS3(lookup, "S3_", true, false)` 填充 `cfg.S3`。删除 `COS_*` 的 `required/optionalInt` 调用。
6. 更新 `DefaultForTest()`：`FontS3`（如 endpoint `127.0.0.1:9000`、region `us-east-1`、bucket `handwriting-fonts`、access `minio`、secret `minio-secret`、UseSSL false、ForcePathStyle true）、`FontPresignTTLSec: 900`、`S3`（endpoint `127.0.0.1:9000`、region `us-east-1`、bucket `handwriting-private`、access `minio`、secret `minio-secret`、UseSSL false、ForcePathStyle false）。

**验证：** `cd backend && go build ./internal/platform/config` 编译通过（旧测试在 T4 更新后运行）。

## T4: 配置层测试更新

**文件：** `backend/internal/platform/config/config_test.go`
**依赖：** T3
**步骤：**
1. 将 `validLicenseEnv()` 中的 `COS_*` 替换为 `FONT_S3_ENDPOINT=127.0.0.1:9000`、`FONT_S3_BUCKET=handwriting-fonts`、`FONT_S3_ACCESS_KEY=font-access`、`FONT_S3_SECRET_KEY=font-secret`。
2. 断言 license 默认值：`cfg.FontS3.Region == "us-east-1"`、`cfg.FontS3.UseSSL == true`、`cfg.FontS3.ForcePathStyle == false`、`cfg.FontPresignTTLSec == 900`。
3. 新增 license 覆盖用例：设置 `FONT_S3_REGION=auto`、`FONT_S3_USE_SSL=false`、`FONT_S3_FORCE_PATH_STYLE=true`、`FONT_S3_PRESIGN_TTL_SECONDS=300` 并断言生效。
4. 新增必填缺失用例：删除 `FONT_S3_ENDPOINT` 后错误包含 `FONT_S3_ENDPOINT`；设置 `FONT_S3_PRESIGN_TTL_SECONDS=901` 与 `0` 均报错包含变量名。
5. handwriting 用例补充 `S3_REGION=auto`、`S3_FORCE_PATH_STYLE=true` 覆盖断言；保留原有 `S3_USE_SSL` 覆盖用例。
6. 新增 `parseFontStorage` 用例：仅提供 4 个必填 `FONT_S3_*` 时返回默认值，不读取任何数据库/授权变量；`parseFontStorage` 缺失必填时报出变量名。

**验证：** `cd backend && go test ./internal/platform/config/...` 全部通过。

## T5: 实现 fontcat.S3Store

**文件：** `backend/internal/license/fontcat/s3.go`（新建），删除 `backend/internal/license/fontcat/cos.go`
**依赖：** T1
**步骤：**
1. 新建 `s3.go`，包名 `fontcat`，导入 `platforms3 "handwriting/web/backend/internal/platform/s3"` 与 `errors`、`crypto/sha256`、`encoding/hex`、`fmt`、`io`、`strings`、`time`、`context`。
2. 定义 sentinel errors：`ErrObjectNotFound`、`ErrObjectSize`、`ErrObjectSHA256`、`ErrStorageNotConfigured = errors.New("storage is not configured")`。
3. 定义 `type S3Store struct { client *platforms3.Client; ttl time.Duration }` 与 `NewS3Store(opts platforms3.Options, ttl time.Duration) (*S3Store, error)`：若 endpoint/bucket/accessKey/secretKey 任一为空白（TrimSpace 后），返回 `ErrStorageNotConfigured`；`ttl <= 0` 设为 `15*time.Minute`；`client, err := platforms3.Open(opts)`，失败返回 `fmt.Errorf("open storage: %w", err)`。
4. 实现 `FontStore`：
   - `PresignPut(ctx, key, contentType) (string, time.Time, error)`：`s.client.PresignPutWithContentType(ctx, key, contentType, s.ttl)`，返回 `url, time.Now().Add(s.ttl)`。
   - `PresignGet(ctx, key, ttl) (string, time.Time, error)`：`ttl <= 0` 用 `s.ttl`；返回 `url, time.Now().Add(ttl)`。
   - `Head(ctx, key) (int64, error)`：`s.client.Head`；`errors.Is(err, platforms3.ErrObjectNotFound)` 返回 `fmt.Errorf("%w: %s", ErrObjectNotFound, key)`，其他包装 `head %s: %w`。
   - `HashAndVerify(ctx, key, size, sha256Hex) error`：`rc, err := s.client.Get(ctx, key)`；缺失映射 `ErrObjectNotFound`；`defer rc.Close()`；用 `sha256.New()` + `io.Copy` 计算；`size > 0 && n != size` 返回 `ErrObjectSize`；摘要小写比较不等返回 `ErrObjectSHA256`；逻辑与 `cos.go` 一致。
   - `Copy(ctx, srcKey, dstKey) error`：`s.client.Copy`；缺失映射 `fmt.Errorf("%w: %s", ErrObjectNotFound, srcKey)`；其他包装 `copy src to dst`。
   - `Delete(ctx, key) error`：`s.client.Delete`；缺失视为 nil；其他包装。
   - `Put(ctx, key, r, size, contentType) error`：`s.client.PutWithCacheControl(ctx, key, r, size, contentType, "public, max-age=31536000, immutable")`。
5. 删除 `cos.go`（其中 `FontStore` 接口定义移到 `s3.go` 或保留在新文件，确保包内仍可见同一接口）。

**验证：** `cd backend && go build ./internal/license/fontcat` 编译通过（旧 `cos_test.go` 在 T6 替换后运行测试）。

## T6: fontcat S3Store 测试

**文件：** 新建 `backend/internal/license/fontcat/s3_test.go`，删除 `backend/internal/license/fontcat/cos_test.go`
**依赖：** T5
**步骤：**
1. `TestNewS3StoreRejectsEmptyConfig`：缺 endpoint/bucket/accessKey/secretKey 时返回错误且 `errors.Is(err, ErrStorageNotConfigured)`。
2. `TestS3StorePresignPut`：构造 `NewS3Store(platforms3.Options{Endpoint: "fake.example.com", Region: "auto", Bucket: "fonts", AccessKey: "id", SecretKey: "key", UseSSL: true, ForcePathStyle: true}, 15*time.Minute)`；`PresignPut(ctx, "pending/demo/Font.ttf", "font/ttf")`；断言 host `fake.example.com`、path `/fonts/pending/demo/Font.ttf`、`X-Amz-Algorithm=AWS4-HMAC-SHA256`、`X-Amz-SignedHeaders` 包含 `content-type`、过期时间在 14..16 分钟之间。
3. 假 S3 集成测试：用 `gofakes3` + `s3mem` + `httptest` 服务创建桶 `fonts-test`，`NewS3Store(opts, 15*time.Minute)`。依次验证：
   - `Put` 写入 `fonts/f1/preview.png` 后 `Head` 返回字节数；
   - `HashAndVerify` 正确 SHA/size 返回 nil；错误 size 返回 `errors.Is(err, ErrObjectSize)`；正确 size 错误 SHA 返回 `errors.Is(err, ErrObjectSHA256)`；
   - `Copy` 到 `fonts/f1/font.ttf` 后目标 `Head` 成功；
   - `Head` 不存在 key 返回 `errors.Is(err, ErrObjectNotFound)`；`Copy` 缺失源返回 `errors.Is(err, ErrObjectNotFound)`；
   - `Delete` 已存在对象后再 `Head` 返回 `ErrObjectNotFound`；`Delete` 缺失 key 返回 nil。

**验证：** `cd backend && go test ./internal/license/fontcat/... ./internal/license/service/... ./internal/license/admin/...` 通过。

## T7: 入口改造（handwriting-api）

**文件：** `backend/cmd/handwriting-api/main.go`
**依赖：** T1、T3
**步骤：**
1. 将 `s3.Open(cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3Bucket, cfg.S3UseSSL)` 替换为 `s3.Open(s3.Options{Endpoint: cfg.S3.Endpoint, Region: cfg.S3.Region, Bucket: cfg.S3.Bucket, AccessKey: cfg.S3.AccessKey, SecretKey: cfg.S3.SecretKey, UseSSL: cfg.S3.UseSSL, ForcePathStyle: cfg.S3.ForcePathStyle})`。
2. 其余逻辑（Ping、服务装配、readyz）保持不变；确认文件中不再引用旧 `cfg.S3Endpoint` 等字段。

**验证：** `cd backend && go build ./cmd/handwriting-api` 编译通过（若 license-service 尚未改造，`go build ./...` 在 T8/T9 后验证）。

## T8: 入口改造（license-service 与 font-seed）

**文件：** `backend/cmd/license-service/main.go`、`backend/cmd/font-seed/main.go`
**依赖：** T3、T5
**步骤：**
1. `license-service/main.go`：删除 `cosStore` 初始化，改为：
   ```go
   fontObjects, err := fontcat.NewS3Store(platforms3.Options{
       Endpoint: cfg.FontS3.Endpoint, Region: cfg.FontS3.Region, Bucket: cfg.FontS3.Bucket,
       AccessKey: cfg.FontS3.AccessKey, SecretKey: cfg.FontS3.SecretKey,
       UseSSL: cfg.FontS3.UseSSL, ForcePathStyle: cfg.FontS3.ForcePathStyle,
   }, time.Duration(cfg.FontPresignTTLSec)*time.Second)
   if err != nil { log.Error("init font storage", "error", err); os.Exit(1) }
   ```
   导入 `platforms3 "handwriting/web/backend/internal/platform/s3"`。
2. `font-seed/main.go`：`--dry-run` 判断保持在加载数据库与存储之前，帮助文案改为 `"print planned rows without touching MySQL or object storage"`。在数据库初始化之后、循环之前加入：
   ```go
   fontStorage, err := config.LoadFontStorage()
   if err != nil { fatal("load font storage config: %v", err) }
   store, err := fontcat.NewS3Store(platforms3.Options{...fontStorage.S3}, fontStorage.PresignTTL)
   if err != nil { fatal("init font storage: %v", err) }
   ```
   （按字段写出全部 Options 字段赋值。）将 `cosStore.Head` / `cosStore.Put` 改为 `store.Head` / `store.Put`，删除 `COS_*` 环境变量读取；保持 `--skip-object-check` 与输出格式不变。

**验证：** `cd backend && go build ./cmd/license-service ./cmd/font-seed` 编译通过；`go test ./internal/license/fontcat/...` 仍通过。

## T9: 移除 COS SDK 依赖并全量编译测试

**文件：** `backend/go.mod`、`backend/go.sum`
**依赖：** T2、T4、T6、T7、T8
**步骤：**
1. 确认 backend 代码中不再导入 `github.com/tencentyun/cos-go-sdk-v5`（用 `Grep` 检查）。
2. `cd backend && go mod tidy`，确认 `go.mod` 不再包含 `tencentyun/cos-go-sdk-v5`。
3. 运行全量验证。

**验证：** `cd backend && go build ./... && go vet ./... && go test ./...` 全部通过；`grep -n "tencentyun" backend/go.mod backend/go.sum` 无输出。

## T10: 更新 deploy/env.example

**文件：** `deploy/env.example`
**依赖：** T3（仅文档，可与代码任务并行）
**步骤：**
1. 删除 `# 字体素材库（license-service）：管理端浏览器直传腾讯云 COS` 段落及全部 `COS_*` 变量。
2. 新增 `FONT_S3_*` 段落，说明字体桶独立于私有桶、R2 示例与 CORS 要求：
   ```ini
   # 字体素材库（license-service / font-seed）：S3 兼容存储，Cloudflare R2 示例
   # 字体桶独立于下方手写私有桶；两个服务读取同一份 .env
   # R2 endpoint 填 https://<account_id>.r2.cloudflarestorage.com 去掉 https://
   # 桶保持私有；管理端浏览器直传需配置桶 CORS：允许管理端 Origin，Methods PUT/GET/HEAD，
   # Headers 至少 Content-Type，Expose Headers 包含 ETag
   FONT_S3_ENDPOINT=<account_id>.r2.cloudflarestorage.com
   FONT_S3_REGION=auto
   FONT_S3_BUCKET=handwriting-fonts
   FONT_S3_ACCESS_KEY=
   FONT_S3_SECRET_KEY=
   FONT_S3_USE_SSL=true
   FONT_S3_FORCE_PATH_STYLE=true
   FONT_S3_PRESIGN_TTL_SECONDS=900
   ```
3. 在 `S3_*` 私有桶段落增加 `S3_REGION=auto`、`S3_FORCE_PATH_STYLE=true`（注释说明 R2 推荐配置；本地 MinIO/fake-s3 可用 `us-east-1` 与 `false/true`），确认段落说明 bucket 私有、预签名 endpoint 浏览器/Worker 可访问。

**验证：** `grep -n "COS_" deploy/env.example` 无输出；`grep -n "FONT_S3_\|S3_REGION\|S3_FORCE_PATH_STYLE" deploy/env.example` 显示新增变量。

## T11: 更新 deploy/font-admin.md

**文件：** `deploy/font-admin.md`
**依赖：** T10（术语一致，可与代码并行）
**步骤：**
1. 第 1 节「数据与对象路径」：将「不进入 COS」改为「不进入对象存储」，其余路径保持不变。
2. 第 2 节「环境变量」：`license-service` 块替换为 `FONT_S3_*`（与 `env.example` 一致）；删除 `COS_SECRET_ID/KEY` 说明；保留 `PUBLIC_API_BASE`、`FONT_CDN_BASE`、`FONT_MANIFEST_REFRESH_SECONDS`。补充说明 `FONT_S3_*` 只给 `license-service`/`font-seed`，浏览器只拿短时效预签名 PUT。
3. 第 3 节改为「S3/R2 配置」：桶私有、令牌仅授予 `pending/*` 与 `fonts/*` 读写；Cloudflare R2 控制台 CORS 表（Origins：管理端域名与本地 `http://localhost:5173`；Methods：`PUT`、`HEAD`、`GET`；Headers：`*` 或至少 `Content-Type`；Expose：`ETag`；Max-Age：`600`）；R2 endpoint/region=auto 说明。
4. 第 4 节「首次迁移」：`font-seed` 命令说明使用 `FONT_S3_*` 配置（示例前置环境变量或 `.env`）；补充已有 COS 数据的升级场景：用 rclone/控制台把旧 COS 桶 `fonts/`（如有未完成上传再带上 `pending/`）按原 key 复制到 R2 字体桶，保留数据库记录，再以新 `FONT_S3_*` 启动服务；内置 4 款不涉及对象存储。
5. 第 5、7、8 节清理 COS 措辞（改为「对象存储/R2」），安全约束中 `COS_SECRET_*` 改为 `FONT_S3_ACCESS_KEY`/`FONT_S3_SECRET_KEY`。

**验证：** `grep -n "COS" deploy/font-admin.md` 无残留必填/配置描述（迁移来源提及可保留说明性文字）；文中变量名与 `deploy/env.example` 一致。

## T12: 更新 deploy/font-cdn.md 与 docs/runbook.md

**文件：** `deploy/font-cdn.md`、`docs/runbook.md`
**依赖：** T10
**步骤：**
1. `deploy/font-cdn.md`：标题/说明改为对象存储（S3 兼容，推荐 Cloudflare R2）+ CDN；第 2 节改为在 R2/S3 桶中上传 `web-assets/fonts/` 到 `fonts/` 前缀并按原 key 保存，Content-Type/Cache-Control 约定不变；说明字体 CDN 域名切换不在本次代码范围，`FONT_CDN_BASE` 继续可配置；CORS 与路径/`?v=` 约定保留；迁移注意引用 `deploy/font-admin.md` 的 R2 复制步骤；清理腾讯云 COS 桶专属描述（如桶名/APPID/地域）。
2. `docs/runbook.md`：
   - 本地开发第 3 步改为 `cd backend && go run ./cmd/fake-s3 handwriting-private fonts-dev`（两个桶）。
   - `license-service` 本地启动命令补充 `FONT_S3_ENDPOINT=127.0.0.1:9000 FONT_S3_REGION=us-east-1 FONT_S3_BUCKET=fonts-dev FONT_S3_ACCESS_KEY=minio FONT_S3_SECRET_KEY=minio-secret FONT_S3_USE_SSL=false FONT_S3_FORCE_PATH_STYLE=true`。
   - `handwriting-api` 本地启动命令补充 `S3_REGION=us-east-1`（可选 `S3_FORCE_PATH_STYLE=true`）。
   - 生产/部署配置处加入 R2 双桶变量说明与切换顺序：创建双桶与令牌/CORS → 保留 key 迁移 COS/旧 S3 存量对象 → 更新 `.env`（删除 `COS_*`，配置 `FONT_S3_*` 与 `S3_*`）→ 部署验收；回滚用旧镜像与旧配置。
   - 清理「S3 兼容存储」描述为 R2 可用；保留常见问题条目并补充 R2 CORS/签名错误排查提示。

**验证：** `grep -n "COS_" docs/runbook.md deploy/font-cdn.md` 无必填配置残留（迁移说明性提及除外）；命令与 `env.example` 变量一致。

## T13: 全量最终验证

**文件：** 无新增（验证任务）
**依赖：** T9、T11、T12
**步骤：**
1. 在 `backend` 执行全量构建、静态检查、测试。
2. 检查依赖与配置残留。

**验证：** `cd backend && go build ./... && go vet ./... && go test ./...` 全部通过；`grep -n "tencentyun" backend/go.mod backend/go.sum` 无输出；`grep -rn "COS_\|COSRegion\|COSBucket\|COSSecret" backend --include="*.go"` 无输出；`grep -n "COS_" deploy/env.example` 无输出。

## 执行顺序

```
T1 → T2
T3 → T4
T1 → T5 → T6
T1,T3 → T7
T3,T5 → T8
T2,T4,T6,T7,T8 → T9
T3 → T10 → T11, T12
T9,T11,T12 → T13
```
