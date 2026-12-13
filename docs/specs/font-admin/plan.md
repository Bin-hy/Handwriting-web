# 字体素材管理 Plan

> 基于已批准的 [spec.md](spec.md)。

## 1. 架构概览

- **管理端 `admin-web`**：新增「字体素材」页面，负责列表/编辑/上传向导/预览生成/发布下线。
- **`license-service`（管理服务）**：新增字体目录模块——MySQL 表、管理 API、COS 预签名与对象校验/复制、发布状态机、审计；对外新增 gRPC 方法 `GetFontManifest`。
- **`handwriting-api`（公开 API）**：通过现有 license gRPC 通道拉取已发布字体，写入 Redis 缓存；`/api/assets/manifest` 用缓存字体替换内置 `fonts`，保留内置 backgrounds/presets，并按现有规则重写 URL。
- **COS**：待定文件写 `pending/<font-id>/…`，发布时服务端复制到 `fonts/<id>/<file>` 与 `fonts/<id>/preview.png`；浏览器通过预签名 PUT 直传，不经过服务器。
- **缓存降级**：Redis 存「60 秒刷新」+「最后一次成功发布」两份；管理服务/数据库故障时继续返回 last-good，无缓存时回退到内置清单。

### 数据流

1. 管理端创建草稿（元数据）
2. 申请预签名
3. 浏览器直传字体
4. 完成回调：服务端 HEAD + 流式计算 SHA 校验
5. Canvas 生成预览并直传
6. 发布：校验齐全 → 复制到正式前缀 → 状态变 published
7. `handwriting-api` 60 秒内刷新 gRPC 清单
8. Web 素材库出现，字体从 CDN 加载

草稿对象在发布前不进入清单；下线只改状态，文件保留。

## 2. 核心数据结构

### 表 `font_assets`（license DB，新增迁移）

| 字段 | 说明 |
|---|---|
| `id` | 不可变 slug 主键 |
| `name` / `family` / `tags(JSON)` | 展示元数据 |
| `license_name` / `license_url` / `license_spdx` | 授权信息，`license_name` 必填 |
| `source` | `builtin` / `managed` |
| `status` | `draft` / `published` / `offline` |
| `file_key` / `file_name` / `file_sha256` / `file_size` | 正式对象 key 与校验信息；草稿期可空 |
| `preview_key` / `preview_sha256` | 正式预览 key |
| `sort_order` | 列表顺序，发布时取当前最大值 +10 |
| `published_at` / `created_at` / `updated_at` | 时间戳 |

唯一约束：`id`；索引：`status`、`updated_at`。

### gRPC 契约（license.proto 新增）

```proto
rpc GetFontManifest(GetFontManifestRequest) returns (GetFontManifestResponse);

message FontAsset {
  string id = 1; string name = 2; repeated string tags = 3;
  string family = 4; string file_url = 5; string preview_url = 6;
  string sha256 = 7; int64 size = 8;
  string license_name = 9; string license_url = 10; string license_spdx = 11;
  bool builtin = 12;
}
message GetFontManifestRequest { string product_id = 1; }
message GetFontManifestResponse { repeated FontAsset fonts = 1; int64 version = 2; }
```

返回 `status = published` 的全部行；URL 为相对路径（managed 用 `/fonts/...`，builtin 用 `/api/assets/files/...`），由 `handwriting-api` 重写。

### 管理 HTTP API（`/admin/api/v1`，均需 `asset.manage`）

| 方法 | 路径 | 用途 |
|---|---|---|
| GET | `/fonts?q=&status=` | 列表 |
| POST | `/fonts` | 创建草稿（元数据） |
| GET | `/fonts/{id}` | 详情（含引用方案列表） |
| PATCH | `/fonts/{id}` | 修改元数据（builtin 仅元数据/上下架） |
| POST | `/fonts/{id}/uploads` | 申请预签名：`kind=font|preview`、`filename`、`size`、`sha256` → `{upload_url,key,expires_at}` |
| POST | `/fonts/{id}/uploads/complete` | 完成回调：HEAD + SHA 校验，登记待发布对象 |
| POST | `/fonts/{id}/publish` | 发布 |
| POST | `/fonts/{id}/unpublish` | 下线（引用检查） |
| DELETE | `/fonts/{id}` | 删除草稿（清理对象） |

### COS 抽象接口（license 模块内，便于测试替身）

```go
type FontStore interface {
    PresignPut(ctx, key string, ttl time.Duration, contentType string) (string, error)
    Head(ctx, key string) (size int64, contentType string, err error)
    HashAndVerify(ctx, key string, sha string) error
    Copy(ctx, srcKey, dstKey string) error
    Delete(ctx, key string) error
}
```

### 缓存键（handwriting-api）

- `assets:fonts:manifest:v1` → 已发布字体 JSON，TTL 60s（刷新用）。
- `assets:fonts:manifest:v1:lastgood` → 最近一次成功结果，无过期；gRPC 失败时读取。
- 两键缺失且 gRPC 失败 → 回退内置 `manifest.json` 的 fonts。
- 清单合并：内置 backgrounds/presets 原样保留；`fonts` 整体替换；仍走现有 `/api/`、`/fonts/` 重写。

