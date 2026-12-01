package store

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ReconByStatement đọc đối soát theo statement_ref (khóa dòng); nil nếu không có.
func ReconByStatement(ctx context.Context, tx pgx.Tx, statementRef uuid.UUID) (*Recon, error) {
	r, err := scanRecon(tx.QueryRow(ctx, "SELECT "+reconCols+` FROM mkg_fieldops.buyside_reconciliation_current
	    WHERE statement_ref = $1 FOR UPDATE`, statementRef))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}
