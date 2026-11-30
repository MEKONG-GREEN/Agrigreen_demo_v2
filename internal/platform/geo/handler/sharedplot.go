package handler

// Lớp hình học dùng chung của lõi (#319, ADR-0061 mục 3) — Application API, client credentials, không MFA:
//
//	POST /v1/connector/geo/plot-imports  kn_plot_import (nguồn kn) | htx_plot_import (nguồn htx): nhập thửa của một neo
//	                                     đã nhận quyền {anchor_id, plots: [{source_ref, geometry, area_ha}]} → 200 biên bản
//	                                     đối soát (404 neo lạ, 409 neo chưa nhận quyền)

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/geo/app"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/httpx"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/idempotency"
)

func tallyDTO(t app.Tally) gin.H { return gin.H{"count": t.Count, "area_ha": t.AreaHa.StringFixed(4)} }

func (h Handler) importSharedPlots(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxImportBody)
	var req struct {
		AnchorID *string `json:"anchor_id"`
		Plots    []struct {
			SourceRef string          `json:"source_ref"`
			Geometry  json.RawMessage `json:"geometry"`
			AreaHa    json.RawMessage `json:"area_ha"`
		} `json:"plots"`
	}
	if !bindJSON(c, &req) {
		return
	}
	f := newCollector()
	in := app.SharedPlotImportInput{AnchorID: f.ref("anchor_id", req.AnchorID), IdemKey: idempotency.KeyFromContext(c.Request.Context())}
	if f.bad {
		httpx.Fail(c, f.p)
		return
	}
	for _, p := range req.Plots {
		var area string
		if json.Unmarshal(p.AreaHa, &area) != nil { // chỉ nhận chuỗi; số JSON → từ chối thửa (invalid_area)
			area = ""
		}
		in.Plots = append(in.Plots, app.SharedPlotInput{SourceRef: p.SourceRef, Geometry: p.Geometry, AreaHa: area})
	}
	rep, err := h.Svc.ImportSharedPlots(c.Request.Context(), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	plots := make([]gin.H, 0, len(rep.Plots))
	for _, p := range rep.Plots {
		plots = append(plots, gin.H{"source_ref": p.SourceRef, "plot_id": p.PlotID.String(), "status": p.Status, "area_ha": p.AreaHa.StringFixed(4)})
	}
	accepted := tallyDTO(rep.Accepted)
	accepted["geom_area_ha"] = rep.AcceptedGeomAreaHa.StringFixed(4)
	c.JSON(http.StatusOK, gin.H{"import_id": rep.ImportID.String(), "source": rep.Source, "anchor_id": rep.AnchorID.String(),
		"org_ref": rep.OrgRef.String(), "received": tallyDTO(rep.Received), "accepted": accepted, "replayed": tallyDTO(rep.Replayed),
		"rejected": tallyDTO(rep.Rejected), "plots": plots, "rejections": rep.Rejections})
}

// sharedPlotPageDTO dựng lớp thửa dùng chung dạng FeatureCollection.
func sharedPlotPageDTO(pg app.SharedPlotPage) gin.H {
	fs := make([]gin.H, 0, len(pg.Items))
	for _, p := range pg.Items {
		fs = append(fs, gin.H{"type": "Feature", "id": p.ID.String(), "geometry": json.RawMessage(p.GeoJSON),
			"properties": gin.H{"plot_id": p.ID.String(), "source": p.Source, "anchor_id": p.AnchorID.String(), "org_ref": p.OrgRef.String(),
				"area_ha": p.AreaHa.StringFixed(4), "commune_code": strOrNil(deref(p.CommuneCode))}})
	}
	return gin.H{"type": "FeatureCollection", "features": fs, "truncated": pg.Truncated}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
