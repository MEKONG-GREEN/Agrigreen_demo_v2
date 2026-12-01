package port

import "github.com/google/uuid"

// ---------------------------------------------------------------------------
// G3-2: phía HTX của thu gom rơm MKG (g3-conventions §4, §5) — van collection_* ĐÃ ĐÓNG từ NDC-MKG-VALVE-BILATERAL
// (#330, báo cáo #324 D-21, D-30): lịch gom, bảng kê, phản hồi đi qua sổ song phương ở lõi (pf/apiclient). Còn lại
// entity đồng bộ của lịch sử van và payload sự kiện received (hợp đồng lịch sử, không còn bên phát). Loại thông báo
// collection_schedule / collection_statement chuyển sang hệ HTX (pf/cooperative) từ #338.
// ---------------------------------------------------------------------------

// Entity đồng bộ ngoại tuyến của App HTX (quản lý HTX).
const (
	EntityCollectionSchedule  = "htx_collection_schedule"  // chiều xuống: lịch gom của HTX
	EntityCollectionStatement = "htx_collection_statement" // chiều xuống: bảng kê số cuộn + phản hồi hiện hành
	EntityCollectionResponse  = "htx_collection_response"  // chiều lên: xác nhận / tranh chấp (op create)
)

// Kết quả phản hồi của HTX với một bảng kê.
const (
	ResponseConfirmed = "confirmed"
	ResponseDisputed  = "disputed"
)

// Sự kiện nền tảng phát khi nhận bản mới của van (pf/notify báo quản lý HTX).
const (
	EventCollectionScheduleReceived  = "pf.cropcycle.collection_schedule.received"
	EventCollectionStatementReceived = "pf.cropcycle.collection_statement.received"
)

// CollectionScheduleReceivedV1 là payload khi lịch gom của HTX mới có hoặc đổi
// (revision mới trở thành hiện hành). Chỉ khung thời gian và trạng thái.
//
//ag:event pf.cropcycle.collection_schedule.received v1
type CollectionScheduleReceivedV1 struct {
	ScheduleRef    uuid.UUID `json:"schedule_ref"`
	CooperativeRef uuid.UUID `json:"cooperative_ref"`
	CommuneCode    string    `json:"commune_code"`
	WindowFrom     string    `json:"window_from"`
	WindowTo       string    `json:"window_to"`
	Status         string    `json:"status"`
	Revision       int       `json:"revision"`
	First          bool      `json:"first"` // lần đầu nhận lịch này
}

// CollectionStatementReceivedV1 là payload khi bảng kê số cuộn của một thửa mới có
// hoặc có bản sửa — HTX cần xác nhận hoặc tranh chấp theo revision này.
//
//ag:event pf.cropcycle.collection_statement.received v1
type CollectionStatementReceivedV1 struct {
	StatementRef   uuid.UUID `json:"statement_ref"`
	CooperativeRef uuid.UUID `json:"cooperative_ref"`
	PlotRef        uuid.UUID `json:"plot_ref"`
	CollectedOn    string    `json:"collected_on"`
	Rolls          int       `json:"rolls"`
	Revision       int       `json:"revision"`
	First          bool      `json:"first"`
}
