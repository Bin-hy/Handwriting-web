-- 字体素材目录（license DB）
-- source: builtin（Go API 内置文件）/ managed（COS 托管）
-- status: draft / published / offline

CREATE TABLE IF NOT EXISTS font_assets (
  id VARCHAR(64) NOT NULL,
  name VARCHAR(128) NOT NULL,
  family VARCHAR(128) NOT NULL DEFAULT '',
  tags JSON NULL,
  license_name VARCHAR(255) NOT NULL,
  license_url VARCHAR(512) NOT NULL DEFAULT '',
  license_spdx VARCHAR(64) NOT NULL DEFAULT '',
  source VARCHAR(16) NOT NULL DEFAULT 'managed',
  status VARCHAR(16) NOT NULL DEFAULT 'draft',
  file_key VARCHAR(512) NULL,
  file_name VARCHAR(255) NULL,
  file_sha256 CHAR(64) NULL,
  file_size BIGINT NOT NULL DEFAULT 0,
  preview_key VARCHAR(512) NULL,
  preview_sha256 CHAR(64) NULL,
  sort_order INT NOT NULL DEFAULT 0,
  published_at DATETIME(3) NULL,
  created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (id),
  KEY idx_font_assets_status (status, sort_order),
  KEY idx_font_assets_updated (updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
