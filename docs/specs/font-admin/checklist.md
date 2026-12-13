# 字体素材管理 Checklist

> 每项以运行命令或观察界面为准；「证据」在实现阶段记录实际输出。

## 实现完整性

- [ ] `font_assets` 表已创建，含 id/name/family/tags/license/source/status/file/preview/sort/时间字段（验证：本地库 `SHOW CREATE TABLE font_assets`）
- [ ] 管理端字体列表接口返回内置与托管字体，字段完整（验证：`GET /admin/api/v1/fonts` 返回 14 条，含 status/source/size）
- [ ] 管理端支持创建草稿、修改元数据、上传申请、上传完成、发布、下线、删除（验证：逐个调用 9 个端点均返回 2xx/4xx 语义正确）
- [ ] 浏览器直传使用预签名地址，服务端校验对象存在、大小、SHA-256（验证：上传后详情 `file_sha256` 与本地计算一致）
- [ ] 浏览器自动生成 1120×280 预览并登记（验证：列表/详情可看到预览图）
- [ ] 发布前校验元数据、文件、预览、SHA（验证：缺任一项时发布返回可读错误）
- [ ] 下线前检查精选方案引用（验证：被引用字体下线返回引用方案列表）
- [ ] 删除仅限草稿并清理 COS 对象（验证：删除后管理端列表无该字体，COS 对应前缀为空）
- [ ] 公共清单 `manifest` v2 结构不变，fonts 来自数据库，backgrounds/presets 保持内置（验证：清单 JSON 字段与现网一致）
- [ ] 内置 4 款字体文件由 Go API 提供，元数据与上下架可编辑（验证：内置行文件操作禁用，URL 仍为 `/api/assets/files/...`）
- [ ] 权限 `asset.manage` 已加入超管与运营角色（验证：两角色可写，其他角色 403）
- [ ] 审计覆盖发布、下线、删除、元数据修改、上传完成（验证：审计表可按字体 ID 查到对应动作）

## 集成

- [ ] license-service 通过 gRPC 向 handwriting-api 提供已发布字体（验证：调用 `GetFontManifest` 返回 published 列表且按 sort_order 排序）
- [ ] handwriting-api 成功调用后写 Redis 刷新键（TTL 60s）与 lastgood 键（验证：两个 key 均存在，刷新键过期后仍可读）
- [ ] 公共清单读取 lastgood，不每次请求直连 license-service（验证：停掉 license-service 后清单仍 200）
- [ ] managed 字体 URL 为 `/fonts/<id>/<file>?v=<sha8>`，经 `FONT_CDN_BASE` 重写为 CDN 绝对地址（验证：清单中 URL 以 `https://hw-cos.gataccay.com/fonts/` 开头）
- [ ] 发布/下线后 60 秒内清单变化（验证：发布后等待 ≤60s 请求清单，字体出现；下线后消失）
- [ ] 管理端 API 使用会话 + CSRF，前端封装自动带 `X-CSRF-Token`（验证：缺 CSRF 的写请求被拒绝）
- [ ] 同一字体并发上传被拒绝（验证：第二个上传申请返回 409 或可读冲突错误）

## 编译与测试

- [ ] `cd backend && go build ./...` 无错误
- [ ] `cd backend && go test ./...` 全部通过
- [ ] `cd backend && go vet ./...` 无告警
- [ ] `cd admin-web && pnpm typecheck` 通过
- [ ] `cd admin-web && pnpm build` 通过
- [ ] `python3 scripts/fonts/verify.py` 输出 `errors=0`（14 款字体、18 套方案）
- [ ] 迁移与导入脚本可重复执行且幂等（验证：连续执行两次 `migrate up`、`font-seed`，行数不变）

## 端到端场景

- [ ] 场景 1（首次迁移）：本地库执行迁移 + seed → 管理端列表 14 款（4 内置 + 10 已发布）→ 公共清单 14 款、18 套方案，旧 4 款 URL 不变
- [ ] 场景 2（新建发布）：新建草稿 → 上传 `.ttf` → 自动预览 → 发布 → 60 秒内清单出现 → Web 素材库选中并渲染成功
- [ ] 场景 3（下线与引用拦截）：下线未被引用字体 → 清单消失、COS 文件保留；对 `wujiarui-a4` 依赖的字体下线 → 被拒绝并列出方案
- [ ] 场景 4（替换文件）：已发布字体下线 → 替换文件 → 重新发布 → 清单 `?v` 变化，浏览器获取到新文件
- [ ] 场景 5（删除）：草稿删除 → 列表消失、COS 对象清理；已发布字体删除按钮不可用
- [ ] 场景 6（故障降级）：停掉 license-service / MySQL → 公共清单仍返回最近成功内容，无 5xx、无空数组
- [ ] 场景 7（异常上传）：超过 50MB、`.woff2`、SHA 不符、中途取消 → 均有可读错误，不进入可发布状态
- [ ] 场景 8（权限与审计）：只读账号调用写接口 403；超管完成一次发布/下线/删除/元数据修改/上传完成，审计日志均能按字体 ID 查到
