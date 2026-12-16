# COS → S3/R2 对象存储兼容 Plan

## 架构概览

- `internal/platform/s3` 升级为统一的 S3 兼容客户端层（minio-go v7）：新增 `Options`（region、TLS、path-style）与字体库需要但当前缺失的对象操作（带 `Content-Type` 签名的预签名 PUT、HEAD、读取、复制、带缓存头的写入、统一 404 映射）。私有资产与字体库共用这一层。
- `internal/platform/config` 引入通用 `S3Config`：`license-service` 读取 `FONT_S3_*` 与字体预签名 TTL，`handwriting-api` 读取 `S3_*`；`font-seed` 通过独立加载函数只读取 `FONT_S3_*`，不要求数据库/授权配置；删除全部 `COS_*` 字段。
- `internal/license/fontcat` 用 `S3Store` 替换 `COSStore`，继续实现现有 `FontStore` 接口，`service`/`admin` 层无需改动；删除腾讯云 COS SDK 依赖。
- 入口与文档：`license-service`、`font-seed`、`handwriting-api` 改接新配置；更新 `deploy/env.example`、`deploy/font-admin.md`、`deploy/font-cdn.md`、`docs/runbook.md`。

## 核心数据结构

### S3Config

```go
// internal/platform/config
type S3Config struct {
    Endpoint       string
    Region         string
    Bucket         string
    AccessKey      string
    SecretKey      string
    UseSSL         bool
    ForcePathStyle bool
}
```

`Config` 中替换原有分散字段：

```go
FontS3            S3Config // license-service 字体桶
FontPresignTTLSec int      // FONT_S3_PRESIGN_TTL_SECONDS，默认 900，范围 1..900
S3                S3Config // handwriting-api 私有桶
```

| 角色 | 必填 | 可选（默认值） |
|------|------|----------------|
| license | `FONT_S3_ENDPOINT`、`FONT_S3_BUCKET`、`FONT_S3_ACCESS_KEY`、`FONT_S3_SECRET_KEY` | `FONT_S3_REGION`（`us-east-1`）、`FONT_S3_USE_SSL`（`true`）、`FONT_S3_FORCE_PATH_STYLE`（`false`）、`FONT_S3_PRESIGN_TTL_SECONDS`（`900`） |
| handwriting | `S3_ENDPOINT`、`S3_BUCKET`、`S3_ACCESS_KEY`、`S3_SECRET_KEY` | `S3_REGION`（`us-east-1`）、`S3_USE_SSL`（`false`，保持现有默认）、`S3_FORCE_PATH_STYLE`（`false`） |

`font-seed` 使用导出函数（仅读 `FONT_S3_*`）：

```go
type FontStorage struct {
    S3         S3Config
    PresignTTL time.Duration
}
func LoadFontStorage() (FontStorage, error)
```

### platform/s3 Client

```go
// internal/platform/s3
var ErrObjectNotFound = errors.New("object not found")

type Options struct {
    Endpoint, Region, Bucket, AccessKey, SecretKey string
    UseSSL, ForcePathStyle bool
}

func Open(opts Options) (*Client, error)

// 保留现有方法：Ping、PresignPut、PresignGet、Put、Delete
// 新增方法：
func (c *Client) PresignPutWithContentType(ctx context.Context, key, contentType string, ttl time.Duration) (string, error)
func (c *Client) PutWithCacheControl(ctx context.Context, key string, r io.Reader, size int64, contentType, cacheControl string) error
func (c *Client) Head(ctx context.Context, key string) (int64, error)
func (c *Client) Get(ctx context.Context, key string) (io.ReadCloser, error)
func (c *Client) Copy(ctx context.Context, srcKey, dstKey string) error
```

`Open` 设置 `credentials.NewStaticV4`、`Region`、以及 `ForcePathStyle` 时的 `BucketLookupPath`。

### fontcat S3Store

```go
// internal/license/fontcat
type S3Store struct {
    client *platforms3.Client
    ttl    time.Duration
}

func NewS3Store(opts platforms3.Options, ttl time.Duration) (*S3Store, error)
```

