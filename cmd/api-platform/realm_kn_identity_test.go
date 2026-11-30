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

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz/authztest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/dbadmin"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/telemetry"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/vault/identity/client/clienttest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/migrations"
)

// ADR-0061 mục 1 (#320): client dịch vụ của bộ nối App KN trên realm agrigreen và realm người dùng KN.

const knConnector = "agrigreen-kn-connector"

// knConnectorRoles là phạm vi đã duyệt của bộ nối: neo HTX, đọc cấp quyền, nhập thửa.
var knConnectorRoles = []string{"kn_anchor_sync", "kn_grant_reader", "kn_plot_import"}

type idpClient struct {
	ClientID        string              `json:"clientId"`
	Enabled         bool                `json:"enabled"`
	PublicClient    bool                `json:"publicClient"`
	BearerOnly      bool                `json:"bearerOnly"`
	StandardFlow    *bool               `json:"standardFlowEnabled"`
	ImplicitFlow    *bool               `json:"implicitFlowEnabled"`
	DirectGrants    *bool               `json:"directAccessGrantsEnabled"`
	ServiceAccounts bool                `json:"serviceAccountsEnabled"`
	Secret          *string             `json:"secret"`
	DefaultScopes   []string            `json:"defaultClientScopes"`
	OptionalScopes  []string            `json:"optionalClientScopes"`
	RedirectURIs    []string            `json:"redirectUris"`
	Attributes      map[string]string   `json:"attributes"`
	ProtocolMappers []idpProtocolMapper `json:"protocolMappers"`
}

type idpProtocolMapper struct {
	ProtocolMapper string            `json:"protocolMapper"`
	Config         map[string]string `json:"config"`
}

type idpRealm struct {
	Realm               string `json:"realm"`
	RegistrationAllowed bool   `json:"registrationAllowed"`
	BruteForceProtected bool   `json:"bruteForceProtected"`
	PasswordPolicy      string `json:"passwordPolicy"`
	BrowserFlow         string `json:"browserFlow"`
	Roles               struct {
		Realm []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Composite   bool   `json:"composite"`
		} `json:"realm"`
	} `json:"roles"`
	Users []struct {
		Username               string              `json:"username"`
		ServiceAccountClientID string              `json:"serviceAccountClientId"`
		RealmRoles             []string            `json:"realmRoles"`
		ClientRoles            map[string][]string `json:"clientRoles"`
	} `json:"users"`
	Groups []struct {
		RealmRoles  []string            `json:"realmRoles"`
		ClientRoles map[string][]string `json:"clientRoles"`
	} `json:"groups"`
	Clients []idpClient `json:"clients"`
}

func loadIdPRealm(t *testing.T, file string) idpRealm {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot, "deploy", "compose", "keycloak", file))
	if err != nil {
		t.Fatal(err)
	}
	var r idpRealm
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return r
}

func (r idpRealm) client(t *testing.T, id string) idpClient {
	t.Helper()
	var out []idpClient
	for _, c := range r.Clients {
		if c.ClientID == id {
			out = append(out, c)
		}
	}
	if len(out) != 1 {
		t.Fatalf("realm %s: cần đúng một client %s, có %d", r.Realm, id, len(out))
	}
	return out[0]
}

// serviceAccount trả vai realm và vai client của tài khoản dịch vụ gắn với client id.
func (r idpRealm) serviceAccount(t *testing.T, id string) ([]string, map[string][]string) {
	t.Helper()
	n := 0
	var realmRoles []string
	var clientRoles map[string][]string
	for _, u := range r.Users {
		if u.ServiceAccountClientID == id {
			n++
			realmRoles, clientRoles = u.RealmRoles, u.ClientRoles
		}
	}
	if n != 1 {
		t.Fatalf("realm %s: cần đúng một service account cho %s, có %d", r.Realm, id, n)
	}
	return realmRoles, clientRoles
}

