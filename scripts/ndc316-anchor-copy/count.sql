-- NDC-ANCHOR-SERVICE (#316): đếm sổ neo HTX trước/sau khi chép một lần từ hệ HTX pf_coop.htx_anchor* (chỉ đọc sau
-- migration 20261129174903) sang lõi chung pf_party.htx_anchor* (migration 20261129174901).
-- Chạy bằng vai quản trị (psql -f), chỉ SELECT.
--   1. TRƯỚC khi chép (chạy được bất cứ lúc nào): số dòng nguồn theo tenant × bảng — lưu lại kết quả.
--   2. SAU khi chép: so từng (tenant, bảng) — nguon = dich, số neo đã nhận quyền khớp, cột khop = true; dòng cuối là tổng.
--      Dòng lõi tạo mới sau migration (neo mới) làm dich > nguon — chạy ngay sau migration để đối soát.

-- 1. Trước
SELECT 'htx_anchor_event' AS bang, tenant_id, count(*) AS nguon FROM pf_coop.htx_anchor_event GROUP BY tenant_id
UNION ALL SELECT 'htx_anchor', tenant_id, count(*) FROM pf_coop.htx_anchor GROUP BY tenant_id
UNION ALL SELECT 'htx_anchor_alias', tenant_id, count(*) FROM pf_coop.htx_anchor_alias GROUP BY tenant_id
UNION ALL SELECT 'htx_anchor_claim', tenant_id, count(*) FROM pf_coop.htx_anchor_claim GROUP BY tenant_id
ORDER BY 1, 2;

-- 2. Sau
WITH src AS (
  SELECT 'htx_anchor_event' AS bang, tenant_id, count(*) AS n, count(*) FILTER (WHERE action = 'claimed') AS claimed FROM pf_coop.htx_anchor_event GROUP BY tenant_id
  UNION ALL SELECT 'htx_anchor', tenant_id, count(*), count(*) FILTER (WHERE status = 'claimed') FROM pf_coop.htx_anchor GROUP BY tenant_id
  UNION ALL SELECT 'htx_anchor_alias', tenant_id, count(*), count(*) FILTER (WHERE role = 'claimed') FROM pf_coop.htx_anchor_alias GROUP BY tenant_id
  UNION ALL SELECT 'htx_anchor_claim', tenant_id, count(*), count(*) FROM pf_coop.htx_anchor_claim GROUP BY tenant_id
), dst AS (
  SELECT 'htx_anchor_event' AS bang, tenant_id, count(*) AS n, count(*) FILTER (WHERE action = 'claimed') AS claimed FROM pf_party.htx_anchor_event GROUP BY tenant_id
  UNION ALL SELECT 'htx_anchor', tenant_id, count(*), count(*) FILTER (WHERE status = 'claimed') FROM pf_party.htx_anchor GROUP BY tenant_id
  UNION ALL SELECT 'htx_anchor_alias', tenant_id, count(*), count(*) FILTER (WHERE role = 'claimed') FROM pf_party.htx_anchor_alias GROUP BY tenant_id
  UNION ALL SELECT 'htx_anchor_claim', tenant_id, count(*), count(*) FROM pf_party.htx_anchor_claim GROUP BY tenant_id
), cmp AS (
  SELECT coalesce(s.bang, d.bang) AS bang, coalesce(s.tenant_id, d.tenant_id)::text AS tenant_id,
         coalesce(s.n, 0) AS nguon, coalesce(d.n, 0) AS dich, coalesce(s.claimed, 0) AS nguon_claimed, coalesce(d.claimed, 0) AS dich_claimed
  FROM src s FULL JOIN dst d ON d.bang = s.bang AND d.tenant_id = s.tenant_id
)
SELECT * FROM (
SELECT bang, tenant_id, nguon, dich, nguon_claimed, dich_claimed, (nguon = dich AND nguon_claimed = dich_claimed) AS khop FROM cmp
UNION ALL
SELECT 'TONG', '', sum(nguon), sum(dich), sum(nguon_claimed), sum(dich_claimed), bool_and(nguon = dich AND nguon_claimed = dich_claimed) FROM cmp
) r
ORDER BY (bang = 'TONG'), bang, tenant_id;
