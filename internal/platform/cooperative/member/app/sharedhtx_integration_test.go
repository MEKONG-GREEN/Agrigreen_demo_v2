package app

// NDC-SHARE-FIELD-SCOPE (#317): cổng partyport.SharedHTXData của hệ HTX — đọc view pf_cooperative_pub dưới r_cooperative
// ở tenant của context (bên cấp), nhóm 0 luôn có, nhóm 1–3 chỉ khi được xin; tenant khác không thấy gì (RLS nguồn).
// Phần gác bằng cấp quyền ở lõi: party/handler/shared_htx_integration_test.go.

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	shareddb "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/db"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/dbadmin"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

// seedSharedHTX ghi dữ liệu nguồn của hệ HTX (vai admin — như HTX tự nhập) cho tenant tid: hồ sơ, 2 xã viên, thửa
// (1 retired), vụ mở và neo đã nhận quyền của coop1; một thửa của coop2.
func seedSharedHTX(t *testing.T, admin *pgxpool.Pool, tid, coop1, coop2 uuid.UUID, claimed time.Time) {
	t.Helper()
	actor := ids.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := admin.Exec(context.Background(), q, args...); err != nil {
			t.Fatalf("seed HTX: %v", err)
		}
	}
	for i, ref := range []uuid.UUID{coop1, coop2} {
		exec(`INSERT INTO pf_party.org (tenant_id, ref, kind, code, name, admin_unit_code, last_event_id, last_seq)
		  VALUES ($1, $2, 'cooperative', $3, 'HTX dùng chung', $4, gen_random_uuid(), 1)`, tid, ref, "H"+ref.String()[24:], []string{"30001", "30002"}[i])
	}
	exec(`INSERT INTO pf_coop.cooperative(tenant_id,org_ref,area_ha,established_on,location,head_office)
	  VALUES($1,$2,120.5,'2019-03-01',ST_SetSRID(ST_MakePoint(105.4352,10.3861),4326),'Ấp 1, xã A')`, tid, coop1)
	for i := 0; i < 2; i++ {
		hh := ids.New()
		exec(`INSERT INTO pf_coop.household(tenant_id,household_ref,commune_code,active,created_by) VALUES($1,$2,'30001',true,$3)`, tid, hh, actor)
		exec(`INSERT INTO pf_coop.household_membership(tenant_id,id,household_ref,org_ref,since_date) VALUES($1,$2,$3,$4,'2026-01-01')`, tid, ids.New(), hh, coop1)
	}
	plot := func(coop uuid.UUID, status, area string) uuid.UUID {
		ref := ids.New()
		exec(`INSERT INTO pf_coop.plot(tenant_id,ref,code,commune_code,cooperative_ref,status,current_version,current_boundary_id,
		  geom,area_ha,source,created_by) VALUES($1,$2,$3,'30001',$4,$5,1,$6,
		  ST_Multi(ST_GeomFromText('POLYGON((105 10,105.001 10,105.001 10.001,105 10.001,105 10))',4326)),$7,'web',$8)`,
			tid, ref, "P-"+ref.String()[24:], coop, status, ids.New(), area, actor)
		return ref
	}
	p1 := plot(coop1, "active", "2.5")
	plot(coop1, "retired", "1.0")
	plot(coop2, "active", "3.0")
	season := ids.New()
	exec(`INSERT INTO pf_coop.season_current(tenant_id,season_ref,plot_ref,plot_code,household_ref,cooperative_ref,commune_code,
	 season_code,season_year,variety_code,sop_template_ref,sop_version_id,sop_version_no,sowing_date,expected_harvest_date,
	 harvest_open_date,area_ha,status,current_event_id,version,location_status,gps_source,on_behalf,opened_by,opened_at)
	 VALUES($1,$2,$3,'P1',$4,$5,'30001','DX',2026,'OM5451',$6,$7,1,'2026-11-02','2027-02-20','2027-02-01',2.5,'open',$8,1,'matched','manual',false,$9,now())`,
		tid, season, p1, ids.New(), coop1, ids.New(), ids.New(), ids.New(), actor)
	exec(`INSERT INTO pf_coop.yield_summary(tenant_id,season_ref,plot_ref,household_ref,cooperative_ref,commune_code,
	 season_code,season_year,variety_code,status,area_ha,expected_kg,actual_kg,sop_steps,sop_mandatory_steps,
	 sop_steps_done,sop_mandatory_done,approved_logs,pending_logs)
	 VALUES($1,$2,$3,$4,$5,'30001','DX',2026,'OM5451','open',2.5,4200.500,NULL,20,0,7,0,0,0)`, tid, season, p1, ids.New(), coop1)
	anchor := ids.New()
	exec(`INSERT INTO pf_party.htx_anchor(tenant_id,anchor_id,anchor_key,mst,status,created_by_kind,created_by,
	 provisional_org_ref,org_ref,htx_account_ref,claimed_at,claimed_by,last_event_id,last_seq)
	 VALUES($1,$2,'0312345678','0312345678','claimed','kn',$3,$4,$4,$5,$6,$3,$7,2)`, tid, anchor, actor, coop1, ids.New(), claimed, ids.New())
	exec(`INSERT INTO pf_party.htx_anchor_alias(tenant_id,org_ref,anchor_id,role,event_id) VALUES($1,$2,$3,'provisional',$4)`, tid, coop1, anchor, ids.New())
}

