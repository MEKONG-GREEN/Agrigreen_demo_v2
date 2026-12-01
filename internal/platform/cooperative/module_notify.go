package cooperative

// Thông báo của hệ HTX đăng ký qua pf/notify (NDC-MKG-NOTIFY-REG, báo cáo #324 D-05): nhật ký chờ duyệt / kết quả
// duyệt, nông dân mở vụ → quản lý HTX hoặc người ghi; nông hộ mới từ App HTX, nông hộ vào/rời/chuyển HTX → cán bộ
// khuyến nông của xã. pf/notify chỉ giữ hộp thư, người nhận theo chủ đề và kênh gửi. Không có dữ liệu cá nhân: chỉ mã
// hoạt động, mã lô, mã vụ, mã xã; nội dung nhật ký đọc qua API trong phạm vi.

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/contracts/events"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/port"
	notifyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/notify/port"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
)

// NotificationKinds là loại thông báo của hệ HTX.
func NotificationKinds() notifyport.KindRegistration {
	return notifyport.KindRegistration{Kinds: []string{
		port.KindHouseholdRegistered, port.KindHouseholdMembershipChanged, port.KindFarmLogPending, port.KindFarmLogReviewed, port.KindSeasonOpened,
		port.KindCollectionSchedule, port.KindCollectionStatement,
	}}
}

// NotificationConsumers bổ sung sự kiện HTX vào nhóm pf.notify.party (5) và pf.notify.cropcycle (6) — giữ nguyên
// danh mục hàng đợi đã triển khai. Lịch gom / bảng kê của sổ song phương (pf/apiclient, #338) vào nhóm 6 thay sự kiện van
// của pf/cropcycle.
func NotificationConsumers() notifyport.ConsumerRegistration {
	return notifyport.ConsumerRegistration{Definitions: []notifyport.ConsumerDefinition{
		{Name: notifyport.ConsumerParty, Order: 5, Events: []string{port.EventHouseholdRegistered, port.EventHouseholdMembershipChanged}},
		{Name: notifyport.ConsumerCropCycle, Order: 6, Events: []string{port.EventFarmLogRecorded, port.EventFarmLogReviewed, port.EventSeasonOpened,
			events.EventApiclientCollectionScheduleReceived, events.EventApiclientRollCountStatementReceived}},
	}}
}

// NotificationRenderers dựng thông báo nhật ký, mở vụ và lịch gom / bảng kê MKG (không cần tra cứu).
func NotificationRenderers() []notifyport.EventRendererRegistration {
	return []notifyport.EventRendererRegistration{{
		Events: []string{port.EventFarmLogRecorded, port.EventFarmLogReviewed, port.EventSeasonOpened},
		Render: renderSeasonNotification,
	}, {
		Events: []string{events.EventApiclientCollectionScheduleReceived, events.EventApiclientRollCountStatementReceived},
		Render: renderCollectionNotification,
	}}
}

// NotificationBuilders dựng thông báo nông hộ; staff là danh bạ cán bộ (nil → thông báo chủ đề kn_officer của xã).
func NotificationBuilders(staff notifyport.StaffDirectory) []notifyport.EventBuilderRegistration {
	return []notifyport.EventBuilderRegistration{{
		Events: []string{port.EventHouseholdRegistered, port.EventHouseholdMembershipChanged},
		Build: func(ctx context.Context, tid uuid.UUID, event string, payload json.RawMessage, at time.Time) ([]notifyport.NotificationDraft, error) {
			commune, tpl, ok, err := householdNotification(event, payload, at)
			if err != nil || !ok {
				return nil, err
			}
			return communeOfficers(ctx, tid, staff, commune, tpl)
		},
	}}
}

