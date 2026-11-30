package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/tenant"
)

// zeroHTXData là hệ HTX giả của báo cáo nhận quyền (port.HTXData): Nút chưa có dữ liệu.
type zeroHTXData struct{}

func (zeroHTXData) DataCounts(context.Context, uuid.UUID) (port.HTXDataCounts, error) {
	return port.HTXDataCounts{}, nil
}

// htxAnchor lập HTX tạm qua bề mặt tài khoản dịch vụ (vai role, org_ref org) và trả (Nút HTX, mã neo).
func (f *fixture) htxAnchor(svc caller, name, mst string) (uuid.UUID, string) {
	f.t.Helper()
	r := svc.appDo(http.MethodPost, "/v1/connector/htx-anchors", map[string]any{"name": name, "admin_unit_code": "30001", "mst": mst})
	wantStatus(f.t, r, http.StatusCreated, "lập HTX tạm "+name)
	return uuid.MustParse(str(r.body, "org_ref")), str(r.body, "anchor_id")
}

func selfClaim(mst string, accepted bool, groups ...string) map[string]any {
	return map[string]any{"mst": mst, "agreement": map[string]any{"accepted": accepted, "field_groups": groups}}
}

// sharedFor trả hồ sơ HTX mà tài khoản đọc của KN thấy cho Nút coop (nil = không có cấp quyền nào của Nút).
func sharedFor(reader caller, coop uuid.UUID) map[string]any {
	for _, it := range items(reader.appDo(http.MethodGet, "/v1/shared/htx-profiles", nil)) {
		if it["cooperative_ref"] == coop.String() {
			return it
		}
	}
	return nil
}

func (f *fixture) scalar(tid uuid.UUID, q string, args ...any) string {
	f.t.Helper()
	var s string
	if err := tenant.WithTenantTx(context.Background(), f.pool, tid, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), q, args...).Scan(&s)
	}); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
	return s
}

