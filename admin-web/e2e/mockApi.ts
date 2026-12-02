import type { Page, Route } from '@playwright/test'

export interface MockOptions {
  requireTotp?: boolean
  username?: string
  password?: string
}

interface MockState {
  loggedIn: boolean
  csrf: string
  admin: Record<string, unknown>
  templates: Array<Record<string, unknown>>
  batches: Array<Record<string, unknown>>
  keys: Array<Record<string, unknown>>
  orders: Array<Record<string, unknown>>
}

function json(route: Route, status: number, data: unknown) {
  return route.fulfill({
    status,
    contentType: 'application/json; charset=utf-8',
    body: JSON.stringify(data),
  })
}

export function installMock(page: Page, options: MockOptions = {}) {
  const username = options.username || 'root'
  const password = options.password || 'correct horse battery staple'
  const now = new Date().toISOString()
  const state: MockState & { requireTotp: boolean } = {
    loggedIn: false,
    requireTotp: !!options.requireTotp,
    csrf: 'csrf-test-token',
    admin: {
      id: 'admin-1',
      username,
      role: 'super_admin',
      status: 'active',
      totp_enabled: false,
      last_login_at: now,
    },
    templates: [
      {
        id: 'tpl-1',
        product_id: 'prod-1',
        name: '单次',
        quota_kind: 'one_time',
        daily_export_cap: 20,
        daily_page_cap: 300,
        max_pages_per_job: 100,
        status: 'active',
        created_at: now,
      },
    ],
    batches: [
      {
        id: 'batch-1',
        product_id: 'prod-1',
        sku_id: 'sku-1',
        template_id: 'tpl-1',
        quantity: 100,
        note: 'mock',
        status: 'generated',
        created_by: 'admin-1',
        created_at: now,
      },
    ],
    keys: [
      {
        id: 'key-1',
        product_id: 'prod-1',
        batch_id: 'batch-1',
        sku_id: 'sku-1',
        key_prefix: 'HW7K2M',
        key_last4: '9F3A',
        status: 'active',
        remaining_uses: 1,
        expires_at: null,
        daily_export_cap: 20,
        daily_page_cap: 300,
        max_pages_per_job: 100,
        created_at: now,
        updated_at: now,
      },
    ],
    orders: [
      {
        id: 'order-1',
        product_id: 'prod-1',
        order_no: 'TA-1001',
        sku_id: 'sku-1',
        amount_cents: 500,
        status: 'paid',
        buyer_note: '',
        created_at: now,
        updated_at: now,
      },
    ],
  }

  const product = {
    id: 'prod-1',
    code: 'handwriting',
    name: '手写模拟器',
    key_prefix: 'HW',
    status: 'active',
    created_at: now,
  }
  const sku = {
    id: 'sku-1',
    product_id: 'prod-1',
    code: 'pdf_1',
    name: '单次 PDF',
    price_cents: 500,
    currency: 'CNY',
    status: 'active',
    created_at: now,
  }
  const client = {
    id: 'client-1',
    product_id: 'prod-1',
    name: 'handwriting-api',
    client_id: 'client-test',
    status: 'active',
    created_at: now,
  }
  const permissions = [
    'key.generate',
    'key.export',
    'key.revoke',
    'order.manage',
    'admin.manage',
    'audit.read',
    'support.read',
    'product.manage',
    'template.manage',
    'settings.write',
  ]

  page.route('**/admin/api/v1/**', async (route) => {
    const req = route.request()
    const url = new URL(req.url())
    const path = url.pathname.replace('/admin/api/v1', '')
    const method = req.method()

    if (path === '/auth/login' && method === 'POST') {
      const body = req.postDataJSON() as { username: string; password: string; totp_code?: string }
      if (body.username !== username || body.password !== password) {
        return json(route, 401, { code: 'INVALID_CREDENTIALS', message: '用户名或密码错误' })
      }
      if (state.requireTotp && !body.totp_code) {
        return json(route, 200, { requires_totp: true })
      }
      if (state.requireTotp && body.totp_code !== '123456') {
        return json(route, 401, { code: 'INVALID_TOTP', message: '验证码错误' })
      }
      state.loggedIn = true
      return json(route, 200, { requires_totp: false, csrf_token: state.csrf, admin: state.admin })
    }

    if (path === '/auth/me' && method === 'GET') {
      if (!state.loggedIn) return json(route, 401, { code: 'UNAUTHORIZED', message: '请先登录' })
      return json(route, 200, { admin: state.admin, csrf_token: state.csrf, permissions })
    }

    if (path === '/auth/logout' && method === 'POST') {
      state.loggedIn = false
      return route.fulfill({ status: 204, body: '' })
    }

    if (path === '/auth/reauth' && method === 'POST') {
      return json(route, 200, { reauth_token: 'reauth-test-token', expires_in: 300 })
    }

    if (path === '/auth/totp/setup' && method === 'POST') {
      return json(route, 200, {
        otpauth_url: 'otpauth://totp/Handwriting:root?secret=JBSWY3DPEHPK3PXP&issuer=Handwriting',
      })
    }
    if ((path === '/auth/totp/confirm' || path === '/auth/totp/disable') && method === 'POST') {
      return json(route, 200, { enabled: path.endsWith('confirm') })
    }

    if (!state.loggedIn) return json(route, 401, { code: 'UNAUTHORIZED', message: '请先登录' })

    if (path === '/dashboard' && method === 'GET') {
      return json(route, 200, {
        keys: { active: 10, exhausted: 2, expired: 0, revoked: 0 },
        total_keys: 12,
        today: { success: 5, failed: 0, success_rate: 1 },
        card_pool: { available: 8 },
      })
    }
    if (path === '/stats' && method === 'GET') {
      return json(route, 200, {
        queue: { jobs: 3, results: 10, pending_jobs: 0 },
        today: { success: 5, failed: 0 },
        workers: [{ name: 'mock-worker', last_seen: now, age_seconds: 2, ttl_seconds: 60 }],
      })
    }
    if (path === '/audit' && method === 'GET') {
      return json(route, 200, {
        items: [
          {
            id: 'audit-1',
            product_id: 'prod-1',
            actor_type: 'admin',
            actor_id: 'admin-1',
            action: 'batch.generate',
            target_type: 'key_batch',
            target_id: 'batch-1',
            ip: '127.0.0.1',
            created_at: now,
          },
        ],
        limit: 50,
        offset: 0,
      })
    }
    if (path === '/products' && method === 'GET') {
      return json(route, 200, { items: [product] })
    }
    if (path === '/products/prod-1/skus' && method === 'GET') {
      return json(route, 200, { items: [sku] })
    }
    if (path === '/products/prod-1/clients' && method === 'GET') {
      return json(route, 200, { items: [client] })
    }
    if (path === '/key-templates' && method === 'GET') {
      return json(route, 200, { items: state.templates })
    }
    if (path === '/key-templates' && method === 'POST') {
      const body = req.postDataJSON() as Record<string, unknown>
      const created = {
        id: `tpl-${state.templates.length + 1}`,
        product_id: 'prod-1',
        created_at: now,
        status: 'active',
        ...body,
      }
      state.templates.push(created)
      return json(route, 201, created)
    }
    if (path === '/key-batches' && method === 'GET') {
      return json(route, 200, { items: state.batches })
    }
    if (path === '/key-batches' && method === 'POST') {
      const body = req.postDataJSON() as Record<string, unknown>
      const id = `batch-${state.batches.length + 1}`
      const batch = {
        id,
        product_id: 'prod-1',
        sku_id: 'sku-1',
        template_id: 'tpl-1',
        quantity: body.quantity,
        note: body.note || '',
        status: 'generated',
        created_by: 'admin-1',
        created_at: now,
      }
      state.batches.unshift(batch)
      return json(route, 201, {
        batch,
        total: body.quantity,
        sample: ['HW-AAAA-BBBB-CCCC-DDDD', 'HW-EEEE-FFFF-GGGG-HHHH'],
      })
    }
    if (/^\/key-batches\/[^/]+\/export$/.test(path) && method === 'POST') {
      return route.fulfill({ status: 200, contentType: 'text/csv', body: '密钥,SKU\nHW-AAAA-BBBB-CCCC-DDDD,pdf_1\n' })
    }
    if (path === '/keys' && method === 'GET') {
      return json(route, 200, { items: state.keys, total: state.keys.length, limit: 100, offset: 0 })
    }
    if (/^\/keys\/[^/]+$/.test(path) && method === 'GET') {
      const id = path.split('/').pop()
      const key = state.keys.find((k) => k.id === id)
      return key ? json(route, 200, key) : json(route, 404, { code: 'NOT_FOUND', message: '密钥不存在' })
    }
    if (/^\/keys\/[^/]+\/revoke$/.test(path) && method === 'POST') {
      const id = path.split('/')[2]
      const key = state.keys.find((k) => k.id === id)
      if (key) {
        key.status = 'revoked'
        key.updated_at = now
      }
      return json(route, 200, key || {})
    }
    if (path === '/card-pool' && method === 'GET') {
      return json(route, 200, {
        items: [{
          batch: state.batches[0],
          total: 100,
          available: 90,
          sold: 10,
          manual_sold: 7,
          revoked: 0,
          exhausted: 0,
          expired: 0,
          inventory_status: 'partial_sold',
        }],
      })
    }
    if (/^\/card-pool\/[^/]+\/(sold|unsold)$/.test(path) && method === 'POST') {
      return json(route, 200, { batch_id: 'batch-1', marked: 1, total: 100, available: 89, sold: 11, manual_sold: 8, inventory_status: 'partial_sold' })
    }
    if (/^\/card-pool\/[^/]+\/mark-uploaded$/.test(path) && method === 'POST') {
      return json(route, 200, state.batches[0])
    }
    if (path === '/orders' && method === 'GET') {
      return json(route, 200, { items: state.orders, limit: 100, offset: 0 })
    }
    if (path === '/orders/import' && method === 'POST') {
      return json(route, 200, {
        total: 2,
        matched: 2,
        unmatched: 0,
        duplicates: 0,
        committed: 1,
        auto_revoked: 0,
        manual_refunds: 0,
        errors: [],
      })
    }
    if (/^\/orders\/[^/]+\/(bind|refund)$/.test(path) && method === 'POST') {
      return json(route, 200, state.orders[0])
    }
    if (path === '/admins' && method === 'GET') {
      return json(route, 200, { items: [state.admin] })
    }
    if (path === '/settings' && method === 'GET') {
      return json(route, 200, { scope: 'product', product_id: 'prod-1', settings: {} })
    }
    if (path === '/settings' && method === 'PUT') {
      return json(route, 200, { ok: true })
    }
    if (path === '/support' && method === 'GET') {
      return json(route, 200, { keys: state.keys })
    }

    return json(route, 404, { code: 'NOT_FOUND', message: `mock not implemented: ${method} ${path}` })
  })

  return state
}
