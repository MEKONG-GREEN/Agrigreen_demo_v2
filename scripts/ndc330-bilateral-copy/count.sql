-- NDC-MKG-VALVE-BILATERAL (#330): đếm sổ song phương trước/sau khi chép một lần từ hệ HTX pf_coop.bilateral_* (chỉ đọc
-- sau migration 20261201030002) sang lõi chung pf_apiclient.bilateral_* (migration 20261201030001).
-- Chạy bằng vai quản trị (psql -f), chỉ SELECT.
--   1. TRƯỚC khi chép (chạy được bất cứ lúc nào): số dòng nguồn theo bảng × tenant chủ — lưu lại kết quả.
--   2. SAU khi chép: so từng (bảng, tenant chủ): số dòng, số cặp, seq lớn nhất của mọi cặp và số dòng có
--      origin_recorded_at = recorded_at cũ; cột khop = true; dòng cuối là tổng. Bản ghi lõi tạo mới sau migration làm
--      dich > nguon — chạy ngay sau migration để đối soát.

-- 1. Trước
SELECT 'bilateral_pair_event' AS bang, tenant_id, count(*) AS nguon FROM pf_coop.bilateral_pair_event GROUP BY tenant_id
UNION ALL SELECT 'bilateral_record', tenant_id, count(*) FROM pf_coop.bilateral_record GROUP BY tenant_id
ORDER BY 1, 2;

-- 2. Sau
WITH src AS (
  SELECT 'bilateral_pair_event' AS bang, tenant_id, count(*) AS n, count(DISTINCT pair_id) AS pairs, sum(seq) AS seqs
    FROM pf_coop.bilateral_pair_event GROUP BY tenant_id
  UNION ALL SELECT 'bilateral_record', tenant_id, count(*), count(DISTINCT pair_id), sum(seq)
    FROM pf_coop.bilateral_record GROUP BY tenant_id
), dst AS (
  SELECT 'bilateral_pair_event' AS bang, d.tenant_id, count(*) AS n, count(DISTINCT d.pair_id) AS pairs, sum(d.seq) AS seqs,
         count(*) FILTER (WHERE o.recorded_at = d.origin_recorded_at AND o.seq = d.seq) AS same
    FROM pf_apiclient.bilateral_pair_event d LEFT JOIN pf_coop.bilateral_pair_event o ON o.id = d.id GROUP BY d.tenant_id
  UNION ALL SELECT 'bilateral_record', d.tenant_id, count(*), count(DISTINCT d.pair_id), sum(d.seq),
         count(*) FILTER (WHERE o.recorded_at = d.origin_recorded_at AND o.seq = d.seq AND o.payload_sha256 = d.payload_sha256)
    FROM pf_apiclient.bilateral_record d LEFT JOIN pf_coop.bilateral_record o ON o.id = d.id GROUP BY d.tenant_id
), cmp AS (
  SELECT coalesce(s.bang, d.bang) AS bang, coalesce(s.tenant_id, d.tenant_id)::text AS tenant_id,
         coalesce(s.n, 0) AS nguon, coalesce(d.n, 0) AS dich, coalesce(s.pairs, 0) AS cap_nguon, coalesce(d.pairs, 0) AS cap_dich,
         coalesce(s.seqs, 0) AS seq_nguon, coalesce(d.seqs, 0) AS seq_dich, coalesce(d.same, 0) AS giu_nguyen
  FROM src s FULL JOIN dst d ON d.bang = s.bang AND d.tenant_id = s.tenant_id
)
SELECT * FROM (
SELECT bang, tenant_id, nguon, dich, cap_nguon, cap_dich, (nguon = dich AND cap_nguon = cap_dich AND seq_nguon = seq_dich AND giu_nguyen = nguon) AS khop
  FROM cmp
UNION ALL
SELECT 'TONG', '', sum(nguon), sum(dich), sum(cap_nguon), sum(cap_dich),
       bool_and(nguon = dich AND cap_nguon = cap_dich AND seq_nguon = seq_dich AND giu_nguyen = nguon) FROM cmp
) r
ORDER BY (bang = 'TONG'), bang, tenant_id;
