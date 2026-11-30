-- pf_party_pub NDC-ANCHOR-SERVICE (#316; ADR-0061 bổ sung 30/11/2026): hợp đồng đọc của sổ neo HTX ở lõi cho các hệ
-- (contracts/pubview/pf_party_pub.htx_anchor_aliases.v1.json). Mỗi Nút là bí danh của một neo: neo, Nút hiện hành của
-- neo, trạng thái, thời điểm nhận quyền. Hệ HTX (pf/cooperative) đọc trạng thái xác nhận và phân giải bí danh khi đồng bộ
-- ngoại tuyến từ view này thay bảng pf_coop.htx_anchor* (đã chỉ đọc). Không MST, không tài khoản HTX, không người thao tác.
SET LOCAL lock_timeout = '5s';

CREATE VIEW pf_party_pub.v1_htx_anchor_aliases WITH (security_barrier=true) AS
  SELECT al.tenant_id, al.org_ref, al.anchor_id, a.org_ref AS anchor_org_ref, a.status, a.claimed_at
  FROM pf_party.htx_anchor_alias al
  JOIN pf_party.htx_anchor a ON a.tenant_id = al.tenant_id AND a.anchor_id = al.anchor_id;

REVOKE ALL ON pf_party_pub.v1_htx_anchor_aliases FROM PUBLIC;
GRANT SELECT ON pf_party_pub.v1_htx_anchor_aliases TO r_party_pub;
