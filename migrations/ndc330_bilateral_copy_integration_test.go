package migrations_test

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

// NDC-MKG-VALVE-BILATERAL (#330, báo cáo #324 D-30): diễn tập chép một lần sổ song phương MKG ↔ HTX từ hệ HTX
// (pf_coop.bilateral_*, pf 000135) ra lõi chung (pf_apiclient.bilateral_*, pf 20261201030000–03). Database dừng ở
// migration pf cuối trước gói, nạp sổ cũ cho hai tenant chủ (ba Nút HTX, cặp đang hiệu lực và cặp đã chấm dứt, bản ghi
// bên a của MKG và xác nhận bên b của HTX), nâng lên đầu rồi kiểm:
//   - đếm trước/sau bằng scripts/ndc330-bilateral-copy/count.sql khớp từng (bảng, tenant chủ);
//   - từng dòng giữ id, seq của cặp, băm payload; origin_recorded_at = recorded_at cũ; chuỗi của cặp đi tiếp (bản ghi
//     mới sau chép nhận seq kế tiếp);
//   - bảng cũ còn đủ dòng nhưng r_cooperative hết quyền INSERT; van pf_cropcycle.collection_* hết quyền ghi của
//     r_cropcycle (giữ SELECT).

const seedPairEventSQL = `INSERT INTO pf_coop.bilateral_pair_event (id, tenant_id, stream_key, pair_id, htx_node_id, counterparty_tenant_id,
    author_side, action, reason, event_time, actor_ref, idem_key, rule_version)
  VALUES ($1::uuid, $2::uuid, 'pair:' || $3::uuid::text, $3::uuid, $4::uuid, $5::uuid, 'b', $6::text, $7::text, now(), $8::uuid,
    'pair:' || $3::uuid::text || ':' || $9::text, 'cooperative.bilateral.v1')`

const seedRecordSQL = `INSERT INTO pf_coop.bilateral_record (id, tenant_id, stream_key, pair_id, htx_node_id, counterparty_tenant_id, contract,
    contract_version, record_ref, business_key, payload, payload_sha256, author_side, channel, client_id, batch_id, item_index, event_time,
    actor_ref, idem_key, rule_version)
  VALUES ($1::uuid, $2::uuid, 'pair:' || $3::uuid::text, $3::uuid, $4::uuid, $5::uuid, $6::text, 1, $7::text, $8::text, $9::text::jsonb,
    encode(sha256(convert_to($9::text, 'UTF8')), 'hex'), $10::text, CASE WHEN $10::text = 'a' THEN 'api' ELSE 'app' END,
    CASE WHEN $10::text = 'a' THEN gen_random_uuid() END, CASE WHEN $10::text = 'a' THEN gen_random_uuid() END, CASE WHEN $10::text = 'a' THEN 0 END,
    now(), gen_random_uuid(), 'rec:' || $3::uuid::text || ':' || $6::text || ':v1:' || $8::text, 'cooperative.bilateral.v1')`

