package main

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/apiclient"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/clock"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/schedule"
)

// apiclientKeyJobs dựng pf/apiclient cho job apiclientport.JobKeyExpiry: pool r_apiclient nối
// thẳng cụm pf, tenant đơn vị vận hành từ AG_PUBLIC_OPERATOR_TENANT. Không cần pepper (job chỉ ghi
// sự kiện expired, không phát hành khóa).
func apiclientKeyJobs(ctx context.Context, direct string, closeFn *func()) (*apiclient.Module, error) {
	op, err := apiclient.OperatorTenantFromEnv()
	if err != nil {
		return nil, err
	}
	pool, err := openPF(ctx, direct, closeFn)
	if err != nil {
		return nil, err
	}
	return apiclient.New(pool, clock.System{}, apiclient.Deps{OperatorTenant: op, Log: slog.Default()}), nil
}

// apiclientBilateralNotifyJobs dựng job apiclientport.JobBilateralNotify (#338): pool r_apiclient nối thẳng cụm pf (đọc
// sổ song phương và ghi outbox dưới chính tenant chủ của cặp), ops là pool ag_ops_jobs tìm (tenant chủ, Nút HTX).
func apiclientBilateralNotifyJobs(ctx context.Context, direct string, closeFn *func(), ops *pgxpool.Pool, log *slog.Logger) ([]schedule.Job, error) {
	pool, err := openPF(ctx, direct, closeFn)
	if err != nil {
		return nil, err
	}
	mod := apiclient.New(pool, clock.System{}, apiclient.Deps{Log: log})
	return mod.BilateralNotifyJobs(apiclient.BilateralNotifyParties(ops), log), nil
}
