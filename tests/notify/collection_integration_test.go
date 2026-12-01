package notify_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient"
	apiclientport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient/port"
	coopport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/notify/port"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/dbadmin"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/outbox"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

// RB-6 chiều mua (G3-2), mẫu của hệ HTX (#338): lịch gom / bảng kê số cuộn MKG mới trong sổ song phương → quản lý HTX của
// đúng Nút HTX nhận thông báo (mở /htx/thu-gom); Nút khác không nhận; giao lặp không trùng.
func TestCollectionNotifications_RB6_BuySide(t *testing.T) {
	f := newFixture(t)
	coopA, coopB := ids.New(), ids.New()
	mgrA := f.userIn(f.tenant, coopA, authz.Scope{Units: []string{ward1}}, partyport.RoleCoopManager)
	mgrB := f.userIn(f.tenant, coopB, authz.Scope{Units: []string{ward1}}, partyport.RoleCoopManager)
	sched := f.event(f.tenant, apiclientport.EventCollectionScheduleReceived, apiclientport.CollectionScheduleReceivedV1{
		RecordID: ids.New(), PairID: ids.New(), HTXRef: coopA, ScheduleRef: ids.New(), CommuneCode: ward1, WindowFrom: "2026-10-01",
		WindowTo: "2026-10-05", Status: "planned", Revision: 1})
	f.process(port.ConsumerCropCycle, sched)
	f.process(port.ConsumerCropCycle, sched)
	f.process(port.ConsumerCropCycle, f.event(f.tenant, apiclientport.EventRollCountStatementReceived, apiclientport.RollCountStatementReceivedV1{
		RecordID: ids.New(), PairID: ids.New(), HTXRef: coopA, StatementRef: ids.New(), CollectedOn: "2026-09-29", Rolls: 120, Revision: 2}))
	in := mgrA.inbox()
	if len(in) != 2 {
		t.Fatalf("quản lý HTX A: %v", in)
	}
	kinds := map[any]map[string]any{}
	for _, n := range in {
		kinds[n["kind"]] = n
	}
	s, st := kinds[coopport.KindCollectionSchedule], kinds[coopport.KindCollectionStatement]
	if s == nil || st == nil || s["deep_link"] != "/htx/thu-gom" || !strings.Contains(s["body"].(string), "01/10/2026") ||
		!strings.Contains(st["title"].(string), "đã được MKG sửa") || !strings.Contains(st["body"].(string), "120 cuộn") {
		t.Fatalf("nội dung thông báo: %v", in)
	}
	if len(mgrB.inbox()) != 0 {
		t.Fatal("HTX khác không nhận thông báo thu gom")
	}
}

