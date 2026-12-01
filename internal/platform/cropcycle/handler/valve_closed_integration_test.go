package handler_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cropcycle/port"
	syncport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/sync/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// seedHistory nạp lịch sử van (lịch gom + bảng kê đã có phản hồi) của HTX coop vào tenant f.tenant bằng vai chủ bảng.
func (f *fixture) seedHistory(coop uuid.UUID, commune string) (schedule, statement uuid.UUID) {
	f.t.Helper()
	schedule, statement = ids.New(), ids.New()
	if err := tenant.WithTenantTx(context.Background(), f.owner, f.tenant, func(tx pgx.Tx) error {
		ctx := context.Background()
		if _, err := tx.Exec(ctx, `INSERT INTO pf_cropcycle.collection_schedule_view (tenant_id, schedule_ref, cooperative_ref, commune_code,
		    window_from, window_to, status, revision, receipt_id, source_tenant_id, published_at, received_at)
		  VALUES ($1, $2, $3, $4, '2026-10-01', '2026-10-05', 'completed', 2, $5, $6, now(), now())`,
			f.tenant, schedule, coop, commune, ids.New(), f.mkg); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO pf_cropcycle.collection_statement_view (tenant_id, statement_ref, cooperative_ref, plot_ref,
		    collected_on, rolls, revision, receipt_id, source_tenant_id, published_at, received_at, response_id, response_revision,
		    response_outcome, response_htx_rolls, responded_at)
		  VALUES ($1, $2, $3, $4, '2026-09-28', 46, 1, $5, $6, now(), now(), $7, 1, 'confirmed', 46, now())`,
			f.tenant, statement, coop, ids.New(), ids.New(), f.mkg, ids.New())
		return err
	}); err != nil {
		f.t.Fatalf("nạp lịch sử van: %v", err)
	}
	return schedule, statement
}

// NDC-MKG-VALVE-BILATERAL (#330, báo cáo #324 D-21, D-30): van thu gom đóng — lịch sử vẫn đọc được trong đúng phạm vi
// (quản lý HTX của mình, cán bộ KN theo xã chỉ lịch gom), mọi đường ghi phản hồi và luồng phản hồi cho MKG trả 410
// cropcycle.valve_closed (route /v1/partner/htx-collection/responses giữ để partnerlegacy gắn Deprecation + Link),
// chiều lên đồng bộ htx_collection_response bị từ chối, và r_cropcycle không ghi được bảng collection_* nào.
func TestValveClosedHistoryReadOnly_NDC330(t *testing.T) {
	f := newFixture(t)
	schedA, stmtA := f.seedHistory(f.coopA, "31117")
	f.seedHistory(f.coopB, "31120")

	r := f.managerA().get("/v1/cropcycle/htx-collection/schedules")
	expect(t, r, http.StatusOK, "lịch gom HTX A")
	if items := list(r.body, "items"); len(items) != 1 || str(items[0], "schedule_ref") != schedA.String() {
		t.Fatalf("quản lý HTX A chỉ thấy lịch gom của HTX mình: %s", r.raw)
	}
	r = f.managerA().get("/v1/cropcycle/htx-collection/statements")
	expect(t, r, http.StatusOK, "bảng kê HTX A")
	if items := list(r.body, "items"); len(items) != 1 || str(items[0], "statement_ref") != stmtA.String() ||
		str(items[0], "response", "outcome") != "confirmed" || get(items[0], "plot_code") != nil {
		t.Fatalf("bảng kê lịch sử (không mã thửa từ #330): %s", r.raw)
	}
	expect(t, f.managerA().get("/v1/cropcycle/htx-collection/statements/"+stmtA.String()), http.StatusOK, "chi tiết bảng kê")
	r = f.officerA().get("/v1/cropcycle/htx-collection/schedules")
	if expect(t, r, http.StatusOK, "cán bộ KN xã 31117"); len(list(r.body, "items")) != 1 {
		t.Fatalf("cán bộ KN chỉ thấy lịch gom trong xã: %s", r.raw)
	}
	expectCode(t, f.managerB().get("/v1/cropcycle/htx-collection/statements/"+stmtA.String()), http.StatusNotFound,
		"cropcycle.collection_statement_not_found", "HTX B không đọc bảng kê HTX A")

	expectCode(t, f.managerA().post("/v1/cropcycle/htx-collection/statements/"+stmtA.String()+"/responses",
		map[string]any{"revision": 1, "outcome": "confirmed"}), http.StatusGone, "cropcycle.valve_closed", "ghi phản hồi qua van")
	mkgSync := f.as(f.mkg, uuid.Nil, "mkg_sync")
	for _, path := range []string{"/v1/partner/htx-collection/responses", "/v1/cropcycle/htx-collection/responses"} {
		expectCode(t, mkgSync.get(path+"?grantor="+f.tenant.String()), http.StatusGone, "cropcycle.valve_closed", "luồng phản hồi "+path)
	}

	sink := f.mod.SyncSink()
	res := sink.Accept(f.ctxFor(f.managerA(), port.RoleCoopManager), authz.Scope{}, syncport.Record{ID: ids.New(), Entity: port.EntityCollectionResponse,
		Op: syncport.OpCreate, IdemKey: "k-" + ids.New().String(), Payload: []byte(`{"statement_ref":"` + stmtA.String() + `","revision":1,"outcome":"confirmed"}`)})
	if res.Status != syncport.StatusRejected || res.Code != "cropcycle.valve_closed" {
		t.Fatalf("chiều lên đồng bộ phải bị từ chối 410: %+v", res)
	}
	changes, _, err := f.mod.SyncSource().Changes(f.ctxFor(f.managerA(), port.RoleCoopManager), authz.Scope{}, port.EntityCollectionStatement, 0, 100)
	if err != nil || len(changes) != 1 {
		t.Fatalf("chiều xuống đồng bộ vẫn trả lịch sử của HTX: %d %v", len(changes), err)
	}

	for _, q := range []string{
		`INSERT INTO pf_cropcycle.collection_schedule_view (tenant_id, schedule_ref, cooperative_ref, commune_code, window_from, window_to,
		   status, revision, receipt_id, source_tenant_id, published_at, received_at)
		 VALUES (current_setting('app.tenant_id')::uuid, gen_random_uuid(), gen_random_uuid(), '31117', '2026-10-01', '2026-10-02', 'planned', 1,
		   gen_random_uuid(), gen_random_uuid(), now(), now())`,
		`UPDATE pf_cropcycle.collection_statement_view SET rolls = 1`,
		`DELETE FROM pf_cropcycle.collection_schedule_view`,
	} {
		err := tenant.WithTenantTx(context.Background(), f.db, f.tenant, func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), q)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("r_cropcycle phải hết quyền ghi van (%s): %v", strings.Fields(q)[0], err)
		}
	}
}
