### pf/cooperative (neo HTX theo mã số thuế — D2, ADR-0052; sổ ở lõi pf/party từ #316, mã lỗi giữ nguyên)

| HTTP | code | Khi nào |
|---|---|---|
| 404 | `cooperative.htx_anchor_not_found` | Không có neo HTX này (hoặc tenant khác) |
| 422 | `cooperative.htx_anchor_mst_malformed` | Mã số thuế sau chuẩn hóa (bỏ khoảng trắng, gạch) không là 10 chữ số hoặc 10 + 3 chữ số chi nhánh 001–999 |
| 409 | `cooperative.htx_anchor_mst_taken` | MST đã có neo (KN và MKG cùng lập) hoặc đã gắn hồ sơ HTX khác — `existing_anchor_id`, `existing_created_by` hoặc `existing_org_ref` chỉ bản đã có; không gộp ngầm |
| 422 | `cooperative.htx_anchor_org_not_cooperative` | Nút (org_ref / target_org_ref) không phải HTX có hồ sơ |
| 409 | `cooperative.htx_anchor_org_anchored` | Nút HTX đã thuộc một neo khác (`existing_anchor_id`) |
| 422 | `cooperative.htx_anchor_mst_profile_mismatch` | MST khác mã số thuế trong hồ sơ HTX của Nút (`profile_tax_code`) |
| 409 | `cooperative.htx_anchor_mst_present` | Gắn MST cho neo đã có MST khác |
| 422 | `cooperative.htx_anchor_mst_required` | Nhận quyền neo mã tạm — gắn MST trước |
| 422 | `cooperative.htx_anchor_mst_mismatch` | `verified_mst` khác MST của neo |
| 409 | `cooperative.htx_anchor_already_claimed` | Neo đã được nhận quyền bởi tài khoản / Nút khác (một lần nhận quyền mỗi neo) |
| 409 | `cooperative.htx_anchor_claim_conflict` | Nút HTX đích đã có dữ liệu / thuộc neo khác / MST hồ sơ khác — `conflict_report` (cùng dạng báo cáo chạy thử) |
| 422 | `cooperative.htx_anchor_created_by` | `created_by` không phải `kn` hoặc `mkg` |
| 503 | `cooperative.htx_anchor_audit_unavailable` | Bề mặt `/v1/connector/htx-anchors` (tài khoản dịch vụ App KN/App HTX, #316): không ghi được vết kiểm toán lời gọi vào `pf_party.htx_anchor_connector_call` — không trả dữ liệu |
| 503 | `cooperative.htx_anchor_htx_unavailable` | Sổ neo ở lõi (`pf/party`, #316): gốc lắp ráp chưa nối cổng hồ sơ HTX (`CoopProfiles`) hoặc số dòng dữ liệu HTX (`HTXData`) |
| 404 | `cooperative.htx_anchor_feed_unknown` | Job dựng feed hỏi nguồn neo đã nhận quyền với tập khác `htx_anchor_claims`, tenant rỗng hoặc mã tỉnh sai dạng (`AG_INTEGRATION_ANCHOR_PUBLISHERS`) |
| 422 | `cooperative.htx_anchor_agreement_not_offered` | Người dùng HTX ký thỏa thuận chia sẻ (`POST /v1/htx-claim`, #318) với neo mà bên lập không có thỏa thuận (vd MKG lập) — không nhận quyền |
| 503 | `cooperative.htx_anchor_agreement_unavailable` | Người dùng HTX ký thỏa thuận chia sẻ khi chưa cấu hình tenant bên nhận (App KN: `AG_KN_TENANT_ID`, #318) — không nhận quyền; nhận quyền không ký vẫn chạy |

| 503 | `cooperative.registrar_unavailable` | Tạo Neo với HTX mới nhưng assembly chưa nối CooperativeRegistrar |