func explicitlyFalse(b *bool) bool { return b != nil && !*b }

// Client dịch vụ chỉ dùng client credentials, bí mật do Keycloak sinh (không trong repo), chỉ ba vai
// đã duyệt, KHÔNG có manage-users hay bất kỳ vai client nào của realm-management.
func TestKNConnectorClientNarrowScope_NDC320(t *testing.T) {
	realm := loadIdPRealm(t, "agrigreen-realm.json")
	c := realm.client(t, knConnector)
	if !c.Enabled || c.PublicClient || c.BearerOnly || !c.ServiceAccounts {
		t.Error("agrigreen-kn-connector phải là client confidential bật service account")
	}
	for name, v := range map[string]*bool{"standard flow": c.StandardFlow, "implicit": c.ImplicitFlow, "direct grant": c.DirectGrants} {
		if !explicitlyFalse(v) {
			t.Errorf("agrigreen-kn-connector: %s phải tắt tường minh", name)
		}
	}
	if c.Secret != nil {
		t.Error("agrigreen-kn-connector không được khai secret trong repo (Keycloak tự sinh)")
	}
	// basic: sub; roles: realm_access.roles; agrigreen-claims: tenant_id + aud agrigreen-api. Không offline.
	if !slices.Equal(c.DefaultScopes, []string{"basic", "roles", "agrigreen-claims"}) || len(c.OptionalScopes) != 0 || len(c.ProtocolMappers) != 0 {
		t.Errorf("agrigreen-kn-connector scopes=%v optional=%v mappers=%d", c.DefaultScopes, c.OptionalScopes, len(c.ProtocolMappers))
	}

	realmRoles, clientRoles := realm.serviceAccount(t, knConnector)
	got := slices.Clone(realmRoles)
	slices.Sort(got)
	if !slices.Equal(got, knConnectorRoles) {
		t.Errorf("service account bộ nối có vai %v, chỉ được %v", realmRoles, knConnectorRoles)
	}
	if len(clientRoles) != 0 {
		t.Errorf("service account bộ nối không được có vai client (manage-users, realm-management…): %v", clientRoles)
	}
	// Vai của bộ nối không được là vai tổng hợp (không kéo theo vai khác) và không phải vai [MFA].
	for _, r := range realm.Roles.Realm {
		if slices.Contains(knConnectorRoles, r.Name) && (r.Composite || strings.Contains(r.Description, "[MFA]")) {
			t.Errorf("vai %s phải là vai đơn, không [MFA]", r.Name)
		}
	}
	// Trên realm agrigreen chỉ agrigreen-accounts (pf/accounts) được manage-users — nhóm cũng không cấp.
	for _, u := range realm.Users {
		if slices.Contains(u.ClientRoles["realm-management"], "manage-users") && u.ServiceAccountClientID != "agrigreen-accounts" {
			t.Errorf("%s có manage-users trên realm agrigreen", u.Username)
		}
	}
	for _, g := range realm.Groups {
		if len(g.ClientRoles["realm-management"]) != 0 {
			t.Errorf("nhóm cấp vai realm-management: %v", g.ClientRoles)
		}
	}
}

