// Package cropcycle là module pf/cropcycle (hệ MKG). Từ NDC-MKG-VALVE-BILATERAL (#330, báo cáo #324 D-01, D-02, D-21,
// D-30) van thu gom rơm MKG ↔ HTX (G3-2, pf 000040) THÔI NHẬN GHI: lịch gom, bảng kê, phản hồi của HTX và sản phẩm dữ
// liệu collection_volume đi một đường qua sổ song phương ở lõi (pf/apiclient). Module chỉ còn đọc lịch sử van (route
// /v1/cropcycle/htx-collection/*, chiều xuống đồng bộ của App HTX); ghi phản hồi, chiều lên đồng bộ và luồng phản hồi
// cho MKG /v1/partner/htx-collection/responses trả 410 cropcycle.valve_closed. Vụ mùa, nhật ký canh tác, SOP, sản lượng
// ở pf/cooperative (schema pf_coop, docs/design/cooperative.md).
//
// Module khác chỉ được import cropcycle/port (R-02). Tệp này nối các lớp cho cmd/api-platform.
package cropcycle

import (
	"github.com/gin-gonic/gin"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cropcycle/app"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cropcycle/handler"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	syncport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/sync/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// Deps là port của module khác mà cropcycle cần.
type Deps struct {
	// Scope: phạm vi TW → Tỉnh → Xã của cán bộ KN (pf/party, ADR-0009) — đọc lịch gom.
	Scope partyport.ScopeResolver
}

// Module là pf/cropcycle đã nối.
type Module struct{ svc *app.Service }

// New tạo module; mọi giao dịch chạy dưới r_cropcycle (db.ForModule).
func New(db tenant.Beginner, clk clock.Clock, deps Deps) *Module {
	db = forModule(db)
	return &Module{svc: &app.Service{DB: db, Clock: clk, Scope: deps.Scope}}
}

// RegisterApp gắn route Application API.
func (m *Module) RegisterApp(rg *gin.RouterGroup) { handler.Handler{Svc: m.svc}.RegisterApp(rg) }

// RegisterAdmin gắn route Admin API (không còn route nào từ W3.3).
func (m *Module) RegisterAdmin(rg *gin.RouterGroup) { handler.Handler{Svc: m.svc}.RegisterAdmin(rg) }

// SyncSource là chiều xuống entity htx_collection_schedule, htx_collection_statement (lịch sử van) cho pf/sync.
func (m *Module) SyncSource() syncport.Source { return app.SyncSource{Svc: m.svc} }

// SyncSink là chiều lên entity htx_collection_response cho pf/sync — van đóng, mọi bản ghi bị từ chối 410.
func (m *Module) SyncSink() syncport.Sink { return app.SyncSink{Svc: m.svc} }
