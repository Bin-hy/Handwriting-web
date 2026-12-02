-- 售出库存：sold_at 只影响卡密池库存，不改变额度状态。
ALTER TABLE license_keys
  ADD COLUMN sold_at DATETIME(3) NULL,
  ADD COLUMN sold_source VARCHAR(16) NOT NULL DEFAULT '',
  ADD COLUMN sold_order_id CHAR(26) NULL,
  ADD KEY idx_keys_batch_sold (batch_id, sold_at);
