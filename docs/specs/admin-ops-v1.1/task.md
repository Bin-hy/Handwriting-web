# 后台补全 v1.1 Tasks

> 基于已批准的 [spec.md](spec.md) 与 [plan.md](plan.md)。完成一个任务后运行其验证，再进入下一个。

## 执行约定

- Go 命令在 `backend/` 下执行；前端在 `admin-web/` 下执行。
- 集成测试：`INTEGRATION=1 TEST_MYSQL_DSN='root:root@tcp(127.0.0.1:13306)/hw_test?parseTime=true&multiStatements=true' go test ./internal/license/store -run Inventory`
- 前端构建：`pnpm build`；Playwright：`pnpm e2e`。
- 不改动 `handwriting-api`、Rust Worker、授权 gRPC 契约。

## 文件清单

| 操作 | 文件 | 职责 |
|---|---|---|
| 新建 | `backend/migrations/license/0002_sold_inventory.sql` | 售出字段与索引 |
| 新建 | `backend/internal/license/store/inventory.go` | 库存查询、回填、撤销、订单绑定 |
| 修改 | `backend/internal/license/store/store.go` | `keyColumns`/扫描新增售出字段 |
| 修改 | `backend/internal/license/store/admin.go` | 卡密池/密钥筛选/可用数 |
| 新建 | `backend/internal/license/admin/handlers_cardpool.go` | 回填/撤销接口（或扩展现有卡密池 handler） |
| 修改 | `backend/internal/license/admin/handlers_keys.go` | 售出字段 DTO、筛选、订单绑定 |
| 修改 | `backend/internal/license/admin/handlers_system.go` | 超管重置 2FA 审计/路由 |
| 修改 | `backend/internal/license/admin/handlers_auth.go` | 个人停用 2FA |
| 修改 | `backend/internal/license/admin/auth.go` | `DisableTOTP` |
| 修改 | `backend/internal/license/admin/router.go` | 新增路由与 reauth |
| 修改 | `admin-web/src/types.ts` | 售出字段与库存类型 |
| 新建 | `admin-web/src/components/SecuritySettingsModal.vue` | 2FA 启用/停用 |
| 修改 | `admin-web/src/views/CardPoolView.vue` | 回填/撤销弹窗与库存展示 |
| 修改 | `admin-web/src/views/KeysView.vue` | 售出筛选/徽章/详情 |
| 修改 | `admin-web/src/views/SystemView.vue` | 管理员重置 2FA |
| 修改 | `admin-web/src/layouts/AdminLayout.vue` | 账号菜单“安全设置” |
| 修改 | `admin-web/package.json` / `pnpm-lock.yaml` | 新增 Playwright、qrcode.vue、脚本 |
| 新建 | `admin-web/playwright.config.ts` | Playwright 配置 |
| 新建 | `admin-web/e2e/mockApi.ts` | 浏览器级 API mock |
| 新建 | `admin-web/e2e/{auth,batch,keys,order,system}.spec.ts` | 7 条主路径 |
| 修改 | `docs/runbook.md` | 售出回填与 2FA 操作说明 |

---

## 阶段 1：数据与库存

### T1.1 售出字段迁移

**文件：** `backend/migrations/license/0002_sold_inventory.sql`
**依赖：** 无
**步骤：**
1. 给 `license_keys` 增加 `sold_at DATETIME(3) NULL`、`sold_source VARCHAR(16) NOT NULL DEFAULT ''`、`sold_order_id CHAR(26) NULL`。
2. 增加索引 `idx_keys_batch_sold (batch_id, sold_at)`。
3. 不修改旧数据。

**验证：** 本地 MySQL 执行迁移成功；`DESCRIBE license_keys` 可见 3 个新字段；重复执行迁移命令不重复 ALTER。

### T1.2 密钥查询与扫描适配

**文件：** `backend/internal/license/store/store.go`
**依赖：** T1.1
**步骤：**
1. `keyColumns` 增加 `sold_at, sold_source, sold_order_id`。
2. `scanKey` 支持可空时间/字符串。
3. 更新所有 SELECT 列顺序保持一致。
4. 编译通过。

**验证：** `go build ./...`；现有 `go test ./internal/license/...` 通过。

### T1.3 库存查询

**文件：** `backend/internal/license/store/inventory.go`
**依赖：** T1.2
**步骤：**
1. 定义 `BatchInventory`：Total/Available/Sold/Exhausted/Revoked/Expired/ManualSold。
2. `BatchInventory(ctx,batchID)`：单条聚合 SQL。
3. `ProductAvailableKeys(ctx,productID)`：active 且未售出。
4. `CountManualSold(ctx,batchID)`。

**验证：** 单元/集成测试构造混合状态密钥，断言六项计数。

### T1.4 回填与撤销事务

