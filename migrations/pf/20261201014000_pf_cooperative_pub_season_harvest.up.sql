-- pf/cooperative NDC-MKG-CROPCYCLE-PUB (#328; ADR-0061 bổ sung 30/11/2026, báo cáo #324 D-11): hệ HTX CÔNG BỐ sổ sự kiện
-- vụ và sổ khai sản lượng của chính mình. Từ W3.3 (pf 000132) hai bảng nguồn ở pf_coop nhưng view vẫn mang tên module
-- MKG pf_cropcycle_pub.* (view bám OID) — hệ MKG đang công bố dữ liệu HTX dưới tên của mình.
--
--   v1_season_event, v1_harvest_declaration  chuyển nguyên view từ pf_cropcycle_pub sang pf_cooperative_pub (ALTER TABLE …
--                                            SET SCHEMA như #322 — PostgreSQL áp cho view): giữ OID, tên, cột hợp đồng.
--                                            Không DROP. Tên cũ hết tồn tại nên không bên nào đọc thêm được (ngừng dùng).
--
-- pf/metrics (lõi) nhận cc.season_area_ha, cc.yield_t_per_ha qua cổng metricsport.Source do hệ HTX cài (đọc view này bằng
-- vai r_cooperative ∈ r_cooperative_pub); job tổng hợp cc.harvest_by_commune (v2) do hệ HTX khai, bộ chạy r_agg của lõi
-- đọc qua membership r_cooperative_pub. Chủ view là vai migration (NOBYPASSRLS), bảng nguồn FORCE RLS: bên đọc phải ở
-- ngữ cảnh tenant.
SET LOCAL lock_timeout = '5s';

ALTER TABLE pf_cropcycle_pub.v1_season_event SET SCHEMA pf_cooperative_pub;
ALTER TABLE pf_cropcycle_pub.v1_harvest_declaration SET SCHEMA pf_cooperative_pub;
REVOKE ALL ON pf_cooperative_pub.v1_season_event, pf_cooperative_pub.v1_harvest_declaration FROM r_cropcycle_pub, PUBLIC;
GRANT SELECT ON pf_cooperative_pub.v1_season_event, pf_cooperative_pub.v1_harvest_declaration TO r_cooperative_pub;