// execAs chạy q trong giao dịch có ngữ cảnh (app.tenant_id, app.node_id) của phía tác giả (vai migrator NOBYPASSRLS,
// bảng FORCE RLS — chính sách hai bên quyết định WITH CHECK). Câu có RETURNING trả một số nguyên qua out (nil = bỏ qua).
func execAs(t *testing.T, pool *pgxpool.Pool, tenantID, node uuid.UUID, out *int64, q string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	n := ""
	if node != uuid.Nil {
		n = node.String()
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true), set_config('app.node_id', $2, true)`, tenantID.String(), n); err != nil {
		t.Fatal(err)
	}
	if out != nil {
		err = tx.QueryRow(ctx, q, args...).Scan(out)
	} else {
		_, err = tx.Exec(ctx, q, args...)
	}
	if err != nil {
		t.Fatalf("ghi sổ: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestBilateralLedgerCopyToCore_NDC330(t *testing.T) {
	ctx := context.Background()
	pool, dsn := upgradeEnv(t, migrations.PF, lastVersionBefore(t, "pf", 20261201030000))
	env := pgtest.Get(t)

	ownerA, ownerB, mkg := ids.New(), ids.New(), ids.New()
	n1, n2, n3 := ids.New(), ids.New(), ids.New()
	for _, c := range []struct{ owner, node uuid.UUID }{{ownerA, n1}, {ownerA, n2}, {ownerB, n3}} {
		execAs(t, pool, c.owner, uuid.Nil, nil, `INSERT INTO pf_party.org (tenant_id, ref, kind, code, name, admin_unit_code, active, last_event_id, last_seq)
		  VALUES ($1, $2, 'cooperative', $3, 'HTX song phương (thử #330)', '89123', true, gen_random_uuid(), 1)`, c.owner, c.node, "N330-"+c.node.String()[28:])
		execAs(t, pool, c.owner, uuid.Nil, nil, `INSERT INTO pf_coop.cooperative (tenant_id, org_ref) VALUES ($1, $2)`, c.owner, c.node)
	}
	type pairSeed struct {
		owner, node, pair uuid.UUID
		terminated        bool
	}
	pairs := []pairSeed{{ownerA, n1, ids.New(), false}, {ownerA, n2, ids.New(), true}, {ownerB, n3, ids.New(), false}}
	reason := "Kết thúc hợp đồng thu mua vụ"
	for _, p := range pairs {
		execAs(t, pool, p.owner, p.node, nil, seedPairEventSQL, ids.New(), p.owner, p.pair, p.node, mkg, "established", nil, ids.New(), "1")
		if p.terminated {
			execAs(t, pool, p.owner, p.node, nil, seedPairEventSQL, ids.New(), p.owner, p.pair, p.node, mkg, "terminated", reason, ids.New(), "2")
		}
	}
	stmt := func(ref, htx uuid.UUID, rev, rolls int) string {
		return `{"statement_ref":"` + ref.String() + `","schedule_ref":null,"htx_ref":"` + htx.String() + `","plot_ref":"` + ids.New().String() +
			`","season_ref":null,"collected_on":"2026-10-09","rolls":` + strconv.Itoa(rolls) + `,"revision":` + strconv.Itoa(rev) + `}`
	}
	recIDs := map[uuid.UUID]uuid.UUID{} // id → cặp
	add := func(p pairSeed, contract, side, key, payload string) {
		id := ids.New()
		recIDs[id] = p.pair
		tid, node := mkg, uuid.Nil
		if side == "b" {
			tid, node = p.owner, p.node
		}
		execAs(t, pool, tid, node, nil, seedRecordSQL, id, p.owner, p.pair, p.node, mkg, contract, key, key, payload, side)
	}
	st1 := ids.New()
	add(pairs[0], "collection_schedule", "a", ids.New().String()+"|2", `{"schedule_ref":"`+ids.New().String()+`"}`)
	add(pairs[0], "roll_count_statement", "a", st1.String()+"|1", stmt(st1, n1, 1, 46))
	add(pairs[0], "roll_count_statement", "a", st1.String()+"|2", stmt(st1, n1, 2, 44))
	add(pairs[0], "htx_roll_confirmation", "b", ids.New().String(), `{"statement_ref":"`+st1.String()+`","outcome":"confirmed"}`)
	st2, st3 := ids.New(), ids.New()
	add(pairs[1], "roll_count_statement", "a", st2.String()+"|1", stmt(st2, n2, 1, 12))
	add(pairs[2], "roll_count_statement", "a", st3.String()+"|1", stmt(st3, n3, 1, 7))

	admin := adminPoolFor(t, env.AdminURL, dsn)
	script, err := os.ReadFile("../scripts/ndc330-bilateral-copy/count.sql")
	if err != nil {
		t.Fatal(err)
	}
	before, after, ok := strings.Cut(string(script), "-- 2. Sau")
	if !ok {
		t.Fatal("count.sql thiếu mục 2. Sau")
	}
	_, before, _ = strings.Cut(before, "-- 1. Trước")
	counts := map[string]int64{}
	rows, err := admin.Query(ctx, before)
	if err != nil {
		t.Fatalf("count.sql mục 1: %v", err)
	}
	for rows.Next() {
		var bang string
		var tid uuid.UUID
		var n int64
		if err := rows.Scan(&bang, &tid, &n); err != nil {
			t.Fatal(err)
		}
		counts[bang+" "+tid.String()] = n
	}
	rows.Close()
	if counts["bilateral_pair_event "+ownerA.String()] != 3 || counts["bilateral_pair_event "+ownerB.String()] != 1 ||
		counts["bilateral_record "+ownerA.String()] != 5 || counts["bilateral_record "+ownerB.String()] != 1 {
		t.Fatalf("đếm trước: %v", counts)
	}
	oldAt := map[uuid.UUID]time.Time{}
	rows, err = admin.Query(ctx, `SELECT id, recorded_at FROM pf_coop.bilateral_record`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			t.Fatal(err)
		}
		oldAt[id] = at
	}
	rows.Close()

	migrateDir(t, dsn, "pf", 0)

	// Mục 2 của kịch bản đếm: mọi (bảng, tenant chủ) khớp, dòng TONG = 4 sự kiện cặp + 6 bản ghi.
	rows, err = admin.Query(ctx, after)
	if err != nil {
		t.Fatalf("count.sql mục 2: %v", err)
	}
	lines := 0
	var totalSrc, totalDst int64
	for rows.Next() {
		var bang, tid string
		var src, dst, ps, pd int64
		var match bool
		if err := rows.Scan(&bang, &tid, &src, &dst, &ps, &pd, &match); err != nil {
			t.Fatal(err)
		}
		lines++
		if !match {
			t.Errorf("không khớp %s/%s: nguồn %d đích %d, cặp %d/%d", bang, tid, src, dst, ps, pd)
		}
		if bang == "TONG" {
			totalSrc, totalDst = src, dst
		}
	}
	rows.Close()
	if lines != 5 || totalSrc != 10 || totalDst != 10 {
		t.Fatalf("đếm sau: %d dòng, tổng nguồn %d đích %d", lines, totalSrc, totalDst)
	}

	// Từng bản ghi: cùng cặp, seq, băm; origin_recorded_at = recorded_at cũ.
	for id, pair := range recIDs {
		var gotPair uuid.UUID
		var seq, oldSeq int64
		var sum, oldSum string
		var origin time.Time
		if err := admin.QueryRow(ctx, `SELECT d.pair_id, d.seq, o.seq, d.payload_sha256, o.payload_sha256, d.origin_recorded_at
		  FROM pf_apiclient.bilateral_record d JOIN pf_coop.bilateral_record o ON o.id = d.id WHERE d.id = $1`, id).
			Scan(&gotPair, &seq, &oldSeq, &sum, &oldSum, &origin); err != nil {
			t.Fatalf("bản ghi %s: %v", id, err)
		}
		if gotPair != pair || seq != oldSeq || sum != oldSum || !origin.Equal(oldAt[id]) {
			t.Errorf("bản ghi %s: cặp %s/%s seq %d/%d băm khớp %v origin %v/%v", id, gotPair, pair, seq, oldSeq, sum == oldSum, origin, oldAt[id])
		}
	}
	// Chuỗi của cặp n1 đi tiếp ở sổ mới: bản ghi bên a kế tiếp nhận seq 5.
	st4 := ids.New()
	newRecord := strings.Replace(strings.Replace(seedRecordSQL, "pf_coop.bilateral_record", "pf_apiclient.bilateral_record", 1),
		"'cooperative.bilateral.v1')", "'apiclient.bilateral.v1') RETURNING seq", 1)
	var next int64
	execAs(t, pool, mkg, uuid.Nil, &next, newRecord, ids.New(), ownerA, pairs[0].pair, n1, mkg, "roll_count_statement", st4.String()+"|1",
		st4.String()+"|1", stmt(st4, n1, 1, 3), "a")
	if next != 5 {
		t.Fatalf("seq kế tiếp của cặp sau chép = %d, muốn 5", next)
	}

	// Quyền: sổ cũ chỉ đọc; sổ mới r_apiclient SELECT/INSERT; van collection_* hết quyền ghi, giữ đọc.
	var oldRows int
	var coopIns, coopSel, apiIns, apiSel, ccIns, ccUpd, ccSel bool
	if err := admin.QueryRow(ctx, `SELECT (SELECT count(*) FROM pf_coop.bilateral_record),
	    has_table_privilege('r_cooperative', 'pf_coop.bilateral_record', 'INSERT'),
	    has_table_privilege('r_cooperative', 'pf_coop.bilateral_record', 'SELECT'),
	    has_table_privilege('r_apiclient', 'pf_apiclient.bilateral_record', 'INSERT'),
	    has_table_privilege('r_apiclient', 'pf_apiclient.bilateral_record', 'SELECT'),
	    has_table_privilege('r_cropcycle', 'pf_cropcycle.collection_response', 'INSERT'),
	    has_table_privilege('r_cropcycle', 'pf_cropcycle.collection_statement_view', 'UPDATE'),
	    has_table_privilege('r_cropcycle', 'pf_cropcycle.collection_statement_view', 'SELECT')`).
		Scan(&oldRows, &coopIns, &coopSel, &apiIns, &apiSel, &ccIns, &ccUpd, &ccSel); err != nil {
		t.Fatal(err)
	}
	if oldRows != 6 || coopIns || !coopSel || !apiIns || !apiSel || ccIns || ccUpd || !ccSel {
		t.Fatalf("sổ cũ %d dòng; r_cooperative INSERT %v SELECT %v; r_apiclient INSERT %v SELECT %v; r_cropcycle INSERT %v UPDATE %v SELECT %v",
			oldRows, coopIns, coopSel, apiIns, apiSel, ccIns, ccUpd, ccSel)
	}
}