// bilateralEvents đọc sự kiện bản ghi song phương mới trong outbox của tenant tid (vai ag_outbox_publisher, như
// outbox-publisher), cũ trước.
func bilateralEvents(t *testing.T, env *pgtest.Env, tid uuid.UUID) []outbox.Envelope {
	t.Helper()
	rows, err := env.Pool(t, migrations.PF, dbadmin.OutboxPublisher).Query(context.Background(), `SELECT id, tenant_id, event_type,
	    schema_version, occurred_at, recorded_at, producer, payload FROM shared.outbox
	  WHERE tenant_id = $1 AND event_type = ANY($2) ORDER BY recorded_at, id`, tid,
		[]string{apiclientport.EventCollectionScheduleReceived, apiclientport.EventRollCountStatementReceived})
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (outbox.Envelope, error) {
		var e outbox.Envelope
		var payload []byte
		err := r.Scan(&e.EventID, &e.TenantID, &e.EventType, &e.SchemaVersion, &e.OccurredAt, &e.RecordedAt, &e.Producer, &payload)
		e.Payload = payload
		return e, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// NDC-MKG-VALVE-BILATERAL-NOTIFY (#338), DB thật: MKG (tenant đối tác) nạp lịch gom + bảng kê vào sổ song phương ở lõi qua
// cổng BilateralLedger của cổng tích hợp → job apiclient_bilateral_notify (tìm việc bằng ag_ops_jobs, chạy dưới tenant
// chủ) phát sự kiện vào outbox của TENANT CHỦ → pf/notify + mẫu của hệ HTX → quản lý HTX của đúng Nút nhận đúng một thông
// báo mỗi bản ghi. Nút khác cùng tenant, tenant thứ ba (kể cả người cùng mã Nút) và tenant MKG không nhận gì; chạy lại job,
// nộp lặp cùng nội dung (no-op ở sổ) và giao lặp sự kiện không sinh thông báo thứ hai; bản sửa (revision 2) báo "đã được
// MKG sửa".
func TestBilateralRecordNotifiesOwnerCoopManager_NDC338(t *testing.T) {
	f := newFixture(t)
	env := pgtest.Get(t)
	ctx := context.Background()
	mod := apiclient.New(env.Pool(t, migrations.PF, dbadmin.AppPlatform), clock.System{}, apiclient.Deps{})
	parties := apiclient.BilateralNotifyParties(env.Pool(t, migrations.PF, dbadmin.OpsJobs))
	owner, third, mkg := f.tenant, ids.New(), ids.New()
	htx1, htx2, htx3 := ids.New(), ids.New(), ids.New()
	party := func(tid, node uuid.UUID) apiclientport.HTXParty {
		return apiclientport.HTXParty{Tenant: tid, Node: node, Actor: ids.New()}
	}
	// Cặp của Nút htx1 (tenant chủ) và của Nút htx3 ở tenant thứ ba, cùng đối tác MKG.
	if _, err := mod.BilateralHTX().EstablishPair(ctx, party(owner, htx1), mkg); err != nil {
		t.Fatal(err)
	}
	if _, err := mod.BilateralHTX().EstablishPair(ctx, party(third, htx3), mkg); err != nil {
		t.Fatal(err)
	}
	sc := authz.Scope{Units: []string{ward1}}
	mgr1 := f.userIn(owner, htx1, sc, partyport.RoleCoopManager)
	others := map[string]caller{
		"Nút khác cùng tenant":      f.userIn(owner, htx2, sc, partyport.RoleCoopManager),
		"cán bộ khuyến nông":        f.userIn(owner, htx1, sc, partyport.RoleKNOfficer),
		"tenant thứ ba":             f.userIn(third, htx3, sc, partyport.RoleCoopManager),
		"tenant thứ ba cùng mã Nút": f.userIn(third, htx1, sc, partyport.RoleCoopManager),
		"tenant MKG":                f.userIn(mkg, htx1, sc, partyport.RoleCoopManager),
	}

	schedRef, stRef := ids.New(), ids.New()
	submit := func(contract string, payload map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		if err := mod.BilateralLedger().AppendCounterparty(ctx, mkg, apiclientport.BilateralSubmission{Contract: contract, ContractVersion: 1,
			HTXRef: htx1, Payload: raw, Channel: apiclientport.ChannelAPI, ClientID: ids.New(), BatchID: ids.New()}); err != nil {
			t.Fatalf("MKG nạp %s: %v", contract, err)
		}
	}
	statement := func(rev, rolls int) map[string]any {
		return map[string]any{"statement_ref": stRef.String(), "schedule_ref": schedRef.String(), "htx_ref": htx1.String(),
			"plot_ref": ids.New().String(), "season_ref": nil, "collected_on": "2026-10-09", "rolls": rolls, "revision": rev}
	}
	run := func(what string) int {
		t.Helper()
		n, err := mod.BilateralNotifier().Run(ctx, parties)
		if err != nil {
			t.Fatalf("%s: job: %v", what, err)
		}
		return n
	}
	delivered := map[uuid.UUID]bool{}
	deliver := func() int {
		t.Helper()
		n := 0
		for _, e := range bilateralEvents(t, env, owner) {
			if !delivered[e.EventID] {
				delivered[e.EventID] = true
				f.process(port.ConsumerCropCycle, e)
				n++
			}
		}
		return n
	}

	submit("collection_schedule", map[string]any{"schedule_ref": schedRef.String(), "htx_ref": htx1.String(),
		"commune_code": ward1, "window_from": "2026-10-10", "window_to": "2026-10-12", "status": "confirmed", "revision": 1})
	p1 := statement(1, 46)
	submit("roll_count_statement", p1)
	if n := run("lượt 1"); n != 2 {
		t.Fatalf("lượt 1: 2 sự kiện (lịch gom + bảng kê), có %d", n)
	}
	if n := deliver(); n != 2 {
		t.Fatalf("outbox tenant chủ: 2 sự kiện, có %d", n)
	}
	for _, tid := range []uuid.UUID{mkg, third} {
		if evs := bilateralEvents(t, env, tid); len(evs) != 0 {
			t.Fatalf("tenant %s không được có sự kiện: %v", tid, evs)
		}
	}
	in := mgr1.inbox()
	byKind := map[any]map[string]any{}
	for _, n := range in {
		byKind[n["kind"]] = n
	}
	s, st := byKind[coopport.KindCollectionSchedule], byKind[coopport.KindCollectionStatement]
	if len(in) != 2 || s == nil || st == nil || s["deep_link"] != "/htx/thu-gom" || st["deep_link"] != "/htx/thu-gom" ||
		!strings.Contains(s["body"].(string), "10/10/2026") || st["title"] != "Bảng kê số cuộn cần xác nhận" ||
		!strings.Contains(st["body"].(string), "46 cuộn") || strings.Contains(st["body"].(string), p1["plot_ref"].(string)) {
		t.Fatalf("quản lý HTX của Nút htx1: %v", in)
	}
	for who, c := range others {
		if got := c.inbox(); len(got) != 0 {
			t.Fatalf("%s không được nhận thông báo: %v", who, got)
		}
	}

	// Chạy lại job, nộp lặp cùng nội dung (no-op ở sổ), giao lặp sự kiện → không có gì mới.
	if n := run("lượt lặp"); n != 0 {
		t.Fatalf("chạy lại job: %d sự kiện mới", n)
	}
	submit("roll_count_statement", p1)
	if n := run("nộp lặp"); n != 0 {
		t.Fatalf("nộp lặp cùng nội dung: %d sự kiện mới", n)
	}
	for _, e := range bilateralEvents(t, env, owner) {
		if f.process(port.ConsumerCropCycle, e) {
			t.Fatal("inbox phải bỏ qua lần giao lặp")
		}
	}
	if got := mgr1.inbox(); len(got) != 2 {
		t.Fatalf("không báo trùng: %v", got)
	}

	// Bản sửa (revision 2) → đúng một thông báo "đã được MKG sửa".
	submit("roll_count_statement", statement(2, 44))
	if n := run("bản sửa"); n != 1 {
		t.Fatalf("bản sửa: 1 sự kiện, có %d", n)
	}
	if n := deliver(); n != 1 {
		t.Fatalf("bản sửa: 1 sự kiện ở tenant chủ, có %d", n)
	}
	in = mgr1.inbox()
	if len(in) != 3 || in[0]["title"] != "Bảng kê số cuộn đã được MKG sửa — cần xác nhận lại" || !strings.Contains(in[0]["body"].(string), "44 cuộn") {
		t.Fatalf("bản sửa: %v", in)
	}
	for who, c := range others {
		if got := c.inbox(); len(got) != 0 {
			t.Fatalf("%s không được nhận thông báo: %v", who, got)
		}
	}
}
