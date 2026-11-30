package port

// Published data contracts. No default KN reader is granted in this package.
// PubSchema follows <cluster>_<module>_pub, so modgen resolves ownership without aliases.
// plot_export/v1 (#271): nguồn đọc của migration chép một lần thửa KN sang kho KN (pf 20261110013755).
// shared_*/v1 (#317 NDC-SHARE-FIELD-SCOPE): hồ sơ HTX dùng chung theo phụ lục A ADR-0061 — hệ HTX tự đọc cho
// pf/party (partyport.SharedHTXData), sau khi lõi gác bằng share_grant htx_profile (GET /v1/shared/htx-profiles).
//
// Hợp đồng đọc của lõi mà hệ HTX dùng (#316): trạng thái xác nhận và bí danh của sổ neo HTX ở pf/party.
//
//ag:pubview pf_cooperative_pub.cooperatives v1
//ag:pubview pf_cooperative_pub.plots v1
//ag:pubview pf_cooperative_pub.seasons v1
//ag:pubview pf_cooperative_pub.confirmations v1
//ag:pubview pf_cooperative_pub.plot_export v1
//ag:pubview pf_cooperative_pub.shared_profiles v1
//ag:pubview pf_cooperative_pub.shared_plot_totals v1
//ag:pubview pf_cooperative_pub.shared_open_seasons v1
//ag:readpubview pf_party_pub.htx_anchor_aliases v1
const PubSchema = "pf_cooperative_pub"

// Hệ HTX tự đọc hợp đồng mình công bố cho cổng partyport.SharedHTXData (#317, member/store/sharedhtx.go): lõi pf/party
// gác bằng cấp quyền htx_profile, không đọc view hay bảng của hệ HTX (ADR-0061 bổ sung 30/11). confirmations/v1 là
// nguồn nhóm 0 tạm thời tới khi sổ định danh ở lõi (#316) gộp.
//ag:readpubview pf_cooperative_pub.confirmations v1
//ag:readpubview pf_cooperative_pub.plots v1
//ag:readpubview pf_cooperative_pub.shared_profiles v1
//ag:readpubview pf_cooperative_pub.shared_plot_totals v1
//ag:readpubview pf_cooperative_pub.shared_open_seasons v1
