package apiclient

// Sổ song phương MKG ↔ HTX ở lõi chung (NDC-MKG-VALVE-BILATERAL #330, báo cáo #324 D-01, D-30; ADR-0034): sổ
// pf_apiclient.bilateral_* (pf 20261201030000), cổng cho bên a (cổng tích hợp), cổng cho bên b (hệ HTX) và tổng hợp
// collection_volume / nguồn ô thô của feed từ bảng kê số cuộn của sổ.

import (
	bilateralapp "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/bilateral/app"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/port"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
)

// BilateralLedger là cổng hẹp của sổ cho phía đối tác (bên a — MKG qua cổng tích hợp, job feed của cặp).
func (m *Module) BilateralLedger() port.BilateralLedger {
	return bilateralapp.Ledger{DB: m.svc.DB, Clock: m.svc.Clock}
}

// BilateralHTX là cổng của sổ cho phía HTX (bên b) — hệ HTX gọi sau khi tự kiểm vai, Nút và hợp đồng.
func (m *Module) BilateralHTX() port.BilateralHTX {
	return bilateralapp.HTX{DB: m.svc.DB, Clock: m.svc.Clock}
}

// UseCollectionFacts nối dữ kiện thửa/vụ của hệ HTX và đơn vị hành chính (pf/masterdata) cho collection_volume và nguồn
// ô thô của feed. Gọi trước CollectionVolumeSource / AggregateSource.
func (m *Module) UseCollectionFacts(facts port.CollectionFacts, units partyport.AdminUnits) {
	m.coll = &bilateralapp.Collection{DB: m.svc.DB, Clock: m.svc.Clock, Facts: facts, Units: units}
}

// CollectionVolumeSource là nguồn sản phẩm dữ liệu collection_volume (G5, ADR-0022) tính ở lõi; chưa UseCollectionFacts →
// nguồn trả 503 apiclient.collection_source_unavailable.
func (m *Module) CollectionVolumeSource() port.CollectionVolumeSource { return m.collection() }

// AggregateSource là nguồn ô thô của harvest_progress_by_commune và collection_volume_by_commune (W5.3).
func (m *Module) AggregateSource() port.AggregateSource { return m.collection() }

func (m *Module) collection() *bilateralapp.Collection {
	if m.coll == nil {
		m.coll = &bilateralapp.Collection{DB: m.svc.DB, Clock: m.svc.Clock}
	}
	return m.coll
}
