-- pf/geo NDC-CORE-DECOUPLE (#322; báo cáo #324 D-12): view lõi pf_geo_pub.v1_layer_geometry (pf 000124) chỉ còn hình
-- học của lõi (facility_event — kho/hub). Hai nhánh plot_boundary, cooperative_boundary đọc bảng HTX pf_coop (W3.3,
-- view bám OID) — hệ HTX công bố chúng ở pf_cooperative_pub.v1_boundary_geometry (migration trước). Giữ nguyên tên và
-- cột hợp đồng (tenant_id, kind, id, geojson); view lõi không còn phụ thuộc bảng pf_coop.
SET LOCAL lock_timeout = '5s';

CREATE OR REPLACE VIEW pf_geo_pub.v1_layer_geometry AS
  SELECT tenant_id, 'facility_event'::text AS kind, id, ST_AsGeoJSON(geom, 7) AS geojson
    FROM pf_geo.facility_event WHERE geom IS NOT NULL;