**文件：** `backend/internal/license/store/inventory.go`
**依赖：** T1.3
**步骤：**
1. `MarkKeysSold`：`FOR UPDATE` 选最早未售有效密钥；数量不足回滚；批量更新 `sold_at/sold_source='manual'`。
2. `UnmarkManualSold`：只选 `sold_source='manual'` 且未被订单绑定的密钥；数量不足回滚；清空三字段。
3. 返回实际标记/撤销数量。
4. 集成测试覆盖：正常、超量、并发、订单绑定保护。

**验证：** `INTEGRATION=1 ... go test ./internal/license/store -run Inventory` 通过；并发回填不超卖。

### T1.5 订单绑定标记售出

**文件：** `backend/internal/license/store/inventory.go`、`admin.go`
**依赖：** T1.4
**步骤：**
1. `BindOrderKeyAndMarkSold` 事务：更新订单 key_id；密钥 `sold_at=COALESCE(sold_at,now)`、`sold_source='order'`、`sold_order_id=orderID`。
2. 手工售出被订单绑定时来源改为 order。
3. 退款逻辑不改售出字段。
4. 集成测试：绑定后 sold+1；退款后 sold 保留；手工撤销不可回退订单售出。

**验证：** 集成测试通过；数据库字段值符合预期。

---

## 阶段 2：管理 API

### T2.1 卡密池回填/撤销接口

**文件：** `backend/internal/license/admin/handlers_cardpool.go`、`router.go`
**依赖：** T1.4
**步骤：**
1. `POST /card-pool/{batchId}/sold`：body `{count}`，reauth + `order.manage`；调用 `MarkKeysSold`；返回库存。
2. `POST /card-pool/{batchId}/unsold`：同样调用 `UnmarkManualSold`。
3. 数量 ≤0 或超量返回 400/409 稳定错误码。
4. 写审计 `card_pool.backfill_sold`、`card_pool.unmark_sold`。

**验证：** curl 回填 10 个后库存变化；超量返回 400；审计记录存在。

### T2.2 卡密池列表与密钥筛选

**文件：** `handlers_cardpool.go`、`handlers_keys.go`、`admin.go`
**依赖：** T2.1
**步骤：**
1. `GET /card-pool` 使用 `BatchInventory`，返回 `sold/available/inventory_status`。
2. `GET /keys` 支持 `sold=true|false`。
3. 密钥 DTO 增加 `sold_at/sold_source`。
4. Dashboard 的 `card_pool.available` 改用 `ProductAvailableKeys`。

**验证：** 列表数值与数据库一致；`sold=true` 只返回已售密钥。

### T2.3 个人停用 2FA

**文件：** `admin/auth.go`、`handlers_auth.go`、`router.go`
**依赖：** 无（可与 T1.x 并行）
**步骤：**
1. `Auth.DisableTOTP(ctx, admin, code)`：解密当前 TOTP，校验验证码，清空密钥。
2. `POST /auth/totp/disable`，要求 reauth + 当前验证码。
3. `setup`、`confirm`、`disable` 统一挂 `RequireReauth`。
4. 写审计 `totp.disable`；`setup/confirm` 也补审计。
5. 单测：启用后用验证码停用；错误验证码拒绝；无 reauth 返回 403。

**验证：** `go test ./internal/license/admin -run TOTP` 通过；curl 无 reauth 返回 403。

### T2.4 超管重置 2FA 收口

**文件：** `handlers_system.go`、`router.go`
**依赖：** T2.3
**步骤：**
1. 给 `POST /admins/{id}/reset-totp` 增加 `RequireReauth`。
2. 保留 `admin.manage` 权限；写审计。
3. 测试：运营无法调用；超管可重置；目标下次登录只需密码。

**验证：** RBAC 测试与 curl 通过。

---

## 阶段 3：管理后台

### T3.1 类型与 API 适配

**文件：** `admin-web/src/types.ts`、相关 view
**依赖：** T2.2
**步骤：**
1. `LicenseKey` 增加 `sold_at`、`sold_source`。
2. 卡密池行增加 `sold/available/inventory_status`。
3. 修正现有页面的类型引用。

**验证：** `pnpm build` 通过。

### T3.2 卡密池回填/撤销 UI

**文件：** `admin-web/src/views/CardPoolView.vue`
**依赖：** T3.1、T2.1
**步骤：**
1. 列表显示总量/可售/已售/用尽/撤销/过期，以及推导状态。
2. “回填售出”弹窗：输入数量，reauth 后提交；成功刷新。
3. “撤销售出”弹窗：同样流程；错误信息可读。
4. 低库存/售罄状态样式。

**验证：** 浏览器操作回填 5 个，列表可售减少、已售增加；超量显示错误。

### T3.3 密钥售出展示

**文件：** `admin-web/src/views/KeysView.vue`
**依赖：** T3.1
**步骤：**
1. 筛选栏增加“售出状态：全部/已售/未售”。
2. 列表显示售出徽章。
3. 详情展示售出时间与来源。
4. 查询参数传递给 `/keys?sold=`。

**验证：** 切换筛选结果正确；详情字段可见。

### T3.4 安全设置与 2FA