实现现有 `FontStore`：`PresignPut` / `PresignGet` / `Head` / `HashAndVerify` / `Copy` / `Delete` / `Put`。`ErrCOSNotConfigured` 替换为 `ErrStorageNotConfigured`；`ErrObjectNotFound` / `ErrObjectSize` / `ErrObjectSHA256` 保留。

## 模块设计

### internal/platform/config

**职责：** 解析并校验双桶 S3 配置，移除 COS 配置。

**对外接口：** `Load(role)`（更新）、`DefaultForTest()`（更新）、`LoadFontStorage()`（新增）、`S3Config`、`FontStorage`。

**依赖：** 标准库。

设计要点：

- 内部解析辅助按前缀读取 endpoint/bucket/access key/secret key（必填）与 region/useSSL/forcePathStyle（可选），供角色配置与 `LoadFontStorage` 共用。
- `parseFontStorage(lookup)` 解析 `FONT_S3_*` 与 TTL（默认 900，校验 1..900，越界报错并指出 `FONT_S3_PRESIGN_TTL_SECONDS`）。
- `parseS3(lookup)` 解析 `S3_*`；默认值与上表一致。
- 删除 `COSRegion/COSBucket/COSSecretID/COSSecretKey/COSPresignTTLSec` 及对应环境变量解析；缺失必填项错误包含具体变量名。
- `DefaultForTest()` 填充 `FontS3`、`FontPresignTTLSec`、`S3`。

### internal/platform/s3

**职责：** 提供通用 S3 兼容对象操作与预签名能力。

**对外接口：** 见核心数据结构；保留现有方法签名。

**依赖：** `github.com/minio/minio-go/v7`。

设计要点：

- `Open(Options)` 校验 endpoint/bucket/access key/secret key 非空；region 为空回退 `us-east-1`；`ForcePathStyle=true` 时 `BucketLookup: minio.BucketLookupPath`。
- 内部 `isNotFound(err)` 通过 minio 错误响应状态码/错误码（404、`NoSuchKey`、`NoSuchObject`、`NotFound`）映射 `ErrObjectNotFound`。
- `PresignPutWithContentType` 用 `PresignHeader` 把 `Content-Type` 纳入签名头；空类型回退普通预签名 PUT。
- `Head` 用 `StatObject` 返回 `Size`；`Get` 用 `GetObject` 后先 `Stat()` 提前暴露缺失错误，出错时关闭 reader；`Copy` 用 `CopyObject` 同桶复制并映射源缺失；`Delete` 缺失视为成功；`PutWithCacheControl` 透传 `CacheControl`，`Put` 委托它。
- `PresignPut`/`PresignGet` 现有调用方（job/importjob/assets/reconcile）保持签名与行为不变。

### internal/license/fontcat

**职责：** 以 S3 实现 `FontStore`，保持字体业务层不变。

**对外接口：** `NewS3Store(opts, ttl)`、`S3Store` 实现 `FontStore`、`ErrStorageNotConfigured`、`ErrObjectNotFound`、`ErrObjectSize`、`ErrObjectSHA256`。

**依赖：** `internal/platform/s3`。

设计要点：

- 删除 `cos.go` / `cos_test.go`，新增 `s3.go` / `s3_test.go`。
- `NewS3Store`：必填配置缺失映射为 `ErrStorageNotConfigured`；`ttl<=0` 回退 15 分钟；调用 `platforms3.Open`。
- `PresignPut` 调用 `PresignPutWithContentType`，返回 `(url, now+ttl)`；`PresignGet` 的 `ttl<=0` 用构造时默认 TTL，返回 `(url, now+ttl)`。
- `Head`/`Copy` 将平台 `ErrObjectNotFound` 包装为 `fontcat.ErrObjectNotFound`；`HashAndVerify` 沿用现有流式 SHA-256 与大小/摘要比对逻辑，仅数据源改为平台 `Get`；`Delete` 缺失返回 nil；`Put` 固定写入 `Cache-Control: public, max-age=31536000, immutable`。

### 入口

