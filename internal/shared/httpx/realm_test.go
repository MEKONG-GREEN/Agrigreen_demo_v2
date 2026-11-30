package httpx_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz/authztest"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/httpx"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/telemetry"
)

const htxIssuer = "https://auth.test.agrigreen.local/realms/htx"

// #323: token realm phụ (htx) chỉ vào route trong tiền tố của realm đó, vai lọc theo danh sách; realm chính giữ nguyên.
func TestAuthenticateRealmsScopesSecondaryRealm_NDC323(t *testing.T) {
	primary, htx := authztest.New(t), authztest.New(t)
	scope := httpx.RealmScope{
		Verifier: htx.VerifierFor(htxIssuer).WithRoleAllowlist(authz.HTXRealmRoles),
		Prefixes: []string{"/v1/me", "/v1/cooperatives"},
	}
	engine := func(scopes ...httpx.RealmScope) *gin.Engine {
		r := httpx.NewEngine(telemetry.NewLogger("test", io.Discard), 1<<20)
		v1 := r.Group("/v1", httpx.AuthenticateRealms(primary.Verifier(), scopes...))
		roles := func(c *gin.Context) {
			p, _ := authz.FromContext(c.Request.Context())
			c.JSON(http.StatusOK, gin.H{"roles": p.Roles, "sub": p.ActorRef.String()})
		}
		for _, path := range []string{"/me", "/me/contexts", "/cooperatives/:ref/households", "/members", "/consents"} {
			v1.GET(path, roles)
		}
		return r
	}
	call := func(r http.Handler, path, token string) (int, []string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var body struct {
			Roles []string `json:"roles"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body.Roles
	}

	tid := ids.New()
	// Quản trị realm htx gán nhầm vai quản trị lõi: backend bỏ, chỉ giữ vai HTX.
	htxTok := htx.Sign(t, authztest.Token{Subject: ids.New(), TenantID: tid, Issuer: htxIssuer,
		Roles: []string{"coop_manager", "platform_admin", "registry_admin", "default-roles-htx", "offline_access"}})
	mainTok := primary.Sign(t, authztest.Token{Subject: ids.New(), TenantID: tid, Roles: []string{"platform_admin"}})
	// Khóa realm chính nhưng issuer htx, và khóa htx nhưng issuer chính: cả hai không hợp lệ.
	forgedHTX := primary.Sign(t, authztest.Token{Subject: ids.New(), TenantID: tid, Issuer: htxIssuer, Roles: []string{"coop_manager"}})
	forgedMain := htx.Sign(t, authztest.Token{Subject: ids.New(), TenantID: tid, Roles: []string{"platform_admin"}})

	r := engine(scope)
	for _, path := range []string{"/v1/me", "/v1/me/contexts", "/v1/cooperatives/" + ids.New().String() + "/households"} {
		if code, roles := call(r, path, htxTok); code != http.StatusOK || !slices.Equal(roles, []string{"coop_manager"}) {
			t.Errorf("token htx %s → %d %v, mong 200 [coop_manager]", path, code, roles)
		}
	}
	// "/v1/members" chỉ trùng chuỗi đầu với "/v1/me", không phải route dưới "/v1/me".
	for _, path := range []string{"/v1/members", "/v1/consents"} {
		if code, _ := call(r, path, htxTok); code != http.StatusForbidden {
			t.Errorf("token htx %s → %d, mong 403", path, code)
		}
	}
	for _, path := range []string{"/v1/me", "/v1/consents"} {
		if code, roles := call(r, path, mainTok); code != http.StatusOK || !slices.Equal(roles, []string{"platform_admin"}) {
			t.Errorf("token realm chính %s → %d %v, mong 200 không lọc vai", path, code, roles)
		}
		for name, tok := range map[string]string{"issuer htx ký bằng khóa realm chính": forgedHTX, "issuer chính ký bằng khóa htx": forgedMain} {
			if code, _ := call(r, path, tok); code != http.StatusUnauthorized {
				t.Errorf("%s %s → %d, mong 401", name, path, code)
			}
		}
	}
	// Không cấu hình realm phụ (mặc định, và Admin API): token htx bị 401.
	if code, _ := call(engine(), "/v1/me", htxTok); code != http.StatusUnauthorized {
		t.Errorf("không có realm phụ: token htx → %d, mong 401", code)
	}
}
