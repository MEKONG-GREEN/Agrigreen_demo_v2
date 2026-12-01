package app

// Phản hồi của HTX về bảng kê số cuộn (RB-6 chiều mua, G3-2). Từ NDC-MKG-VALVE-BILATERAL (#330, báo cáo #324 D-30) MKG
// đọc MỘT đường: bản ghi htx_roll_confirmation trong feed của cặp (GET /v1/feeds/bilateral của cổng tích hợp, job
// fieldops_bilateral — app/bilateral.go) được áp thành htx_confirmation kênh platform và cập nhật đối soát chiều mua,
// CÙNG giao dịch với trang feed đã chép. Luồng cũ GET /v1/partner/htx-collection/responses đã gỡ (nền tảng trả 410).

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/mkg/fieldops/domain"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/mkg/fieldops/store"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
)

// PlatformSyncActor là người ghi của xác nhận kênh platform (job kéo feed của cặp — hệ thống). Người phản hồi thật (quản
// lý HTX) ở sổ song phương của nền tảng; MKG giữ confirmation_ref ở evidence_ref để truy vết, không nhận định danh người
// dùng nền tảng.
var PlatformSyncActor = uuid.MustParse("00000000-0000-7000-8000-00000000f5c1")

// htxConfirmation là các trường của htx_roll_confirmation v1 MKG cần để ghi xác nhận (bản ghi đã kiểm hợp đồng).
type htxConfirmation struct {
	ConfirmationRef   uuid.UUID `json:"confirmation_ref"`
	StatementRef      uuid.UUID `json:"statement_ref"`
	StatementRevision int       `json:"statement_revision"`
	HTXRef            uuid.UUID `json:"htx_ref"`
	PlotRef           uuid.UUID `json:"plot_ref"`
	MKGRolls          int       `json:"mkg_rolls"`
	Outcome           string    `json:"outcome"`
	HTXRolls          *int      `json:"htx_rolls"`
	Reason            *string   `json:"reason"`
	RespondedAt       time.Time `json:"responded_at"`
}

// ConfirmationIdemKey là khóa chống trùng của xác nhận kênh platform lấy từ feed của cặp.
func ConfirmationIdemKey(confirmationRef uuid.UUID) string {
	return "bilateral:" + confirmationRef.String()
}

// applyConfirmation áp một bản ghi htx_roll_confirmation (record là JSON chuẩn đã kiểm hợp đồng) trong giao dịch tx của
// trang feed. Trả true khi ghi được htx_confirmation mới. Bỏ qua (false, nil): đã áp (phát lại / lượt trước), bảng kê
// không do tenant này gửi, đã có bản sửa sau (revision / số cuộn lệch — chờ HTX phản hồi bản hiện hành), sai HTX/thửa
// hoặc sai quy tắc RB-6.
func applyConfirmation(ctx context.Context, tx pgx.Tx, tid uuid.UUID, record []byte) (bool, error) {
	var it htxConfirmation
	if err := json.Unmarshal(record, &it); err != nil || it.ConfirmationRef == uuid.Nil {
		return false, nil
	}
	key := ConfirmationIdemKey(it.ConfirmationRef)
	if c, err := store.ConfirmationByIdem(ctx, tx, key); err != nil || c != nil {
		return false, err
	}
	r, err := store.ReconByStatement(ctx, tx, it.StatementRef)
	if err != nil || r == nil {
		return false, err
	}
	if r.HTXRef != it.HTXRef || r.PlotRef != it.PlotRef || r.StatementRevision != it.StatementRevision || r.MKGRolls != it.MKGRolls {
		return false, nil
	}
	var reason *string
	if it.Reason != nil && strings.TrimSpace(*it.Reason) != "" {
		rs, err := domain.CheckReason("reason", *it.Reason, false)
		if err != nil {
			return false, nil
		}
		reason = &rs
	}
	htxRolls := r.MKGRolls
	if it.HTXRolls != nil {
		htxRolls = *it.HTXRolls
	}
	switch it.Outcome {
	case "confirmed":
		if htxRolls != r.MKGRolls {
			return false, nil
		}
	case "disputed":
		if reason == nil || htxRolls == r.MKGRolls || htxRolls < 0 {
			return false, nil
		}
	default:
		return false, nil
	}
	ref := it.ConfirmationRef
	c := store.Confirmation{
		ID: ids.New(), TenantID: tid, OrderID: r.OrderID, PlotRef: r.PlotRef, HTXRef: r.HTXRef, StatementRef: r.StatementRef,
		StatementRevision: r.StatementRevision, RollCountID: r.MKGRollCountID, MKGRolls: r.MKGRolls, Outcome: it.Outcome,
		HTXRolls: htxRolls, Reason: reason, Channel: ChannelPlatform, EvidenceRef: &ref, EventTime: it.RespondedAt.UTC(),
		ActorRef: PlatformSyncActor, IdemKey: key,
	}
	if err := insert(store.InsertConfirmation(ctx, tx, &c)); err != nil {
		return false, err
	}
	o, rev := c.Outcome, c.StatementRevision
	r.HTXRolls, r.Outcome, r.ConfirmationID, r.ConfirmedRevision = &htxRolls, &o, &c.ID, &rev
	r.Status = domain.ReconStatus(r.MKGRolls, r.HTXRolls)
	return true, store.PutRecon(ctx, tx, tid, *r)
}
