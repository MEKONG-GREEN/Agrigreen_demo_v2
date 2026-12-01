// Package store: SQL phía hệ HTX của luồng song phương (W5.6 — ADR-0034). Sổ song phương ở lõi chung pf/apiclient từ
// NDC-MKG-VALVE-BILATERAL (#330); hệ HTX chỉ còn kiểm Nút HTX có hồ sơ trước khi gọi cổng lõi.
package store

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// CooperativeExists: Nút htx là HTX có hồ sơ ở pf_coop.cooperative của tenant hiện hành.
func CooperativeExists(ctx context.Context, tx pgx.Tx, htx uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pf_coop.cooperative WHERE org_ref = $1::uuid)`, htx).Scan(&ok)
	return ok, err
}