func TestSharedHTX_NDC317(t *testing.T) {
	env := pgtest.Get(t)
	svc := &Service{DB: shareddb.ForModule(env.Pool(t, migrations.PF, dbadmin.AppPlatform), shareddb.Module("pf/cooperative")), Clock: clock.System{}}
	tid, coop1, coop2 := ids.New(), ids.New(), ids.New()
	claimed := time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC)
	seedSharedHTX(t, env.AdminPool(t, migrations.PF), tid, coop1, coop2, claimed)
	ctx := tenant.WithID(context.Background(), tid)

	// Nhóm 1 + 2 của coop1 (nhóm "representative" thuộc kho định danh — cổng bỏ qua).
	a, err := svc.SharedHTX(ctx, coop1, []string{partyport.FieldGroupProfile, partyport.FieldGroupProduction, partyport.FieldGroupRepresentative})
	if err != nil {
		t.Fatal(err)
	}
	if !a.Confirmation.Confirmed || a.Confirmation.ClaimedAt == nil || !a.Confirmation.ClaimedAt.Equal(claimed) {
		t.Fatalf("nhóm 0 của HTX 1: %+v", a.Confirmation)
	}
	p := a.Profile
	if p == nil || p.AreaHa.String() != "120.5" || p.EstablishedOn.Format(time.DateOnly) != "2019-03-01" || p.MemberHouseholds != 2 ||
		p.Lat.String() != "10.3861" || p.Lon.String() != "105.4352" || p.HeadOffice == nil || *p.HeadOffice != "Ấp 1, xã A" {
		t.Fatalf("nhóm 1 của HTX 1: %+v", p)
	}
	pr := a.Production
	if pr == nil || pr.PlotCount != 1 || pr.PlotAreaHa.String() != "2.5" || len(pr.Seasons) != 1 {
		t.Fatalf("nhóm 2 của HTX 1 (thửa retired không tính): %+v", pr)
	}
	if s := pr.Seasons[0]; s.SeasonCode != "DX" || s.SeasonYear != 2026 || s.VarietyCode != "OM5451" || s.Seasons != 1 || s.AreaHa.String() != "2.5" ||
		s.ExpectedKg == nil || s.ExpectedKg.String() != "4200.5" || s.ActualKg != nil || s.SOPSteps != 20 || s.SOPDone != 7 ||
		s.FirstSowingDate.Format(time.DateOnly) != "2026-11-02" || s.LastExpectedHarvestOn.Format(time.DateOnly) != "2027-02-20" {
		t.Fatalf("vụ mở HTX 1: %+v", s)
	}
	if a.Plots != nil {
		t.Fatalf("HTX 1 không xin nhóm thửa nhưng có: %+v", a.Plots)
	}

	// Nhóm thửa của coop2; chưa có neo, chưa có hồ sơ.
	b, err := svc.SharedHTX(ctx, coop2, []string{partyport.FieldGroupPlots, partyport.FieldGroupProfile})
	if err != nil {
		t.Fatal(err)
	}
	if b.Confirmation.Confirmed || b.Confirmation.ClaimedAt != nil || b.Production != nil {
		t.Fatalf("HTX 2: %+v", b)
	}
	if b.Profile == nil || b.Profile.AreaHa != nil || b.Profile.MemberHouseholds != 0 {
		t.Fatalf("HTX 2 chưa có hồ sơ: muốn nhóm 1 rỗng, nhận %+v", b.Profile)
	}
	if len(b.Plots) != 1 || b.Plots[0].AreaHa.String() != "3" || b.Plots[0].CommuneCode != "30001" || b.Plots[0].Status != "active" {
		t.Fatalf("nhóm 3 thửa: %+v", b.Plots)
	}

	// Không xin nhóm nào (cấp quyền đã thu hồi/hết hạn): chỉ nhóm 0.
	c, err := svc.SharedHTX(ctx, coop1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Confirmation.Confirmed || c.Profile != nil || c.Production != nil || c.Plots != nil {
		t.Fatalf("không xin nhóm: %+v", c)
	}

	// Tenant khác: RLS nguồn — không thấy gì; thiếu tenant trong context → lỗi.
	o, err := svc.SharedHTX(tenant.WithID(context.Background(), ids.New()), coop1, []string{partyport.FieldGroupProfile, partyport.FieldGroupProduction, partyport.FieldGroupPlots})
	if err != nil {
		t.Fatal(err)
	}
	if o.Confirmation.Confirmed || o.Profile == nil || o.Profile.AreaHa != nil || o.Production == nil || o.Production.PlotCount != 0 ||
		len(o.Production.Seasons) != 0 || len(o.Plots) != 0 {
		t.Fatalf("tenant khác thấy dữ liệu HTX: %+v", o)
	}
	if _, err := svc.SharedHTX(context.Background(), coop1, nil); err == nil {
		t.Fatal("thiếu tenant trong context: muốn lỗi")
	}
}