## 3. 模块设计

### license 字体目录

- `domain`：`FontAsset`、`FontStatus(draft/published/offline)`、`FontSource(builtin/managed)`。
- `store/fonts.go`：CRUD、按状态查询、`Publish/Unpublish` 状态更新（事务）、`MaxSortOrder`。
- `service/fonts.go`：发布前校验、引用检查、COS 复制/删除、上传锁、审计动作编排。
- `admin/handlers_fonts.go`：HTTP 参数解析、`asset.manage` 权限、审计写入。
- `rpc`：实现 `GetFontManifest`，复用现有 service-client 鉴权拦截器。
- `fontcat/references.go`：只读加载内置方案 JSON，建立 `fontID → 方案列表`，用于下线/删除拦截。

### handwriting-api

- `assets/fontprovider.go`：`FontProvider.Get(ctx) (fontsJSON, version, err)`；gRPC 拉取 + Redis 两级缓存。
- `builtin_assets.go`：清单合并（替换 fonts、保留 backgrounds/presets）与既有 URL 重写。
- `main.go`：注入 provider；新增 `FONT_MANIFEST_REFRESH_SECONDS`（默认 60）。

### admin-web

- `views/FontsView.vue`：列表、搜索、状态筛选、发布/下线/删除操作。
- `components/FontUploadModal.vue`：元数据 → 文件 → 预览三步向导。
- `utils/fontPreview.ts`：Canvas 1120×280，样句「永字八法 春夏秋冬」/「Aa 123 期末复习」，与现有样张一致。
- `api/fonts.ts`、`types.ts`、`router.ts`、菜单与权限显隐。

### 数据迁移

- `0003_font_assets.sql` 建表。
- `cmd/font-seed` 读取内置 manifest，幂等 upsert 14 款（10 托管 published、4 builtin published）。

## 4. 文件组织

```
backend/
├── migrations/license/0003_font_assets.sql
├── cmd/font-seed/main.go
├── api/proto/license/v1/license.proto          # + GetFontManifest
├── gen/license/v1/*.pb.go                      # 重新生成
└── internal/
    ├── license/
    │   ├── domain/fonts.go
    │   ├── store/fonts.go
    │   ├── service/fonts.go
    │   ├── admin/handlers_fonts.go
    │   ├── rpc/handlers.go                     # GetFontManifest
    │   └── fontcat/references.go
    ├── handwriting/
    │   ├── api/builtin_assets.go               # 合并缓存字体
    │   └── assets/fontprovider.go
    └── platform/config/config.go               # COS_* 与刷新间隔
admin-web/src/
├── views/FontsView.vue
├── components/FontUploadModal.vue
├── utils/fontPreview.ts
├── api/fonts.ts
└── router.ts / types.ts
```

## 5. 技术决策

| 决策点 | 选择 | 理由 |
|---|---|---|
| 目录归属 | license-service | 复用现有会话、RBAC、审计；管理面统一 |
| 清单下发 | gRPC + Redis 两级缓存 | 复用已有安全通道；handwriting-api 不需要 COS 读凭据；故障可降级 |
| 上传方式 | 预签名 PUT 直传 | 大文件不占服务器带宽（用户已选） |
| 暂存与发布 | `pending/` 暂存，发布时服务端 Copy | 草稿不暴露；发布原子；COS 内网复制快 |
| 文件命名 | 保留 `fonts/<id>/<sanitized>.<ext>`、预览 `preview.png`，URL 带 `?v=<sha8>` | 与现有 CDN 对象兼容，缓存自然换键 |
| 旧字体 | 迁移为 builtin 行，文件只读 | 满足统一目录，避免重复上传 17MB |
| 权限 | 新增 `asset.manage`，授予超管与运营 | 素材属运营职责；客服/审计只读 |
| 引用检查 | license-service 只读嵌入方案 JSON | 不新增跨服务 HTTP 耦合 |
| 新增依赖 | license-service 引入腾讯云 COS Go SDK | 预签名/HEAD/Copy/Delete 需要原生签名 |
| 上传并发 | Redis 锁 `font:upload:<id>`，TTL 20 分钟 | 满足 N8，异常退出自动释放 |
| 生效时延 | 刷新间隔 60s，发布即写 DB | 满足 F6/AC3，无需推送通道 |

## 6. 上线顺序与风险

- 上线顺序：迁移 + seed → license-service（含 COS 配置）→ handwriting-api（provider）→ admin-web。
- COS 桶需为管理端 Origin 增加 PUT CORS（`https://hw-admin.gataccay.com`）。
- proto 重新生成需要 `protoc-gen-go`/`protoc-gen-go-grpc`，生成文件一并提交。
- 发布复制失败时状态保持原样，管理端提示重试；不会产生半发布状态。
- 旧 Web 构建兼容：清单 v2 字段不变，builtin 4 款 URL 保持 `/api/assets/files/...`。
