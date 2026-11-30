package handler_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/accounts"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/accounts/keycloak"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/accounts/port"
	mdport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/masterdata/port"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz/authztest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/dbadmin"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/httpx"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/idempotency"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/inbox"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/pgtest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/telemetry"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/vault/identity/client/clienttest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

// #335 (ADR-0061 bổ sung 30/11): pf/accounts với hai realm — người dùng hệ HTX (coop_manager, farmer) ở realm htx,
// tài khoản khác ở realm agrigreen. Một module, Admin API và Application API dùng chung Directory keycloak.Realms.
type realmsFixture struct {
	adm       *fixture       // Admin API (/v1/accounts/users…)
	app       *farmerFixture // Application API (/v1/farmer-accounts…)
	main, htx *keycloak.Memory
}

func newRealmsFixture(t *testing.T) *realmsFixture {
	env := pgtest.Get(t)
	iss := authztest.New(t)
	ops := env.Pool(t, migrations.PF, "platform_api")
	main := keycloak.NewMemory()
	htx := keycloak.NewMemory(append([]string{"offline_access"}, authz.HTXRealmRoles...)...)
	pty := newFakeParty()
	hh := &fakeHouseholds{m: map[uuid.UUID]map[uuid.UUID]partyport.HouseholdMembership{}}
	vault := clienttest.New()
	mod := accounts.New(env.Pool(t, migrations.PF, dbadmin.AppPlatform), clock.System{}, accounts.Deps{
		Directory: &keycloak.Realms{Main: main, HTX: htx}, Scope: pty, Orgs: pty, Households: hh, Vault: vault,
		Params: fixedParams{mdport.ParamActivationGrantLifespan: "48"}})
	adminEng := httpx.NewEngine(telemetry.NewLogger("test", io.Discard), 1<<20)
	mod.RegisterAdmin(adminEng.Group("/v1", httpx.Authenticate(iss.Verifier()), httpx.RequireMFA(), idempotency.Middleware(ops)))
	appEng := httpx.NewEngine(telemetry.NewLogger("test", io.Discard), 1<<20)
	mod.RegisterApp(appEng.Group("/v1", httpx.Authenticate(iss.Verifier()), idempotency.Middleware(ops)))
	adminSrv, appSrv := httptest.NewServer(adminEng), httptest.NewServer(appEng)
	t.Cleanup(adminSrv.Close)
	t.Cleanup(appSrv.Close)
	pool := env.Pool(t, migrations.PF, accounts.DBRole)
	tid := ids.New()
	adm := &fixture{t: t, env: env, iss: iss, admin: adminSrv, dir: main, party: pty, mod: mod, pool: pool, tenant: tid}
	adm.national = pty.add(tid, partyport.OrgTTKNNational, "")
	adm.team30292 = pty.add(tid, partyport.OrgExtensionTeam, "30292")
	adm.coop30292 = pty.add(tid, partyport.OrgCooperative, "30292")
	app := &farmerFixture{t: t, env: env, iss: iss, srv: appSrv, dir: htx, party: pty, hh: hh, vault: vault,
		mod: mod, pool: pool, logs: &syncBuffer{}, tenant: tid, team30292: adm.team30292, coop30292: adm.coop30292}
	return &realmsFixture{adm: adm, app: app, main: main, htx: htx}
}

func in(m *keycloak.Memory, id uuid.UUID) bool {
	_, err := m.GetUser(context.Background(), id)
	return err == nil
}

func enabledIn(m *keycloak.Memory, id uuid.UUID) bool {
	u, err := m.GetUser(context.Background(), id)
	return err == nil && u.Enabled
}

