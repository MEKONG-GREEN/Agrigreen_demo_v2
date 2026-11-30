-- pf_party NDC-SHARE-FIELD-SCOPE (#317; ADR-0061 mục 2 bước 4–6, phụ lục A): cấp quyền hồ sơ HTX theo nhóm trường.
--
-- HTX (qua đơn vị chủ = tenant lưu ký) cấp cho bên nhận (App KN) quyền đọc hồ sơ của CHÍNH HTX đó theo nhóm trường
-- của phụ lục A. Bên nhận đọc qua API GET /v1/shared/htx-profiles (pf/party): nhóm 0 (định danh) luôn có với mọi cấp
-- quyền đã từng duyệt; nhóm 1–3 chỉ khi cấp quyền đang hiệu lực và có nhóm đó; thu hồi → lần đọc kế tiếp chỉ nhóm 0.
--
-- 1. Loại cấp quyền mới htx_profile (lớp partner, ADR-0020 "thêm loại = migration mới"): nới CHECK của sổ
--    share_grant_event như pf 000046, 000080, 000120. Không sửa dòng nào đã ghi (RB-1, R-25).
-- 2. Sổ phụ điều khoản share_grant_terms thêm phạm vi trường (NULL được — cấp quyền khác giữ NULL; ADR-0012:
--    register_ledger_columns để verify_chain băm lại dòng cũ):
--      field_subject_ref  Nút HTX (pf_party.org kind = cooperative của tenant bên cấp) — chủ thể của hồ sơ chia sẻ
--      field_groups       nhóm trường: profile (nhóm 1), production (nhóm 2 — chỉ tổng hợp theo HTX),
--                         representative, plots (nhóm 3 — từng mục HTX tích chọn)
--    Ghi cùng giao dịch với dòng 'proposed' (seq = 1, không đổi sau đề xuất — đổi phạm vi = cấp quyền mới).
-- 3. Bảng chiếu share_grant (bên cấp) mang hai cột tương ứng. Bên nhận tra share_grant_inbound (kinds có htx_profile)
--    rồi đọc phạm vi ở bảng chiếu bên cấp khi kiểm hai phía — bảng chiếu bên nhận không thêm cột.
--
-- Không dữ liệu cá nhân (R-04): chỉ mã tham chiếu và tên nhóm. Không bảng, vai hay quyền mới.

SET LOCAL lock_timeout = '5s';

-- ---------------------------------------------------------------------------
-- 1. Loại htx_profile
-- ---------------------------------------------------------------------------
ALTER TABLE pf_party.share_grant_event DROP CONSTRAINT share_grant_event_kinds_check;
ALTER TABLE pf_party.share_grant_event ADD CONSTRAINT share_grant_event_kinds_check
  CHECK (cardinality(kinds) <= 16 AND kinds <@ ARRAY[
    'cooperative_directory', 'plot_directory', 'season_harvest_dates', 'htx_collection_responses',
    'waterway_routes',
    'valve_hub', 'valve_collection', 'valve_mrv_evidence',
    'dp_collection_volume', 'dp_hub_capacity', 'dp_mrv_package_status',
    'htx_profile']::text[]) NOT VALID;
ALTER TABLE pf_party.share_grant_event VALIDATE CONSTRAINT share_grant_event_kinds_check;

-- ---------------------------------------------------------------------------
-- 2. Sổ phụ điều khoản: phạm vi trường
-- ---------------------------------------------------------------------------
ALTER TABLE pf_party.share_grant_terms
  ADD COLUMN field_subject_ref uuid   NULL,
  ADD COLUMN field_groups      text[] NULL;
SELECT shared.register_ledger_columns('pf_party.share_grant_terms', ARRAY['field_subject_ref', 'field_groups']);
ALTER TABLE pf_party.share_grant_terms ADD CONSTRAINT share_grant_terms_fields
  CHECK ((field_subject_ref IS NULL) = (field_groups IS NULL)
         AND (field_groups IS NULL OR (cardinality(field_groups) BETWEEN 1 AND 4
              AND field_groups <@ ARRAY['profile', 'production', 'representative', 'plots']::text[]))
         AND (field_groups IS NULL OR (grant_class = 'partner' AND purpose_code IS NOT NULL AND basis_ref IS NOT NULL))) NOT VALID;
ALTER TABLE pf_party.share_grant_terms VALIDATE CONSTRAINT share_grant_terms_fields;

-- ---------------------------------------------------------------------------
-- 3. Bảng chiếu share_grant
-- ---------------------------------------------------------------------------
ALTER TABLE pf_party.share_grant
  ADD COLUMN field_subject_ref uuid   NULL,
  ADD COLUMN field_groups      text[] NULL;
ALTER TABLE pf_party.share_grant ADD CONSTRAINT share_grant_fields
  CHECK ((field_subject_ref IS NULL) = (field_groups IS NULL)
         AND (field_groups IS NULL OR kinds = ARRAY['htx_profile']::text[])) NOT VALID;
ALTER TABLE pf_party.share_grant VALIDATE CONSTRAINT share_grant_fields;
CREATE INDEX share_grant_field_subject ON pf_party.share_grant (tenant_id, field_subject_ref) WHERE field_subject_ref IS NOT NULL;
