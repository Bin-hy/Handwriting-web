# 字体素材管理 Tasks

## 文件清单

| 操作 | 文件 | 职责 |
|---|---|---|
| 修改 | `backend/api/proto/license/v1/license.proto` | 新增 `GetFontManifest` 契约 |
| 修改 | `backend/gen/license/v1/*.pb.go` | 重新生成 |
| 新建 | `backend/migrations/license/0003_font_assets.sql` | `font_assets` 表 |
| 新建 | `backend/internal/license/domain/fonts.go` | 字体类型与状态 |
| 新建 | `backend/internal/license/store/fonts.go` | 字体 CRUD 与状态更新 |
| 新建 | `backend/internal/license/fontcat/references.go` | 方案引用映射 |
| 新建 | `backend/internal/license/fontcat/cos.go` | COS `FontStore` 实现 |
| 新建 | `backend/internal/license/service/fonts.go` | 发布/下线/删除业务规则 |
| 新建 | `backend/internal/license/admin/handlers_fonts.go` | 管理 HTTP 接口 |
| 修改 | `backend/internal/license/admin/rbac.go` | 新增 `asset.manage` |
| 修改 | `backend/internal/license/admin/router.go` | 注册字体路由 |
| 修改 | `backend/internal/license/rpc/handlers.go` | `GetFontManifest` |
| 新建 | `backend/cmd/font-seed/main.go` | 14 款初始数据导入 |
| 修改 | `backend/internal/platform/config/config.go` | COS 配置、刷新间隔 |
| 新建 | `backend/internal/handwriting/assets/fontprovider.go` | gRPC + Redis 缓存 |
| 修改 | `backend/internal/handwriting/api/builtin_assets.go` | 合并缓存字体 |
| 修改 | `backend/internal/handwriting/api/handlers.go` / `main.go` | 注入 provider |
| 新建 | `admin-web/src/api/fonts.ts` | 管理端 API 封装 |
| 新建 | `admin-web/src/views/FontsView.vue` | 字体列表与操作 |
| 新建 | `admin-web/src/components/FontUploadModal.vue` | 三步上传向导 |
| 新建 | `admin-web/src/utils/fontPreview.ts` | Canvas 样张与 SHA |
| 修改 | `admin-web/src/types.ts` / `router.ts` / 布局菜单 | 类型、路由、入口 |
| 修改 | `deploy/env.example`、`deploy/font-cdn.md` | 新环境变量与 CORS 说明 |

## T1: 扩展 proto 契约并重新生成

**文件：** `backend/api/proto/license/v1/license.proto`、`backend/gen/license/v1/`
**依赖：** 无
**步骤：**
1. 增加 `GetFontManifest` RPC 与 `FontAsset`/请求/响应消息（字段见 plan）。
2. 安装 `protoc-gen-go`、`protoc-gen-go-grpc`（版本与现生成文件一致）。
3. 用现有路径参数生成到 `backend/gen/license/v1/`。

**验证：** `cd backend && go build ./...` 通过；`gen/license/v1` 中存在 `GetFontManifest` 方法。

## T2: 新增 `font_assets` 迁移

**文件：** `backend/migrations/license/0003_font_assets.sql`
**依赖：** 无
**步骤：**
1. 建表，字段与 plan 表结构一致，`id` 主键，`status`/`updated_at` 索引。
2. `source` 与 `status` 使用 VARCHAR，限制应用层枚举。

**验证：** 本地 compose 启动 MySQL 后 `go run ./cmd/migrate up` 成功；`SHOW CREATE TABLE font_assets` 字段齐全。

## T3: 字体 domain 类型

**文件：** `backend/internal/license/domain/fonts.go`
**依赖：** T2
**步骤：**
1. 定义 `FontAsset`、`FontStatus`、`FontSource` 与合法状态常量。
2. 提供 `IsBuiltin()`、`CanDelete()`、`CanPublish()` 等纯函数。

**验证：** `go build ./internal/license/...` 通过。