func renderSeasonNotification(event string, payload json.RawMessage, at time.Time) ([]notifyport.NotificationDraft, error) {
	switch event {
	case port.EventFarmLogRecorded:
		var p port.FarmLogRecordedV1
		if err := decodeNotification(event, payload, &p); err != nil {
			return nil, err
		}
		// Chỉ nhật ký do nông dân tự ghi và đang là bản hiện hành: quản lý HTX ghi hộ / ghi hàng loạt đã biết nhật ký
		// của mình, không làm tràn hộp thư.
		if p.OnBehalf || !p.BecameCurrent || p.CooperativeRef == uuid.Nil {
			return nil, nil
		}
		body := fmt.Sprintf("Hoạt động %s, ghi lúc %s — mở để phê duyệt hoặc yêu cầu bổ sung.", p.ActivityCode, notificationTime(eventTime(p.EventTime, at)))
		if p.LocationStatus == "mismatch" || p.LocationStatus == "missing" {
			body += " Có nhãn cảnh báo vị trí."
		}
		title := "Nhật ký canh tác chờ duyệt"
		if p.SupersedesID != nil {
			title = "Nhật ký canh tác đã bổ sung — chờ duyệt lại"
		}
		d := draft(port.KindFarmLogPending, title, body, "/cropcycle/farm-logs/"+p.LogID.String(), p.LogRef, eventTime(p.EventTime, at))
		d.Audience = coopManagers(p.CooperativeRef)
		return []notifyport.NotificationDraft{d}, nil
	case port.EventFarmLogReviewed:
		var p port.FarmLogReviewedV1
		if err := decodeNotification(event, payload, &p); err != nil {
			return nil, err
		}
		if p.AuthorRef == uuid.Nil || p.AuthorRef == p.ReviewerRef {
			return nil, nil
		}
		// HTX US-LOG-05 AC-3: yêu cầu bổ sung trả về nông dân chỉnh sửa. Ghi chú của người duyệt KHÔNG đưa vào thông báo
		// (có thể chứa thông tin tự do) — người nhận mở nhật ký để đọc.
		title, body := "Nhật ký canh tác đã được duyệt", "Nhật ký đã được quản lý HTX phê duyệt và tính vào số liệu của HTX."
		if p.Decision == port.LogNeedsSupplement {
			title, body = "Nhật ký canh tác cần bổ sung", "Quản lý HTX yêu cầu bổ sung — mở nhật ký để xem ghi chú và chỉnh sửa."
		}
		d := draft(port.KindFarmLogReviewed, title, body, "/cropcycle/farm-logs/"+p.LogID.String(), p.LogRef, eventTime(p.EventTime, at))
		author := p.AuthorRef
		d.RecipientRef = &author
		return []notifyport.NotificationDraft{d}, nil
	case port.EventSeasonOpened:
		var p port.SeasonOpenedV1
		if err := decodeNotification(event, payload, &p); err != nil {
			return nil, err
		}
		if p.OnBehalf || p.CooperativeRef == uuid.Nil {
			return nil, nil // quản lý HTX mở vụ hộ: không tự báo cho mình
		}
		body := fmt.Sprintf("Lô %s, vụ %s %d, giống %s, ngày sạ %s.", p.PlotCode, p.SeasonCode, p.SeasonYear, p.VarietyCode, p.SowingDate)
		d := draft(port.KindSeasonOpened, "Nông dân vừa mở vụ mới", body, "/cropcycle/seasons/"+p.SeasonRef.String(), p.SeasonRef, eventTime(p.EventTime, at))
		d.Audience = coopManagers(p.CooperativeRef)
		return []notifyport.NotificationDraft{d}, nil
	}
	return nil, nil
}

// collectionScheduleStatus là nhãn trạng thái lịch gom MKG.
var collectionScheduleStatus = map[string]string{
	"planned": "dự kiến", "confirmed": "đã chốt", "in_progress": "đang gom", "completed": "đã gom xong", "cancelled": "đã hủy",
}

// renderCollectionNotification báo quản lý HTX của đúng Nút HTX (htx_ref) khi sổ song phương nhận lịch gom / bảng kê MKG
// (sự kiện ở tenant chủ của cặp — #338); revision > 1 là bản MKG sửa. Mở /htx/thu-gom để xem, xác nhận hoặc tranh chấp.
func renderCollectionNotification(event string, payload json.RawMessage, at time.Time) ([]notifyport.NotificationDraft, error) {
	var (
		htx, subject      uuid.UUID
		kind, title, body string
	)
	switch event {
	case events.EventApiclientCollectionScheduleReceived:
		var p events.ApiclientCollectionScheduleReceivedV1
		if err := decodeNotification(event, payload, &p); err != nil {
			return nil, err
		}
		htx, subject, kind = p.HTXRef, p.ScheduleRef, port.KindCollectionSchedule
		title = "Lịch gom rơm mới của Mekong Green"
		if p.Revision > 1 {
			title = "Lịch gom rơm đã thay đổi"
		}
		body = fmt.Sprintf("Xã %s, từ %s đến %s — %s.", p.CommuneCode, viDay(p.WindowFrom), viDay(p.WindowTo), collectionScheduleStatus[p.Status])
	case events.EventApiclientRollCountStatementReceived:
		var p events.ApiclientRollCountStatementReceivedV1
		if err := decodeNotification(event, payload, &p); err != nil {
			return nil, err
		}
		htx, subject, kind = p.HTXRef, p.StatementRef, port.KindCollectionStatement
		title = "Bảng kê số cuộn cần xác nhận"
		if p.Revision > 1 {
			title = "Bảng kê số cuộn đã được MKG sửa — cần xác nhận lại"
		}
		body = fmt.Sprintf("MKG ghi %d cuộn đã gom ngày %s — mở để xác nhận hoặc tranh chấp.", p.Rolls, viDay(p.CollectedOn))
	default:
		return nil, nil
	}
	if htx == uuid.Nil {
		return nil, nil
	}
	d := draft(kind, title, body, "/htx/thu-gom", subject, at.UTC())
	d.Audience = coopManagers(htx)
	return []notifyport.NotificationDraft{d}, nil
}

