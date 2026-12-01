package app

// Lớp hình học dùng chung của lõi (NDC-GEO-PLOT-IMPORT #319; ADR-0061 mục 3, bổ sung 30/11/2026). Các hệ ĐẨY thửa xuống
// lõi khi được phép — App KN chuyển một lần thửa của HTX vừa nhận quyền (vai kn_plot_import, nguồn kn), hệ HTX đẩy thửa
// được chia sẻ (vai htx_plot_import, nguồn htx). Lõi không đọc bảng của hệ nào; trạng thái neo đọc qua partyport.HTXAnchors.
//
//   - Chỉ nhận cho neo đã nhận quyền (neo lạ → 404, chưa nhận quyền → 409), gắn thửa vào Nút hiện hành của neo.
//   - Idempotent theo (nguồn, mã thửa nguồn): nhập lại cùng hình, cùng neo → "đã có", không tạo dòng; khác → từ chối.
//   - Từng thửa bị từ chối kèm lý do; biên bản đối soát (số thửa, tổng diện tích nhận / nhập mới / đã có / từ chối) trả
//     về và lưu pf_geo.shared_plot_import cùng giao dịch với thửa.
//   - MỌI lời gọi đã qua kiểm vai ghi một dòng biên bản: lời gọi bị từ chối cả lô ghi ở giao dịch riêng (kết cục = mã
//     problem). Không ghi được → ErrImportAuditUnavailable, không trả kết quả.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/geo/domain"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/geo/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/geo/store"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
)

// Lỗi của bề mặt nhập thửa dùng chung (docs/errors.md).
var (
	ErrAnchorNotFound         = problem.New(http.StatusNotFound, "geo.anchor_not_found", "Không có neo HTX này trong sổ định danh")
	ErrAnchorNotClaimed       = problem.New(http.StatusConflict, "geo.anchor_not_claimed", "HTX chưa nhận quyền — chưa được chuyển thửa vào lớp hình học dùng chung")
	ErrImportAuditUnavailable = problem.New(http.StatusServiceUnavailable, "geo.plot_import_audit_unavailable", "Không ghi được biên bản nhập thửa — thử lại sau")
)

// Nguồn thửa (hệ đẩy xuống).
const (
	SourceExtension = "kn"
	SourceHTX       = "htx"
)

// Lý do từ chối một thửa.
const (
	RejectInvalidSourceRef = "invalid_source_ref"
	RejectDuplicateInBatch = "duplicate_in_batch"
	RejectInvalidArea      = "invalid_area"
	RejectInvalidGeometry  = "invalid_geometry"
	RejectSourceRefClash   = "source_ref_conflict"
)

// MaxSharedPlotsPerImport là số thửa tối đa một lời gọi.
const MaxSharedPlotsPerImport = 1000

var (
	sourceRefRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,99}$`)
	// diện tích khai báo: thập phân thường, tối đa 4 chữ số phần nguyên và 4 chữ số lẻ — kiểm TRƯỚC khi parse.
	areaRe     = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4})?$`)
	outcomeRe  = regexp.MustCompile(`^[a-z][a-z0-9_.]{1,99}$`)
	importRole = []string{port.RoleExtensionPlotImport, port.RoleHTXPlotImport}
)

// SharedPlotInput là một thửa hệ nguồn gửi.
type SharedPlotInput struct {
	SourceRef string
	Geometry  json.RawMessage // GeoJSON Polygon | MultiPolygon, WGS84
	AreaHa    string          // diện tích hệ nguồn khai (ha), chuỗi thập phân
}

// SharedPlotImportInput là một lời gọi nhập.
type SharedPlotImportInput struct {
	AnchorID uuid.UUID
	Plots    []SharedPlotInput
	IdemKey  string
}

// ImportedPlot là thửa đã có trong lớp sau lời gọi (nhập mới hoặc đã có).
type ImportedPlot struct {
	SourceRef string          `json:"source_ref"`
	PlotID    uuid.UUID       `json:"plot_id"`
	Status    string          `json:"status"` // accepted | replayed
	AreaHa    decimal.Decimal `json:"-"`      // trắc địa
}

// Rejection là một thửa bị từ chối.
type Rejection struct {
	SourceRef string `json:"source_ref"`
	Reason    string `json:"reason"`
	Detail    string `json:"detail"`
}

