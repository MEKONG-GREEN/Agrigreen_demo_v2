package migrations_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

// NDC-MKG-VALVE-BILATERAL-NOTIFY (#338): database dừng ở migration pf cuối trước gói, sổ song phương ở lõi đã có bản ghi
// của hai cặp (hai tenant chủ) và một cặp chưa có bản ghi; nâng lên đầu rồi kiểm: con trỏ thông báo của mỗi cặp có bản ghi
// = last_seq của cặp (bản ghi cũ không báo hồi tố), cặp chưa có bản ghi không có con trỏ; r_apiclient chỉ SELECT /
// INSERT / UPDATE con trỏ (không DELETE); ag_ops_jobs chỉ đọc hai cột định danh của sổ vòng đời cặp, không đọc bản ghi.
func TestBilateralNotifyCursorSeed_NDC338(t *testing.T) {
	ctx := context.Background()
	pool, dsn := upgradeEnv(t, migrations.PF, lastVersionBefore(t, "pf", 20261202030000))
	env := pgtest.Get(t)
	admin := adminPoolFor(t, env.AdminURL, dsn)

	ownerA, ownerB, mkg := ids.New(), ids.New(), ids.New()
	type pairSeed struct{ owner, node, pair uuid.UUID }
	pairs := []pairSeed{{ownerA, ids.New(), ids.New()}, {ownerB, ids.New(), ids.New()}, {ownerB, ids.New(), ids.New()}}
	newPairEvent := strings.Replace(strings.Replace(seedPairEventSQL, "pf_coop.bilateral_pair_event", "pf_apiclient.bilateral_pair_event", 1),
		"'cooperative.bilateral.v1'", "'apiclient.bilateral.v1'", 1)
	newRecord := strings.Replace(strings.Replace(seedRecordSQL, "pf_coop.bilateral_record", "pf_apiclient.bilateral_record", 1),
		"'cooperative.bilateral.v1'", "'apiclient.bilateral.v1'", 1)
	for _, p := range pairs {
		execAs(t, pool, p.owner, p.node, nil, newPairEvent, ids.New(), p.owner, p.pair, p.node, mkg, "established", nil, ids.New(), "1")
	}
	add := func(p pairSeed, n int) {
		for i := 0; i < n; i++ {
			ref := ids.New().String()
			execAs(t, pool, mkg, uuid.Nil, nil, newRecord, ids.New(), p.owner, p.pair, p.node, mkg, "roll_count_statement", ref+"|1", ref+"|1",
				`{"statement_ref":"`+ref+`","schedule_ref":null,"htx_ref":"`+p.node.String()+`","plot_ref":"`+ids.New().String()+
					`","season_ref":null,"collected_on":"2026-10-09","rolls":5,"revision":1}`, "a")
		}
	}
	add(pairs[0], 3)
	add(pairs[1], 1)

	migrateDir(t, dsn, "pf", 0)

	want := map[uuid.UUID]int64{pairs[0].pair: 3, pairs[1].pair: 1}
	for _, p := range pairs {
		var last int64
		err := admin.QueryRow(ctx, `SELECT last_seq FROM pf_apiclient.bilateral_notify_cursor WHERE tenant_id = $1 AND pair_id = $2`,
			p.owner, p.pair).Scan(&last)
		if w, ok := want[p.pair]; ok {
			if err != nil || last != w {
				t.Fatalf("con trỏ cặp %s: %d %v, muốn %d", p.pair, last, err, w)
			}
		} else if err == nil {
			t.Fatalf("cặp chưa có bản ghi không có con trỏ khởi tạo: %d", last)
		}
	}
	var sel, ins, upd, del, opsCols, opsRecord, opsPayload bool
	if err := admin.QueryRow(ctx, `SELECT
	    has_table_privilege('r_apiclient', 'pf_apiclient.bilateral_notify_cursor', 'SELECT'),
	    has_table_privilege('r_apiclient', 'pf_apiclient.bilateral_notify_cursor', 'INSERT'),
	    has_table_privilege('r_apiclient', 'pf_apiclient.bilateral_notify_cursor', 'UPDATE'),
	    has_table_privilege('r_apiclient', 'pf_apiclient.bilateral_notify_cursor', 'DELETE'),
	    has_column_privilege('ag_ops_jobs', 'pf_apiclient.bilateral_pair_event', 'htx_node_id', 'SELECT'),
	    has_table_privilege('ag_ops_jobs', 'pf_apiclient.bilateral_record', 'SELECT'),
	    has_column_privilege('ag_ops_jobs', 'pf_apiclient.bilateral_pair_event', 'counterparty_tenant_id', 'SELECT')`).
		Scan(&sel, &ins, &upd, &del, &opsCols, &opsRecord, &opsPayload); err != nil {
		t.Fatal(err)
	}
	if !sel || !ins || !upd || del || !opsCols || opsRecord || opsPayload {
		t.Fatalf("quyền: r_apiclient S/I/U/D %v/%v/%v/%v; ag_ops_jobs htx_node_id %v, bản ghi %v, counterparty %v",
			sel, ins, upd, del, opsCols, opsRecord, opsPayload)
	}
}