// Realm người dùng KN: Access của APP_KN có client agrigreen-access (service account manage-users CHỈ
// trong realm kn), token đăng nhập mang aud agrigreen-access và amr; không đăng ký công khai, không ROPC.
func TestKNUserRealmForAppKNAccess_NDC320(t *testing.T) {
	realm := loadIdPRealm(t, "kn-realm.json")
	if realm.Realm != "kn" {
		t.Fatalf("realm=%q, cần kn", realm.Realm)
	}
	if realm.RegistrationAllowed || !realm.BruteForceProtected || !strings.Contains(realm.PasswordPolicy, "length(12)") {
		t.Errorf("realm kn: đăng ký=%v chống dò=%v mật khẩu=%q", realm.RegistrationAllowed, realm.BruteForceProtected, realm.PasswordPolicy)
	}
	access := realm.client(t, "agrigreen-access")
	if !access.Enabled || access.PublicClient || !access.ServiceAccounts || access.Secret != nil ||
		!explicitlyFalse(access.StandardFlow) || !explicitlyFalse(access.DirectGrants) || !explicitlyFalse(access.ImplicitFlow) {
		t.Error("agrigreen-access phải là client confidential chỉ service account, không secret trong repo")
	}
	realmRoles, clientRoles := realm.serviceAccount(t, "agrigreen-access")
	got := slices.Clone(clientRoles["realm-management"])
	slices.Sort(got)
	if len(realmRoles) != 0 || len(clientRoles) != 1 || !slices.Equal(got, []string{"manage-users", "query-users", "view-realm", "view-users"}) {
		t.Errorf("service account agrigreen-access: realm=%v client=%v", realmRoles, clientRoles)
	}
	for _, id := range []string{"agrigreen-web", "agrigreen-mobile"} {
		c := realm.client(t, id)
		if !c.Enabled || !c.PublicClient || c.Secret != nil || c.ServiceAccounts || !explicitlyFalse(c.DirectGrants) ||
			!explicitlyFalse(c.ImplicitFlow) || c.Attributes["pkce.code.challenge.method"] != "S256" {
			t.Errorf("%s phải là client công khai PKCE S256, không direct grant/service account", id)
		}
		aud, amr := false, false
		for _, m := range c.ProtocolMappers {
			switch m.ProtocolMapper {
			case "oidc-audience-mapper":
				aud = m.Config["included.client.audience"] == "agrigreen-access" && m.Config["access.token.claim"] == "true"
			case "oidc-amr-mapper":
				amr = m.Config["access.token.claim"] == "true"
			}
		}
		if !aud || !amr {
			t.Errorf("%s: token phải có aud agrigreen-access (%v) và amr (%v)", id, aud, amr)
		}
		for _, u := range c.RedirectURIs {
			if strings.Contains(u, "*") && !strings.HasSuffix(u, "/*") {
				t.Errorf("%s: redirect URI quá rộng %q", id, u)
			}
		}
	}
	// Không client nào của realm kn bật ROPC hoặc khai bí mật.
	for _, c := range realm.Clients {
		if !explicitlyFalse(c.DirectGrants) || c.Secret != nil {
			t.Errorf("client %s của realm kn: direct grant phải tắt, không secret trong repo", c.ClientID)
		}
	}
	if realm.BrowserFlow != "kn browser" {
		t.Errorf("realm kn phải dùng luồng 'kn browser' (TOTP cho vai admin), có %q", realm.BrowserFlow)
	}
	// prepare.sh sinh realm VPS cho cả realm kn (Keycloak VPS chỉ nhập thư mục .vps/keycloak).
	if raw, err := os.ReadFile(filepath.Join(repoRoot, "deploy", "vps", "prepare.sh")); err != nil || !strings.Contains(string(raw), "kn-realm.json") {
		t.Errorf("deploy/vps/prepare.sh chưa sinh kn-realm.json cho VPS (%v)", err)
	}
}

