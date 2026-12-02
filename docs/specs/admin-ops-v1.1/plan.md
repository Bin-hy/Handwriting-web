# 后台补全 v1.1 Plan

> 基于已批准的 [spec.md](spec.md)。范围：售出库存、2FA 自助管理、Playwright mock 主路径。

## 1. 架构概览

本期不新增服务，只扩展现有三个组件：

| 组件 | 变更 |
|---|---|
| `license-service` | `license_keys` 增加售出字段；卡密池回填/撤销接口；订单绑定标记售出；2FA 停用接口；`/stats` 已有 |
| `admin-web` | 卡密池回填/撤销 UI；账号安全设置（2FA）；管理员列表重置 2FA；密钥售出标记 |
| `e2e` | 新增 Playwright 配置、mock API、7 条 UI 主路径 |
| `handwriting-api` / `render-worker` | 不修改 |
| MySQL | 新增迁移 `0002_sold_inventory.sql` |

售出是**库存属性**，与额度状态解耦：

```
license_keys.status     = 有效 / 用尽 / 过期 / 撤销   ← 决定能否导出
license_keys.sold_at    = 是否已售出                   ← 只影响卡密池库存
```

## 2. 数据模型

### 2.1 迁移 `license/0002_sold_inventory.sql`

```sql
ALTER TABLE license_keys
  ADD COLUMN sold_at DATETIME(3) NULL,
  ADD COLUMN sold_source VARCHAR(16) NOT NULL DEFAULT '',
  ADD COLUMN sold_order_id CHAR(26) NULL,
  ADD KEY idx_keys_batch_sold (batch_id, sold_at);
```

约定：

- `sold_at IS NULL` = 未售出；非空 = 已售出。
- `sold_source`：`manual`（后台回填）或 `order`（订单绑定）。
- `sold_order_id`：订单绑定时写入，便于追溯；手工回填为空。
- 迁移由 `cmd/migrate` 版本表保证只执行一次；旧数据默认未售出。

### 2.2 查询口径

| 指标 | 口径 |
|---|---|
| 总量 | 批次全部密钥 |
| 可售 | `sold_at IS NULL AND status = 'active'` |
| 已售出 | `sold_at IS NOT NULL`（可与用尽/撤销/过期重叠） |
| 已用尽 | `status = 'exhausted'` |
| 已撤销 | `status = 'revoked'` |
| 已过期 | `status = 'expired'` |

批次展示状态由库存推导，不写回 `key_batches.status`：

```
sold >= total              → sold_out
sold > 0                   → partial_sold
否则                        → 沿用 uploaded / generated
```

## 3. 接口与模块

### 3.1 卡密池接口

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/card-pool?product_id=` | 返回每批次 total/available/sold/revoked/exhausted/expired + `inventory_status` |
| POST | `/card-pool/{batchId}/sold` | 回填售出，body `{count}`，要求 reauth + `order.manage` |
| POST | `/card-pool/{batchId}/unsold` | 撤销手工售出，body `{count}`，要求 reauth + `order.manage` |

响应统一返回更新后的库存计数：

```json
{
  "batch_id": "01J...",
  "marked": 100,
  "total": 1000,
  "available": 800,
  "sold": 200,
  "inventory_status": "partial_sold"
}
```

错误码：

- `INSUFFICIENT_UNSOLD`：回填数量超过可售。
- `INSUFFICIENT_MANUAL_SOLD`：撤销数量超过手工售出。
- `BATCH_NOT_FOUND`。

### 3.2 密钥接口扩展

- `GET /keys` 新增查询参数 `sold=true|false`。
- 密钥 DTO 新增：
  - `sold_at`（可空）
  - `sold_source`（`manual`/`order`/空）
- 列表可显示“已售出”库存徽章；详情展示售出时间与来源。

### 3.3 订单绑定联动

`BindOrderKey` 改为事务：

1. 更新订单 `key_id`。
2. 更新密钥：
   ```sql
   sold_at = COALESCE(sold_at, NOW(3)),
   sold_source = 'order',
   sold_order_id = ?
   ```
3. 若密钥此前是手工售出，来源改为 `order`，之后不可通过“撤销手工售出”回退。
4. 退款不修改售出字段；原有撤销/额度处理保持不变。

### 3.4 2FA 接口

已有：

- `POST /auth/totp/setup`（返回 otpauth URL，Redis 暂存 10 分钟）
- `POST /auth/totp/confirm`（验证 6 位码后加密存库）
- `POST /admins/{id}/reset-totp`（超管重置）

新增：

- `POST /auth/totp/disable`：个人停用，body `{code}`；要求 reauth；校验当前 TOTP 后清空密钥。
- 在路由层为 `setup`、`confirm`、`disable` 统一加 `RequireReauth`。
- 所有操作写审计：`totp.setup`、`totp.confirm`、`totp.disable`、`admin.reset_totp`。

### 3.5 Playwright Mock

目录：

```
admin-web/
├── playwright.config.ts
└── e2e/
    ├── mockApi.ts
    ├── auth.spec.ts
    ├── batch.spec.ts
    ├── keys.spec.ts
    ├── order.spec.ts
    └── system.spec.ts
