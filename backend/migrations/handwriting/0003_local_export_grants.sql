-- Web 本地导出授权（MySQL 8）

CREATE TABLE IF NOT EXISTS local_export_grants (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  reservation_id CHAR(26) NOT NULL,
  job_id CHAR(26) NOT NULL,
  key_prefix VARCHAR(16) NOT NULL,
  key_hash CHAR(64) NOT NULL,
  idempotency_key VARCHAR(64) NOT NULL,
  pages INT NOT NULL,
  format VARCHAR(16) NOT NULL,
  token_hash CHAR(64) NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'authorized',
  expires_at DATETIME(3) NOT NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  UNIQUE KEY uk_local_grant_idem (product_id, idempotency_key),
  UNIQUE KEY uk_local_grant_res (reservation_id),
  KEY idx_local_grant_status_expiry (status, expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
