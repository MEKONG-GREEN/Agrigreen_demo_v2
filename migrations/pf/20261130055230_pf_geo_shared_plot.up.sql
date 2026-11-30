-- pf_geo NDC-GEO-PLOT-IMPORT (#319; ADR-0061 mục 3, bổ sung 30/11/2026): LỚP HÌNH HỌC DÙNG CHUNG CỦA LÕI.
--
-- Thửa gốc của HTX thuộc hệ HTX (pf_coop), thửa KN của HTX tạm ở APP_KN. Khi được phép, các hệ ĐẨY hình học xuống lõi qua
-- POST /v1/connector/geo/plot-imports (tài khoản dịch vụ vai kn_plot_import → nguồn kn, htx_plot_import → nguồn htx); lõi
-- không đọc bảng của hệ nào. Chỉ nhận cho neo HTX đã nhận quyền (sổ định danh ở pf/party, đọc qua cổng partyport.HTXAnchors).
--   shared_plot         một dòng mỗi thửa đã nhập: nguồn + mã thửa nguồn duy nhất trong tenant (nhập lại không tạo trùng),
--                       neo và Nút hiện hành của neo lúc nhập, hình hợp lệ (ST_IsValid), diện tích nguồn khai và diện tích
--                       trắc địa tính trong DB, xã chứa điểm trong thửa (phạm vi đọc của lớp bản đồ chung). Chuyển một lần:
--                       không UPDATE/DELETE/TRUNCATE.
--   shared_plot_import  biên bản đối soát + vết kiểm toán của MỖI lời gọi (cả lời gọi bị từ chối cả lô): kết cục hoặc mã
--                       problem, số thửa và tổng diện tích nhận / nhập mới / đã có / từ chối, danh sách từ chối kèm lý do.
-- RLS p_tenant. Không PII: người gọi chỉ là actor_ref; mã thửa nguồn là định danh kỹ thuật của hệ nguồn.

SET LOCAL lock_timeout = '5s';

CREATE TABLE pf_geo.shared_plot (
  tenant_id        uuid                         NOT NULL,
  id               uuid                         NOT NULL,     -- UUIDv7
  source           text                         NOT NULL CHECK (source IN ('kn', 'htx')),
  source_ref       text                         NOT NULL CHECK (source_ref ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$'),
  anchor_id        uuid                         NOT NULL,     -- pf_party.htx_anchor (UUID thuần, R-06)
  org_ref          uuid                         NOT NULL,     -- Nút hiện hành của neo lúc nhập
  geom             geometry(MultiPolygon, 4326) NOT NULL CHECK (ST_IsValid(geom)),
  point_count      integer                      NOT NULL CHECK (point_count >= 3),
  declared_area_ha numeric(14,4)                NOT NULL CHECK (declared_area_ha > 0),
  area_ha          numeric(14,4)                NOT NULL CHECK (area_ha > 0),   -- trắc địa, tính trong DB
  commune_code     text                         NULL,
  import_id        uuid                         NOT NULL,
  actor_ref        uuid                         NOT NULL,
  imported_at      timestamptz                  NOT NULL,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (tenant_id, source, source_ref)
);
CREATE INDEX shared_plot_anchor  ON pf_geo.shared_plot (tenant_id, anchor_id);
CREATE INDEX shared_plot_commune ON pf_geo.shared_plot (tenant_id, commune_code);
CREATE INDEX shared_plot_geom    ON pf_geo.shared_plot USING gist (geom);
SELECT shared.apply_tenant_rls('pf_geo.shared_plot');

CREATE TABLE pf_geo.shared_plot_import (
  tenant_id             uuid          NOT NULL,
  id                    uuid          NOT NULL,     -- UUIDv7 = import_id của thửa nhập mới
  source                text          NOT NULL CHECK (source IN ('kn', 'htx')),
  anchor_id             uuid          NULL,
  outcome               text          NOT NULL CHECK (outcome ~ '^[a-z][a-z0-9_.]{1,99}$'),  -- completed | mã problem
  received              integer       NOT NULL CHECK (received >= 0),
  accepted              integer       NOT NULL CHECK (accepted >= 0),
  replayed              integer       NOT NULL CHECK (replayed >= 0),
  rejected              integer       NOT NULL CHECK (rejected >= 0),
  received_area_ha      numeric(18,4) NOT NULL CHECK (received_area_ha >= 0),
  accepted_area_ha      numeric(18,4) NOT NULL CHECK (accepted_area_ha >= 0),
  replayed_area_ha      numeric(18,4) NOT NULL CHECK (replayed_area_ha >= 0),
  rejected_area_ha      numeric(18,4) NOT NULL CHECK (rejected_area_ha >= 0),
  accepted_geom_area_ha numeric(18,4) NOT NULL CHECK (accepted_geom_area_ha >= 0),
  rejections            jsonb         NOT NULL CHECK (jsonb_typeof(rejections) = 'array'),
  actor_ref             uuid          NOT NULL,
  idem_key              text          NULL CHECK (idem_key IS NULL OR char_length(idem_key) BETWEEN 1 AND 255),
  called_at             timestamptz   NOT NULL,
  PRIMARY KEY (tenant_id, id),
  CHECK (received = accepted + replayed + rejected),
  CHECK (received_area_ha = accepted_area_ha + replayed_area_ha + rejected_area_ha),
  -- lời gọi bị từ chối cả lô (neo lạ, chưa nhận quyền, lỗi đầu vào) không nhập gì: chỉ kết cục, không số đếm
  CHECK (outcome = 'completed' OR (received = 0 AND rejections = '[]'::jsonb))
);
CREATE INDEX shared_plot_import_time ON pf_geo.shared_plot_import (tenant_id, called_at DESC);
SELECT shared.apply_tenant_rls('pf_geo.shared_plot_import');

CREATE TRIGGER trg_no_update BEFORE UPDATE ON pf_geo.shared_plot
  FOR EACH ROW EXECUTE FUNCTION shared.fn_immutable();
CREATE TRIGGER trg_no_delete BEFORE DELETE ON pf_geo.shared_plot
  FOR EACH ROW EXECUTE FUNCTION shared.fn_immutable();
CREATE TRIGGER trg_no_truncate BEFORE TRUNCATE ON pf_geo.shared_plot
  FOR EACH STATEMENT EXECUTE FUNCTION shared.fn_immutable();
CREATE TRIGGER trg_no_update BEFORE UPDATE ON pf_geo.shared_plot_import
  FOR EACH ROW EXECUTE FUNCTION shared.fn_immutable();
CREATE TRIGGER trg_no_delete BEFORE DELETE ON pf_geo.shared_plot_import
  FOR EACH ROW EXECUTE FUNCTION shared.fn_immutable();
CREATE TRIGGER trg_no_truncate BEFORE TRUNCATE ON pf_geo.shared_plot_import
  FOR EACH STATEMENT EXECUTE FUNCTION shared.fn_immutable();

REVOKE ALL ON pf_geo.shared_plot, pf_geo.shared_plot_import FROM PUBLIC;
GRANT SELECT, INSERT ON pf_geo.shared_plot, pf_geo.shared_plot_import TO r_geo;
