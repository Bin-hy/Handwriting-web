# 字体素材管理（管理端）

字体包不再手动传对象存储、改清单。管理端「密钥 → 字体素材」页面完成上传、预览、发布与下线；公共清单由 `handwriting-api` 从授权服务拉取并缓存。

## 1. 数据与对象路径

| 内容 | 路径 | 说明 |
|------|------|------|
| 待上传字体 | `pending/<font-id>/<sha8>/<file>.ttf\|otf` | 浏览器直传，未登记前不对外可见 |
| 已发布字体 | `fonts/<font-id>/<file>.ttf\|otf` | 发布时从 pending 复制，URL 带 `?v=<sha8>` |
| 已发布预览 | `fonts/<font-id>/preview.png` | 1120×280 样张，发布时同上复制 |
| 内置字体 | 不进入对象存储 | 文件仍由 `handwriting-api` 内置资源提供，只读 |

数据库：`license` 库 `font_assets` 表（迁移 `backend/migrations/license/0003_font_assets.sql`）。

权限：`asset.manage`（super_admin / operator 默认拥有）。列表与写接口均需该权限；前端菜单按权限显隐。

## 2. 环境变量

`license-service`：

```ini
FONT_S3_ENDPOINT=<account_id>.r2.cloudflarestorage.com
FONT_S3_REGION=auto
FONT_S3_BUCKET=handwriting-fonts
FONT_S3_ACCESS_KEY=<R2 API 令牌 Access Key ID>
FONT_S3_SECRET_KEY=<R2 API 令牌 Secret Access Key>
FONT_S3_USE_SSL=true
FONT_S3_FORCE_PATH_STYLE=true
FONT_S3_PRESIGN_TTL_SECONDS=900
PUBLIC_API_BASE=https://hw-api.gataccay.com
```

`handwriting-api`：

```ini
PUBLIC_API_BASE=https://hw-api.gataccay.com
FONT_CDN_BASE=https://hw-cos.gataccay.com
FONT_MANIFEST_REFRESH_SECONDS=60
```

- 字体桶独立于 `handwriting-api` 的私有桶，均为私有读；Cloudflare R2 的 endpoint 为 `https://<account_id>.r2.cloudflarestorage.com`（配置时去掉 `https://`），region 填 `auto`。
- `FONT_S3_*` 只给 `license-service` 与 `font-seed`；`font-seed` 只读取这组变量，不需要数据库/授权以外的配置。浏览器永远拿不到密钥，只拿到单对象、短时效的预签名 PUT 地址。
- `FONT_MANIFEST_REFRESH_SECONDS` 是公共清单缓存 TTL，管理端发布/下线最迟该时长生效。
- CDN、Referer 白名单、限频与流量封顶见 `deploy/font-cdn.md`。

## 3. S3/R2 配置

1. **桶权限**：私有读，禁止匿名访问；CDN 通过回源鉴权读取。
2. **CORS（必须）**：管理端浏览器要向桶发 `PUT`（直传）并读取预签名预览图。在 Cloudflare R2 桶「Settings → CORS Policy」添加（AWS S3 控制台为跨域访问配置）：

   | 项 | 值 |
   |----|----|
   | 来源 Origin | `https://hw-admin.gataccay.com`、`http://localhost:5173`（本地联调，可移除） |
   | 允许 Methods | `PUT`、`HEAD`、`GET` |
   | 允许 Headers | `*`（至少 `Content-Type`；预签名地址签名了 Content-Type） |
   | 暴露 Headers | `ETag` |
   | 超时 Max-Age | `600` |

   浏览器上传 `.ttf` 会以 `Content-Type: font/ttf`（`.otf` 为 `font/otf`）发起跨域 PUT，触发预检 `OPTIONS`；CORS 未配置时表现为上传进度开始即失败。
3. **访问令牌**：创建仅作用于字体桶的 R2 API 令牌，权限只授予该桶 `pending/*`、`fonts/*` 的对象读写与列举（HEAD），不授予桶管理权限，也不要使用全局密钥。
4. **CDN**：缓存键必须包含查询参数，保证 `?v=<sha8>` 变化后立即换键；`pending/` 无需、也不应暴露 CDN 路径。

## 4. 首次迁移

