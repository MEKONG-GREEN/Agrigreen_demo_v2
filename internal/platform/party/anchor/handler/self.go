package handler

// HTX tự nhận quyền và ký thỏa thuận chia sẻ cho KN (#318, ADR-0061 mục 2 bước 2, 4, 6) — Application API, người dùng
// HTX (coop_manager, org_ref = Nút HTX; realm htx hoặc agrigreen), App HTX và web /htx gọi:
//
//	GET  /v1/htx-claim                            neo của Nút, mẫu thỏa thuận, cấp quyền theo thỏa thuận của Nút
//	POST /v1/htx-claim                            nhận quyền {mst, agreement: {accepted, field_groups}} — Idempotency-Key
//	                                              bắt buộc; ký → cùng giao dịch tạo cấp quyền htx_profile cho KN
//	POST /v1/htx-claim/grants/{grant_id}/revoke   HTX thu hồi cấp quyền của Nút mình {reason}

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/app"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/domain"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/httpx"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/idempotency"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
)

func (h Handler) registerSelf(rg *gin.RouterGroup) {
	rg.GET("/htx-claim", h.selfState)
	rg.POST("/htx-claim", h.selfClaim)
	rg.POST("/htx-claim/grants/:grant_id/revoke", h.selfRevoke)
}

func agreementGrantDTO(g app.AgreementGrantView) gin.H {
	return gin.H{"grant_id": g.GrantID.String(), "status": g.Status, "field_groups": g.FieldGroups, "agreement_ref": g.AgreementRef,
		"purpose_code": g.PurposeCode, "valid_from": g.ValidFrom.UTC().Format(time.RFC3339Nano), "valid_to": g.ValidTo.UTC().Format(time.RFC3339Nano),
		"approved_at": ts(g.ApprovedAt), "revoked_at": ts(g.RevokedAt), "revoke_reason": g.RevokeReason}
}

func (h Handler) selfState(c *gin.Context) {
	st, err := h.Svc.SelfState(c.Request.Context())
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	a := st.Anchor
	grants := make([]gin.H, 0, len(st.Grants))
	for _, g := range st.Grants {
		grants = append(grants, agreementGrantDTO(g))
	}
	agreement := gin.H{"offered": st.Offered, "grantee_label": nil, "purpose_code": nil, "template": app.AgreementTemplate}
	if st.Party != nil {
		agreement["grantee_label"], agreement["purpose_code"] = st.Party.Label, st.Party.PurposeCode
	}
	c.JSON(http.StatusOK, gin.H{
		"anchor": gin.H{"anchor_id": a.AnchorID.String(), "anchor_key": a.AnchorKey, "mst": a.MST, "temporary": a.MST == nil,
			"status": a.Status, "created_by": a.CreatedByKind, "org_ref": a.OrgRef.String(), "agreement_ref": a.AgreementRef,
			"confirmation_status": a.Confirmation, "confirmation_label": domain.ConfirmationLabel(a.Confirmation), "claimed_at": ts(a.ClaimedAt)},
		"agreement": agreement,
		"grants":    grants,
	})
}

func (h Handler) selfClaim(c *gin.Context) {
	var req struct {
		MST       string `json:"mst"`
		Agreement struct {
			Accepted    bool     `json:"accepted"`
			FieldGroups []string `json:"field_groups"`
		} `json:"agreement"`
	}
	if !bind(c, &req) {
		return
	}
	rep, err := h.Svc.SelfClaim(c.Request.Context(), app.SelfClaimInput{MST: req.MST, Accepted: req.Agreement.Accepted,
		FieldGroups: req.Agreement.FieldGroups, IdemKey: idempotency.KeyFromContext(c.Request.Context())})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, rep)
}

func (h Handler) selfRevoke(c *gin.Context) {
	id, err := uuid.Parse(c.Param("grant_id"))
	if err != nil {
		httpx.Fail(c, problem.Validation.WithField("grant_id", "phải là UUID"))
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if !bind(c, &req) {
		return
	}
	g, err := h.Svc.SelfRevoke(c.Request.Context(), id, req.Reason)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, agreementGrantDTO(g))
}
