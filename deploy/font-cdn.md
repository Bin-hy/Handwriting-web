# 字体包 CDN 部署（S3 兼容对象存储 + CDN）

字体包不再随 Web 构建产物发布。10 款字体存放在 S3 兼容对象存储（推荐 Cloudflare R2）的 `fonts/` 前缀，由 CDN 域名 `https://hw-cos.gataccay.com` 提供；Go API 下发清单时把 `/fonts/` 前缀重写为该域名。字体 CDN 域名切换不在本次存储改造的代码范围，`FONT_CDN_BASE` 继续可配置。

## 1. 资源与路径约定

- 本地暂存目录：`web-assets/fonts/`（已在 `.gitignore`，不入库），布局与清单一致：
  `web-assets/fonts/<id>/<file>.ttf|otf`。开发态 Vite 直接从该目录提供 `/fonts/`，不依赖 CDN。
- 对象存储路径：`fonts/<id>/<file>.ttf|otf`，与清单 `fileUrl` 一一对应；字体桶由 `FONT_S3_*` 配置（R2 示例桶名 `handwriting-fonts`）。
- 清单只保留相对路径与内容版本：`/fonts/<id>/<file>?v=<sha256 前 8 位>`；重写逻辑在 `backend/internal/handwriting/api/builtin_assets.go`。
- 文件约 101MB，最大单文件 26.8 MiB（芊柔体）；S3/R2 单对象无 25 MiB 限制。

## 2. R2/S3 存储桶

1. 字体桶独立于手写私有桶（R2 示例桶名 `handwriting-fonts`，由 `FONT_S3_BUCKET` 配置）；R2 endpoint 为 `<account_id>.r2.cloudflarestorage.com`，region 用 `auto`，`FONT_S3_USE_SSL=true`、`FONT_S3_FORCE_PATH_STYLE=true`。
2. 权限设为**私有读**，禁止匿名访问；对象只经 CDN 回源鉴权读取。API 令牌只授予该桶 `pending/*`、`fonts/*` 的读写与列举（HEAD）。
3. 上传 `web-assets/fonts/` 到桶内 `fonts/` 前缀，保持目录结构与原 key（rclone、R2 控制台或 S3 客户端均可）；本地联调可上传到 fake-s3 的 `fonts-dev` 桶。
4. 对象属性：
   - `Content-Type`：`.ttf` → `font/ttf`，`.otf` → `font/otf`；
   - `Cache-Control`：`public, max-age=31536000, immutable`（URL 带 `?v=`，内容变更即换 URL）。

已有 COS 存量迁移：按 `deploy/font-admin.md` 第 4 节的 R2 复制步骤，把旧 COS 桶 `fonts/`（如有未完成上传再带上 `pending/`）按原 key 复制到 R2 字体桶，数据库与清单无需改动，再切换 CDN 回源。后续字体更新只替换同名对象并同步更新清单的 `?v=`。

## 3. CDN 域名与回源

1. CDN 域名 `hw-cos.gataccay.com` 指向字体桶；按所用 CDN/代理配置回源（例如 Cloudflare 自定义域/Worker 代理到 R2，或 CDN 私有源站回源），开启 HTTPS。Cloudflare 中该记录需保持灰云（DNS only，若使用自有反代/Worker 代理）。
2. 源站鉴权：桶保持私有，CDN 通过回源鉴权（S3 预签名回源、Worker 代理或云厂商私有源站鉴权）读取对象，避免绕过 CDN 直连桶。
3. 缓存配置：
   - 文件类型 `.ttf`、`.otf`：缓存 30 天；
   - **不要忽略查询参数**：`?v=<sha8>` 必须参与缓存键，否则换字体会命中旧缓存。
4. CORS：字体由 `fetch` 跨域读取，需返回
   `Access-Control-Allow-Origin: *`（字体请求不带凭证，`*` 即可）。
   可在桶 CORS（管理端直传需要的 PUT/HEAD/GET、Content-Type、ETag 见 `deploy/font-admin.md`）或 CDN「自定义响应头」配置；推荐 CDN 响应头，避免缓存头随源站变化。

## 4. 防刷配置（CDN）

按「Referer 白名单 + IP 限频 + 流量封顶」组合，URL 保持稳定，浏览器缓存可长期复用；以所用 CDN 控制台（如 Cloudflare 或腾讯云 CDN）提供的功能为准。

1. **Referer 防盗链**
   - 类型：白名单；
   - 允许：`hw-app.gataccay.com`、`localhost`（本地联调，可上线后移除）；
   - 不允许空 Referer。
2. **IP 访问限频**
   - 单 IP 约 10 QPS，超出返回 403；
   - 字体是一次性大文件下载，正常用户远低于该阈值。
3. **用量封顶 / 告警**
   - 设置日流量封顶（示例 50GB/天）并配置告警；
   - 可选带宽封顶，防止突发刷量产生高额账单。
4. 注意：Referer 可由非浏览器客户端伪造，限频与流量封顶是兜底；本期不做签名 URL，以保证 URL 稳定、CacheStorage 长期命中。

## 5. 后端配置

`deploy/.env`：

```ini
# 字体 CDN 基址；清单里的 /fonts/ 会重写为该前缀
FONT_CDN_BASE=https://hw-cos.gataccay.com
```

重启 `handwriting-api` 后验证：

```bash
curl -s https://hw-api.gataccay.com/api/assets/manifest \
  | python3 -c "import sys,json; [print(f['fileUrl']) for f in json.load(sys.stdin)['fonts']]"
```

应输出 `https://hw-cos.gataccay.com/fonts/...?v=<sha8>`（旧版 4 款仍为 `/api/assets/files/...`）。

## 6. 验证

```bash
# 带白名单 Referer：200，且返回 CORS 头
curl -sI -H 'Referer: https://hw-app.gataccay.com/' \
  -H 'Origin: https://hw-app.gataccay.com' \
  'https://hw-cos.gataccay.com/fonts/zhongqi-wujiarui/WuJiaRui.ttf?v=484976ba' \
  | grep -iE 'HTTP/|access-control|cache-control|content-type'

# 不带 Referer：应被拒绝（403）
curl -sI 'https://hw-cos.gataccay.com/fonts/zhongqi-wujiarui/WuJiaRui.ttf?v=484976ba' | head -1
```

浏览器验收：清除 CacheStorage 后刷新 `hw-app`，Network 中字体请求指向 `hw-cos.gataccay.com`，状态 200、大小与清单 `size` 一致。

## 7. 字体更新流程

字体新增、替换、预览与上下架统一在管理端「密钥 → 字体素材」完成（详见 `deploy/font-admin.md`），不再手动改清单或直传对象存储：

1. 管理端上传字体并生成预览 → 发布；
2. 发布时对象复制到 `fonts/<id>/`，公共清单自动带上新的 `?v=<sha8>`，CDN 缓存键随之变化；
3. 下线从公共清单移除，对象存储对象保留；被精选方案引用时拒绝下线。

仅当需要绕过管理端直接修资源时，才按旧流程操作：替换 `web-assets/fonts/<id>/<file>`、同步清单 `sha256`/`size`/`?v=`、上传同名对象、运行 `python3 scripts/fonts/verify.py` 并重新部署后端。

## 8. 授权约束

CDN 上的字体必须是已获 Web 嵌入/再分发授权的款式；当前 10 款均已确认授权。新增字体先确认授权再上传。
