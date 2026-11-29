-- pf_coop NDC-ANCHOR-SERVICE (#316; ADR-0061 bổ sung 30/11/2026): sổ neo HTX đã chuyển về lõi chung (pf_party.htx_anchor*,
-- chép một lần ở pf 20261129174901). Bảng cũ của hệ HTX chuyển CHỈ ĐỌC — thu quyền ghi của r_cooperative, không DROP,
-- không sửa/xóa dòng nào (đối soát bằng scripts/ndc316-anchor-copy/count.sql).
-- Hợp đồng pf_cooperative_pub.confirmations/v1 giữ nguyên cột, đổi nguồn sang hợp đồng đọc của lõi
-- pf_party_pub.v1_htx_anchor_aliases (pf 20261129174902): Nút có neo đã nhận quyền → confirmed.
SET LOCAL lock_timeout = '5s';

REVOKE INSERT, UPDATE ON pf_coop.htx_anchor_event, pf_coop.htx_anchor, pf_coop.htx_anchor_alias, pf_coop.htx_anchor_claim
  FROM r_cooperative;

CREATE OR REPLACE VIEW pf_cooperative_pub.v1_confirmations WITH (security_barrier=true) AS
  SELECT v.tenant_id, v.org_ref, v.claimed_at, 'confirmed'::text AS confirmation_status
  FROM pf_party_pub.v1_htx_anchor_aliases v
  WHERE v.status = 'claimed';
