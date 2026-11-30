package handler

// Bề mặt sổ neo HTX ở lõi cho tài khoản dịch vụ các hệ (#316, ADR-0061 mục 2 bước 1–3, bổ sung 30/11) — Application API,
// client credentials, không MFA:
//
//	POST /v1/connector/htx-anchors                  App KN (kn_anchor_sync) hoặc MKG (mkg_anchor_sync, #329): lập HTX tạm
//	                                                {name, admin_unit_code, mst?} — Idempotency-Key bắt buộc,
//	                                                created_by_kind = kn | mkg theo vai; trùng MST → 409 kèm existing_anchor_id
//	GET  /v1/connector/htx-anchors?mst=             kn_anchor_sync | mkg_anchor_sync | htx_anchor_sync: tra neo theo MST
//	                                                (404 nếu không có)
//	POST /v1/connector/htx-anchors/{anchor_id}/claim App HTX (htx_anchor_sync): nhận quyền {account_ref, verified_mst,
//	                                                verification_ref, target_org_ref?}

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/app"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/anchor/domain"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/httpx"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/idempotency"
)

// RegisterApp gắn route của tài khoản dịch vụ (nhóm /v1 đã xác thực, có middleware Idempotency-Key).
func (h Handler) RegisterApp(rg *gin.RouterGroup) {
	rg.POST("/connector/htx-anchors", h.connectorCreate)
	rg.GET("/connector/htx-anchors", h.connectorLookup)
	rg.POST("/connector/htx-anchors/:anchor_id/claim", h.connectorClaim)
	h.registerSelf(rg) // #318: /v1/htx-claim (người dùng HTX tự nhận quyền, ký thỏa thuận chia sẻ cho KN)
}

// connectorDTO chỉ trả trường bộ nối cần (không bí danh, tài khoản HTX, thỏa thuận).
func connectorDTO(a app.Anchor) gin.H {
	return gin.H{"anchor_id": a.AnchorID.String(), "anchor_key": a.AnchorKey, "mst": a.MST, "temporary": a.MST == nil,
		"status": a.Status, "created_by": a.CreatedByKind, "org_ref": a.OrgRef.String(),
		"confirmation_status": a.Confirmation, "confirmation_label": domain.ConfirmationLabel(a.Confirmation),
		"claimed_at": ts(a.ClaimedAt), "created_at": a.CreatedAt.UTC().Format(time.RFC3339Nano)}
}

func (h Handler) connectorCreate(c *gin.Context) {
	var req struct {
		Name        string `json:"name"`
		CommuneCode string `json:"admin_unit_code"`
		MST         string `json:"mst"`
	}
	if !bind(c, &req) {
		return
	}
	a, replayed, err := h.Svc.ConnectorCreate(c.Request.Context(), app.ConnectorCreateInput{Name: req.Name, CommuneCode: req.CommuneCode,
		MST: req.MST, IdemKey: idempotency.KeyFromContext(c.Request.Context())})
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	st := http.StatusCreated
	if replayed {
		st = http.StatusOK
	}
	c.JSON(st, connectorDTO(a))
}

func (h Handler) connectorLookup(c *gin.Context) {
	a, err := h.Svc.ConnectorLookup(c.Request.Context(), c.Query("mst"))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, connectorDTO(a))
}

func (h Handler) connectorClaim(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	in, ok := claimInput(c)
	if !ok {
		return
	}
	rep, err := h.Svc.ConnectorClaim(c.Request.Context(), id, in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	c.JSON(http.StatusOK, rep)
}
