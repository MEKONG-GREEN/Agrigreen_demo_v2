package port

// Published data contracts. No default KN reader is granted in this package.
// PubSchema follows <cluster>_<module>_pub, so modgen resolves ownership without aliases.
// plot_export/v1 (#271): nguồn đọc của migration chép một lần thửa KN sang kho KN (pf 20261110013755).
// shared_*/v1 (#317 NDC-SHARE-FIELD-SCOPE): hồ sơ HTX dùng chung theo phụ lục A ADR-0061 — chỉ pf/party đọc, sau khi
// gác bằng share_grant htx_profile (GET /v1/shared/htx-profiles).
//
//ag:pubview pf_cooperative_pub.cooperatives v1
//ag:pubview pf_cooperative_pub.plots v1
//ag:pubview pf_cooperative_pub.seasons v1
//ag:pubview pf_cooperative_pub.confirmations v1
//ag:pubview pf_cooperative_pub.plot_export v1
//ag:pubview pf_cooperative_pub.shared_profiles v1
//ag:pubview pf_cooperative_pub.shared_plot_totals v1
//ag:pubview pf_cooperative_pub.shared_open_seasons v1
const PubSchema = "pf_cooperative_pub"
