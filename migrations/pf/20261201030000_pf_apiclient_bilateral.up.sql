-- pf_apiclient NDC-MKG-VALVE-BILATERAL (#330; báo cáo #324 D-01, D-21, D-30; ADR-0061 bổ sung 30/11/2026, ADR-0034): SỔ
-- SONG PHƯƠNG MKG ↔ HTX ra LÕI CHUNG — module pf/apiclient (Public API + cổng tích hợp), thay chủ cũ pf/cooperative
-- (pf_coop.bilateral_*, pf 000135, hệ HTX). Lõi là nơi trung lập để hai bên cùng nhìn (ADR-0034 bối cảnh): MKG (bên a)
-- ghi và đọc qua cổng tích hợp, HTX (bên b) ghi xác nhận/phản đối qua port lõi apiclientport.BilateralHTX. Đây là đường
-- DUY NHẤT của lịch gom, bảng kê, phản hồi — van collection_* (pf 000040) thôi nhận ghi ở pf 20261201030003.
--
-- Lược đồ giữ đúng cột của pf 000135 (bản ghi chép một lần ở pf 20261201030001 giữ seq của từng cặp), thêm:
--   origin_recorded_at  recorded_at ở sổ cũ của bản ghi chép (fn_chain chỉ nhận recorded_at = now()). Ngày nghiệp vụ của
--                       tổng kiểm bilateral_day.v1 = coalesce(origin_recorded_at, recorded_at): ngày cũ không đổi.
--
-- CHÍNH SÁCH (một chính sách, tên p_tenant — shared.v_missing_rls): biểu thức hai bên của ADR-0034 §3 (như pf 000135)
-- cộng MỘT nhánh chỉ đọc cho sản phẩm k-ẩn danh collection_volume và nguồn ô thô collection_volume_by_commune tính ở lõi
-- (D-01; sửa đổi có chủ đích ADR-0034 §5, ghi ở ADR): tenant chủ thấy roll_count_statement khi module đặt
-- app.bilateral_read = 'aggregate' trong giao dịch. Nhánh này không có ở WITH CHECK. Chỉ r_apiclient có quyền bảng.
--
-- Không UPDATE/DELETE (R-25). Không dữ liệu cá nhân (R-04).
SET LOCAL lock_timeout = '5s';

-- ---------------------------------------------------------------------------
-- 1. Vòng đời cặp
-- ---------------------------------------------------------------------------
CREATE TABLE pf_apiclient.bilateral_pair_event (
  id                     uuid        NOT NULL,
  tenant_id              uuid        NOT NULL,            -- tenant CHỦ của bên HTX
  stream_key             text        NOT NULL,            -- 'pair:<pair_id>'
  seq                    bigint      NOT NULL,
  pair_id                uuid        NOT NULL,            -- UUIDv5(counterparty_tenant_id, htx_node_id) — apiclient/port.PairID
  htx_node_id            uuid        NOT NULL,
  counterparty_tenant_id uuid        NOT NULL,            -- tenant MKG
  author_side            text        NOT NULL CHECK (author_side IN ('a', 'b')),
  action                 text        NOT NULL CHECK (action IN ('established', 'terminated')),
  reason                 text        NULL CHECK (reason IS NULL OR char_length(reason) BETWEEN 10 AND 500),
  event_time             timestamptz NOT NULL,
  recorded_at            timestamptz NOT NULL DEFAULT now(),
  origin_recorded_at     timestamptz NULL,                -- chỉ bản ghi chép từ pf_coop
  supersedes_id          uuid        NULL,
  correction_reason      text        NULL,
  actor_ref              uuid        NOT NULL,
  device_id              text        NULL,
  idem_key               text        NOT NULL,            -- 'pair:<pair_id>:<n>'
  rule_version           text        NOT NULL,
  prev_hash              bytea       NOT NULL,
  row_hash               bytea       NOT NULL,
  PRIMARY KEY (id, recorded_at),
  CHECK (counterparty_tenant_id <> tenant_id),
  CHECK (action = 'terminated' OR author_side = 'b'),
  CHECK ((action = 'terminated') = (reason IS NOT NULL)),
  CHECK ((supersedes_id IS NULL) = (correction_reason IS NULL))
) PARTITION BY RANGE (recorded_at);
CREATE INDEX bilateral_pair_event_pair ON pf_apiclient.bilateral_pair_event (pair_id, seq);
CREATE INDEX bilateral_pair_event_cp   ON pf_apiclient.bilateral_pair_event (counterparty_tenant_id, htx_node_id);
CREATE INDEX bilateral_pair_event_htx  ON pf_apiclient.bilateral_pair_event (tenant_id, htx_node_id);
SELECT shared.apply_ledger('pf_apiclient.bilateral_pair_event', 'pf_apiclient.bilateral_pair_event');

-- ---------------------------------------------------------------------------
-- 2. Bản ghi song phương
-- ---------------------------------------------------------------------------
CREATE TABLE pf_apiclient.bilateral_record (
  id                     uuid        NOT NULL,
  tenant_id              uuid        NOT NULL,            -- tenant CHỦ của bên HTX
  stream_key             text        NOT NULL,            -- 'pair:<pair_id>'
  seq                    bigint      NOT NULL,            -- thứ tự trong cặp (fn_chain, liên tục)
  pair_id                uuid        NOT NULL,
  htx_node_id            uuid        NOT NULL,
  counterparty_tenant_id uuid        NOT NULL,
  contract               text        NOT NULL CHECK (contract IN ('collection_schedule', 'roll_count_statement', 'htx_roll_confirmation')),
  contract_version       integer     NOT NULL CHECK (contract_version >= 1),
  record_ref             text        NOT NULL CHECK (char_length(record_ref) BETWEEN 1 AND 200),
  business_key           text        NOT NULL CHECK (char_length(business_key) BETWEEN 1 AND 400),
  payload                jsonb       NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
  payload_sha256         text        NOT NULL CHECK (payload_sha256 ~ '^[0-9a-f]{64}$'),
  author_side            text        NOT NULL CHECK (author_side IN ('a', 'b')),
  channel                text        NOT NULL CHECK (channel IN ('api', 'file', 'app')),
  client_id              uuid        NULL,
  batch_id               uuid        NULL,
  item_index             integer     NULL CHECK (item_index IS NULL OR item_index >= 0),
  event_time             timestamptz NOT NULL,
  recorded_at            timestamptz NOT NULL DEFAULT now(),
  origin_recorded_at     timestamptz NULL,                -- chỉ bản ghi chép từ pf_coop
  supersedes_id          uuid        NULL,
  correction_reason      text        NULL,
  actor_ref              uuid        NOT NULL,
  device_id              text        NULL,
  idem_key               text        NOT NULL,
  rule_version           text        NOT NULL,
  prev_hash              bytea       NOT NULL,
  row_hash               bytea       NOT NULL,
  PRIMARY KEY (id, recorded_at),
  CHECK (counterparty_tenant_id <> tenant_id),
  CHECK ((author_side = 'b') = (contract = 'htx_roll_confirmation')),
  CHECK ((author_side = 'a') = (client_id IS NOT NULL AND batch_id IS NOT NULL AND item_index IS NOT NULL)),
  CHECK ((author_side = 'a') = (channel IN ('api', 'file'))),
  CHECK ((supersedes_id IS NULL) = (correction_reason IS NULL))
) PARTITION BY RANGE (recorded_at);
CREATE INDEX bilateral_record_pair ON pf_apiclient.bilateral_record (pair_id, seq);
CREATE INDEX bilateral_record_key  ON pf_apiclient.bilateral_record (pair_id, contract, contract_version, business_key);
CREATE INDEX bilateral_record_cp   ON pf_apiclient.bilateral_record (counterparty_tenant_id, contract, recorded_at);
CREATE INDEX bilateral_record_htx  ON pf_apiclient.bilateral_record (tenant_id, htx_node_id, recorded_at);
CREATE INDEX bilateral_record_agg  ON pf_apiclient.bilateral_record (tenant_id, contract, recorded_at);
SELECT shared.apply_ledger('pf_apiclient.bilateral_record', 'pf_apiclient.bilateral_record');

-- ---------------------------------------------------------------------------
-- 3. Chính sách hai bên (ADR-0034 §3) — ALTER biểu thức của p_tenant mặc định (không DROP: migratecheck RB-2).
-- ---------------------------------------------------------------------------
ALTER POLICY p_tenant ON pf_apiclient.bilateral_pair_event
  USING (
    (tenant_id = shared.current_tenant() AND htx_node_id = k_ref.ctx_uuid('app.node_id'))
    OR counterparty_tenant_id = shared.current_tenant())
  WITH CHECK (
    (author_side = 'b' AND tenant_id = shared.current_tenant() AND htx_node_id = k_ref.ctx_uuid('app.node_id'))
    OR (author_side = 'a' AND counterparty_tenant_id = shared.current_tenant()));

ALTER POLICY p_tenant ON pf_apiclient.bilateral_record
  USING (
    (tenant_id = shared.current_tenant() AND htx_node_id = k_ref.ctx_uuid('app.node_id'))
    OR counterparty_tenant_id = shared.current_tenant()
    OR (tenant_id = shared.current_tenant() AND contract = 'roll_count_statement'
        AND k_ref.ctx_text('app.bilateral_read') = 'aggregate'))
  WITH CHECK (
    (author_side = 'b' AND tenant_id = shared.current_tenant() AND htx_node_id = k_ref.ctx_uuid('app.node_id'))
    OR (author_side = 'a' AND counterparty_tenant_id = shared.current_tenant()));

-- ---------------------------------------------------------------------------
-- 4. Quyền: chỉ vai nhóm của module chủ; sổ chỉ SELECT, INSERT (R-05, R-20)
-- ---------------------------------------------------------------------------
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'r_apiclient' AND NOT rolcanlogin) THEN
    RAISE EXCEPTION 'thiếu vai nhóm r_apiclient (NOLOGIN) — chạy cmd/migrate bootstrap trước migrate up (ADR-0028)';
  END IF;
END $$;
REVOKE ALL ON pf_apiclient.bilateral_pair_event, pf_apiclient.bilateral_record FROM PUBLIC;
GRANT SELECT, INSERT ON pf_apiclient.bilateral_pair_event, pf_apiclient.bilateral_record TO r_apiclient;
