package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz/authztest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/httpx"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/telemetry"
)

// #333 NDC-MKG-AUDIENCE (báo cáo #324 D-41, D-44): api-internal của hệ MKG có audience riêng.

const (
	mkgAudience    = "agrigreen-api-internal"
	mkgClaimsScope = "agrigreen-mkg-claims"
)

// mkgUserClients là các client có người dùng của hệ MKG (gọi api-internal). Tài khoản dịch vụ MKG gọi lõi
// (agrigreen-mkg-sync, agrigreen-mkg-anchor) giữ aud agrigreen-api.
var mkgUserClients = []string{"agrigreen-web-internal", "agrigreen-mkg-field-app"}

// Realm: client audience agrigreen-api-internal chỉ là bearer-only; scope agrigreen-mkg-claims giống hệt agrigreen-claims
// trừ audience; hai client MKG dùng scope này thay agrigreen-claims; không client nào khác mang audience MKG.
func TestMKGRealmAudience_NDC333(t *testing.T) {
	realm := loadIdPRealm(t, "agrigreen-realm.json")
	if c := realm.client(t, mkgAudience); !c.Enabled || !c.BearerOnly || c.PublicClient || c.ServiceAccounts {
		t.Errorf("%s phải là client bearer-only (chỉ là audience)", mkgAudience)
	}
	var scopes realmFile
	raw, err := os.ReadFile(filepath.Join(repoRoot, "deploy", "compose", "keycloak", "agrigreen-realm.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &scopes); err != nil {
		t.Fatal(err)
	}
	// mappers trả "loại|claim|cấu hình" của mọi mapper trong scope, audience tách riêng.
	mappers := func(name string) (rest []string, aud []string) {
		n := 0
		for _, s := range scopes.ClientScopes {
			if s.Name != name {
				continue
			}
			n++
			for _, m := range s.ProtocolMappers {
				if m.ProtocolMapper == "oidc-audience-mapper" {
					aud = append(aud, m.Config["included.client.audience"])
					continue
				}
				cfg, _ := json.Marshal(m.Config)
				rest = append(rest, m.ProtocolMapper+"|"+m.Name+"|"+string(cfg))
			}
		}
		if n != 1 {
			t.Fatalf("realm cần đúng một client scope %s, có %d", name, n)
		}
		slices.Sort(rest)
		return rest, aud
	}
	coreRest, coreAud := mappers("agrigreen-claims")
	mkgRest, mkgAud := mappers(mkgClaimsScope)
	if !slices.Equal(coreAud, []string{"agrigreen-api"}) || !slices.Equal(mkgAud, []string{mkgAudience}) {
		t.Errorf("audience: agrigreen-claims=%v (cần [agrigreen-api]), %s=%v (cần [%s])", coreAud, mkgClaimsScope, mkgAud, mkgAudience)
	}
	if !slices.Equal(coreRest, mkgRest) {
		t.Errorf("%s phải có đúng các mapper tenant_id, org_ref, amr như agrigreen-claims:\n%v\n%v", mkgClaimsScope, mkgRest, coreRest)
	}
	for _, c := range realm.Clients {
		mkg := slices.Contains(mkgUserClients, c.ClientID)
		has, core := slices.Contains(c.DefaultScopes, mkgClaimsScope), slices.Contains(c.DefaultScopes, "agrigreen-claims")
		if mkg && (!has || core) {
			t.Errorf("client MKG %s: scope %v, cần %s và không agrigreen-claims (token không được mang aud agrigreen-api)",
				c.ClientID, c.DefaultScopes, mkgClaimsScope)
		}
		if !mkg && (has || slices.Contains(c.OptionalScopes, mkgClaimsScope)) {
			t.Errorf("client %s không thuộc hệ MKG mà có scope %s", c.ClientID, mkgClaimsScope)
		}
		for _, m := range c.ProtocolMappers {
			if m.ProtocolMapper == "oidc-audience-mapper" {
				t.Errorf("client %s tự khai mapper audience %v — audience chỉ đi qua client scope", c.ClientID, m.Config)
			}
		}
	}
	// Triển khai: api-internal so audience MKG (compose, Helm; VPS kế thừa compose), api-platform giữ agrigreen-api.
	for file, needles := range map[string][]string{
		"deploy/compose/docker-compose.yml":       {"  AG_OIDC_AUDIENCE: agrigreen-api\n", "      AG_OIDC_AUDIENCE: " + mkgAudience + "\n      AG_HTTP_ADDR: \":8081\""},
		"deploy/k8s/charts/agrigreen/values.yaml": {"    audience: agrigreen-api\n", "      AG_OIDC_AUDIENCE: " + mkgAudience + " "},
		"scripts/dev-edge-bootstrap.sh":           {`'config."included.client.audience"=` + mkgAudience + `' \`},
		"apps/mkg-field-app/lib/main.dart":        {"AG_MKG_OIDC_ISSUER", "AG_MKG_OIDC_AUDIENCE", "defaultValue: '" + mkgAudience + "'"},
	} {
		b, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range needles {
			if !strings.Contains(strings.ReplaceAll(string(b), "\r\n", "\n"), n) {
				t.Errorf("%s thiếu %q", file, n)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(repoRoot, "deploy", "compose", "docker-compose.yml")); err != nil || strings.Count(string(b), "AG_OIDC_AUDIENCE: "+mkgAudience) != 1 {
		t.Errorf("docker-compose.yml: chỉ api-internal được đặt audience MKG (%v)", err)
	}
}

// Cùng một người dùng (cùng sub, cùng realm): token client MKG vào api-internal, bị api-platform từ chối (401);
// token client lõi thì ngược lại. Hai API dùng đúng bộ kiểm token như cmd/api-platform và cmd/api-internal.
func TestMKGTokenRejectedByPlatform_NDC333(t *testing.T) {
	iss := authztest.New(t)
	platform := httpx.AuthenticateRealms(iss.Verifier()) // api-platform: AG_OIDC_AUDIENCE=agrigreen-api
	internal := httpx.Authenticate(iss.VerifierForAudience(mkgAudience))
	engine := func(auth gin.HandlerFunc) *gin.Engine {
		r := httpx.NewEngine(telemetry.NewLogger("test", io.Discard), 1<<20)
		r.Group("/v1", auth).GET("/whoami", func(c *gin.Context) {
			p, _ := authz.FromContext(c.Request.Context())
			c.JSON(http.StatusOK, gin.H{"sub": p.ActorRef.String()})
		})
		return r
	}
	call := func(r http.Handler, token string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/whoami", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var body struct {
			Sub string `json:"sub"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body.Sub
	}
	user, tid := ids.New(), ids.New()
	mkgTok := iss.Sign(t, authztest.Token{Subject: user, TenantID: tid, Roles: []string{"hub_operator"}, Audience: mkgAudience})
	coreTok := iss.Sign(t, authztest.Token{Subject: user, TenantID: tid, Roles: []string{"hub_operator"}})
	for _, tc := range []struct {
		name  string
		api   *gin.Engine
		token string
		want  int
	}{
		{"token MKG → api-platform", engine(platform), mkgTok, http.StatusUnauthorized},
		{"token MKG → api-internal", engine(internal), mkgTok, http.StatusOK},
		{"token lõi → api-platform", engine(platform), coreTok, http.StatusOK},
		{"token lõi → api-internal", engine(internal), coreTok, http.StatusUnauthorized},
	} {
		code, sub := call(tc.api, tc.token)
		if code != tc.want {
			t.Errorf("%s: %d, cần %d", tc.name, code, tc.want)
		}
		if code == http.StatusOK && sub != user.String() {
			t.Errorf("%s: sub=%s, cần giữ %s", tc.name, sub, user)
		}
	}
}
