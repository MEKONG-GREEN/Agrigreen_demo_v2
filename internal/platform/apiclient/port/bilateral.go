package port

// Luồng song phương (W5.6 — ADR-0034, kiến trúc v4.1 §38.2): sổ song phương MKG ↔ HTX ở LÕI CHUNG — module pf/apiclient
// (schema pf_apiclient, chính sách hai bên p_pair; NDC-MKG-VALVE-BILATERAL #330 chuyển từ pf_coop của hệ HTX). Cổng tích
// hợp (bên a — đối tác, ở đây MKG) chỉ đi qua cổng hẹp BilateralLedger với tenant của khách hàng API (lấy từ bản ghi khóa,
// không bao giờ từ request); hệ HTX (bên b) đi qua BilateralHTX sau khi tự kiểm vai và Nút. Kiểu chỉ thư viện chuẩn + uuid.
//
//   - Nạp theo lô (W5.4): collection_schedule, roll_count_statement (author_side a) → AppendCounterparty.
//   - Feed của cặp GET /v1/feeds/bilateral?pair=<htx_ref>: kho feed W5.3, phân vùng = PairID; job pf/apiclient chép
//     bản ghi của sổ theo seq của cặp (PairRecords).
//   - Tổng kiểm theo ngày bilateral_day.v1 (W5.7, R-INT-10) trên sổ thật (DayRecords).
//
// Bản ghi song phương chỉ hai bên thấy; ngoại lệ duy nhất (D-01, ADR-0034 §5 bổ sung): roll_count_statement bản hiện
// hành vào ô k-ẩn danh của collection_volume / collection_volume_by_commune, tính ở chính module chủ.

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/problem"
)

// FeedBilateral là tên feed của cặp (contracts/integration bilateral.pair_feed).
const FeedBilateral = "bilateral"

// Phía tác giả của bản ghi song phương.
const (
	SideA = "a" // đối tác (MKG) qua cổng tích hợp
	SideB = "b" // HTX trong tenant chủ (App HTX)
)

// Kênh ghi của bản ghi song phương.
const (
	ChannelAPI  = "api"
	ChannelFile = "file"
	ChannelApp  = "app"
)

// Mã lỗi của luồng song phương (docs/errors.md mục "Cổng tích hợp — luồng song phương").
var (
	// ErrPairMissing: không có cặp song phương đang hiệu lực giữa tenant bên gọi và HTX (chưa lập / đã chấm dứt).
	ErrPairMissing = problem.New(http.StatusForbidden, "integration.pair_missing", "Không có cặp song phương đang hiệu lực giữa bên gọi và HTX này")
	// ErrBilateralWrongSide: hợp đồng song phương do bên kia ghi (vd htx_roll_confirmation chỉ HTX ghi).
	ErrBilateralWrongSide = problem.New(http.StatusForbidden, "integration.bilateral_wrong_side", "Hợp đồng song phương này do bên kia của cặp ghi")
	// ErrBilateralRecordInvalid: bản ghi không đúng hợp đồng song phương (cùng mã với nạp theo lô).
	ErrBilateralRecordInvalid = problem.New(http.StatusUnprocessableEntity, "integration.record_invalid", "Bản ghi không đúng hợp đồng nạp")
	// ErrBilateralKeyConflict: khóa nghiệp vụ đã ghi trong cặp với nội dung khác (cùng mã với nạp theo lô).
	ErrBilateralKeyConflict = problem.New(http.StatusConflict, "integration.business_key_conflict", "Khóa nghiệp vụ đã nhận với nội dung khác")
	// ErrBilateralUnavailable: sổ song phương chưa nối ở tiến trình này.
	ErrBilateralUnavailable = problem.New(http.StatusServiceUnavailable, "integration.bilateral_unavailable", "Sổ song phương chưa sẵn sàng")
)

// pairNamespace là không gian tên UUIDv5 của mã cặp.
var pairNamespace = uuid.MustParse("0199c8a0-5a6e-7c10-9d2e-1b2c3d4e5f60")

// PairID là mã cặp song phương (counterparty_tenant_id, htx_ref) — UUIDv5 tất định, dùng làm partition_key của feed
// cặp và stream của sổ. Hai bên tự tính được, không phải bí mật (quyền đọc do chính sách p_pair + kiểm cặp ở cổng).
func PairID(counterparty, htxRef uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(pairNamespace, append(counterparty[:], htxRef[:]...))
}

// BilateralPair là trạng thái một cặp song phương.
type BilateralPair struct {
	PairID       uuid.UUID
	OwnerTenant  uuid.UUID // tenant chủ của bên HTX
	HTXRef       uuid.UUID // = htx_node_id (Nút HTX trong cây tổ chức của tenant chủ)
	Counterparty uuid.UUID // tenant đối tác (MKG)
	Active       bool
	Since        time.Time  // lần lập gần nhất
	TerminatedAt *time.Time // lần chấm dứt gần nhất (khi !Active)
}

// BilateralSubmission là một bản ghi song phương đã qua hợp đồng (ValidateRecord ở bên gọi) gửi tới sổ.
type BilateralSubmission struct {
	Contract        string
	ContractVersion int
	EntityKey       string
	BusinessKey     string
	HTXRef          uuid.UUID
	Payload         json.RawMessage
	Channel         string // api | file
	ClientID        uuid.UUID
	BatchID         uuid.UUID
	Index           int
	ReceivedAt      time.Time
}

// BilateralRecord là một bản ghi của sổ song phương.
type BilateralRecord struct {
	ID              uuid.UUID
	PairID          uuid.UUID
	HTXRef          uuid.UUID
	Seq             int64 // thứ tự trong cặp (liên tục từ 1, theo thứ tự commit)
	Contract        string
	ContractVersion int
	EntityKey       string
	BusinessKey     string
	AuthorSide      string
	Channel         string
	Payload         json.RawMessage
	PayloadSHA256   string
	RecordedAt      time.Time // thời điểm sổ nhận — ngày nghiệp vụ của tổng kiểm bilateral_day.v1
}

