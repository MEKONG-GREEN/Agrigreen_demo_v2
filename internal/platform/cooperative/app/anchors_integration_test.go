package app_test

// #316 (ADR-0061 bổ sung 30/11): hệ HTX đọc sổ neo ở lõi chung qua hợp đồng pf_party_pub.v1_htx_anchor_aliases dưới vai
// r_cooperative (thành viên r_party_pub do //ag:readpubview) — trạng thái xác nhận (hiện tại và tại mốc báo cáo), phân
// giải bí danh khi đồng bộ ngoại tuyến, lọc hồ sơ HTX theo trạng thái; và đếm dữ liệu của mình cho báo cáo nhận quyền.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/app"
	memberstore "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/member/store"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	shareddb "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/db"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/dbadmin"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

type anchorFx struct {
	t     *testing.T
	admin *pgxpool.Pool
	db    tenant.Beginner
	tid   uuid.UUID
}

func (f anchorFx) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.admin.Exec(context.Background(), q, args...); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
}

// coop tạo Nút HTX (sổ tổ chức ở lõi) + hồ sơ (hệ HTX).
func (f anchorFx) coop() uuid.UUID {
	ref := ids.New()
	f.exec(`INSERT INTO pf_party.org (tenant_id, ref, kind, code, name, admin_unit_code, last_event_id, last_seq)
	  VALUES ($1, $2, 'cooperative', $3, 'HTX', '30001', gen_random_uuid(), 1)`, f.tid, ref, "H"+ref.String()[24:])
	f.exec(`INSERT INTO pf_coop.cooperative (tenant_id, org_ref) VALUES ($1, $2)`, f.tid, ref)
	return ref
}

// anchor ghi bảng chiếu + bí danh của một neo ở lõi (dòng sổ không cần cho hợp đồng đọc): Nút tạm prov (và extra) là bí
// danh, cur là Nút hiện hành; claimedAt != nil → đã nhận quyền (có MST).
func (f anchorFx) anchor(prov, cur uuid.UUID, claimedAt *time.Time, extra ...uuid.UUID) {
	id := ids.New()
	status, key := "provisional", "TMP-"+strings.ToUpper(strings.ReplaceAll(id.String(), "-", "")[20:])
	var mst *string
	var account, by *uuid.UUID
	if claimedAt != nil {
		status, key = "claimed", fmt.Sprintf("16%08d", id[15])
		mst = &key
		a, b := ids.New(), ids.New()
		account, by = &a, &b
	}
	f.exec(`INSERT INTO pf_party.htx_anchor (tenant_id, anchor_id, anchor_key, mst, status, created_by_kind, created_by, provisional_org_ref,
	    org_ref, htx_account_ref, claimed_at, claimed_by, last_event_id, last_seq)
	  VALUES ($1, $2, $3, $4, $5, 'kn', gen_random_uuid(), $6, $7, $8, $9, $10, gen_random_uuid(), 1)`,
		f.tid, id, key, mst, status, prov, cur, account, claimedAt, by)
	for _, org := range append([]uuid.UUID{prov}, extra...) {
		f.exec(`INSERT INTO pf_party.htx_anchor_alias (tenant_id, org_ref, anchor_id, role, event_id) VALUES ($1, $2, $3, 'provisional', gen_random_uuid())`,
			f.tid, org, id)
	}
}

func TestAnchorsReadCorePublication_NDC316(t *testing.T) {
	env := pgtest.Get(t)
	pool := env.Pool(t, migrations.PF, dbadmin.AppPlatform)
	f := anchorFx{t: t, admin: env.AdminPool(t, migrations.PF), db: shareddb.ForModule(pool, shareddb.Module("pf/cooperative")), tid: ids.New()}
	prov, claimedNode, provOnly, none := f.coop(), f.coop(), f.coop(), f.coop()
	at := time.Date(2026, 11, 30, 2, 0, 0, 0, time.UTC)
	f.anchor(prov, claimedNode, &at, claimedNode) // HTX tạm prov đã được HTX thật (claimedNode) nhận quyền
	f.anchor(provOnly, provOnly, nil)             // HTX tạm chưa nhận quyền
	f.exec(`INSERT INTO pf_coop.household (tenant_id, household_ref, commune_code, created_by) VALUES ($1, $2, '30001', gen_random_uuid())`, f.tid, ids.New())
	hh := ids.New()
	f.exec(`INSERT INTO pf_coop.household (tenant_id, household_ref, commune_code, created_by) VALUES ($1, $2, '30001', gen_random_uuid())`, f.tid, hh)
	f.exec(`INSERT INTO pf_coop.household_membership (tenant_id, id, household_ref, org_ref, since_date) VALUES ($1, gen_random_uuid(), $2, $3, '2026-01-01')`,
		f.tid, hh, provOnly)

	p := authz.Principal{ActorRef: ids.New(), TenantID: f.tid, Roles: []string{authz.RolePlatformAdmin}}
	ctx := tenant.WithID(authz.WithPrincipal(context.Background(), p), f.tid)
	a := app.Anchors{DB: f.db}
	all := []uuid.UUID{prov, claimedNode, provOnly, none}
	conf, err := a.Confirmed(ctx, all)
	if err != nil || !conf[prov] || !conf[claimedNode] || conf[provOnly] || conf[none] {
		t.Fatalf("trạng thái xác nhận: %v %v", conf, err)
	}
	for _, tc := range []struct {
		at   time.Time
		want bool
	}{{at.Add(-time.Nanosecond), false}, {at, true}, {at.Add(time.Hour), true}} {
		got, err := a.ConfirmedAt(ctx, []uuid.UUID{prov}, tc.at)
		if err != nil || got[prov] != tc.want {
			t.Fatalf("tại mốc %s muốn %v có %v %v", tc.at, tc.want, got, err)
		}
	}
	for org, want := range map[uuid.UUID]uuid.UUID{prov: claimedNode, claimedNode: claimedNode, provOnly: provOnly, none: none} {
		if cur, err := a.CurrentOrg(ctx, f.tid, org); err != nil || cur != want {
			t.Fatalf("phân giải bí danh %s: %s %v", org, cur, err)
		}
	}
	if c, err := a.DataCounts(ctx, provOnly); err != nil || c.Memberships != 1 || c.Total() != 1 {
		t.Fatalf("đếm dữ liệu HTX: %+v %v", c, err)
	}
	// Đường đọc hồ sơ HTX của hệ HTX: mang trạng thái, lọc được theo trạng thái từ sổ ở lõi.
	err = tenant.WithTenantTx(ctx, f.db, f.tid, func(tx pgx.Tx) error {
		ps, err := memberstore.ProfilesByRefs(ctx, tx, all)
		if err != nil {
			return err
		}
		if len(ps) != 4 || !ps[prov].Confirmed || !ps[claimedNode].Confirmed || ps[provOnly].Confirmed || ps[none].Confirmed {
			t.Errorf("hồ sơ mang trạng thái: %+v", ps)
		}
		ok, err := memberstore.MatchProfiles(ctx, tx, "", nil, nil, "confirmed")
		if err != nil {
			return err
		}
		un, err := memberstore.MatchProfiles(ctx, tx, "", nil, nil, "unconfirmed")
		if err != nil {
			return err
		}
		if len(ok) != 2 || len(un) != 2 {
			t.Errorf("lọc: đã xác nhận %v, chưa xác nhận %v", ok, un)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
