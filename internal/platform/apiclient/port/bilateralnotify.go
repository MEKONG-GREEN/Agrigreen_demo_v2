package port

import "github.com/google/uuid"

// Thông báo bản ghi song phương mới cho tenant chủ (NDC-MKG-VALVE-BILATERAL-NOTIFY #338): job JobBilateralNotify chạy dưới
// CHÍNH tenant chủ của cặp (app.node_id = Nút HTX), đọc bản ghi bên a mới sau con trỏ và phát một sự kiện vào outbox của
// tenant chủ cho mỗi lịch gom / bảng kê — không đường ghi chéo tenant. Hệ HTX (pf/cooperative) dựng thông báo cho quản lý
// HTX. Payload không có dữ liệu cá nhân: mã tham chiếu, mã xã, khung ngày, trạng thái, số cuộn, ngày gom, revision.

// JobBilateralNotify là tên job phát sự kiện bản ghi song phương mới trong cmd/worker (-jobs).
const JobBilateralNotify = "apiclient_bilateral_notify"

// Sự kiện bản ghi song phương mới (tenant của phong bì = tenant chủ của cặp).
const (
	EventCollectionScheduleReceived = "pf.apiclient.collection_schedule.received"
	EventRollCountStatementReceived = "pf.apiclient.roll_count_statement.received"
)

// CollectionScheduleReceivedV1 là payload khi sổ nhận một revision lịch gom của MKG cho Nút HTX.
//
//ag:event pf.apiclient.collection_schedule.received v1
type CollectionScheduleReceivedV1 struct {
	RecordID    uuid.UUID `json:"record_id"`
	PairID      uuid.UUID `json:"pair_id"`
	HTXRef      uuid.UUID `json:"htx_ref"`
	ScheduleRef uuid.UUID `json:"schedule_ref"`
	CommuneCode string    `json:"commune_code"`
	WindowFrom  string    `json:"window_from"`
	WindowTo    string    `json:"window_to"`
	Status      string    `json:"status"`
	Revision    int       `json:"revision"`
}

// RollCountStatementReceivedV1 là payload khi sổ nhận một revision bảng kê số cuộn của MKG cho Nút HTX.
//
//ag:event pf.apiclient.roll_count_statement.received v1
type RollCountStatementReceivedV1 struct {
	RecordID     uuid.UUID `json:"record_id"`
	PairID       uuid.UUID `json:"pair_id"`
	HTXRef       uuid.UUID `json:"htx_ref"`
	StatementRef uuid.UUID `json:"statement_ref"`
	CollectedOn  string    `json:"collected_on"`
	Rolls        int       `json:"rolls"`
	Revision     int       `json:"revision"`
}
