-- pf/cooperative NDC-CORE-DECOUPLE (#322; ADR-0061 bổ sung 30/11/2026, báo cáo #324 D-12): hệ HTX CÔNG BỐ sổ thửa và
-- hình học ranh giới thửa/HTX của chính mình. Từ W3.3 (pf 000132) các bảng nguồn ở pf_coop nhưng view vẫn mang tên lõi
-- pf_geo_pub.* (view bám OID) — lõi đang công bố dữ liệu HTX dưới tên của mình.
--
--   v1_plot_event, v1_plot_boundary  chuyển nguyên view từ pf_geo_pub sang pf_cooperative_pub (ALTER TABLE … SET SCHEMA
--                                    như W3.3 — PostgreSQL áp cho view): giữ OID, tên, cột hợp đồng. Không DROP.
--   v1_boundary_geometry             mới — hai loại hình học HTX trước nằm trong pf_geo_pub.v1_layer_geometry (cùng cột);
--                                    view lõi đó chỉ còn nhánh facility_event (migration pf/geo kế tiếp).
--
-- pf/metrics (lõi) nhận các số liệu này qua cổng metricsport.Source/GeometryResolver do hệ HTX cài (đọc view này bằng
-- vai r_cooperative ∈ r_cooperative_pub), không đọc view của hệ HTX. Chủ view là vai migration (NOBYPASSRLS), bảng
-- nguồn FORCE RLS: bên đọc phải ở ngữ cảnh tenant.
SET LOCAL lock_timeout = '5s';

ALTER TABLE pf_geo_pub.v1_plot_event SET SCHEMA pf_cooperative_pub;
ALTER TABLE pf_geo_pub.v1_plot_boundary SET SCHEMA pf_cooperative_pub;
REVOKE ALL ON pf_cooperative_pub.v1_plot_event, pf_cooperative_pub.v1_plot_boundary FROM r_geo_pub;

CREATE VIEW pf_cooperative_pub.v1_boundary_geometry AS
  SELECT tenant_id, 'plot_boundary'::text AS kind, id, ST_AsGeoJSON(geom, 7) AS geojson
    FROM pf_coop.plot_boundary WHERE geom IS NOT NULL
  UNION ALL
  SELECT tenant_id, 'cooperative_boundary'::text, id, ST_AsGeoJSON(geom, 7)
    FROM pf_coop.cooperative_boundary WHERE geom IS NOT NULL;

REVOKE ALL ON pf_cooperative_pub.v1_plot_event, pf_cooperative_pub.v1_plot_boundary,
  pf_cooperative_pub.v1_boundary_geometry FROM PUBLIC;
GRANT SELECT ON pf_cooperative_pub.v1_plot_event, pf_cooperative_pub.v1_plot_boundary,
  pf_cooperative_pub.v1_boundary_geometry TO r_cooperative_pub;
