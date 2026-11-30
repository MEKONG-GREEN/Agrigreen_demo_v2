-- pf/cooperative NDC-SHARE-FIELD-SCOPE (#317; ADR-0061 phụ lục A, bổ sung 30/11/2026): hệ HTX CÔNG BỐ phần hồ sơ dùng
-- chung xuống lõi. Lõi (pf/party, GET /v1/shared/htx-profiles) chỉ đọc các view này sau khi gác bằng share_grant loại
-- htx_profile — không đọc bảng pf_coop. Chỉ thêm view; không ghi dữ liệu, không đổi RLS/sổ. Chủ view là vai migration
-- (NOBYPASSRLS), nguồn FORCE RLS: bên đọc vẫn phải ở ngữ cảnh tenant bên cấp.
--
--   v1_shared_profiles     nhóm 1 — hồ sơ HTX do HTX khai + số nông hộ xã viên đang hoạt động (chỉ số đếm)
--   v1_shared_plot_totals  nhóm 2 — số thửa và tổng diện tích thửa đang dùng (status ≠ retired) theo HTX
--   v1_shared_open_seasons nhóm 2 — vụ đang mở gộp theo HTX × vụ × năm × giống; KHÔNG household_ref, plot_ref
-- Nhóm 3 "plots" dùng hợp đồng sẵn có v1_plots; nhóm 0 tạm dùng v1_confirmations (tới khi sổ định danh ở lõi — #316).
SET LOCAL lock_timeout = '5s';

CREATE VIEW pf_cooperative_pub.v1_shared_profiles WITH (security_barrier=true) AS
  WITH members AS (
    SELECT m.tenant_id,m.org_ref,count(*)::bigint AS member_households
    FROM pf_coop.household_membership m
    JOIN pf_coop.household h ON h.tenant_id=m.tenant_id AND h.household_ref=m.household_ref
    WHERE m.until_date IS NULL AND h.active
    GROUP BY m.tenant_id,m.org_ref
  )
  SELECT c.tenant_id,c.org_ref,c.head_office,c.established_on,c.area_ha,
    ST_Y(c.location)::numeric(10,7) AS lat,ST_X(c.location)::numeric(10,7) AS lon,
    coalesce(m.member_households,0)::bigint AS member_households,c.updated_at
  FROM pf_coop.cooperative c
  LEFT JOIN members m ON m.tenant_id=c.tenant_id AND m.org_ref=c.org_ref;

CREATE VIEW pf_cooperative_pub.v1_shared_plot_totals WITH (security_barrier=true) AS
  SELECT tenant_id,cooperative_ref,count(*)::bigint AS plot_count,sum(area_ha) AS plot_area_ha
  FROM pf_coop.plot
  WHERE cooperative_ref IS NOT NULL AND status <> 'retired'
  GROUP BY tenant_id,cooperative_ref;

CREATE VIEW pf_cooperative_pub.v1_shared_open_seasons WITH (security_barrier=true) AS
  SELECT s.tenant_id,s.cooperative_ref,s.season_code,s.season_year,s.variety_code,
    count(*)::bigint AS seasons,sum(s.area_ha) AS area_ha,
    min(s.sowing_date) AS first_sowing_date,max(s.expected_harvest_date) AS last_expected_harvest_date,
    sum(y.expected_kg) AS expected_kg,sum(y.actual_kg) AS actual_kg,
    coalesce(sum(y.sop_steps),0)::bigint AS sop_steps,coalesce(sum(y.sop_steps_done),0)::bigint AS sop_steps_done
  FROM pf_coop.season_current s
  LEFT JOIN pf_coop.yield_summary y ON y.tenant_id=s.tenant_id AND y.season_ref=s.season_ref
  WHERE s.status='open'
  GROUP BY s.tenant_id,s.cooperative_ref,s.season_code,s.season_year,s.variety_code;

REVOKE ALL ON pf_cooperative_pub.v1_shared_profiles,pf_cooperative_pub.v1_shared_plot_totals,
  pf_cooperative_pub.v1_shared_open_seasons FROM PUBLIC;
GRANT SELECT ON pf_cooperative_pub.v1_shared_profiles,pf_cooperative_pub.v1_shared_plot_totals,
  pf_cooperative_pub.v1_shared_open_seasons TO r_cooperative_pub;