// viDay đổi YYYY-MM-DD sang DD/MM/YYYY (giữ nguyên nếu sai dạng).
func viDay(s string) string {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return s
	}
	return t.Format("02/01/2006")
}

var membershipLabel = map[string]string{
	port.MembershipJoined: "vào HTX", port.MembershipLeft: "rời HTX", port.MembershipTransferred: "chuyển HTX",
}

// householdNotification dựng nội dung thông báo nông hộ (KN US-HTX-05) và trả mã xã nhận; ok=false → không báo.
func householdNotification(event string, payload json.RawMessage, at time.Time) (string, notifyport.NotificationDraft, bool, error) {
	switch event {
	case port.EventHouseholdRegistered:
		var p port.HouseholdRegisteredV1
		if err := decodeNotification(event, payload, &p); err != nil {
			return "", notifyport.NotificationDraft{}, false, err
		}
		if p.Source != port.HouseholdSourceHTXApp {
			return "", notifyport.NotificationDraft{}, false, nil // chỉ báo nông hộ đến từ App HTX; nhập tệp không làm tràn hộp thư
		}
		return p.CommuneCode, draft(port.KindHouseholdRegistered, "Nông hộ mới đăng ký từ App HTX",
			fmt.Sprintf("Xã %s: hồ sơ nông hộ đã đồng bộ vào App Khuyến nông, không cần nhập lại.", p.CommuneCode),
			"/households/"+p.HouseholdRef.String(), p.HouseholdRef, eventTime(p.EventTime, at)), true, nil
	case port.EventHouseholdMembershipChanged:
		var p port.HouseholdMembershipChangedV1
		if err := decodeNotification(event, payload, &p); err != nil {
			return "", notifyport.NotificationDraft{}, false, err
		}
		label := membershipLabel[p.Change]
		if label == "" {
			label = "đổi thành viên HTX"
		}
		return p.CommuneCode, draft(port.KindHouseholdMembershipChanged, "Nông hộ trong địa bàn "+label,
			fmt.Sprintf("Xã %s, hiệu lực từ %s.", p.CommuneCode, p.EffectiveDate),
			"/households/"+p.HouseholdRef.String(), p.HouseholdRef, eventTime(p.EventTime, at)), true, nil
	}
	return "", notifyport.NotificationDraft{}, false, nil
}

// communeOfficers: người nhận là cán bộ khuyến nông cấp XÃ của xã có nông hộ (danh bạ trực); xã chưa có ai trong danh
// bạ → thông báo chủ đề cho vai kn_officer của xã.
func communeOfficers(ctx context.Context, tid uuid.UUID, staff notifyport.StaffDirectory, commune string, tpl notifyport.NotificationDraft) ([]notifyport.NotificationDraft, error) {
	if commune == "" {
		return nil, nil
	}
	var out []notifyport.NotificationDraft
	if staff != nil {
		refs, err := staff.ActiveStaff(ctx, tid, []string{commune})
		if err != nil {
			return nil, err
		}
		seen := map[uuid.UUID]bool{}
		for _, st := range refs {
			if st.UnitCode != commune || st.ActorRef == uuid.Nil || seen[st.ActorRef] {
				continue
			}
			seen[st.ActorRef] = true
			d, r := tpl, st.ActorRef
			d.RecipientRef = &r
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		tpl.Audience = notifyport.DraftAudience{Units: []string{commune}, Roles: []string{partyport.RoleKNOfficer}}
		out = append(out, tpl)
	}
	return out, nil
}

// coopManagers là chủ đề "quản lý HTX của HTX coop" (khớp Principal.OrgRef + vai coop_manager).
func coopManagers(coop uuid.UUID) notifyport.DraftAudience {
	return notifyport.DraftAudience{OrgRef: &coop, Roles: []string{partyport.RoleCoopManager}}
}

func draft(kind, title, body, link string, subject uuid.UUID, at time.Time) notifyport.NotificationDraft {
	d := notifyport.NotificationDraft{Kind: kind, Severity: notifyport.SeverityNormal, Title: title, Body: body, DeepLink: link, CreatedAt: at}
	if subject != uuid.Nil {
		d.SubjectRef = &subject
	}
	return d
}

func decodeNotification(event string, payload json.RawMessage, v any) error {
	if err := json.Unmarshal(payload, v); err != nil {
		// Payload hỏng không bao giờ tự lành: trả lỗi để đi DLQ sau giới hạn giao lại (R-62).
		return fmt.Errorf("cooperative: payload %s hỏng: %w", event, err)
	}
	return nil
}

// eventTime đọc thời điểm RFC 3339 của payload; sai dạng → occurred_at của phong bì.
func eventTime(s string, fallback time.Time) time.Time {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	return fallback.UTC()
}

// notificationTime hiển thị giờ Việt Nam dạng 15/09/2026 10:00.
func notificationTime(t time.Time) string { return t.In(clock.Zone()).Format("02/01/2006 15:04") }
