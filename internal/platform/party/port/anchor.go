package port

import (
	"context"

	"github.com/google/uuid"
)

// Sổ định danh HTX theo mã số thuế ở lõi chung (ADR-0052; ADR-0061 bổ sung 30/11, #316): neo HTX, HTX tạm, nhận quyền.
// pf/party là chủ ghi (pf_party.htx_anchor*); các hệ (App KN, App HTX, MKG) gọi qua API của lõi, hệ HTX đọc trạng thái
// xác nhận qua view công bố pf_party_pub.v1_htx_anchor_aliases.

// RoleHTXAnchorSync là vai của tài khoản dịch vụ hệ HTX: CHỈ tra neo theo MST và nhận quyền ở /v1/connector/htx-anchors
// (client và realm htx ở #323). Mọi lời gọi ghi vết kiểm toán pf_party.htx_anchor_connector_call.
const RoleHTXAnchorSync = "htx_anchor_sync"

// RoleMKGAnchorSync là vai của tài khoản dịch vụ MKG (client agrigreen-mkg-anchor, #329): CHỈ lập HTX tạm
// (created_by_kind = mkg, Nút HTX đứng độc lập) và tra neo theo MST ở /v1/connector/htx-anchors, phạm vi cả tenant của
// token (không gắn Nút). Mọi lời gọi ghi vết kiểm toán pf_party.htx_anchor_connector_call.
const RoleMKGAnchorSync = "mkg_anchor_sync"

// EventHTXAnchorClaimed: HTX thật nhận quyền một neo — phát đúng một lần mỗi neo, cùng giao dịch với dòng sổ claimed.
const EventHTXAnchorClaimed = "pf.party.htx_anchor.claimed"

// HTXAnchorClaimedV1 là payload của pf.party.htx_anchor.claimed. Không có tài khoản HTX, người xác minh hay PII.
//
//ag:event pf.party.htx_anchor.claimed v1
type HTXAnchorClaimedV1 struct {
	AnchorID          uuid.UUID `json:"anchor_id"`
	MST               string    `json:"mst"`
	CreatedBy         string    `json:"created_by"`
	ProvisionalOrgRef uuid.UUID `json:"provisional_org_ref"`
	OrgRef            uuid.UUID `json:"org_ref"`
	LedgerEventID     uuid.UUID `json:"ledger_event_id"`
	ClaimedAt         string    `json:"claimed_at"`
}

// HTXAnchorState là trạng thái hiện hành của một neo cho module lõi khác: Nút hiện hành và provisional | claimed.
type HTXAnchorState struct {
	AnchorID uuid.UUID
	OrgRef   uuid.UUID
	Status   string
}

// HTXAnchors cho module lõi khác (pf/geo, #319: lớp hình học dùng chung chỉ nhận thửa của neo đã nhận quyền) đọc trạng
// thái neo trong tenant của context, không đọc bảng pf_party. found = false khi neo không có. Không kiểm vai (bên gọi đã
// kiểm). Trạng thái chỉ đi provisional → claimed.
type HTXAnchors interface {
	AnchorState(ctx context.Context, anchorID uuid.UUID) (st HTXAnchorState, found bool, err error)
}

// HTXDataCounts là số dòng dữ liệu nghiệp vụ hệ HTX gắn một Nút HTX (báo cáo chuyển chủ và xung đột khi nhận quyền).
type HTXDataCounts struct {
	Plots       int64 `json:"plots"`
	Memberships int64 `json:"memberships"`
	Seasons     int64 `json:"seasons"`
	FarmLogs    int64 `json:"farm_logs"`
	SeasonAreas int64 `json:"season_areas"`
}

// Total là tổng số dòng.
func (d HTXDataCounts) Total() int64 {
	return d.Plots + d.Memberships + d.Seasons + d.FarmLogs + d.SeasonAreas
}

// HTXData cho sổ neo ở lõi: hệ HTX (pf/cooperative) đếm dữ liệu của mình gắn từng Nút, trong tenant của context — lõi
// không đọc bảng của hệ HTX. Gốc lắp ráp nối (party.Module.UseHTXData).
type HTXData interface {
	DataCounts(ctx context.Context, org uuid.UUID) (HTXDataCounts, error)
}