// Tally là số thửa và tổng diện tích khai báo của một nhóm.
type Tally struct {
	Count  int
	AreaHa decimal.Decimal
}

func (t *Tally) add(area decimal.Decimal) { t.Count++; t.AreaHa = t.AreaHa.Add(area) }

// SharedPlotImportReport là biên bản đối soát của một lời gọi.
type SharedPlotImportReport struct {
	ImportID           uuid.UUID
	Source             string
	AnchorID           uuid.UUID
	OrgRef             uuid.UUID
	Received           Tally
	Accepted           Tally
	Replayed           Tally
	Rejected           Tally
	AcceptedGeomAreaHa decimal.Decimal
	Plots              []ImportedPlot
	Rejections         []Rejection
}

// candidate là thửa đã qua kiểm phía Go.
type candidate struct {
	ref    string
	area   decimal.Decimal
	mp     domain.MultiPolygon
	points int
}

func sourceOf(p authz.Principal) string {
	if p.Has(port.RoleExtensionPlotImport) {
		return SourceExtension
	}
	return SourceHTX
}

// ImportSharedPlots nhập thửa của một neo đã nhận quyền vào lớp hình học dùng chung.
func (s *Service) ImportSharedPlots(ctx context.Context, in SharedPlotImportInput) (SharedPlotImportReport, error) {
	p, err := authz.Require(ctx, importRole...)
	if err != nil {
		return SharedPlotImportReport{}, err
	}
	rep := SharedPlotImportReport{ImportID: ids.New(), Source: sourceOf(p), AnchorID: in.AnchorID, Plots: []ImportedPlot{},
		Rejections: []Rejection{}}
	rec := store.SharedPlotImport{TenantID: p.TenantID, ID: rep.ImportID, Source: rep.Source, ActorRef: p.ActorRef, CalledAt: s.now()}
	if in.AnchorID != uuid.Nil {
		rec.AnchorID = &in.AnchorID
	}
	if in.IdemKey != "" {
		rec.IdemKey = &in.IdemKey
	}
	if err := s.checkImport(ctx, in, &rep); err != nil {
		return SharedPlotImportReport{}, s.recordImportFailure(ctx, rec, err)
	}
	cands := s.screen(in.Plots, &rep)
	// Ghi theo thứ tự khoá duy nhất (tenant, nguồn, mã thửa nguồn — tenant và nguồn cố định trong lời gọi): hai lô đồng
	// thời cùng tập mã nhưng khác thứ tự chờ khoá theo cùng một chiều, không khoá chéo nhau (40P01).
	slices.SortFunc(cands, func(a, b candidate) int { return strings.Compare(a.ref, b.ref) })
	err = s.inTx(ctx, p.TenantID, func(tx pgx.Tx) error {
		for _, c := range cands {
			if err := s.importOne(ctx, tx, p, c, &rep); err != nil {
				return err
			}
		}
		rec.Outcome = "completed"
		rec.Received, rec.Accepted, rec.Replayed, rec.Rejected = rep.Received.Count, rep.Accepted.Count, rep.Replayed.Count, rep.Rejected.Count
		rec.ReceivedAreaHa, rec.AcceptedAreaHa, rec.ReplayedAreaHa, rec.RejectedAreaHa = rep.Received.AreaHa, rep.Accepted.AreaHa,
			rep.Replayed.AreaHa, rep.Rejected.AreaHa
		rec.AcceptedGeomAreaHa = rep.AcceptedGeomAreaHa
		b, err := json.Marshal(rep.Rejections)
		if err != nil {
			return err
		}
		rec.Rejections = b
		if err := store.InsertSharedPlotImport(ctx, tx, rec); err != nil {
			return ErrImportAuditUnavailable.WithCause(err)
		}
		return nil
	})
	if err != nil {
		return SharedPlotImportReport{}, s.recordImportFailure(ctx, rec, err)
	}
	return rep, nil
}

