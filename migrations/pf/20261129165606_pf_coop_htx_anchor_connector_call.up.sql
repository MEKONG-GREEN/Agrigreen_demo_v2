-- pf_coop NDC-ANCHOR-SERVICE (#316, ADR-0061 mục 2 bước 1–3): VẾT KIỂM TOÁN mỗi lời gọi của tài khoản dịch vụ App KN
-- (vai kn_anchor_sync) vào bề mặt neo HTX /v1/connector/htx-anchors — tạo neo tạm và tra neo theo MST.
--
-- Một dòng mỗi lời gọi đã qua kiểm vai: thao tác (create | lookup), kết cục (created | replayed | found | not_found, hoặc
-- mã problem khi lỗi — vd cooperative.htx_anchor_mst_taken), MST chuẩn hóa nếu có, neo liên quan, người gọi (sub của tài
-- khoản dịch vụ), khóa idem. Lời gọi thành công ghi cùng giao dịch với dữ liệu; lời gọi lỗi ghi giao dịch riêng.
-- Chỉ ghi thêm (trigger chặn UPDATE/DELETE/TRUNCATE), RLS tenant. Không PII (MST là mã số thuế tổ chức).

SET LOCAL lock_timeout = '5s';

CREATE TABLE pf_coop.htx_anchor_connector_call (
  tenant_id  uuid        NOT NULL,
  id         uuid        NOT NULL,                 -- UUIDv7 (R-11)
  operation  text        NOT NULL CHECK (operation IN ('create', 'lookup')),
  outcome    text        NOT NULL CHECK (outcome ~ '^[a-z][a-z0-9_.]{1,99}$'),
  mst        text        NULL CHECK (mst IS NULL OR mst ~ '^[0-9]{10}(-[0-9]{3})?$'),
  anchor_id  uuid        NULL,
  actor_ref  uuid        NOT NULL,
  idem_key   text        NULL CHECK (idem_key IS NULL OR char_length(idem_key) BETWEEN 1 AND 255),
  called_at  timestamptz NOT NULL,
  PRIMARY KEY (tenant_id, id)
);
CREATE INDEX htx_anchor_connector_call_time ON pf_coop.htx_anchor_connector_call (tenant_id, called_at DESC);
SELECT shared.apply_tenant_rls('pf_coop.htx_anchor_connector_call');

CREATE TRIGGER trg_no_update BEFORE UPDATE ON pf_coop.htx_anchor_connector_call
  FOR EACH ROW EXECUTE FUNCTION shared.fn_immutable();
CREATE TRIGGER trg_no_delete BEFORE DELETE ON pf_coop.htx_anchor_connector_call
  FOR EACH ROW EXECUTE FUNCTION shared.fn_immutable();
CREATE TRIGGER trg_no_truncate BEFORE TRUNCATE ON pf_coop.htx_anchor_connector_call
  FOR EACH STATEMENT EXECUTE FUNCTION shared.fn_immutable();

REVOKE ALL ON pf_coop.htx_anchor_connector_call FROM PUBLIC;
GRANT SELECT, INSERT ON pf_coop.htx_anchor_connector_call TO r_cooperative;
