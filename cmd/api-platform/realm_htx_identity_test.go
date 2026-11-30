package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz/authztest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/dbadmin"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/telemetry"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/vault/identity/client/clienttest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

// ADR-0061 bổ sung 30/11 (#323): realm htx cho người dùng và tài khoản dịch vụ của hệ HTX.

const (
	htxConnector = "agrigreen-htx-connector"
	htxAccounts  = "agrigreen-htx-accounts"
)

// Realm htx chỉ có vai của hệ HTX (backend cũng chỉ giữ các vai này — authz.HTXRealmRoles); client đăng nhập là PKCE,
// client dịch vụ chỉ có scope lõi (sổ định danh, lớp hình học chung), không manage-users; không ROPC, không bí mật.
func TestHTXRealmClientsAndRoles_NDC323(t *testing.T) {
	realm := loadIdPRealm(t, "htx-realm.json")
	if realm.Realm != "htx" {
		t.Fatalf("realm=%q, cần htx", realm.Realm)
	}
	if realm.RegistrationAllowed || !realm.BruteForceProtected || !strings.Contains(realm.PasswordPolicy, "length(12)") {
		t.Errorf("realm htx: đăng ký=%v chống dò=%v mật khẩu=%q", realm.RegistrationAllowed, realm.BruteForceProtected, realm.PasswordPolicy)
	}
	var business []string
	for _, r := range realm.Roles.Realm {
		if r.Name == "offline_access" || r.Name == "default-roles-htx" {
			continue
		}
		business = append(business, r.Name)
		if r.Composite || strings.Contains(r.Description, "[MFA]") {
			t.Errorf("vai %s của realm htx phải là vai đơn, không [MFA]", r.Name)
		}
	}
	slices.Sort(business)
	want := slices.Sorted(slices.Values(authz.HTXRealmRoles))
	if !slices.Equal(business, want) {
		t.Errorf("vai nghiệp vụ realm htx = %v, phải đúng %v (authz.HTXRealmRoles)", business, want)
	}

	for _, id := range []string{"agrigreen-htx-app", "htx-web"} {
		c := realm.client(t, id)
		if !c.Enabled || !c.PublicClient || c.ServiceAccounts || !explicitlyFalse(c.ImplicitFlow) ||
			c.Attributes["pkce.code.challenge.method"] != "S256" || !slices.Contains(c.DefaultScopes, "agrigreen-claims") {
			t.Errorf("%s phải là client công khai PKCE S256 có scope agrigreen-claims", id)
		}
		for _, u := range c.RedirectURIs {
			if strings.Contains(u, "*") && !strings.HasSuffix(u, "/*") {
				t.Errorf("%s: redirect URI quá rộng %q", id, u)
			}
		}
	}
	c := realm.client(t, htxConnector)
	if !c.Enabled || c.PublicClient || c.BearerOnly || !c.ServiceAccounts || !explicitlyFalse(c.StandardFlow) {
		t.Errorf("%s phải là client confidential chỉ service account", htxConnector)
	}
	if !slices.Equal(c.DefaultScopes, []string{"basic", "roles", "agrigreen-claims"}) || len(c.OptionalScopes) != 0 || len(c.ProtocolMappers) != 0 {
		t.Errorf("%s scopes=%v optional=%v mappers=%d", htxConnector, c.DefaultScopes, c.OptionalScopes, len(c.ProtocolMappers))
	}
	realmRoles, clientRoles := realm.serviceAccount(t, htxConnector)
	if got := slices.Sorted(slices.Values(realmRoles)); !slices.Equal(got, []string{"htx_anchor_sync", "htx_plot_import"}) || len(clientRoles) != 0 {
		t.Errorf("service account %s: realm=%v client=%v, chỉ được htx_anchor_sync, htx_plot_import", htxConnector, realmRoles, clientRoles)
	}
	// #335: pf/accounts quản lý tài khoản HTX bằng client dịch vụ riêng của realm htx — chỉ vai realm-management quản
	// lý người dùng, không vai realm; bí mật lấy từ biến môi trường lúc nhập realm (placeholder, không giá trị thật).
	a := realm.client(t, htxAccounts)
	if !a.Enabled || a.PublicClient || !a.ServiceAccounts || !explicitlyFalse(a.StandardFlow) ||
		a.Secret == nil || *a.Secret != "${AG_KC_HTX_CLIENT_SECRET}" || !slices.Equal(a.DefaultScopes, []string{"basic", "roles"}) {
		t.Errorf("%s phải là client confidential chỉ service account, bí mật ${AG_KC_HTX_CLIENT_SECRET}", htxAccounts)
	}
	realmRoles, clientRoles = realm.serviceAccount(t, htxAccounts)
	if len(realmRoles) != 0 || len(clientRoles) != 1 ||
		!slices.Equal(clientRoles["realm-management"], []string{"manage-users", "view-users", "query-users", "view-events"}) {
		t.Errorf("service account %s: realm=%v client=%v", htxAccounts, realmRoles, clientRoles)
	}
	for _, u := range realm.Users {
		if u.ServiceAccountClientID != htxConnector && u.ServiceAccountClientID != htxAccounts {
			t.Errorf("realm htx chỉ khai service account của %s, %s; có %s", htxConnector, htxAccounts, u.Username)
		}
	}
	for _, c := range realm.Clients {
		if !explicitlyFalse(c.DirectGrants) || (c.Secret != nil && c.ClientID != htxAccounts) {
			t.Errorf("client %s của realm htx: direct grant phải tắt, không secret trong repo", c.ClientID)
		}
	}
	// Token mang đủ claim backend đọc như realm agrigreen: tenant_id, org_ref (hồ sơ người dùng khai), aud agrigreen-api.
	raw, err := os.ReadFile(filepath.Join(repoRoot, "deploy", "compose", "keycloak", "htx-realm.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`\"name\":\"tenant_id\"`, `\"name\":\"org_ref\"`, `\"name\":\"phone_number\"`, `"included.client.audience": "agrigreen-api"`} {
		if !strings.Contains(string(raw), s) {
			t.Errorf("htx-realm.json thiếu %s", s)
		}
	}
	// Triển khai: Compose và VPS nhập realm htx; api-platform và identity-vault nhận issuer htx, api-internal thì không.
	for file, needles := range map[string][]string{
		"deploy/vps/prepare.sh": {"htx-realm.json"},
		"deploy/compose/docker-compose.yml": {"AG_OIDC_HTX_ISSUER: http://localhost:8180/realms/htx", "<<: [*otel-env, *oidc-env, *oidc-htx-env, *s3-env, *kc-admin-env]",
			// #335: pf/accounts (api-platform, worker qua *kc-admin-env) quản lý tài khoản HTX ở realm htx.
			"AG_KC_HTX_REALM: htx", "AG_KC_HTX_CLIENT_ID: " + htxAccounts, "AG_KC_HTX_ACTIONS_CLIENT_ID: htx-web",
			"AG_KC_HTX_CLIENT_SECRET: ${AG_KC_HTX_CLIENT_SECRET:?"},
		"scripts/gen-dev-secrets.sh":            {"AG_KC_HTX_CLIENT_SECRET="},
		"scripts/gen-dev-secrets.ps1":           {"AG_KC_HTX_CLIENT_SECRET="},
		"deploy/compose/docker-compose.vps.yml": {"AG_OIDC_HTX_ISSUER: https://auth.${AG_DOMAIN}/realms/htx"},
	} {
		b, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range needles {
			if !strings.Contains(string(b), n) {
				t.Errorf("%s thiếu %q", file, n)
			}
		}
	}
}

// Token realm htx: vào được nhóm API HTX của Application API (vai đã lọc), 403 ở API ngoài nhóm, 401 ở Admin API;
// token realm agrigreen không đổi hành vi.
func TestHTXRealmTokenScopedToHTXAPI_NDC323(t *testing.T) {
	f := newFixture(t)
	mods, pools, err := buildModules(context.Background(), func(_ context.Context, role string) (*pgxpool.Pool, error) {
		return f.env.Pool(t, migrations.PF, role), nil
	}, clock.System{}, External{Vault: clienttest.New()})
	if err != nil {
		t.Fatal(err)
	}
	const htxIss = "https://auth.test.agrigreen.local/realms/htx"
	htxKeys := authztest.New(t)
	d := Deps{
		Log: telemetry.NewLogger("test", io.Discard), Verifier: f.iss.Verifier(),
		HTXVerifier: htxKeys.VerifierFor(htxIss).WithRoleAllowlist(authz.HTXRealmRoles),
		Ops:         f.env.Pool(t, migrations.PF, dbadmin.AppPlatform), Modules: mods, Pools: pools,
	}
	app, admin := httptest.NewServer(NewRouter(d)), httptest.NewServer(NewAdminRouter(d))
	t.Cleanup(app.Close)
	t.Cleanup(admin.Close)

	tid, sub := ids.New(), ids.New()
	// Gán nhầm vai quản trị lõi ở realm htx vẫn không có hiệu lực.
	extra := []string{"platform_admin", "registry_admin", "consent_reader", "mkg_sync", "account_admin", "default-roles-htx", "offline_access"}
	user := htxKeys.Sign(t, authztest.Token{Subject: sub, TenantID: tid, Issuer: htxIss, MFA: true,
		Roles: append([]string{"coop_manager"}, extra...)})
	connector := htxKeys.Sign(t, authztest.Token{Subject: ids.New(), TenantID: tid, Issuer: htxIss, AMR: []string{},
		Roles: append([]string{"htx_anchor_sync", "htx_plot_import"}, extra...)})

	call := func(base, method, path, token string) (int, map[string]any) {
		t.Helper()
		var body io.Reader
		if method == http.MethodPost {
			body = strings.NewReader("{}")
		}
		req, _ := http.NewRequest(method, base+path, body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "k-"+ids.New().String())
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		out := map[string]any{}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}

	// Trong nhóm API HTX: /v1/me thấy đúng sub và chỉ vai HTX.
	st, me := call(app.URL, "GET", "/v1/me", user)
	if st != http.StatusOK || me["actor_ref"] != sub.String() || !slices.Equal(anyStrings(me["roles"]), []string{"coop_manager"}) {
		t.Fatalf("token htx GET /v1/me → %d %v, mong 200, actor_ref %s, roles [coop_manager]", st, me, sub)
	}
	// Tài khoản dịch vụ HTX qua được xác thực và phân quyền ở sổ định danh: MST chưa có neo → 404 của handler.
	if st, body := call(app.URL, "GET", "/v1/connector/htx-anchors?mst=0312345678", connector); st != http.StatusNotFound {
		t.Fatalf("token dịch vụ htx GET /v1/connector/htx-anchors → %d %v, mong 404 (không có neo)", st, body)
	}

	ref := ids.New().String()
	outside := []struct{ method, path string }{
		{"GET", "/v1/consents?subject_ref=" + ref},
		{"POST", "/v1/consents"},
		{"GET", "/v1/partner/cooperatives"},
		{"GET", "/v1/partner/htx-collection/responses"},
		{"GET", "/v1/geo/standard-map"},
	}
	for _, c := range outside {
		for name, tok := range map[string]string{"người dùng": user, "dịch vụ": connector} {
			if st, body := call(app.URL, c.method, c.path, tok); st != http.StatusForbidden || body["code"] != "forbidden" {
				t.Errorf("token htx (%s) %s %s → %d %v, mong 403 forbidden", name, c.method, c.path, st, body["code"])
			}
		}
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/v1/accounts/users"}, {"POST", "/v1/accounts/users"}, {"POST", "/v1/share-grants"},
		{"POST", "/v1/htx-anchors"}, {"POST", "/v1/geo/plots/import"},
	} {
		for name, tok := range map[string]string{"người dùng": user, "dịch vụ": connector} {
			if st, _ := call(admin.URL, c.method, c.path, tok); st != http.StatusUnauthorized {
				t.Errorf("Admin API: token htx (%s) %s %s → %d, mong 401", name, c.method, c.path, st)
			}
		}
	}
	// Không cấu hình AG_OIDC_HTX_ISSUER: token htx bị 401 như trước.
	plain := httptest.NewServer(NewRouter(Deps{Log: d.Log, Verifier: d.Verifier, Ops: d.Ops, Modules: mods, Pools: pools}))
	t.Cleanup(plain.Close)
	if st, _ := call(plain.URL, "GET", "/v1/me", user); st != http.StatusUnauthorized {
		t.Errorf("không đặt realm htx: token htx GET /v1/me → %d, mong 401", st)
	}
	// Realm agrigreen giữ nguyên: vai không bị lọc, mã trả về ngoài nhóm HTX như router không có realm htx.
	ag := f.iss.Sign(t, authztest.Token{Subject: ids.New(), TenantID: tid, Roles: []string{"coop_manager", "consent_reader", "mkg_sync"}})
	if st, me := call(app.URL, "GET", "/v1/me", ag); st != http.StatusOK || !slices.Equal(anyStrings(me["roles"]), []string{"coop_manager", "consent_reader", "mkg_sync"}) {
		t.Errorf("token agrigreen GET /v1/me → %d %v", st, me["roles"])
	}
	for _, c := range outside {
		got, _ := call(app.URL, c.method, c.path, ag)
		if want, _ := call(plain.URL, c.method, c.path, ag); got != want || got == http.StatusUnauthorized {
			t.Errorf("token agrigreen %s %s → %d, router không có realm htx → %d", c.method, c.path, got, want)
		}
	}
}

func anyStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}
