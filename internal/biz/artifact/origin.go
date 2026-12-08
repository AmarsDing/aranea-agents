package artifact

import "context"

// Artifact origins (C5): who put the file into the session. The conversation
// center splits "你给的" (user_upload) from "AI 产出" (tool_output) on this
// field instead of guessing from time windows and per-device local records.
const (
	OriginUserUpload = "user_upload"
	OriginToolOutput = "tool_output"
)

type originCtxKey struct{}

// WithOrigin tags artifacts saved under ctx with the given origin.
func WithOrigin(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, originCtxKey{}, origin)
}

// OriginFromContext returns the origin set by WithOrigin. Saves without an
// explicit origin come from agent tools / media / delivery paths, so the
// default is OriginToolOutput.
func OriginFromContext(ctx context.Context) string {
	if ctx != nil {
		if v, ok := ctx.Value(originCtxKey{}).(string); ok && v != "" {
			return v
		}
	}
	return OriginToolOutput
}