// checkImport kiểm đầu vào cả lô và neo: có, đã nhận quyền; ghi Nút hiện hành của neo vào biên bản.
func (s *Service) checkImport(ctx context.Context, in SharedPlotImportInput, rep *SharedPlotImportReport) error {
	if in.AnchorID == uuid.Nil {
		return problem.Validation.WithField("anchor_id", "bắt buộc, phải là UUID")
	}
	if len(in.Plots) == 0 || len(in.Plots) > MaxSharedPlotsPerImport {
		return problem.Validation.WithField("plots", "cần từ 1 đến 1.000 thửa mỗi lời gọi")
	}
	if s.Anchors == nil {
		return ErrDependency.WithDetail("chưa nối sổ định danh HTX (pf/party)")
	}
	st, found, err := s.Anchors.AnchorState(ctx, in.AnchorID)
	if err != nil {
		return err
	}
	if !found {
		return ErrAnchorNotFound
	}
	if st.Status != "claimed" {
		return ErrAnchorNotClaimed
	}
	rep.OrgRef = st.OrgRef
	return nil
}

// screen kiểm từng thửa phía Go (mã nguồn, trùng trong lô, diện tích khai báo, hình GeoJSON); thửa hỏng vào danh sách từ
// chối. Diện tích khai báo hợp lệ luôn cộng vào tổng nhận.
func (s *Service) screen(plots []SharedPlotInput, rep *SharedPlotImportReport) []candidate {
	seen := map[string]bool{}
	out := make([]candidate, 0, len(plots))
	for _, in := range plots {
		ref := strings.TrimSpace(in.SourceRef)
		area, areaErr := declaredArea(in.AreaHa)
		rep.Received.add(area)
		reject := func(reason, detail string) { rep.reject(ref, area, reason, detail) }
		switch {
		case !sourceRefRe.MatchString(ref):
			reject(RejectInvalidSourceRef, "mã thửa nguồn 1–100 ký tự chữ, số, . _ : -")
		case seen[ref]:
			reject(RejectDuplicateInBatch, "mã thửa nguồn lặp trong cùng lời gọi")
		case areaErr != "":
			reject(RejectInvalidArea, areaErr)
		default:
			mp, n, err := domain.ParseGeometry(in.Geometry)
			if err != nil {
				reject(RejectInvalidGeometry, violationDetail(err))
				break
			}
			out = append(out, candidate{ref: ref, area: area, mp: mp, points: n})
		}
		if sourceRefRe.MatchString(ref) {
			seen[ref] = true
		}
	}
	return out
}

func (r *SharedPlotImportReport) reject(ref string, area decimal.Decimal, reason, detail string) {
	if utf8.RuneCountInString(ref) > 100 {
		ref = string([]rune(ref)[:100])
	}
	r.Rejected.add(area)
	r.Rejections = append(r.Rejections, Rejection{SourceRef: ref, Reason: reason, Detail: detail})
}

// declaredArea đọc diện tích hệ nguồn khai: cú pháp thập phân thường kiểm trước khi parse, 0 < x ≤ 1.000 ha. Lỗi → (0, lý do).
func declaredArea(raw string) (decimal.Decimal, string) {
	t := strings.TrimSpace(raw)
	if !areaRe.MatchString(t) {
		return decimal.Zero, "diện tích (ha) phải là số thập phân dạng 123.4567"
	}
	d, err := decimal.NewFromString(t)
	if err != nil || !d.IsPositive() || d.GreaterThan(domain.MaxAreaHa) {
		return decimal.Zero, "diện tích (ha) phải lớn hơn 0 và không quá 1.000"
	}
	return d, ""
}

func violationDetail(err error) string {
	if v, ok := domain.AsViolation(err); ok {
		return v.Msg
	}
	return err.Error()
}

