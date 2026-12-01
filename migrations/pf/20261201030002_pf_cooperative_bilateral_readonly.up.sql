-- pf_coop NDC-MKG-VALVE-BILATERAL (#330; báo cáo #324 D-30): sổ song phương MKG ↔ HTX đã chuyển ra lõi chung
-- (pf_apiclient.bilateral_*, chép một lần ở pf 20261201030001). Bảng cũ của hệ HTX chuyển CHỈ ĐỌC — thu quyền ghi của
-- r_cooperative, không DROP, không sửa/xóa dòng nào (đối soát bằng scripts/ndc330-bilateral-copy/count.sql).
SET LOCAL lock_timeout = '5s';

REVOKE INSERT ON pf_coop.bilateral_pair_event, pf_coop.bilateral_record FROM r_cooperative;