## T4: 字体 store

**文件：** `backend/internal/license/store/fonts.go`
**依赖：** T3
**步骤：**
1. 实现 `ListFonts(filter)`、`GetFont(id)`、`CreateFont`、`UpdateFontMeta`。
2. 实现 `SetFontFile`、`SetFontPreview`、`PublishFont`、`UnpublishFont`、`DeleteFont`（事务）。
3. 实现 `ListPublishedFonts`、`MaxSortOrder`。

**验证：** `INTEGRATION=1 go test ./internal/license/store/...` 通过；新增字体可查、状态更新幂等。

## T5: COS 客户端与 `FontStore`

**文件：** `backend/internal/license/fontcat/cos.go`、`backend/internal/platform/config/config.go`
**依赖：** T4
**步骤：**
1. 配置新增 `COS_REGION`、`COS_BUCKET`、`COS_SECRET_ID`、`COS_SECRET_KEY`、`COS_PRESIGN_TTL_SECONDS`（默认 900）。
2. 用腾讯云 COS Go SDK 实现 `PresignPut`、`Head`、`HashAndVerify`、`Copy`、`Delete`。
3. `HashAndVerify` 流式读取对象并计算 SHA-256。

**验证：** 单元测试用假凭证生成预签名 URL（含 bucket 与 key）；`go build ./...` 通过。

## T6: 一次性导入命令

**文件：** `backend/cmd/font-seed/main.go`
**依赖：** T4
**步骤：**
1. 读取内置 `manifest.json` 的 14 款字体。
2. managed 10 款写 `published` + `file_key`/预览 key；builtin 4 款写 `builtin` + `published`。
3. 支持 `--dry-run` 仅打印，不连数据库；重复执行 upsert 幂等。

**验证：** `go run ./cmd/font-seed --dry-run` 输出 14 款且 4 款标记 builtin；再次执行数量不变。

## T7: 方案引用映射

**文件：** `backend/internal/license/fontcat/references.go`
**依赖：** T3
**步骤：**
1. 只读加载内置 presets，建立 `fontID → []presetID`。
2. 提供 `ReferencedPresets(fontID) []string`。

**验证：** 单元测试断言 `wujiarui-a4` 引用 `zhongqi-wujiarui`。

## T8: 发布/下线/删除业务规则

**文件：** `backend/internal/license/service/fonts.go`
**依赖：** T4、T5、T7
**步骤：**
1. 发布校验：元数据、文件、预览、SHA 齐全；复制 pending → 正式 key。
2. 下线前检查方案引用，命中则返回引用列表。
3. 删除仅限草稿并清理对象；上传锁用 Redis `font:upload:<id>`（TTL 20 分钟）。
4. 发布/下线幂等。

**验证：** 单元测试覆盖：缺预览拒绝发布、被引用拒绝下线、已发布拒绝删除、重复发布结果一致。

## T9: 管理 API 与权限

**文件：** `backend/internal/license/admin/handlers_fonts.go`、`rbac.go`、`router.go`
**依赖：** T8
**步骤：**
1. 新增 `PermAssetManage = "asset.manage"`，授予超管与运营。
2. 实现 9 个端点（见 plan），写操作调用 `audit`。
3. 上传申请返回预签名与 key；完成回调校验 HEAD + SHA。

**验证：** handler 测试：无权限 403；创建/列表成功；发布后审计记录存在。

## T10: 对外 `GetFontManifest`

**文件：** `backend/internal/license/rpc/handlers.go`
**依赖：** T4
**步骤：**
1. 查询 `published` 行，映射为 proto `FontAsset`，按 `sort_order` 排序。
2. managed 生成 `/fonts/<id>/<file>?v=<sha8>` 与 `/fonts/<id>/preview.png?v=<sha8>`；builtin 生成 `/api/assets/files/...`。

**验证：** 单元测试只返回 published、URL 格式正确、builtin 标记正确。

## T11: handwriting 字体提供者

