package htxdata_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// NDC-SHARE-FIELD-SCOPE (#317): SQL thật của partyport.SharedHTX (pf/cooperative, vai r_cooperative, RLS) trên bộ
// dữ liệu chung của gói htxdata. HTX 101 của tenant chính: neo 601 đã nhận quyền (MST 0312345601), thửa 301 (active)
// + 303 (retired), vụ mở 401 (HT 2026 OM1) và vụ đã xong 402. Tenant khác cùng mã Nút có số liệu khác (99.9999 ha):
// ngữ cảnh tenant quyết định dòng đọc được — pf/party chỉ đặt tenant bên cấp sau khi kiểm cấp quyền.
func TestSharedHTXReadsGrantorTenantOnly_NDC317(t *testing.T) {
	f := newFixture(t)
	src := f.native.SharedHTX()
	// Người gọi là tài khoản dịch vụ của bên nhận (không Nút) — như đường /v1/shared/htx-profiles.
	reader := authz.WithPrincipal(context.Background(), authz.Principal{ActorRef: ids.New(), TenantID: ids.New(), Roles: []string{partyport.RolePartnerSync}})
	ctx := tenant.WithID(reader, f.tid)

	id, err := src.Identity(ctx, ref(101))
	if err != nil {
		t.Fatal(err)
	}
	if id.AnchorID == nil || *id.AnchorID != ref(601) || id.MST == nil || *id.MST != "0312345601" || !id.Confirmed || id.ClaimedAt == nil ||
		!id.ClaimedAt.Equal(time.Date(2026, 10, 14, 16, 59, 59, 0, time.UTC)) {
		t.Fatalf("nhóm 0 HTX 101: %+v", id)
	}
	if id, err := src.Identity(ctx, ref(105)); err != nil || id.AnchorID != nil || id.Confirmed {
		t.Fatalf("HTX không neo: %+v %v", id, err)
	}
	if id, err := src.Identity(ctx, ref(104)); err != nil || id.AnchorID == nil || *id.AnchorID != ref(603) || id.Confirmed || id.MST != nil {
		t.Fatalf("HTX neo tạm mã tạm: %+v %v", id, err)
	}

	prod, err := src.Production(ctx, ref(101))
	if err != nil {
		t.Fatal(err)
	}
	if prod.PlotCount != 1 || !prod.PlotAreaHa.Equal(decimal.RequireFromString("1.2345")) || len(prod.Seasons) != 1 {
		t.Fatalf("nhóm 2 HTX 101 (thửa retired và vụ đã xong không tính): %+v", prod)
	}
	s := prod.Seasons[0]
	if s.SeasonCode != "HT" || s.SeasonYear != 2026 || s.VarietyCode != "OM1" || s.Seasons != 1 || !s.AreaHa.Equal(decimal.RequireFromString("1.2345")) ||
		s.FirstSowingDate.Format(time.DateOnly) != "2026-07-01" || s.LastExpectedHarvestOn.Format(time.DateOnly) != "2026-10-15" ||
		s.ExpectedKg == nil || s.ExpectedKg.String() != "1234.5" || s.ActualKg != nil || s.SOPSteps != 3 || s.SOPDone != 1 {
		t.Fatalf("vụ mở HTX 101: %+v", s)
	}

	plots, err := src.Plots(ctx, ref(101))
	if err != nil {
		t.Fatal(err)
	}
	if len(plots) != 2 || plots[0].Ref != ref(301) || plots[0].Status != "active" || plots[1].Ref != ref(303) || plots[1].Status != "retired" ||
		plots[0].CommuneCode != "89001" || !plots[0].AreaHa.Equal(decimal.RequireFromString("1.2345")) {
		t.Fatalf("nhóm 3 thửa HTX 101: %+v", plots)
	}

	// Tenant khác cùng mã Nút: chỉ dòng của tenant đó.
	octx := tenant.WithID(reader, f.other)
	if op, err := src.Plots(octx, ref(101)); err != nil || len(op) != 1 || !op[0].AreaHa.Equal(decimal.RequireFromString("99.9999")) {
		t.Fatalf("thửa của tenant khác: %+v %v", op, err)
	}
	if oi, err := src.Identity(octx, ref(101)); err != nil || oi.AnchorID == nil || *oi.AnchorID != ref(601) || oi.Confirmed {
		t.Fatalf("neo của tenant khác (tạm): %+v %v", oi, err)
	}
	// Tenant không có dữ liệu: rỗng hết.
	nctx := tenant.WithID(reader, uuid.New())
	if p, err := src.Production(nctx, ref(101)); err != nil || p.PlotCount != 0 || !p.PlotAreaHa.IsZero() || len(p.Seasons) != 0 {
		t.Fatalf("nhóm 2 ở tenant lạ: %+v %v", p, err)
	}
	if p, err := src.Plots(nctx, ref(101)); err != nil || len(p) != 0 {
		t.Fatalf("nhóm 3 ở tenant lạ: %+v %v", p, err)
	}
	if i, err := src.Identity(nctx, ref(101)); err != nil || i.AnchorID != nil {
		t.Fatalf("nhóm 0 ở tenant lạ: %+v %v", i, err)
	}
}
