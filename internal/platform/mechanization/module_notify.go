package mechanization

// Thông báo của hệ CGH đăng ký qua pf/notify (NDC-MKG-NOTIFY-REG, báo cáo #324 D-05): dữ liệu diện tích vụ App HTX
// quá ngưỡng độ tươi → Admin CGH (CGH FN-07 AC-02/AC-03). Không có dữ liệu nghiệp vụ hay dữ liệu cá nhân.

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/mechanization/port"
	notifyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/notify/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
)

// NotificationKinds là loại thông báo của hệ CGH.
func NotificationKinds() notifyport.KindRegistration {
	return notifyport.KindRegistration{Kinds: []string{port.KindAreaFeedStale}}
}

// NotificationConsumers bổ sung sự kiện vào nhóm pf.notify.integration (8) — giữ nguyên danh mục hàng đợi đã triển khai.
func NotificationConsumers() notifyport.ConsumerRegistration {
	return notifyport.ConsumerRegistration{Definitions: []notifyport.ConsumerDefinition{
		{Name: notifyport.ConsumerIntegration, Order: 8, Events: []string{port.EventAreaFeedStale}},
	}}
}

// NotificationRenderers dựng thông báo chủ đề toàn tenant cho vai cgh_admin.
func NotificationRenderers() []notifyport.EventRendererRegistration {
	return []notifyport.EventRendererRegistration{{Events: []string{port.EventAreaFeedStale}, Render: renderAreaFeedStale}}
}

func renderAreaFeedStale(event string, payload json.RawMessage, at time.Time) ([]notifyport.NotificationDraft, error) {
	var p port.AreaFeedStaleV1
	if err := json.Unmarshal(payload, &p); err != nil {
		// Payload hỏng không bao giờ tự lành: trả lỗi để đi DLQ sau giới hạn giao lại (R-62).
		return nil, fmt.Errorf("mechanization: payload %s hỏng: %w", event, err)
	}
	return []notifyport.NotificationDraft{{
		Audience: notifyport.DraftAudience{National: true, Roles: []string{port.RoleCGHAdmin}},
		Kind:     port.KindAreaFeedStale, Severity: notifyport.SeverityNormal,
		Title: "Dữ liệu App HTX chưa cập nhật quá ngưỡng độ tươi",
		Body: fmt.Sprintf("Lần đồng bộ diện tích vụ gần nhất lúc %s, quá %s giờ — Bản đồ CGH đang dùng dữ liệu nhập tay dự phòng.",
			feedTime(p.LastSyncAt, at).In(clock.Zone()).Format("02/01/2006 15:04"), p.ThresholdHours),
		DeepLink: "/mechanization/area-sync-log", CreatedAt: feedTime(p.DetectedAt, at),
	}}, nil
}

// feedTime đọc thời điểm RFC 3339 của payload; sai dạng → occurred_at của phong bì.
func feedTime(s string, fallback time.Time) time.Time {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	return fallback.UTC()
}
