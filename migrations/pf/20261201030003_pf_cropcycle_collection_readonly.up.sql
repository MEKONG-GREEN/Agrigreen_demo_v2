-- pf_cropcycle NDC-MKG-VALVE-BILATERAL (#330; báo cáo #324 D-21, D-30): van thu gom collection_* (pf 000040) THÔI NHẬN GHI
-- MỚI — lịch gom, bảng kê và phản hồi đi một đường qua sổ song phương ở lõi (pf_apiclient.bilateral_*, pf
-- 20261201030000). Consumer pf.cropcycle.htx_collection_valve đã gỡ; bảng giữ ĐỌC (lịch sử), không DROP, không sửa/xóa
-- dòng nào: thu quyền ghi và quyền dùng chuỗi số của r_cropcycle.
SET LOCAL lock_timeout = '5s';

REVOKE INSERT, UPDATE, DELETE ON pf_cropcycle.collection_valve_receipt, pf_cropcycle.collection_schedule_view,
  pf_cropcycle.collection_statement_view, pf_cropcycle.collection_response FROM r_cropcycle;
REVOKE USAGE ON SEQUENCE pf_cropcycle.collection_sync_seq, pf_cropcycle.collection_response_feed_seq FROM r_cropcycle;
