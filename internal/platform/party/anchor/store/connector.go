package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ConnectorCall là một dòng vết kiểm toán lời gọi của tài khoản dịch vụ App KN (pf 20261129174900, #316).
type ConnectorCall struct {
	ID        uuid.UUID
	TenantID  uuid.UUID
	Operation string // create | lookup
	Outcome   string // created | replayed | found | not_found | mã problem
	MST       *string
	AnchorID  *uuid.UUID
	ActorRef  uuid.UUID
	IdemKey   *string
	CalledAt  time.Time
}

// InsertConnectorCall ghi một dòng vết kiểm toán.
func InsertConnectorCall(ctx context.Context, tx pgx.Tx, c ConnectorCall) error {
	_, err := tx.Exec(ctx, `INSERT INTO pf_party.htx_anchor_connector_call (tenant_id, id, operation, outcome, mst, anchor_id, actor_ref,
	    idem_key, called_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		c.TenantID, c.ID, c.Operation, c.Outcome, c.MST, c.AnchorID, c.ActorRef, c.IdemKey, c.CalledAt.UTC())
	return err
}

// Claimed trả mọi neo đã nhận quyền của tenant giao dịch, sắp theo anchor_id (nguồn feed htx_anchor_claims).
func Claimed(ctx context.Context, tx pgx.Tx) ([]Anchor, error) {
	rows, err := tx.Query(ctx, "SELECT "+anchorCols+" FROM pf_party.htx_anchor WHERE status = 'claimed' ORDER BY anchor_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Anchor
	for rows.Next() {
		a, err := scanAnchor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
