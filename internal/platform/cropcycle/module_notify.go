package cropcycle

// Thông báo thu gom rơm MKG cho quản lý HTX (G3-2), hệ MKG đăng ký qua pf/notify (NDC-MKG-NOTIFY-REG, báo cáo #324
// D-05, D-07, D-22). Không có dữ liệu cá nhân: chỉ mã xã, khung ngày, số cuộn; chi tiết đọc qua API trong phạm vi.

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cropcycle/port"
	notifyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/notify/port"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
)

// NotificationKinds là loại thông báo thu gom.
func NotificationKinds() notifyport.KindRegistration {
	return notifyport.KindRegistration{Kinds: []string{port.KindCollectionSchedule, port.KindCollectionStatement}}
}

// NotificationConsumers bổ sung sự kiện lịch gom, bảng kê vào nhóm pf.notify.cropcycle (6) — giữ nguyên danh mục hàng
// đợi đã triển khai.
func NotificationConsumers() notifyport.ConsumerRegistration {
	return notifyport.ConsumerRegistration{Definitions: []notifyport.ConsumerDefinition{
		{Name: notifyport.ConsumerCropCycle, Order: 6, Events: []string{port.EventCollectionScheduleReceived, port.EventCollectionStatementReceived}},
	}}
}

// NotificationRenderers dựng thông báo lịch gom và bảng kê cho quản lý HTX của đúng HTX.
func NotificationRenderers() []notifyport.EventRendererRegistration {
	return []notifyport.EventRendererRegistration{{
		Events: []string{port.EventCollectionScheduleReceived, port.EventCollectionStatementReceived},
		Render: renderCollectionNotification,
	}}
}

// collectionScheduleStatus là nhãn trạng thái lịch gom MKG.
var collectionScheduleStatus = map[string]string{
	"planned": "dự kiến", "confirmed": "đã chốt", "in_progress": "đang gom", "completed": "đã gom xong", "cancelled": "đã hủy",
}

func renderCollectionNotification(event string, payload json.RawMessage, at time.Time) ([]notifyport.NotificationDraft, error) {
	var coop, subject uuid.UUID
	var kind, title, body string
	switch event {
	case port.EventCollectionScheduleReceived:
		var p port.CollectionScheduleReceivedV1
		if err := decodeNotification(event, payload, &p); err != nil {
			return nil, err
		}
		coop, subject, kind = p.CooperativeRef, p.ScheduleRef, port.KindCollectionSchedule
		title = "Lịch gom rơm mới của Mekong Green"
		if !p.First {
			title = "Lịch gom rơm đã thay đổi"
		}
		body = fmt.Sprintf("Xã %s, từ %s đến %s — %s.", p.CommuneCode, viDay(p.WindowFrom), viDay(p.WindowTo), collectionScheduleStatus[p.Status])
	case port.EventCollectionStatementReceived:
		var p port.CollectionStatementReceivedV1
		if err := decodeNotification(event, payload, &p); err != nil {
			return nil, err
		}
		coop, subject, kind = p.CooperativeRef, p.StatementRef, port.KindCollectionStatement
		title = "Bảng kê số cuộn cần xác nhận"
		if !p.First {
			title = "Bảng kê số cuộn đã được MKG sửa — cần xác nhận lại"
		}
		body = fmt.Sprintf("MKG ghi %d cuộn đã gom ngày %s — mở để xác nhận hoặc tranh chấp.", p.Rolls, viDay(p.CollectedOn))
	default:
		return nil, nil
	}
	if coop == uuid.Nil {
		return nil, nil
	}
	d := notifyport.NotificationDraft{Kind: kind, Severity: notifyport.SeverityNormal, Title: title, Body: body, DeepLink: "/htx/thu-gom",
		CreatedAt: at.UTC(), Audience: notifyport.DraftAudience{OrgRef: &coop, Roles: []string{partyport.RoleCoopManager}}}
	if subject != uuid.Nil {
		d.SubjectRef = &subject
	}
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

func decodeNotification(event string, payload json.RawMessage, v any) error {
	if err := json.Unmarshal(payload, v); err != nil {
		// Payload hỏng không bao giờ tự lành: trả lỗi để đi DLQ sau giới hạn giao lại (R-62).
		return fmt.Errorf("cropcycle: payload %s hỏng: %w", event, err)
	}
	return nil
}