// NDC-HTX-CLAIM-AGREEMENT (#318; ADR-0061 mục 2 bước 2, 4, 6; phụ lục A): người dùng HTX (coop_manager) tự nhận quyền
// neo do KN lập bằng cách gọi sổ định danh ở lõi; ký thỏa thuận → cùng giao dịch ghi agreement_ref và tạo share_grant
// htx_profile cho tenant App KN (proposed_by = tài khoản KN lập neo, người duyệt = HTX — R-56); không ký → KN không có
// cấp quyền (chỉ nhóm 0 qua neo); HTX xem và thu hồi cấp quyền của Nút mình → KN chỉ còn nhóm 0.
func TestHTXClaimAgreement_NDC318(t *testing.T) {
	f := newFixture(t)
	f.mod.UseHTXData(zeroHTXData{})
	knAgreement := party.ClaimAgreement{PurposeCode: "khuyen-nong", RefPrefix: "TTCS-KN", Label: "App Khuyến nông"} // tenant chưa đặt
	f.mod.UseClaimAgreement("kn", knAgreement)
	tr := f.seedTree(f.root())
	kn := ids.New() // tenant App KN (bên nhận)
	knSvc := f.as(f.tenant, tr.p89, port.RoleAnchorSync)
	reader := f.as(kn, uuid.Nil, port.RolePartnerSync)

	coopA, _ := f.htxAnchor(knSvc, "HTX Không Ký", "1800318001")
	coopB, anchorB := f.htxAnchor(knSvc, "HTX Ký Thỏa Thuận", "1800318002")
	mgrA, mgrB := f.as(f.tenant, coopA, authz.RoleCoopManager), f.as(f.tenant, coopB, authz.RoleCoopManager)

	// --- Vai: chỉ người dùng HTX gắn Nút.
	wantStatus(t, knSvc.appDo(http.MethodGet, "/v1/htx-claim", nil), http.StatusForbidden, "tài khoản dịch vụ KN")
	wantStatus(t, f.as(f.tenant, uuid.Nil, authz.RoleCoopManager).appDo(http.MethodGet, "/v1/htx-claim", nil), http.StatusForbidden, "HTX không gắn Nút")
	wantCode(t, f.as(f.tenant, tr.c1, authz.RoleCoopManager).appDo(http.MethodGet, "/v1/htx-claim", nil), http.StatusNotFound,
		"cooperative.htx_anchor_not_found", "Nút chưa có neo")

	// --- Màn nhận quyền: neo do KN lập, mẫu thỏa thuận nhóm 1–2 chọn sẵn, nhóm 3 tích riêng, chưa có cấp quyền.
	st := mgrB.appDo(http.MethodGet, "/v1/htx-claim", nil)
	wantStatus(t, st, http.StatusOK, "màn nhận quyền")
	if str(st.body, "anchor", "anchor_id") != anchorB || str(st.body, "anchor", "status") != "provisional" ||
		str(st.body, "anchor", "created_by") != "kn" || str(st.body, "anchor", "confirmation_label") != "Chưa xác nhận" {
		t.Fatalf("neo: %v", st.body["anchor"])
	}
	agr, _ := st.body["agreement"].(map[string]any)
	tpl, _ := agr["template"].([]any)
	var defaults []string
	for _, it := range tpl {
		m := it.(map[string]any)
		if m["default"] == true {
			defaults = append(defaults, m["field_group"].(string))
		}
	}
	if agr["offered"] != true || agr["grantee_label"] != "App Khuyến nông" || agr["purpose_code"] != "khuyen-nong" || len(tpl) != 4 || !slices.Equal(defaults, []string{"profile", "production"}) || len(st.body["grants"].([]any)) != 0 {
		t.Fatalf("mẫu thỏa thuận: %v", st.body)
	}

	// --- Không ký: nhận quyền, KN không có cấp quyền nào; nhóm 0 (xác nhận) qua neo.
	r := mgrA.appDo(http.MethodPost, "/v1/htx-claim", selfClaim("1800 318 001", false))
	wantStatus(t, r, http.StatusOK, "nhận quyền không ký")
	if _, ok := r.body["agreement"]; ok || str(r.body, "confirmation", "after") != "confirmed" {
		t.Fatalf("báo cáo không ký: %v", r.body)
	}
	if sharedFor(reader, coopA) != nil || f.countIn(f.tenant, "pf_party.share_grant WHERE field_subject_ref = '"+coopA.String()+"'") != 0 {
		t.Fatal("không ký mà có cấp quyền")
	}
	if lk := knSvc.appDo(http.MethodGet, "/v1/connector/htx-anchors?mst=1800318001", nil); str(lk.body, "confirmation_status") != "confirmed" {
		t.Fatalf("nhóm 0 qua neo: %v", lk.body)
	}

	// --- Kiểm đầu vào: không có thay đổi nào.
	for what, c := range map[string]struct {
		body   map[string]any
		status int
		code   string
	}{
		"ký không chọn nhóm":      {selfClaim("1800318002", true), http.StatusUnprocessableEntity, "validation_failed"},
		"nhóm lạ":                 {selfClaim("1800318002", true, "finance"), http.StatusUnprocessableEntity, "validation_failed"},
		"chọn nhóm mà không ký":   {selfClaim("1800318002", false, "profile"), http.StatusUnprocessableEntity, "validation_failed"},
		"MST khác neo":            {selfClaim("1800318009", true, "profile"), http.StatusUnprocessableEntity, "cooperative.htx_anchor_mst_mismatch"},
		"chưa cấu hình tenant KN": {selfClaim("1800318002", true, "profile"), http.StatusServiceUnavailable, "cooperative.htx_anchor_agreement_unavailable"},
	} {
		wantCode(t, mgrB.appDo(http.MethodPost, "/v1/htx-claim", c.body), c.status, c.code, what)
	}
	if s := f.scalar(f.tenant, "SELECT status FROM pf_party.htx_anchor WHERE anchor_id = $1", anchorB); s != "provisional" {
		t.Fatalf("lỗi giữa chừng mà neo đổi trạng thái: %s", s)
	}
	if n := f.countIn(f.tenant, "pf_party.share_grant_event"); n != 0 {
		t.Fatalf("lỗi giữa chừng mà có sổ cấp quyền: %d", n)
	}

	// --- Ký: nhận quyền + agreement_ref + cấp quyền cho KN trong một giao dịch; gọi lại cùng khóa → cùng kết quả.
	knAgreement.Tenant = kn
	f.mod.UseClaimAgreement("kn", knAgreement)
	body, _ := json.Marshal(selfClaim("1800318002", true, "plots", "production", "profile"))
	idem := key()
	r = mgrB.call(f.app.URL, http.MethodPost, "/v1/htx-claim", idem, "application/json", body)
	wantStatus(t, r, http.StatusOK, "nhận quyền có ký")
	ag, _ := r.body["agreement"].(map[string]any)
	ref := "TTCS-KN/1800318002/" + time.Now().In(clock.Zone()).Format("20060102")
	grant, _ := ag["grant_id"].(string)
	if ag["agreement_ref"] != ref || grant == "" || !slices.Equal(groupsOf(ag), []string{"profile", "production", "plots"}) {
		t.Fatalf("thỏa thuận trong báo cáo: %v", r.body)
	}
	again := mgrB.call(f.app.URL, http.MethodPost, "/v1/htx-claim", idem, "application/json", body)
	if again.status != http.StatusOK || again.body["agreement"].(map[string]any)["grant_id"] != grant {
		t.Fatalf("gọi lại cùng khóa: %d %v", again.status, again.body)
	}
	wantCode(t, mgrB.appDo(http.MethodPost, "/v1/htx-claim", selfClaim("1800318002", true, "profile")), http.StatusOK, "", "gọi lại khóa khác, cùng tài khoản")
	if n := f.countIn(f.tenant, "pf_party.share_grant WHERE field_subject_ref = '"+coopB.String()+"'"); n != 1 {
		t.Fatalf("gọi lại tạo thêm cấp quyền: %d", n)
	}
	// Sổ neo và bảng chiếu mang agreement_ref; cấp quyền: KN đề xuất, HTX duyệt (R-56), điều khoản theo thỏa thuận.
	if s := f.scalar(f.tenant, "SELECT agreement_ref FROM pf_party.htx_anchor_event WHERE anchor_id = $1 AND action = 'claimed'", anchorB); s != ref {
		t.Fatalf("agreement_ref của dòng sổ claimed: %s", s)
	}
	if s := f.scalar(f.tenant, "SELECT agreement_ref FROM pf_party.htx_anchor WHERE anchor_id = $1", anchorB); s != ref {
		t.Fatalf("agreement_ref của bảng chiếu neo: %s", s)
	}
	row := f.scalar(f.tenant, `SELECT concat_ws('|', status, grantee_tenant_id, proposed_by, approved_by, purpose_code, basis_ref,
	    array_to_string(field_groups, ','), array_to_string(kinds, ','), (valid_to - valid_from) > interval '1820 days')
	  FROM pf_party.share_grant WHERE grant_id = $1`, grant)
	want := "active|" + kn.String() + "|" + knSvc.actor.String() + "|" + mgrB.actor.String() + "|khuyen-nong|" + ref + "|profile,production,plots|htx_profile|t"
	if row != want {
		t.Fatalf("cấp quyền:\n có  %s\n muốn %s", row, want)
	}
	f.verifyStream(f.tenant, "pf_party.share_grant_event", "grant:"+grant, 2)
	if ps := f.outboxPayloads(f.tenant, port.EventShareGrantApproved, grant); len(ps) != 1 || ps[0]["purpose_code"] != "khuyen-nong" || ps[0]["basis_ref"] != ref {
		t.Fatalf("sự kiện approved: %v", ps)
	}
	if f.countIn(kn, "pf_party.share_grant_inbound WHERE status = 'active'") != 1 {
		t.Fatal("bảng chiếu bên nhận")
	}

	// --- KN đọc nhóm đã thỏa thuận; màn HTX thấy cấp quyền, không còn hỏi ký.
	if it := sharedFor(reader, coopB); it == nil || it["grant_status"] != "active" || !slices.Equal(groupsOf(it), []string{"profile", "production", "plots"}) {
		t.Fatalf("KN đọc sau khi ký: %v", it)
	}
	st = mgrB.appDo(http.MethodGet, "/v1/htx-claim", nil)
	gs, _ := st.body["grants"].([]any)
	if st.body["agreement"].(map[string]any)["offered"] != false || len(gs) != 1 || gs[0].(map[string]any)["agreement_ref"] != ref ||
		str(st.body, "anchor", "confirmation_status") != "confirmed" {
		t.Fatalf("màn sau khi ký: %v", st.body)
	}
	if gs := mgrA.appDo(http.MethodGet, "/v1/htx-claim", nil).body["grants"].([]any); len(gs) != 0 {
		t.Fatalf("HTX khác thấy cấp quyền: %v", gs)
	}

	// --- Thu hồi: chỉ HTX chủ thể; lý do 10–500 ký tự; gọi lại → cùng kết quả; KN chỉ còn nhóm 0.
	revoke := "/v1/htx-claim/grants/" + grant + "/revoke"
	reason := map[string]any{"reason": "HTX dừng chia sẻ hồ sơ với KN"}
	wantCode(t, mgrA.appDo(http.MethodPost, revoke, reason), http.StatusNotFound, "party.share_grant_not_found", "HTX khác thu hồi")
	wantStatus(t, mgrB.appDo(http.MethodPost, revoke, map[string]any{"reason": "ngắn"}), http.StatusUnprocessableEntity, "lý do ngắn")
	r = mgrB.appDo(http.MethodPost, revoke, reason)
	wantStatus(t, r, http.StatusOK, "thu hồi")
	if r.body["status"] != "revoked" || r.body["revoke_reason"] != "HTX dừng chia sẻ hồ sơ với KN" || r.body["revoked_at"] == nil {
		t.Fatalf("thu hồi: %v", r.body)
	}
	wantStatus(t, mgrB.appDo(http.MethodPost, revoke, reason), http.StatusOK, "thu hồi lại")
	if it := sharedFor(reader, coopB); it == nil || it["grant_status"] != "revoked" || len(groupsOf(it)) != 0 || it["profile"] != nil {
		t.Fatalf("KN đọc sau thu hồi: %v", it)
	}
	f.verifyStream(f.tenant, "pf_party.share_grant_event", "grant:"+grant, 3)

	// --- Neo do MKG lập: không hỏi thỏa thuận cho KN; ký → 422, không nhận quyền nửa vời.
	mkg := f.as(f.tenant, uuid.Nil, port.RoleMKGAnchorSync)
	coopM, anchorM := f.htxAnchor(mkg, "HTX Do MKG Lập", "1800318003")
	mgrM := f.as(f.tenant, coopM, authz.RoleCoopManager)
	if mgrM.appDo(http.MethodGet, "/v1/htx-claim", nil).body["agreement"].(map[string]any)["offered"] != false {
		t.Fatal("neo MKG vẫn hỏi ký")
	}
	wantCode(t, mgrM.appDo(http.MethodPost, "/v1/htx-claim", selfClaim("1800318003", true, "profile")), http.StatusUnprocessableEntity,
		"cooperative.htx_anchor_agreement_not_offered", "ký với neo MKG")
	if s := f.scalar(f.tenant, "SELECT status FROM pf_party.htx_anchor WHERE anchor_id = $1", anchorM); s != "provisional" {
		t.Fatalf("neo MKG: %s", s)
	}
}