// Nghiệm thu #335: tạo, khóa, kích hoạt nông dân và quản lý HTX đi vào realm htx; tài khoản khác ở realm agrigreen.
func TestHTXAccountsLiveInHTXRealm_NDC335(t *testing.T) {
	r := newRealmsFixture(t)
	f, ctx := r.adm, context.Background()
	nat := f.nationalAdmin()

	// Tạo: quản lý HTX ở realm htx (email kích hoạt từ realm htx); cán bộ KN và cán bộ HTX có vai ngoài hệ HTX
	// (plot_editor) ở realm agrigreen.
	mgrID := nat.create(person(f.coop30292, "coop_manager"))
	knID := nat.create(person(f.team30292, "kn_officer"))
	editorID := nat.create(person(f.coop30292, "plot_editor"))
	if !in(r.htx, mgrID) || in(r.main, mgrID) {
		t.Fatalf("quản lý HTX: htx=%v agrigreen=%v, mong chỉ ở htx", in(r.htx, mgrID), in(r.main, mgrID))
	}
	for _, id := range []uuid.UUID{knID, editorID} {
		if in(r.htx, id) || !in(r.main, id) {
			t.Fatalf("%s: htx=%v agrigreen=%v, mong chỉ ở agrigreen", id, in(r.htx, id), in(r.main, id))
		}
	}
	if s := r.htx.Sent(); len(s) != 1 || s[0].UserID != mgrID {
		t.Fatalf("email kích hoạt quản lý HTX phải phát từ realm htx: %+v", s)
	}
	if roles, _ := r.htx.RealmRoles(ctx, mgrID); !slices.Equal(roles, []string{"coop_manager"}) {
		t.Fatalf("vai quản lý HTX ở realm htx: %v", roles)
	}
	// Trùng email kiểm trên cả hai realm.
	dup := person(f.team30292, "kn_officer")
	mgrUser, _ := r.htx.GetUser(ctx, mgrID)
	dup["email"] = mgrUser.Email
	if res := nat.do(http.MethodPost, "/v1/accounts/users", dup); res.status != http.StatusConflict || res.body["code"] != "accounts.user_exists" {
		t.Fatalf("trùng email với tài khoản realm htx: %d %v", res.status, res.body)
	}

	// Danh sách và chi tiết của Admin API thấy tài khoản cả hai realm.
	lst := nat.do(http.MethodGet, "/v1/accounts/users?limit=100", nil)
	var got []string
	for _, it := range lst.body["items"].([]any) {
		got = append(got, it.(map[string]any)["id"].(string))
	}
	for _, id := range []uuid.UUID{mgrID, knID, editorID} {
		if !slices.Contains(got, id.String()) {
			t.Fatalf("danh sách thiếu %s: %v", id, got)
		}
	}
	if res := nat.do(http.MethodGet, "/v1/accounts/users/"+mgrID.String(), nil); res.status != http.StatusOK || str(res.body, "id") != mgrID.String() {
		t.Fatalf("chi tiết quản lý HTX: %d %v", res.status, res.body)
	}

	// Khóa/mở quản lý HTX: ghi ở realm htx.
	path := "/v1/accounts/users/" + mgrID.String()
	if res := nat.do(http.MethodPost, path+"/lock", map[string]any{"reason": goodReason}); res.status != http.StatusOK {
		t.Fatalf("khóa quản lý HTX: %d %v", res.status, res.body)
	}
	if enabledIn(r.htx, mgrID) || r.htx.Logouts(mgrID) != 1 {
		t.Fatalf("khóa quản lý HTX phải tắt tài khoản và thu hồi phiên ở realm htx")
	}
	if res := nat.do(http.MethodPost, path+"/unlock", map[string]any{"reason": "Đã xác minh, quản lý HTX quay lại"}); res.status != http.StatusOK || !enabledIn(r.htx, mgrID) {
		t.Fatalf("mở khóa quản lý HTX: %d %v", res.status, res.body)
	}
	// Đổi sang vai ngoài hệ HTX: vai không có ở realm htx, tài khoản không đổi realm.
	if res := nat.do(http.MethodPost, path+"/assignment", map[string]any{"org_ref": f.coop30292.String(), "roles": []string{"plot_editor"}}); res.status != http.StatusForbidden || res.body["code"] != "accounts.role_not_grantable" {
		t.Fatalf("gán plot_editor cho tài khoản realm htx: %d %v", res.status, res.body)
	}
	if roles, _ := r.htx.RealmRoles(ctx, mgrID); !slices.Equal(roles, []string{"coop_manager"}) || in(r.main, mgrID) {
		t.Fatalf("sau khi từ chối: vai=%v, agrigreen=%v", roles, in(r.main, mgrID))
	}

	// Nông dân: quản lý HTX tạo tài khoản → realm htx; liên kết kích hoạt phát từ realm htx, phát lại cũng vậy.
	a := r.app
	a.household(f.tenant, f.coop30292, "30292", "0912000335")
	mgr := a.as(f.tenant, f.coop30292, partyport.RoleCoopManager)
	res := mgr.post("/v1/farmer-accounts", key(), map[string]any{"phone": "0912000335", "full_name": "Trần Thị Bé"})
	if res.status != http.StatusCreated || str(res.body, "activation", "link") == "" {
		t.Fatalf("tạo nông dân: %d %v", res.status, res.body)
	}
	farmer := uuid.MustParse(str(res.body, "farmer", "user_ref"))
	if !in(r.htx, farmer) || in(r.main, farmer) {
		t.Fatalf("nông dân: htx=%v agrigreen=%v, mong chỉ ở htx", in(r.htx, farmer), in(r.main, farmer))
	}
	if roles, _ := r.htx.RealmRoles(ctx, farmer); !slices.Equal(roles, []string{port.RoleFarmer}) {
		t.Fatalf("vai nông dân ở realm htx: %v", roles)
	}
	if res := mgr.post("/v1/farmer-accounts/"+farmer.String()+"/activation", key(), nil); res.status != http.StatusCreated {
		t.Fatalf("phát lại kích hoạt: %d %v", res.status, res.body)
	}
	if l := r.htx.Links(); len(l) != 2 || l[0].UserID != farmer || l[1].UserID != farmer || len(r.main.Links()) != 0 {
		t.Fatalf("liên kết kích hoạt: htx=%d agrigreen=%d", len(l), len(r.main.Links()))
	}
	// Trùng SĐT nông dân kiểm ở realm htx.
	if res := mgr.post("/v1/farmer-accounts", key(), map[string]any{"phone": "0912000335"}); res.status != http.StatusConflict {
		t.Fatalf("trùng nông dân: %d %v", res.status, res.body)
	}
	// Khóa nông dân qua Admin API: ghi ở realm htx.
	if res := nat.do(http.MethodPost, "/v1/accounts/users/"+farmer.String()+"/lock", map[string]any{"reason": goodReason}); res.status != http.StatusOK || enabledIn(r.htx, farmer) {
		t.Fatalf("khóa nông dân: %d %v", res.status, res.body)
	}

	// Vô hiệu hóa HTX (consumer trạng thái tổ chức ở worker): khóa tài khoản của HTX ở cả hai realm.
	h := f.mod.OrgStatusHandler()
	if ok, err := inbox.Process(ctx, f.pool, port.OrgStatusConsumer, orgEvent(f, partyport.EventOrgDeactivated, f.coop30292), h); err != nil || !ok {
		t.Fatalf("xử lý deactivated: %v %v", ok, err)
	}
	if enabledIn(r.htx, mgrID) || enabledIn(r.main, editorID) || !enabledIn(r.main, knID) {
		t.Fatalf("vô hiệu HTX: quản lý(htx)=%v plot_editor(agrigreen)=%v kn(agrigreen)=%v",
			enabledIn(r.htx, mgrID), enabledIn(r.main, editorID), enabledIn(r.main, knID))
	}
	if ev := f.events(f.tenant, mgrID); ev[len(ev)-1] != "locked:org_deactivated" {
		t.Fatalf("sổ quản lý HTX: %v", ev)
	}
	f.party.setActive(f.tenant, f.coop30292, false)
	if ok, err := inbox.Process(ctx, f.pool, port.OrgStatusConsumer, orgEvent(f, partyport.EventOrgReactivated, f.coop30292), h); err != nil || !ok {
		t.Fatalf("xử lý reactivated: %v %v", ok, err)
	}
	if !enabledIn(r.htx, mgrID) || !enabledIn(r.main, editorID) {
		t.Fatalf("kích hoạt lại HTX: quản lý(htx)=%v plot_editor(agrigreen)=%v", enabledIn(r.htx, mgrID), enabledIn(r.main, editorID))
	}
}
