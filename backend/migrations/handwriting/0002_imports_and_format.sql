-- Web 文档导入与 PNG 导出（MySQL 8）

ALTER TABLE export_jobs ADD COLUMN format VARCHAR(16) NOT NULL DEFAULT 'pdf' AFTER pages;

CREATE TABLE IF NOT EXISTS import_jobs (
  id CHAR(26) NOT NULL,
  product_id CHAR(26) NOT NULL,
  idempotency_key VARCHAR(64) NOT NULL,
  status VARCHAR(24) NOT NULL DEFAULT 'queued',
  stage VARCHAR(24) NULL,
  input_object_key VARCHAR(512) NOT NULL,
  input_kind VARCHAR(8) NOT NULL,
  extract_regions TINYINT NOT NULL DEFAULT 0,
  pages_count INT NULL,
  pages_json JSON NULL,
  regions_json MEDIUMTEXT NULL,
  omml_count INT NOT NULL DEFAULT 0,
  error_code VARCHAR(32) NULL,
  error_message VARCHAR(255) NULL,
  worker_id VARCHAR(64) NULL,
  attempts INT NOT NULL DEFAULT 0,
  created_at DATETIME(3) NOT NULL,
  queued_at DATETIME(3) NULL,
  started_at DATETIME(3) NULL,
  finished_at DATETIME(3) NULL,
  expires_at DATETIME(3) NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_import_idempotency (product_id, idempotency_key),
  KEY idx_import_status_created (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