// importOne kiểm hình trong PostGIS rồi ghi thửa; mã nguồn đã có → đã có (cùng neo, cùng hình) hoặc từ chối.
func (s *Service) importOne(ctx context.Context, tx pgx.Tx, p authz.Principal, c candidate, rep *SharedPlotImportReport) error {
	gj := c.mp.GeoJSON()
	a, err := store.Analyze(ctx, tx, gj)
	if err != nil {
		return err
	}
	switch {
	case !a.Valid:
		rep.reject(c.ref, c.area, RejectInvalidGeometry, "hình không hợp lệ: "+a.Reason)
		return nil
	case !a.AreaHa.IsPositive():
		rep.reject(c.ref, c.area, RejectInvalidGeometry, "diện tích hình bằng 0")
		return nil
	case a.AreaHa.GreaterThan(domain.MaxAreaHa):
		rep.reject(c.ref, c.area, RejectInvalidGeometry, "diện tích hình vượt 1.000 ha")
		return nil
	}
	id := ids.New()
	ok, err := store.InsertSharedPlot(ctx, tx, store.SharedPlot{TenantID: p.TenantID, ID: id, Source: rep.Source, SourceRef: c.ref,
		AnchorID: rep.AnchorID, OrgRef: rep.OrgRef, GeoJSON: gj, PointCount: c.points, DeclaredAreaHa: c.area, ImportID: rep.ImportID,
		ActorRef: p.ActorRef, ImportedAt: s.now()})
	if err != nil {
		return err
	}
	if ok {
		rep.Accepted.add(c.area)
		rep.AcceptedGeomAreaHa = rep.AcceptedGeomAreaHa.Add(a.AreaHa)
		rep.Plots = append(rep.Plots, ImportedPlot{SourceRef: c.ref, PlotID: id, Status: "accepted", AreaHa: a.AreaHa})
		return nil
	}
	old, same, area, err := store.SharedPlotMatch(ctx, tx, rep.Source, c.ref, rep.AnchorID, gj)
	if err != nil {
		return err
	}
	if !same {
		rep.reject(c.ref, c.area, RejectSourceRefClash, "mã thửa nguồn đã nhập với hình hoặc neo khác")
		return nil
	}
	rep.Replayed.add(c.area)
	rep.Plots = append(rep.Plots, ImportedPlot{SourceRef: c.ref, PlotID: old, Status: "replayed", AreaHa: area})
	return nil
}

// recordImportFailure ghi biên bản của lời gọi bị từ chối cả lô ở giao dịch riêng rồi trả lại lỗi gốc.
func (s *Service) recordImportFailure(ctx context.Context, rec store.SharedPlotImport, cause error) error {
	rec.Outcome = "internal_error"
	if pr := problem.From(cause); pr != nil && outcomeRe.MatchString(pr.Code) {
		rec.Outcome = pr.Code
	}
	rec.Received, rec.Accepted, rec.Replayed, rec.Rejected = 0, 0, 0, 0
	rec.ReceivedAreaHa, rec.AcceptedAreaHa, rec.ReplayedAreaHa, rec.RejectedAreaHa, rec.AcceptedGeomAreaHa =
		decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
	rec.Rejections = nil
	if err := s.inTx(ctx, rec.TenantID, func(tx pgx.Tx) error { return store.InsertSharedPlotImport(ctx, tx, rec) }); err != nil {
		return ErrImportAuditUnavailable.WithCause(errors.Join(err, cause))
	}
	return cause
}

// SharedPlotItem là một thửa của lớp bản đồ chung.
type SharedPlotItem struct {
	ID          uuid.UUID
	Source      string
	AnchorID    uuid.UUID
	OrgRef      uuid.UUID
	AreaHa      decimal.Decimal
	CommuneCode *string
	GeoJSON     string
}

// SharedPlotPage là thửa dùng chung trong khung nhìn.
type SharedPlotPage struct {
	Items     []SharedPlotItem
	Truncated bool
}

// sharedPlotLayer đọc lớp thửa dùng chung theo phạm vi của người gọi.
func (s *Service) sharedPlotLayer(ctx context.Context, a access, in BBoxInput) (SharedPlotPage, error) {
	limit, err := viewportLimit(in.Limit)
	if err != nil {
		return SharedPlotPage{}, err
	}
	pg := SharedPlotPage{Items: []SharedPlotItem{}}
	err = s.inTx(ctx, a.p.TenantID, func(tx pgx.Tx) error {
		ps, err := store.ListSharedPlotsBBox(ctx, tx, store.SharedPlotQuery{
			BBox: store.BBox{MinLon: in.MinLon, MinLat: in.MinLat, MaxLon: in.MaxLon, MaxLat: in.MaxLat}, Filter: a.filter(), Limit: limit + 1})
		if err != nil {
			return err
		}
		if len(ps) > limit {
			ps, pg.Truncated = ps[:limit], true
		}
		for _, p := range ps {
			pg.Items = append(pg.Items, SharedPlotItem{ID: p.ID, Source: p.Source, AnchorID: p.AnchorID, OrgRef: p.OrgRef, AreaHa: p.AreaHa,
				CommuneCode: p.CommuneCode, GeoJSON: p.GeoJSON})
		}
		return nil
	})
	return pg, err
}