// Token của client dịch vụ (vai lấy từ service account trong realm, không amr như client credentials)
// bị tầng xác thực/phân quyền hiện có từ chối ở API ngoài scope; token do realm kn phát không vào được
// API nền tảng (issuer/audience khác).
func TestKNConnectorTokenRejectedOutsideScope_NDC320(t *testing.T) {
	f := newFixture(t)
	mods, pools, err := buildModules(context.Background(), func(_ context.Context, role string) (*pgxpool.Pool, error) {
		return f.env.Pool(t, migrations.PF, role), nil
	}, clock.System{}, External{Vault: clienttest.New()})
	if err != nil {
		t.Fatal(err)
	}
	admin := httptest.NewServer(NewAdminRouter(Deps{
		Log: telemetry.NewLogger("test", io.Discard), Verifier: f.iss.Verifier(),
		Ops: f.env.Pool(t, migrations.PF, dbadmin.AppPlatform), Modules: mods, Pools: pools,
	}))
	t.Cleanup(admin.Close)

	saRoles, _ := loadIdPRealm(t, "agrigreen-realm.json").serviceAccount(t, knConnector)
	// Keycloak thêm vai mặc định của realm vào mọi token.
	roles := append(slices.Clone(saRoles), "default-roles-agrigreen", "offline_access")
	tid := ids.New()
	connector := f.iss.Sign(t, authztest.Token{Subject: ids.New(), TenantID: tid, Roles: roles, AMR: []string{}})
	fromKN := f.iss.Sign(t, authztest.Token{Subject: ids.New(), TenantID: tid, AMR: []string{"pwd"},
		Issuer: "https://auth.test.agrigreen.local/realms/kn", Audience: "agrigreen-access"})
	ref := ids.New().String()

	call := func(base, method, path, token string, payload any) (int, string) {
		t.Helper()
		var body io.Reader
		if method == http.MethodPost {
			if payload == nil {
				payload = map[string]any{}
			}
			raw, _ := json.Marshal(payload)
			body = strings.NewReader(string(raw))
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
		var p struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(res.Body).Decode(&p)
		return res.StatusCode, p.Code
	}

	// Thân hợp lệ khi handler kiểm thân trước vai — để 403 chứng minh là do thiếu vai.
	cases := []struct {
		name, base, method, path string
		body                     any
	}{
		{"đồng ý (consent_writer)", f.srv.URL, "POST", "/v1/consents", consentBody(ids.New(), "granted")},
		{"đồng ý (consent_reader)", f.srv.URL, "GET", "/v1/consents?subject_ref=" + ref, nil},
		{"thửa trong phạm vi (plot_viewer)", f.srv.URL, "GET", "/v1/plots?bbox=105,10,106,11", nil},
		{"vẽ thửa (plot_editor)", f.srv.URL, "POST", "/v1/plots", nil},
		{"ngừng dùng thửa (plot_editor)", f.srv.URL, "POST", "/v1/plots/" + ref + "/retire", nil},
		{"đối tác MKG: phản hồi HTX (mkg_sync)", f.srv.URL, "GET", "/v1/partner/htx-collection/responses", nil},
		{"đối tác MKG: danh bạ HTX (mkg_sync)", f.srv.URL, "GET", "/v1/partner/cooperatives", nil},
		{"Admin: quản trị tài khoản", admin.URL, "GET", "/v1/accounts/users", nil},
		{"Admin: tạo tài khoản", admin.URL, "POST", "/v1/accounts/users", nil},
		{"Admin: đề xuất cấp quyền", admin.URL, "POST", "/v1/share-grants", nil},
		{"Admin: duyệt cấp quyền", admin.URL, "POST", "/v1/share-grants/" + ref + "/approve", nil},
		{"Admin: thu hồi cấp quyền", admin.URL, "POST", "/v1/share-grants/" + ref + "/revoke", nil},
		{"Admin: neo HTX (MFA, ADR-0052)", admin.URL, "POST", "/v1/htx-anchors", nil},
		{"Admin: neo HTX backfill", admin.URL, "POST", "/v1/htx-anchors/backfill", nil},
		{"Admin: nhập tệp thửa (geo_admin)", admin.URL, "POST", "/v1/geo/plots/import", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if st, code := call(c.base, c.method, c.path, connector, c.body); st != http.StatusForbidden {
				t.Fatalf("token bộ nối %s %s → %d %q, mong 403", c.method, c.path, st, code)
			}
			if st, code := call(c.base, c.method, c.path, fromKN, c.body); st != http.StatusUnauthorized {
				t.Fatalf("token realm kn %s %s → %d %q, mong 401", c.method, c.path, st, code)
			}
		})
	}
}