```

`mockApi.ts` 维护一个内存状态：

- `loggedIn`、`csrf`、`admin`、`templates`、`batches`、`keys`、`orders`。
- 拦截 `**/admin/api/v1/**`，按路径返回 JSON。
- 登录支持两种模式：普通密码；密码通过后 `requires_totp=true`，再次提交验证码成功。
- `POST /key-batches` 生成 20 个样本；`POST /orders/import` 返回匹配统计。
- 所有写请求校验 `X-CSRF-Token`，与真实后端行为一致。

`playwright.config.ts`：

- `webServer` 启动 `pnpm dev --host 127.0.0.1 --port 5174`；`baseURL=http://127.0.0.1:5174`。
- `trace: 'retain-on-failure'`、`screenshot: 'only-on-failure'`。
- 不启动 MySQL/Redis/后端；所有 API 由 mock 接管。

## 4. 模块设计

### 4.1 License Store

新增方法：

```go
type BatchInventory struct {
    Total, Available, Sold, Exhausted, Revoked, Expired int
    ManualSold int
}

func (s *Store) BatchInventory(ctx, batchID string) (*BatchInventory, error)
func (s *Store) MarkKeysSold(ctx, batchID string, count int, at time.Time) (int, error)
func (s *Store) UnmarkManualSold(ctx, batchID string, count int) (int, error)
func (s *Store) BindOrderKeyAndMarkSold(ctx, orderID, keyID string, at time.Time) error
func (s *Store) ProductAvailableKeys(ctx, productID string) (int, error)
func (s *Store) CountManualSold(ctx, batchID string) (int, error)
```

事务细节：

- `MarkKeysSold`：
  1. `SELECT id ... FOR UPDATE`，条件 `batch_id=? AND sold_at IS NULL AND status='active' ORDER BY created_at, id LIMIT ?`。
  2. 行数不足 → 回滚 `INSUFFICIENT_UNSOLD`。
  3. 按 ID 批量更新 `sold_at=NOW(3), sold_source='manual'`。
- `UnmarkManualSold`：
  1. 选中 `sold_source='manual'` 且不存在 `orders.key_id` 绑定的密钥；`FOR UPDATE`。
  2. 数量不足 → 回滚。
  3. 清空 `sold_at/sold_source/sold_order_id`。
- 回填/撤销后不需要写 `key_batches.status`；响应动态推导。

### 4.2 Admin Handlers

- `handlers_cardpool.go` 新增 `BackfillSold`、`UnmarkSold`；复用 `audit`。
- `ListCardPool` 改为调用 `BatchInventory`，返回 `inventory_status`。
- `Dashboard` 的 `card_pool.available` 改为 `ProductAvailableKeys`（active 且未售出）。
- `BindOrder` 调用 `BindOrderKeyAndMarkSold`。

### 4.3 2FA Auth

```go
func (a *Auth) DisableTOTP(ctx context.Context, admin *domain.AdminUser, code string) error
```

- 解密现有 TOTP 密钥，`totp.Validate`。
- `store.SetAdminTOTP(ctx, admin.ID, nil)`。
- 失败返回 `ErrInvalidTOTP`。
- Handler `DisableTOTP` 要求 `X-Reauth-Token`。

### 4.4 Admin Web

- `SecuritySettingsModal.vue`：
  - 展示 2FA 状态。
  - 启用：reauth → `POST /auth/totp/setup` → 二维码 + 密钥 → 输入验证码 → `POST /auth/totp/confirm` → 刷新 `/auth/me`。
  - 停用：reauth + 当前验证码 → `POST /auth/totp/disable`。
  - 二维码使用 `qrcode.vue` 本地渲染。
- `AdminLayout.vue` 账号下拉新增“安全设置”。
- `SystemView.vue` 管理员列表新增“重置 2FA”，复用 reauth。
- `CardPoolView.vue` 新增“回填售出”和“撤销售出”弹窗；输入数量，展示更新后的库存。
- `KeysView.vue` 新增售出筛选与徽章；详情展示售出来源/时间。
- 密钥 DTO 类型同步。

### 4.5 Playwright

- 新增 dev 依赖：`@playwright/test`、`qrcode.vue`。
- `package.json` 增加 `e2e`、`e2e:ui`。
- 测试不使用真实网络；`page.route` 在 `beforeEach` 安装。
- 7 条用例与 spec F4 对齐；断言页面可见文本与状态变化。

## 5. 文件组织

```
Handwriting-sim-web/
├── backend/
│   ├── migrations/license/0002_sold_inventory.sql
│   ├── internal/license/store/{store.go,admin.go,inventory.go}
│   ├── internal/license/admin/{handlers_cardpool.go,handlers_keys.go,handlers_system.go,handlers_auth.go,router.go}
│   └── internal/license/admin/auth.go (扩展停用 2FA)
├── admin-web/
│   ├── package.json
│   ├── playwright.config.ts
│   ├── e2e/{mockApi.ts,auth.spec.ts,batch.spec.ts,keys.spec.ts,order.spec.ts,system.spec.ts}
│   └── src/{components/SecuritySettingsModal.vue,views/CardPoolView.vue,views/KeysView.vue,views/SystemView.vue,layouts/AdminLayout.vue}
└── docs/specs/admin-ops-v1.1/{spec,plan,task,checklist}.md
```

## 6. 技术决策

| 决策点 | 选择 | 理由 |
|---|---|---|
| 售出表示 | `sold_at` + `sold_source`，不新增额度状态 | 售出是库存，不应影响买家导出 |
| 手工回填选哪些密钥 | 按创建时间最早优先 | 可预测、可追溯；避免随机挑选 |
| 撤销限制 | 仅手工售出且未绑定订单 | 避免破坏订单对账 |
| 批次状态 | 响应动态推导，不写回 | 上传状态与库存状态解耦，避免状态机爆炸 |
| 2FA 二维码 | 前端本地生成 | 不把 TOTP secret 发给第三方二维码服务 |
| Playwright | 浏览器级 API mock | 无后端依赖、稳定；真实链路已有 `scripts/e2e.sh` |
| 迁移 | 单文件 ALTER + 版本表 | 简单、可回滚；旧数据默认未售出 |

## 7. 测试策略

- 单元/集成：
  - 回填 N 个、超出可售、并发回填不超卖。
  - 撤销手工售出；订单绑定的售出不可撤销。
  - 订单绑定自动标记售出；退款保留售出记录。
  - 已售密钥仍可正常导出（复用额度集成测试）。
- 2FA：
  - 启用 → 登录要求验证码 → 停用 → 只要求密码。
  - 无 reauth 调用 setup/confirm/disable 返回 403。
  - 超管重置他人 TOTP；目标可重新绑定。
- Playwright：
  - 7 条 mock 主路径；失败截图/trace。
- 回归：
  - `go test ./...`、`cargo check`、`pnpm build`、`scripts/e2e.sh` 保持通过。