1. 执行数据库迁移（按现有发布流程执行 `backend/migrations/license/0003_font_assets.sql`）。
2. 导入现有 14 款字体（使用 `FONT_S3_*` 配置，下面以从 `.env`/环境变量前置为例）：

   ```bash
   cd backend
   go run ./cmd/font-seed --dry-run   # 只打印 14 条记录，不写库、不访问对象存储
   go run ./cmd/font-seed             # 上传内置预览到对象存储并写入 font_assets
   ```

   - 托管 10 款写入「已发布」，沿用现有文件 URL 与 SHA；脚本会 HEAD 校验 R2/S3 字体桶中字体对象大小，缺失会报错。
   - 内置 4 款写入「内置」，文件与 SHA 来自内置清单，无对象存储对象。
   - 已存在的 ID 会跳过，脚本可重复执行。
   - 无对象存储访问权限时可用 `--skip-object-check` 仅导入数据库记录。
3. **已有 COS 数据的升级**：用 rclone 或云控制台把旧 COS 桶的 `fonts/` 前缀（如有未完成上传再带上 `pending/`）按原 key 复制到 R2 字体桶，保留数据库中的字体记录不变；随后配置 `FONT_S3_*` 并重启 `license-service`。内置 4 款不涉及对象存储，无需迁移。
4. 部署后访问管理端「字体素材」，应看到 14 款；公共清单与现网一致（14 款字体、18 套方案）。

## 5. 运营流程

1. **新建字体**：填名称、字体族、标签（至少 1 个）、授权说明 → 创建草稿，得到不可变 ID。
2. **上传文件**：浏览器计算 SHA-256 → 申请预签名地址 → 直传对象存储（显示进度，可取消/重试）→ 服务端 HEAD 校验存在、大小与 SHA。中断后在同一弹窗重试即可。
3. **生成预览**：浏览器用所选字体渲染固定样句（「永字八法 春夏秋冬」「Aa 123 期末复习」），确认后上传 PNG。可重新生成。
4. **发布**：校验元数据、文件、预览齐全后把 pending 对象复制到 `fonts/<id>/`，状态变「已发布」，公共清单 60 秒内包含该字体。
5. **下线**：从公共清单移除，对象存储文件保留；若被精选方案引用会拒绝并列出引用方案。重新发布沿用已存文件。
6. **删除**：仅草稿可删，同时清理对象存储中该草稿的字体与预览对象；已发布/已下线/内置不可删。
7. **内置字体**：可编辑名称/标签/授权并上下架，文件不可替换。

所有写操作写审计日志（动作 `font.create/update/upload.complete/publish/unpublish/delete`，对象 `font:<id>`），可在「核销与审计」按字体 ID 查询。

## 6. 验证

```bash
# 发布后 60 秒内，公共清单应包含新字体，URL 指向 CDN 且带 ?v=
curl -s https://hw-api.gataccay.com/api/assets/manifest \
  | python3 -c "import sys,json; [print(f['id'], f['fileUrl']) for f in json.load(sys.stdin)['fonts']]"

# 确认缓存键存在（Redis）
redis-cli GET assets:fonts:manifest:v1 | head -c 200
```

发布/下线后如果清单未变：等待 `FONT_MANIFEST_REFRESH_SECONDS`，或删除 `assets:fonts:manifest:v1` 让下次请求立即回源；`assets:fonts:manifest:v1:lastgood` 是最近一次成功发布的兜底缓存，不要手动删除。

## 7. 故障处理

| 现象 | 原因与处理 |
|------|------------|
| 上传提示「该字体已有进行中的上传」 | 同一字体 20 分钟内只允许一个上传任务；等待锁过期，或确认上次上传已完成 |
| 上传完成校验失败（大小/SHA 不符） | 文件在传输中被改写或选错文件；重新选择并上传 |
| 发布提示缺少文件/预览 | 先完成上传与预览步骤；已发布字体需先下线再替换文件 |
| 下线提示被精选方案引用 | 按提示先调整方案或保留该字体，不能强制下线 |
| 公共清单未更新 | 检查 license-service 与 DB 是否正常、`FONT_MANIFEST_REFRESH_SECONDS` 配置，以及 Redis 中 lastgood 是否被错误清空 |
| 管理服务/数据库故障 | `handwriting-api` 继续返回最近一次成功发布的清单（`lastgood`），不会返回空清单或 5xx |
| 浏览器仍加载旧字体 | 确认 CDN 缓存键包含查询参数；新发布应产生新的 `?v=<sha8>` |

## 8. 安全约束

- 预签名地址有效期 ≤15 分钟，只允许写单个 pending 对象；服务端强制校验扩展名、MIME、大小（字体 ≤50MB、预览 ≤1MB）与 SHA-256。
- `FONT_S3_ACCESS_KEY` / `FONT_S3_SECRET_KEY` 只配置在服务端，禁止写入前端构建变量或提交仓库。
- CDN 上的字体必须持有 Web 嵌入/再分发授权；未确认授权的字体不得发布。