- `cmd/license-service/main.go`：由 `cfg.FontS3` + `cfg.FontPresignTTLSec` 构造 `fontcat.NewS3Store`；初始化失败日志改为字体存储相关描述。
- `cmd/font-seed/main.go`：用 `config.LoadFontStorage()` + `fontcat.NewS3Store`；`--dry-run` 文案改为不触碰 MySQL/对象存储；参数语义与输出结构不变，变量 `cosStore` 改为对象存储语义命名。
- `cmd/handwriting-api/main.go`：`s3.Open(s3.Options{Endpoint: cfg.S3.Endpoint, Region: cfg.S3.Region, Bucket: cfg.S3.Bucket, AccessKey: cfg.S3.AccessKey, SecretKey: cfg.S3.SecretKey, UseSSL: cfg.S3.UseSSL, ForcePathStyle: cfg.S3.ForcePathStyle})`，其余启动/Ping/依赖注入不变。
- `backend/go.mod` / `go.sum`：执行 `go mod tidy` 移除 `github.com/tencentyun/cos-go-sdk-v5` 及其专用间接依赖。

### 文档

- `deploy/env.example`：`COS_*` 块替换为 `FONT_S3_*`（Cloudflare R2 示例：`<account_id>.r2.cloudflarestorage.com`、`FONT_S3_REGION=auto`、`FONT_S3_USE_SSL=true`、`FONT_S3_FORCE_PATH_STYLE=true`、TTL 900、桶 CORS 说明）；`S3_*` 增加 `S3_REGION`、`S3_FORCE_PATH_STYLE` 与 R2 注释。
- `deploy/font-admin.md`：COS 配置节改为 S3/R2 配置、CORS（允许管理端 Origin、`PUT/GET/HEAD`、至少 `Content-Type`、暴露 `ETag`）、令牌最小权限；对象路径与运营流程不变；补充存量字体对象手动迁移（保留 key）说明。
- `deploy/font-cdn.md`：说明存储已为 S3 兼容/R2，CDN 域名切换不在本次；对象路径、缓存头、`?v=` 约定不变。
- `docs/runbook.md`：本地 fake-s3 双桶、各服务新环境变量（license-service 的 `FONT_S3_*`、handwriting-api 的 `S3_*`）、生产 R2 配置、手动迁移与切换顺序。

## 模块交互

1. **字体上传**：管理端 → `license-service` `RequestUpload` → `S3Store.PresignPut`（平台 `PresignPutWithContentType`，`Content-Type` 进入签名头）→ 浏览器直传 R2 endpoint → `CompleteFontUpload` → `S3Store.HashAndVerify`（平台 `Get` + 流式 SHA-256/大小校验）→ 数据库登记。
2. **字体发布/预览/删除**：发布时 `S3Store.Copy` 同桶复制 `pending/<id>/...` → `fonts/<id>/...`；管理端预览经 `S3Store.PresignGet` 返回短时效 GET URL；草稿删除调用 `S3Store.Delete` 清理字体与预览对象。
3. **font-seed**：`LoadFontStorage` → `NewS3Store` → 托管字体 `Head` 校验大小、内置预览 `Put`。
4. **私有资产**：`handwriting-api` 启动 `s3.Open` + `Ping`；资产/导入/导出通过 `PresignPut`/`PresignGet` 生成 URL，浏览器或 Worker 直接访问 R2；回收/清理调用 `Delete`。
5. **公共清单**：`license-service` 返回对象 key，`handwriting-api` 按 `FONT_CDN_BASE` 重写，逻辑与 v2 结构不变。

## 文件组织

```
Handwriting-sim-web/
├── backend/
│   ├── internal/platform/config/
│   │   ├── config.go          — S3Config、FONT_S3_*/S3_* 解析、LoadFontStorage、删除 COS 字段
│   │   └── config_test.go     — 新变量必填/默认值/TTL 范围
│   ├── internal/platform/s3/
│   │   ├── client.go          — Options/Open、预签名、Head/Get/Copy/PutWithCacheControl、404 映射
│   │   └── client_test.go     — 参数校验、SigV4 预签名、fake S3 操作
│   ├── internal/license/fontcat/
│   │   ├── s3.go              — S3Store 实现 FontStore（替代 cos.go）
│   │   └── s3_test.go         — 字体存储行为与错误映射（替代 cos_test.go）
│   ├── cmd/license-service/main.go  — 改接 cfg.FontS3
│   ├── cmd/font-seed/main.go        — 改用 LoadFontStorage + S3Store
│   ├── cmd/handwriting-api/main.go  — 改传 s3.Options（含 region/path-style）
│   └── go.mod / go.sum              — 移除腾讯云 COS SDK
├── deploy/env.example
├── deploy/font-admin.md
├── deploy/font-cdn.md
├── docs/runbook.md
└── docs/specs/s3-r2-storage/{spec,plan,task,checklist}.md
```

