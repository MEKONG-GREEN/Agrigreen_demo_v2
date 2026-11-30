package main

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
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/telemetry"
)

// rolesModule trả vai của người gọi — chỉ để kiểm tầng xác thực của router kho.
type rolesModule struct{}

func (rolesModule) RegisterApp(rg *gin.RouterGroup) {
	rg.GET("/whoami", func(c *gin.Context) {
		p, _ := authz.FromContext(c.Request.Context())
		c.JSON(http.StatusOK, gin.H{"roles": p.Roles})
	})
}
func (rolesModule) RegisterAdmin(*gin.RouterGroup) {}

// #323: api-platform chuyển tiếp token người dùng App HTX (realm htx) sang kho (R-54); kho nhận token đó khi đặt
// AG_OIDC_HTX_ISSUER, vai lọc còn vai HTX; không đặt → 401 như trước.
func TestVaultAcceptsHTXRealmTokenWithHTXRolesOnly_NDC323(t *testing.T) {
	const htxIss = "https://auth.test.agrigreen.local/realms/htx"
	primary, htx := authztest.New(t), authztest.New(t)
	tok := htx.Sign(t, authztest.Token{Subject: ids.New(), TenantID: ids.New(), Issuer: htxIss,
		Roles: []string{"farmer", "vault_registrar", "vault_eraser", "offline_access"}})
	call := func(d Deps) (int, []string) {
		d.Log, d.Module = telemetry.NewLogger("test", io.Discard), rolesModule{}
		req := httptest.NewRequest(http.MethodGet, "/v1/whoami", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		NewRouter(d).ServeHTTP(w, req)
		var body struct {
			Roles []string `json:"roles"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body.Roles
	}
	if st, roles := call(Deps{Verifier: primary.Verifier(), HTXVerifier: htx.VerifierFor(htxIss).WithRoleAllowlist(authz.HTXRealmRoles)}); st != http.StatusOK || !slices.Equal(roles, []string{"farmer"}) {
		t.Errorf("kho có realm htx: → %d %v, mong 200 [farmer]", st, roles)
	}
	if st, _ := call(Deps{Verifier: primary.Verifier()}); st != http.StatusUnauthorized {
		t.Errorf("kho không có realm htx: → %d, mong 401", st)
	}
}