**文件：** `admin-web/src/components/SecuritySettingsModal.vue`、`layouts/AdminLayout.vue`
**依赖：** T2.3、`qrcode.vue`
**步骤：**
1. 账号菜单新增“安全设置”。
2. 未启用：reauth → setup → 展示二维码/密钥 → 输入验证码 → confirm → 刷新状态。
3. 已启用：显示状态；停用需 reauth + 当前验证码。
4. 密钥不明文出现在控制台/网络日志。
5. 成功/失败提示。

**验证：** 浏览器完成启用 → 退出重登要求验证码 → 停用 → 只要求密码。

### T3.5 管理员重置 2FA 入口

**文件：** `admin-web/src/views/SystemView.vue`
**依赖：** T2.4
**步骤：**
1. 管理员列表增加“重置 2FA”（仅超管可见/可用）。
2. 二次确认 + reauth。
3. 成功后刷新列表状态。

**验证：** 超管重置后目标 `totp_enabled=false`；运营账号看不到按钮。

---

## 阶段 4：Playwright

### T4.1 Playwright 配置与依赖

**文件：** `admin-web/package.json`、`playwright.config.ts`
**依赖：** T3.1
**步骤：**
1. 增加 `@playwright/test`、`qrcode.vue`。
2. 脚本：`e2e`、`e2e:ui`。
3. `webServer` 启动 Vite 5174；失败保留 trace/screenshot。
4. 安装 Chromium。

**验证：** `pnpm e2e --list` 列出用例；`pnpm build` 通过。

### T4.2 Mock API

**文件：** `admin-web/e2e/mockApi.ts`
**依赖：** T4.1
**步骤：**
1. 内存状态：登录、CSRF、admin、模板、批次、密钥、订单。
2. 拦截 `**/admin/api/v1/**`；覆盖登录/me/reauth/dashboard/stats/templates/batches/keys/orders/system。
3. 写请求校验 CSRF；登录支持 TOTP 两阶段。
4. 提供 `installMock(page)` 与状态重置。

**验证：** 手工运行一条 smoke 用例，页面能登录并加载总览。

### T4.3 认证主路径

**文件：** `admin-web/e2e/auth.spec.ts`
**依赖：** T4.2
**步骤：**
1. 密码登录 → 总览。
2. 密码通过后 TOTP 步骤 → 验证码 → 总览。
3. 错误密码提示。

**验证：** `pnpm e2e --grep auth` 通过。

### T4.4 模板与批次

**文件：** `admin-web/e2e/batch.spec.ts`
**依赖：** T4.2
**步骤：**
1. 新建模板 → 列表出现。
2. 生成批次 → reauth → 结果弹窗 → 样本可见。
3. 批次列表刷新。

**验证：** 对应用例通过。

### T4.5 密钥/订单/系统

**文件：** `admin-web/e2e/{keys,order,system}.spec.ts`
**依赖：** T4.2
**步骤：**
1. 密钥列表 → 详情 → 撤销。
2. 订单导入：选 CSV → 预览 → 确认。
3. 系统页切换产品/调用方/管理员标签。

**验证：** 对应用例通过。

### T4.6 全量 Playwright

**文件：** `admin-web/e2e/*`
**依赖：** T4.3–T4.5
**步骤：**
1. 运行全部 7 条用例。
2. 修复不稳定选择器，改用 role/label。
3. 确认无真实网络请求。

**验证：** `pnpm e2e` 全绿，耗时 < 60 秒。

---

## 阶段 5：回归与文档

### T5.1 文档更新

**文件：** `docs/runbook.md`
**依赖：** T2.1、T3.4
**步骤：**
1. 补充卡密池回填/撤销操作与语义。
2. 补充 2FA 启用/停用/超管重置步骤。
3. 补充 Playwright 运行方式。

**验证：** 文档步骤与界面一致。

### T5.2 全量回归

**文件：** 全部
**依赖：** T1–T4
**步骤：**
1. `go test ./...`、`go vet ./...`。
2. `cargo check`。
3. `pnpm build`。
4. `pnpm e2e`。
5. `scripts/e2e.sh`（真实后端链路）。

**验证：** 全部通过；记录输出。

### T5.3 验收报告

**文件：** `docs/specs/admin-ops-v1.1/checklist.md`
**依赖：** T5.2
**步骤：**
1. 逐条执行 checklist。
2. 记录证据与未通过项。
3. 输出最终报告。

**验证：** 报告包含通过数/总数、端到端结果、剩余缺口。

## 执行顺序

```
T1.1 → T1.2 → T1.3 → T1.4 → T1.5
T1.4 → T2.1 → T2.2
T2.3 → T2.4（可与 T1 并行）
T2.1 + T2.2 → T3.1 → T3.2/T3.3
T2.3 → T3.4
T2.4 → T3.5
T3.1 → T4.1 → T4.2 → T4.3/T4.4/T4.5 → T4.6
T4.6 + T5.1 → T5.2 → T5.3
```
