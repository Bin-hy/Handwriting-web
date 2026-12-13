export interface Admin {
  id: string
  username: string
  role: string
  status: string
  totp_enabled: boolean
  last_login_at?: string
}

export interface Product {
  id: string
  code: string
  name: string
  key_prefix: string
  status: string
  created_at: string
}

export interface SKU {
  id: string
  product_id: string
  code: string
  name: string
  price_cents: number
  currency: string
  status: string
}

export interface KeyTemplate {
  id: string
  product_id: string
  name: string
  quota_kind: string
  validity_days?: number
  max_uses?: number
  daily_export_cap: number
  daily_page_cap: number
  max_pages_per_job: number
  status: string
}

export interface KeyBatch {
  id: string
  product_id: string
  sku_id: string
  template_id: string
  quantity: number
  note: string
  status: string
  created_by: string
  created_at: string
}

export interface LicenseKey {
  id: string
  product_id: string
  batch_id: string
  sku_id: string
  key_prefix: string
  key_last4: string
  status: string
  remaining_uses: number | null
  expires_at: string | null
  daily_export_cap: number
  daily_page_cap: number
  max_pages_per_job: number
  active_reservation_id?: string
  sold_at?: string
  sold_source?: string
  sold_order_id?: string
  created_at: string
  updated_at: string
}

export interface Order {
  id: string
  product_id: string
  order_no: string
  sku_id?: string
  amount_cents: number
  paid_at?: string
  status: string
  key_id?: string
  buyer_note: string
  created_at: string
}

export interface AuditLog {
  id: string
  product_id: string
  actor_type: string
  actor_id: string
  action: string
  target_type: string
  target_id: string
  before?: unknown
  after?: unknown
  ip: string
  created_at: string
}

export interface Client {
  id: string
  product_id: string
  name: string
  client_id: string
  status: string
  last_used_at?: string
  created_at: string
}

export interface CardPoolRow {
  batch: KeyBatch
  total: number
  available: number
  sold: number
  manual_sold: number
  revoked: number
  exhausted: number
  expired: number
  inventory_status: string
}

export interface ListResponse<T> {
  items: T[]
  total?: number
  limit?: number
  offset?: number
}

export interface FontAsset {
  id: string
  name: string
  family: string
  tags: string[]
  license_name: string
  license_url: string
  license_spdx: string
  source: 'builtin' | 'managed'
  status: 'draft' | 'published' | 'offline'
  file_name: string
  file_sha256: string
  file_size: number
  preview_url: string
  referenced_presets: string[]
  sort_order: number
  published_at?: string
  created_at: string
  updated_at: string
}

export interface FontMetaInput {
  name: string
  family: string
  tags: string[]
  license_name: string
  license_url: string
  license_spdx: string
}

export interface FontUploadTicket {
  key: string
  upload_url: string
  expires_at: string
}
