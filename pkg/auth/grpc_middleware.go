package auth

import (
	"context"
	"strings"

	"aranea-agents/pkg/loggateway"

	"github.com/go-kratos/kratos/v2/middleware"
	"google.golang.org/grpc/metadata"
)

// GRPCMiddleware is a Kratos middleware for gRPC server authentication.
//
// EP-SEC-04: gRPC was previously unauthenticated.  This middleware:
//  1. In dev/bypass mode → injects DevBypassPrincipal (same as HTTP bypass).
//  2. Bearer token present in gRPC metadata (key "authorization") → validates JWT.
//  3. No token → allowed only in dev/test/CI (network-internal posture);
//     any other deployment (DEPLOY_ENV set to a non-dev value) rejects with
//     ErrUnauthorized, closing the S-2 hole where default_user context made
//     the HTTP-side assertSessionAccess gates inert on the gRPC surface.
func GRPCMiddleware(lg loggateway.Logger) middleware.Middleware {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	_ = currentAuthSecret()
	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			// Bypass mode: inject dev principal and continue.
			if HTTPAuthBypassEnabled() {
				lg.Warn("auth bypass active: injecting dev principal (gRPC)",
					loggateway.StepID("auth.bypass"))
				return handler(NewContext(ctx, DevBypassPrincipal()), req)
			}

			token := grpcBearerToken(ctx)
			if token == "" {
				if !isDevOrTestEnv() {
					lg.Warn("gRPC request without credentials rejected",
						loggateway.StepID("grpc.unauthenticated_rejected"))
					emitGRPCUnauthenticated(ctx)
					return nil, ErrUnauthorized
				}
				lg.Info("gRPC request without credentials (internal-only)",
					loggateway.StepID("grpc.unauthenticated"))
				emitGRPCUnauthenticated(ctx)
				return handler(ctx, req)
			}

			auth, err := ParseToken(token, currentAuthSecret())
			if err != nil {
				// K2: 登录失败 Warn 需节流防爆破刷屏（与 HTTP 共享 10s 窗口）。
				if ok, suppressed := tokenInvalidThrottle.allow(); ok {
					fields := []loggateway.Field{
						loggateway.StepID("grpc.token_invalid"),
						loggateway.Err(err),
					}
					if suppressed > 0 {
						fields = append(fields, loggateway.Int("suppressed", suppressed))
					}
					lg.Warn("gRPC auth rejected: token parse failed", fields...)
				}
				return nil, ErrUnauthorized
			}
			// P1-3 会话吊销：claims.tv 与服务端 token_version 逐请求比对。
			if err := enforceTokenVersion(ctx, auth, lg, "grpc.session_revoked"); err != nil {
				return nil, err
			}
			return handler(NewContext(ctx, auth), req)
		}
	}
}

// grpcBearerToken extracts the Bearer token from the "authorization" gRPC metadata key.
func grpcBearerToken(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	vals := md.Get("authorization")
	if len(vals) == 0 {
		return ""
	}
	v := strings.TrimSpace(vals[0])
	after, found := strings.CutPrefix(v, "Bearer ")
	if !found {
		after, found = strings.CutPrefix(v, "bearer ")
	}
	if !found {
		return ""
	}
	return strings.TrimSpace(after)
}
