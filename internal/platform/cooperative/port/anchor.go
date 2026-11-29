package port

import (
	"context"

	"github.com/google/uuid"
)

// Trạng thái xác nhận HTX (D2 — CEO 13/10/2026, ADR-0052). HTX tạm do Khuyến nông/MKG lập vẫn được ghi, dữ liệu vẫn
// vào mọi báo cáo và tính vào tổng mặc định, mang nhãn "Chưa xác nhận" tới khi HTX thật nhận quyền theo mã số thuế.
const (
	HTXConfirmed   = "confirmed"
	HTXUnconfirmed = "unconfirmed"
	// Nhãn hiển thị.
	HTXConfirmedLabel   = "Đã xác nhận"
	HTXUnconfirmedLabel = "Chưa xác nhận"
)

// HTXConfirmations cho đường đọc cấp báo cáo của module khác (cap/forms tổng hợp, báo cáo, danh sách KN): trạng thái
// xác nhận của từng Nút HTX trong tenant của context. Nút không có neo đã nhận quyền → HTXUnconfirmed. Không kiểm vai.
type HTXConfirmations interface {
	Confirmations(ctx context.Context, coops []uuid.UUID) (map[uuid.UUID]string, error)
}

// RoleAnchorSync là vai của tài khoản dịch vụ bộ nối App Khuyến nông (client credentials, ADR-0061 mục 2 bước 1–3,
// #316): CHỈ tạo neo HTX tạm (created_by_kind = kn) và tra neo theo MST ở /v1/connector/htx-anchors. Mọi lời gọi ghi
// vết kiểm toán pf_coop.htx_anchor_connector_call.
const RoleAnchorSync = "kn_anchor_sync"

// EventHTXAnchorClaimed: HTX thật nhận quyền một neo (ADR-0052, ADR-0061 mục 2 bước 3) — phát đúng một lần mỗi neo,
// cùng giao dịch với dòng sổ claimed.
const EventHTXAnchorClaimed = "pf.cooperative.htx_anchor.claimed"

// HTXAnchorClaimedV1 là payload của pf.cooperative.htx_anchor.claimed. Không có tài khoản HTX, người xác minh hay PII.
//
//ag:event pf.cooperative.htx_anchor.claimed v1
type HTXAnchorClaimedV1 struct {
	AnchorID          uuid.UUID `json:"anchor_id"`
	MST               string    `json:"mst"`
	CreatedBy         string    `json:"created_by"`
	ProvisionalOrgRef uuid.UUID `json:"provisional_org_ref"`
	OrgRef            uuid.UUID `json:"org_ref"`
	LedgerEventID     uuid.UUID `json:"ledger_event_id"`
	ClaimedAt         string    `json:"claimed_at"`
}
