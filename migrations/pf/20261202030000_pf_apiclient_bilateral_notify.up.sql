-- pf_apiclient NDC-MKG-VALVE-BILATERAL-NOTIFY (#338, issue con của #337/#330): thông báo quản lý HTX khi MKG ghi lịch gom /
-- bảng kê vào sổ song phương ở lõi (pf 20261201030000). MKG ghi trong giao dịch ở tenant MKG; thông báo phải ở tenant
-- CHỦ của cặp. Không nới RLS của shared.outbox, không hàm SECURITY DEFINER, không quyền ghi chéo tenant: job lõi
-- apiclient_bilateral_notify chạy dưới CHÍNH tenant chủ (app.tenant_id = tenant chủ, app.node_id = Nút HTX — nhánh HTX
-- sẵn có của chính sách hai bên), đọc bản ghi mới của cặp sau con trỏ, ghi sự kiện vào outbox của tenant chủ và nâng
-- con trỏ trong CÙNG giao dịch (không mất, không trùng).
--
--   * bilateral_notify_cursor: seq cuối đã phát của từng cặp (stream 'pair:<pair_id>' của sổ). Bảng trạng thái theo
--     tenant (shared.apply_tenant_rls), r_apiclient SELECT/INSERT/UPDATE, không DELETE.
--   * Khởi tạo con trỏ = last_seq hiện có của từng cặp (shared.chain_head): bản ghi trước gói này đã hiện ở màn thu gom,
--     không báo hồi tố. Vai migration NOBYPASSRLS → ghi từng dòng với app.tenant_id của tenant chủ.
--   * ag_ops_jobs (BYPASSRLS, tìm việc của job định kỳ — mẫu pf 000114) chỉ đọc hai cột định danh (tenant_id,
--     htx_node_id) của bilateral_pair_event để biết (tenant chủ, Nút HTX) nào có cặp; không nội dung, không quyền ghi.
SET LOCAL lock_timeout = '5s';

CREATE TABLE pf_apiclient.bilateral_notify_cursor (
  tenant_id   uuid        NOT NULL,            -- tenant CHỦ của cặp
  pair_id     uuid        NOT NULL,
  last_seq    bigint      NOT NULL CHECK (last_seq >= 0),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, pair_id)
);
SELECT shared.apply_tenant_rls('pf_apiclient.bilateral_notify_cursor');

DO $$
DECLARE
  h      shared.chain_head;
  heads  shared.chain_head[];
  prev_t text := current_setting('app.tenant_id', true);
BEGIN
  heads := ARRAY(SELECT x FROM shared.chain_head x WHERE x.ledger = 'pf_apiclient.bilateral_record' ORDER BY x.tenant_id, x.stream_key);
  FOREACH h IN ARRAY heads LOOP
    PERFORM set_config('app.tenant_id', h.tenant_id::text, true);
    INSERT INTO pf_apiclient.bilateral_notify_cursor (tenant_id, pair_id, last_seq)
      VALUES (h.tenant_id, substr(h.stream_key, 6)::uuid, h.last_seq);
  END LOOP;
  PERFORM set_config('app.tenant_id', coalesce(prev_t, ''), true);
END $$;

REVOKE ALL ON pf_apiclient.bilateral_notify_cursor FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE ON pf_apiclient.bilateral_notify_cursor TO r_apiclient;

GRANT USAGE ON SCHEMA pf_apiclient TO ag_ops_jobs;
GRANT SELECT (tenant_id, htx_node_id) ON pf_apiclient.bilateral_pair_event TO ag_ops_jobs;
