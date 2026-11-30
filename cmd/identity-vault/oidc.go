package main

import (
	"context"
	"os"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/authz"
)

// verifierFromEnv dựng bộ xác minh token: discovery của AG_OIDC_ISSUER, hoặc
// khóa từ AG_OIDC_JWKS_URL khi issuer công khai khác địa chỉ nội bộ (xem
// cmd/api-platform/oidc.go). Issuer và audience luôn được so (R-54).
func verifierFromEnv(ctx context.Context, issuer, audience string) (*authz.Verifier, error) {
	if jwks := os.Getenv("AG_OIDC_JWKS_URL"); jwks != "" {
		return authz.NewVerifierWithKeys(issuer, audience, oidc.NewRemoteKeySet(context.WithoutCancel(ctx), jwks)), nil
	}
	return authz.NewVerifier(ctx, issuer, audience)
}

// htxVerifierFromEnv dựng bộ xác minh token realm htx của hệ HTX (#323; xem cmd/api-platform/oidc.go):
// AG_OIDC_HTX_ISSUER, tùy chọn AG_OIDC_HTX_JWKS_URL, cùng audience với realm chính, vai lọc còn authz.HTXRealmRoles.
// api-platform chuyển tiếp token người dùng HTX sang kho (R-54). Không đặt → nil.
func htxVerifierFromEnv(ctx context.Context, audience string) (*authz.Verifier, error) {
	issuer := os.Getenv("AG_OIDC_HTX_ISSUER")
	if issuer == "" {
		return nil, nil
	}
	var v *authz.Verifier
	if jwks := os.Getenv("AG_OIDC_HTX_JWKS_URL"); jwks != "" {
		v = authz.NewVerifierWithKeys(issuer, audience, oidc.NewRemoteKeySet(context.WithoutCancel(ctx), jwks))
	} else {
		var err error
		if v, err = authz.NewVerifier(ctx, issuer, audience); err != nil {
			return nil, err
		}
	}
	return v.WithRoleAllowlist(authz.HTXRealmRoles), nil
}