// BilateralLedger là cổng hẹp của sổ song phương cho phía đối tác (bên a). Mọi lời gọi chạy với app.tenant_id =
// counterparty (nhánh counterparty_tenant_id của p_pair) — không bao giờ thấy cặp của tenant khác.
type BilateralLedger interface {
	// AppendCounterparty ghi bản ghi author_side a vào cặp (counterparty, s.HTXRef) đang hiệu lực. Idempotent theo
	// (cặp, hợp đồng, phiên bản, khóa nghiệp vụ): cùng nội dung → nil; khác nội dung → problem 409
	// integration.business_key_conflict; không có cặp hiệu lực → ErrPairMissing.
	AppendCounterparty(ctx context.Context, counterparty uuid.UUID, s BilateralSubmission) error
	// CounterpartyPair trả cặp (kể cả đã chấm dứt); không có → ErrPairMissing.
	CounterpartyPair(ctx context.Context, counterparty, htxRef uuid.UUID) (BilateralPair, error)
	// CounterpartyPairs liệt kê mọi cặp (kể cả đã chấm dứt) của counterparty.
	CounterpartyPairs(ctx context.Context, counterparty uuid.UUID) ([]BilateralPair, error)
	// PairRecords trả tối đa limit bản ghi của cặp có seq > afterSeq, theo seq.
	PairRecords(ctx context.Context, counterparty, pairID uuid.UUID, afterSeq int64, limit int) ([]BilateralRecord, error)
	// DayRecords trả bản ghi của hợp đồng contract (mọi cặp của counterparty, hoặc chỉ pairID khác Nil) có recorded_at
	// trong [from, to).
	DayRecords(ctx context.Context, counterparty uuid.UUID, contract string, pairID uuid.UUID, from, to time.Time) ([]BilateralRecord, error)
}

// Mã lỗi phía HTX của sổ song phương (giữ nguyên mã từ khi sổ ở pf/cooperative — hợp đồng HTTP /v1/bilateral/* không
// đổi; docs/errors.md mục pf/cooperative — luồng song phương).
var (
	// ErrBilateralPairState: cặp đã ở trạng thái được yêu cầu (lập khi đang hiệu lực) hoặc vừa bị thao tác đồng thời.
	ErrBilateralPairState = problem.New(http.StatusConflict, "cooperative.bilateral_pair_state", "Cặp song phương đã ở trạng thái này")
	// ErrBilateralStatementUnknown: xác nhận trỏ tới revision bảng kê không có trong cặp của HTX.
	ErrBilateralStatementUnknown = problem.New(http.StatusUnprocessableEntity, "cooperative.bilateral_statement_unknown",
		"Không có bảng kê số cuộn (statement_ref, statement_revision) này trong cặp của HTX")
	// ErrBilateralRollsMismatch: mkg_rolls của xác nhận khác số cuộn của revision bảng kê.
	ErrBilateralRollsMismatch = problem.New(http.StatusUnprocessableEntity, "cooperative.bilateral_rolls_mismatch",
		"mkg_rolls phải bằng số cuộn của revision bảng kê được phản hồi")
)

// HTXParty là bên b (HTX) của luồng song phương mà HỆ HTX đã xác thực trước khi gọi lõi (NDC-MKG-VALVE-BILATERAL #330):
// người dùng vai coop_manager có đơn vị công tác là Nút HTX có hồ sơ, hợp đồng song phương phục vụ được ở môi trường này.
type HTXParty struct {
	Tenant uuid.UUID // tenant chủ của HTX (tenant của Principal)
	Node   uuid.UUID // Nút HTX = htx_ref của hợp đồng
	Actor  uuid.UUID // người dùng ghi (actor_ref)
}

// BilateralHTX là cổng của sổ song phương ở lõi cho phía HTX (bên b) — hệ HTX cài route /v1/bilateral/* và gọi cổng
// này sau khi kiểm vai, Nút và trạng thái hợp đồng. Mọi giao dịch ở tenant chủ với app.node_id = Nút HTX (nhánh HTX của
// chính sách hai bên: cán bộ cấp trên cùng tenant không thấy). Chỉ ghi thêm (RB-1).
type BilateralHTX interface {
	// HTXPairs liệt kê cặp (kể cả đã chấm dứt) của Nút HTX.
	HTXPairs(ctx context.Context, h HTXParty) ([]BilateralPair, error)
	// EstablishPair lập cặp với tenant đối tác (chỉ bên HTX lập). Đang hiệu lực → ErrBilateralPairState.
	EstablishPair(ctx context.Context, h HTXParty, counterparty uuid.UUID) (BilateralPair, error)
	// TerminatePair chấm dứt cặp của Nút HTX (lý do 10–500 ký tự). Không có / đã chấm dứt → ErrPairMissing.
	TerminatePair(ctx context.Context, h HTXParty, pairID uuid.UUID, reason string) (BilateralPair, error)
	// HTXRecords trả tối đa limit bản ghi của cặp (thuộc Nút HTX) có seq > after, theo seq.
	HTXRecords(ctx context.Context, h HTXParty, pairID uuid.UUID, after int64, limit int) ([]BilateralRecord, error)
	// Confirm ghi xác nhận / phản đối số cuộn (htx_roll_confirmation v1, kênh app). Idempotent theo confirmation_ref:
	// cùng nội dung → (bản ghi cũ, false); khác → ErrBilateralKeyConflict.
	Confirm(ctx context.Context, h HTXParty, raw []byte) (BilateralRecord, bool, error)
}
