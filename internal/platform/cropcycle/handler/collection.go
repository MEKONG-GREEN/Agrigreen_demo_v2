package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cropcycle/app"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/httpx"
)

// registerCollection gắn route lịch sử van thu gom MKG phía HTX (G3-2). Van đóng từ #330: đọc giữ nguyên; ghi phản hồi
// và luồng phản hồi cho MKG trả 410 cropcycle.valve_closed — route giữ để bên gọi cũ nhận lỗi rõ ràng, và
// /v1/partner/htx-collection/responses vẫn mang Deprecation + Link tới /v1/feeds/bilateral (partnerlegacy của
// cmd/api-platform).
func (h Handler) registerCollection(rg *gin.RouterGroup) {
	rg.GET("/cropcycle/htx-collection/schedules", h.listSchedules)
	rg.GET("/cropcycle/htx-collection/statements", h.listStatements)
	rg.GET("/cropcycle/htx-collection/statements/:ref", h.getStatement)
	rg.POST("/cropcycle/htx-collection/statements/:ref/responses", valveClosed)
	rg.GET("/partner/htx-collection/responses", valveClosed)
	rg.GET("/cropcycle/htx-collection/responses", valveClosed)
}

// valveClosed trả 410 cho mọi lời gọi ghi hoặc kéo phản hồi của van đã đóng.
func valveClosed(c *gin.Context) { httpx.Fail(c, app.ErrValveClosed) }

func collectionList(c *gin.Context) (app.CollectionListInput, bool) {
	after, limit, ok := cursor(c)
	if !ok {
		return app.CollectionListInput{}, false
	}
	f := newFields()
	in := app.CollectionListInput{CooperativeRef: qRef(c, f, "cooperative_ref"), Status: c.Query("status"), After: after, Limit: limit}
	if f.bad {
		httpx.Fail(c, f.p)
		return in, false
	}
	return in, true
}

func (h Handler) listSchedules(c *gin.Context) {
	in, ok := collectionList(c)
	if !ok {
		return
	}
	pg, err := h.Svc.ListCollectionSchedules(c.Request.Context(), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	items := make([]app.ScheduleData, 0, len(pg.Items))
	for _, v := range pg.Items {
		items = append(items, app.ScheduleOut(v))
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "next_cursor": next(pg.Next)})
}

func (h Handler) listStatements(c *gin.Context) {
	in, ok := collectionList(c)
	if !ok {
		return
	}
	pg, err := h.Svc.ListCollectionStatements(c.Request.Context(), in)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	items := make([]app.StatementData, 0, len(pg.Items))
	for _, v := range pg.Items {
		items = append(items, app.StatementOut(v.StatementView, v.PlotCode))
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "next_cursor": next(pg.Next)})
}

func (h Handler) getStatement(c *gin.Context) {
	ref, ok := pathID(c, "ref", app.ErrStatementNotFound)
	if !ok {
		return
	}
	d, err := h.Svc.GetCollectionStatement(c.Request.Context(), ref)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	hist := make([]app.ResponseData, 0, len(d.Responses))
	for _, r := range d.Responses {
		hist = append(hist, app.ResponseOut(r))
	}
	c.JSON(http.StatusOK, gin.H{"statement": app.StatementOut(d.Statement.StatementView, d.Statement.PlotCode), "responses": hist})
}
