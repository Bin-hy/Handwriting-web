-- 手写业务库初始结构（MySQL 8）

CREATE TABLE IF NOT EXISTS export_jobs (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  reservation_id CHAR(26) NOT NULL,
  key_prefix VARCHAR(12) NOT NULL DEFAULT '',
  idempotency_key VARCHAR(64) NOT NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'queued',
  pages INT NOT NULL,
  input_json JSON NOT NULL,
  error_code VARCHAR(32) NULL,
  error_message VARCHAR(255) NULL,
  pdf_object_key VARCHAR(512) NULL,
  pdf_size_bytes BIGINT NULL,
  worker_id VARCHAR(64) NULL,
  attempts INT NOT NULL DEFAULT 0,
  created_at DATETIME(3) NOT NULL,
  queued_at DATETIME(3) NULL,
  started_at DATETIME(3) NULL,
  finished_at DATETIME(3) NULL,
  expires_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_jobs_idempotency (product_id, idempotency_key),
  KEY idx_jobs_status_created (status, created_at),
  KEY idx_jobs_reservation (reservation_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS job_events (
  id BIGINT NOT NULL AUTO_INCREMENT,
  job_id CHAR(26) NOT NULL,
  status VARCHAR(24) NOT NULL,
  message VARCHAR(255) NOT NULL DEFAULT '',
  created_at DATETIME(3) NOT NULL,
  PRIMARY KEY (id),
  KEY idx_job_events_job (job_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS assets (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  kind VARCHAR(24) NOT NULL,
  object_key VARCHAR(512) NOT NULL,
  sha256 BINARY(32) NOT NULL,
  size_bytes BIGINT NOT NULL,
  mime VARCHAR(128) NOT NULL,
  created_at DATETIME(3) NOT NULL,
  expires_at DATETIME(3) NOT NULL,
  PRIMARY KEY (id),
  KEY idx_assets_product_hash (product_id, sha256),
  KEY idx_assets_expires (expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
