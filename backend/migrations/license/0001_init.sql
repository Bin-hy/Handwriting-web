-- 授权库初始结构（MySQL 8）
-- 约定：主键为 ULID CHAR(26)；时间为 UTC DATETIME(3)。

CREATE TABLE IF NOT EXISTS products (
  id CHAR(26) NOT NULL,
  code VARCHAR(32) NOT NULL,
  name VARCHAR(128) NOT NULL,
  key_prefix VARCHAR(8) NOT NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'active',
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_products_code (code),
  UNIQUE KEY uk_products_prefix (key_prefix)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS skus (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  code VARCHAR(64) NOT NULL,
  name VARCHAR(128) NOT NULL,
  price_cents INT NOT NULL DEFAULT 0,
  currency CHAR(3) NOT NULL DEFAULT 'CNY',
  status VARCHAR(24) NOT NULL DEFAULT 'active',
  metadata JSON NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_skus_product_code (product_id, code),
  KEY idx_skus_product (product_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS service_clients (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  name VARCHAR(64) NOT NULL,
  client_id CHAR(32) NOT NULL,
  secret_hash VARBINARY(32) NOT NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'active',
  last_used_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_clients_client_id (client_id),
  KEY idx_clients_product (product_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS key_templates (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  name VARCHAR(64) NOT NULL,
  quota_kind VARCHAR(24) NOT NULL,
  validity_days INT NULL,
  max_uses BIGINT NULL,
  daily_export_cap INT NOT NULL DEFAULT 20,
  daily_page_cap INT NOT NULL DEFAULT 300,
  max_pages_per_job INT NOT NULL DEFAULT 100,
  status VARCHAR(24) NOT NULL DEFAULT 'active',
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_templates_product (product_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS key_batches (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  sku_id CHAR(26) NOT NULL,
  template_id CHAR(26) NOT NULL,
  quantity INT NOT NULL,
  note VARCHAR(255) NOT NULL DEFAULT '',
  status VARCHAR(24) NOT NULL DEFAULT 'generated',
  created_by CHAR(26) NOT NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_batches_product (product_id, created_at),
  KEY idx_batches_sku (sku_id),
  KEY idx_batches_template (template_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS license_keys (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  batch_id CHAR(26) NOT NULL,
  sku_id CHAR(26) NOT NULL,
  key_hash VARBINARY(32) NOT NULL,
  key_ciphertext VARBINARY(512) NOT NULL,
  key_enc_version SMALLINT NOT NULL DEFAULT 1,
  key_prefix VARCHAR(12) NOT NULL,
  key_last4 CHAR(4) NOT NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'active',
  expires_at DATETIME(3) NULL,
  remaining_uses BIGINT NULL,
  daily_export_cap INT NOT NULL DEFAULT 20,
  daily_page_cap INT NOT NULL DEFAULT 300,
  max_pages_per_job INT NOT NULL DEFAULT 100,
  active_reservation_id CHAR(26) NULL,
  revoked_at DATETIME(3) NULL,
  revoked_by CHAR(26) NULL,
  revoke_reason VARCHAR(64) NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_keys_hash (key_hash),
  KEY idx_keys_product_status (product_id, status, expires_at),
  KEY idx_keys_batch (batch_id),
  KEY idx_keys_prefix (key_prefix),
  KEY idx_keys_last4 (key_last4),
  KEY idx_keys_active_reservation (active_reservation_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS license_daily_usage (
  key_id CHAR(26) NOT NULL,
  usage_date DATE NOT NULL,
  exports INT NOT NULL DEFAULT 0,
  pages INT NOT NULL DEFAULT 0,
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (key_id, usage_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS export_reservations (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  key_id CHAR(26) NOT NULL,
  job_id CHAR(26) NOT NULL,
  idempotency_key VARCHAR(64) NOT NULL,
  pages INT NOT NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'reserved',
  expires_at DATETIME(3) NOT NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  committed_at DATETIME(3) NULL,
  released_at DATETIME(3) NULL,
  release_reason VARCHAR(64) NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_res_idempotency (product_id, idempotency_key),
  UNIQUE KEY uk_res_job (job_id),
  KEY idx_res_key_status (key_id, status),
  KEY idx_res_status_expiry (status, expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS redemptions (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  key_id CHAR(26) NOT NULL,
  reservation_id CHAR(26) NOT NULL,
  job_id CHAR(26) NOT NULL,
  ip VARCHAR(45) NOT NULL DEFAULT '',
  user_agent VARCHAR(512) NOT NULL DEFAULT '',
  pages INT NOT NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'reserved',
  error_code VARCHAR(32) NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_redemptions_job (job_id),
  KEY idx_redemptions_key (key_id, created_at),
  KEY idx_redemptions_status (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS orders (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  order_no VARCHAR(64) NOT NULL,
  sku_id CHAR(26) NULL,
  amount_cents INT NOT NULL DEFAULT 0,
  paid_at DATETIME(3) NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'pending',
  key_id CHAR(26) NULL,
  buyer_note VARCHAR(255) NOT NULL DEFAULT '',
  import_id CHAR(26) NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_orders_no (product_id, order_no),
  KEY idx_orders_status (product_id, status, created_at),
  KEY idx_orders_key (key_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS order_imports (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  filename VARCHAR(255) NOT NULL DEFAULT '',
  total INT NOT NULL DEFAULT 0,
  matched INT NOT NULL DEFAULT 0,
  unmatched INT NOT NULL DEFAULT 0,
  duplicates INT NOT NULL DEFAULT 0,
  status VARCHAR(24) NOT NULL DEFAULT 'preview',
  created_by CHAR(26) NOT NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_order_imports_product (product_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS card_pool_exports (
  id CHAR(26) NOT NULL,
  batch_id CHAR(26) NOT NULL,
  count INT NOT NULL,
  exported_by CHAR(26) NOT NULL,
  ip VARCHAR(45) NOT NULL DEFAULT '',
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_card_exports_batch (batch_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS audit_logs (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL DEFAULT '',
  actor_type VARCHAR(24) NOT NULL,
  actor_id CHAR(26) NOT NULL,
  action VARCHAR(64) NOT NULL,
  target_type VARCHAR(32) NOT NULL DEFAULT '',
  target_id CHAR(26) NOT NULL DEFAULT '',
  before_json JSON NULL,
  after_json JSON NULL,
  ip VARCHAR(45) NOT NULL DEFAULT '',
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_audit_created (created_at),
  KEY idx_audit_target (target_type, target_id),
  KEY idx_audit_actor (actor_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS admin_users (
  id CHAR(26) NOT NULL,
  username VARCHAR(64) NOT NULL,
  password_hash VARCHAR(255) NOT NULL,
  totp_secret_ciphertext VARBINARY(255) NULL,
  role VARCHAR(24) NOT NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'active',
  failed_attempts INT NOT NULL DEFAULT 0,
  locked_until DATETIME(3) NULL,
  last_login_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_admin_username (username)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS system_settings (
  scope VARCHAR(16) NOT NULL,
  product_id CHAR(26) NOT NULL DEFAULT '',
  setting_key VARCHAR(64) NOT NULL,
  setting_value JSON NOT NULL,
  updated_by CHAR(26) NOT NULL DEFAULT '',
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (scope, product_id, setting_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS delivery_channels (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  type VARCHAR(32) NOT NULL,
  config_json JSON NOT NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'active',
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_delivery_product (product_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
