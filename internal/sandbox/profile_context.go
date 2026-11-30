package sandbox

import "context"

type gameWebProfileContextKey struct{}
type requiredSandboxContextKey struct{}

// WithGameWebProfile marks a trusted execution context as game-web QA.
func WithGameWebProfile(ctx context.Context) context.Context {
	return context.WithValue(ctx, gameWebProfileContextKey{}, GameWebProfileName)
}

// WithRequiredSandbox marks a trusted agent build as requiring the pooled
// sandbox without Docker/local fallback.
func WithRequiredSandbox(ctx context.Context) context.Context {
	return context.WithValue(ctx, requiredSandboxContextKey{}, true)
}

// SandboxRequiredFromContext reports whether fallback is forbidden.
func SandboxRequiredFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	required, _ := ctx.Value(requiredSandboxContextKey{}).(bool)
	return required
}

// ProfileFromContext returns the trusted profile override, if present.
func ProfileFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	profile, ok := ctx.Value(gameWebProfileContextKey{}).(string)
	return profile, ok && profile == GameWebProfileName
}