## 技术决策

| 决策点 | 选择 | 理由 |
|--------|------|------|
| S3 客户端 | 复用 minio-go v7，不引入 AWS SDK | 已有依赖且私有资产在用；支持 SigV4、预签名、path-style、region |
| COS 去留 | 直接删除 COS SDK 与 `COS_*` | 只维护一套存储实现；回滚依靠旧镜像与旧环境配置 |
| 桶与变量 | 双桶，`FONT_S3_*` 与 `S3_*` 独立 | 同一 `.env` 不冲突；字体桶可独立绑定公开域名，私有桶保持私有 |
| 字体库适配 | 保留 `FontStore` 接口，新增 `fontcat.S3Store` | service/admin 及其测试零改动，业务层不知道存储协议 |
| 客户端分层 | 通用对象操作与 404 映射放 `platform/s3` | 字体与私有资产共用，避免重复配置和错误判断 |
| 兼容参数默认 | `*_REGION` 默认 `us-east-1`；`FONT_S3_USE_SSL` 默认 `true`；`S3_USE_SSL` 保持 `false`；`*_FORCE_PATH_STYLE` 默认 `false`；字体预签名 TTL 默认 900 且校验 1..900 | 保持现有私有资产行为；字体桶默认 HTTPS；R2 在 env 示例显式 `auto`、`FORCE_PATH_STYLE=true`、`USE_SSL=true` |
| 错误语义 | 404 → `platform/s3.ErrObjectNotFound` → `fontcat.ErrObjectNotFound`；Delete 缺失幂等成功 | 与现有 COS 行为及业务测试一致 |
| 缓存头 | 字体 Put 仍写入 `Cache-Control: public, max-age=31536000, immutable` | 保持 CDN 缓存约定与 `?v=` 换键失效方式 |
| 存量迁移 | 仅文档化手动迁移（保留 key），不写迁移命令 | 本次范围已确认 |

## 验证策略

- `config` 单元测试：`FONT_S3_*` 必填缺失报出变量名、默认值、TTL 范围拒绝、`S3_REGION`/`S3_FORCE_PATH_STYLE` 覆盖解析。
- `platform/s3` 测试：`Open` 参数校验；预签名 URL 主机/路径/查询含 `X-Amz-Algorithm=AWS4-HMAC-SHA256`、`X-Amz-SignedHeaders` 包含 `content-type`；ForcePathStyle 改变 URL 形式；用 `gofakes3`/`s3mem` + `httptest` 假 S3 服务验证 Put/Head/Get/Copy/Delete 及缺失对象映射。
- `fontcat` 测试：预签名签名头、`NewS3Store` 拒绝空配置、`HashAndVerify` 成功/大小不符/SHA 不符、Copy 源缺失映射、Delete 幂等、Put 缓存头，基于假 S3 服务运行。
- 现有 `service`/`admin` 测试继续用 fake `FontStore`，不改断言。
- 命令验证：`go mod tidy`、`go build ./...`、`go vet ./...`、`go test ./...`；检查 `go.mod` 不再含 `tencentyun/cos-go-sdk-v5`。
- 真实 R2 人工验收：桶 CORS（允许管理端 Origin、`PUT/GET/HEAD`、`Content-Type`、暴露 `ETag`）→ 管理端上传/预览/发布字体 → 私有资产预签名上传下载；确认预签名主机为 R2 endpoint。

## 风险与切换顺序

- R2 与 minio-go 的兼容细节（checksum 头、CopyObject、path-style）以假 S3 单测 + 真实 R2 人工验收兜底；若 R2 拒绝可选头，在 `platform/s3` 的 `PutObjectOptions` 中局部调整。
- 上线顺序写入文档：创建 R2 双桶与令牌/CORS → 保留 key 手动迁移存量对象 → 更新 `.env`（删 `COS_*`、加 `FONT_S3_*`、`S3_*` 指向 R2）→ 部署并验收；回滚用旧镜像 + 旧环境配置，原 COS/旧桶对象保留不删。