**文件：** `backend/internal/handwriting/assets/fontprovider.go`
**依赖：** T1
**步骤：**
1. 调用 `GetFontManifest`，序列化 fonts JSON。
2. 写 Redis 刷新键（TTL 60s）与 lastgood 键；失败时读 lastgood。
3. 提供 `Get(ctx)`，返回字体 JSON 与版本。

**验证：** 单元测试：成功写两键；gRPC 失败读 lastgood；均失败返回错误。

## T12: 清单合并与装配

**文件：** `backend/internal/handwriting/api/builtin_assets.go`、`handlers.go`、`main.go`、`config.go`
**依赖：** T11
**步骤：**
1. `AssetManifest` 用 provider 结果替换 `fonts`，保留 backgrounds/presets。
2. provider 失败时使用内置 fonts；保持 `/api/`、`/fonts/` 重写逻辑。
3. 新增 `FONT_MANIFEST_REFRESH_SECONDS`（默认 60）。
4. 更新测试注入 fake provider。

**验证：** 测试：fake provider 返回 1 款时清单 fonts=1 且 backgrounds/presets 不变；provider 报错时回退内置 14 款。

## T13: 管理端类型、API、路由与菜单

**文件：** `admin-web/src/api/fonts.ts`、`types.ts`、`router.ts`、`layouts/AdminLayout.vue`
**依赖：** T9
**步骤：**
1. 定义字体列表/详情/上传/发布请求类型与 API 函数。
2. 新增 `/fonts` 路由与菜单项，按 `asset.manage` 显隐。

**验证：** `cd admin-web && pnpm typecheck` 通过；无权限账号看不到菜单。

## T14: 字体列表页

**文件：** `admin-web/src/views/FontsView.vue`
**依赖：** T13
**步骤：**
1. Naive UI 表格展示名称/ID/状态/大小/标签/授权/更新时间。
2. 搜索、状态筛选、发布/下线/删除按钮与二次确认。
3. 内置行显示「内置」标签，禁用文件操作。

**验证：** `pnpm build` 通过；本地 mock 数据列表正确渲染。

## T15: 上传向导与 Canvas 预览

**文件：** `admin-web/src/components/FontUploadModal.vue`、`admin-web/src/utils/fontPreview.ts`
**依赖：** T14
**步骤：**
1. 三步：元数据 → 选择字体（计算 SHA）→ 预览确认。
2. XHR PUT 预签名地址，显示进度/取消/重试；完成后调用 complete。
3. FontFace 加载字体，Canvas 1120×280 生成样张并上传。

**验证：** `pnpm build` 通过；浏览器上传真实字体后预览图与现有样张风格一致；中断后可重试。

## T16: 文档与环境变量

**文件：** `deploy/env.example`、`deploy/font-cdn.md`、新增 `deploy/font-admin.md`
**依赖：** T5、T12
**步骤：**
1. 记录 `COS_*`、`FONT_MANIFEST_REFRESH_SECONDS`。
2. COS 桶增加管理端 Origin 的 PUT CORS 说明。
3. 写运营流程：上传 → 预览 → 发布 → 下线与引用拦截。

**验证：** 文档中的变量与代码读取一致；按文档可在控制台完成 CORS 配置。

## T17: 全量验证

**依赖：** 全部任务
**步骤：**
1. `cd backend && go test ./... && go vet ./...`
2. `cd admin-web && pnpm typecheck && pnpm build`
3. `python3 scripts/fonts/verify.py`
4. 本地 compose：迁移 → seed → license-service → handwriting-api，校验清单。
5. 浏览器 E2E：上传一款字体 → 发布 → Web 素材库可见。

**验证：** 对应 checklist 全部通过。

## 执行顺序

```
T1 → T2 → T3 → T4 → T5 → T6
                 ↘ T7 → T8 → T9 → T13 → T14 → T15
                 ↘ T10 → T11 → T12 → T17
T16（可并行，依赖 T5/T12） → T17
```
