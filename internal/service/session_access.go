package service

import (
	"context"
	"strconv"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/ctxuser"
)

// isSessionAdmin returns true when the caller holds platform/workspace admin
// privileges (superadmin wildcard or legacy admin access).
func isSessionAdmin(ctx context.Context) bool {
	if a, ok := auth.FromContext(ctx); ok && a != nil {
		if a.HasPermission("*") || strings.EqualFold(strings.TrimSpace(a.Access), "admin") {
			return true
		}
	}
	return false
}

// sessionCallerUserID resolves the authenticated user ID string from context,
// preferring ctxuser (set by auth middleware) and falling back to auth.Auth.
func sessionCallerUserID(ctx context.Context) string {
	uid := strings.TrimSpace(ctxuser.FromContext(ctx))
	if uid != "" && uid != ctxuser.DefaultUserID {
		return uid
	}
	if a, ok := auth.FromContext(ctx); ok && a != nil && a.UserID > 0 {
		return strconv.FormatInt(a.UserID, 10)
	}
	return ctxuser.DefaultUserID
}

// checkSessionOwnership verifies both workspace isolation and per-user ownership
// for a loaded session.
//   - System callers (workspace.IsSystem) bypass checks (cron/background workers).
//   - Cross-workspace access returns NotFound (no tenant existence leak).
//   - Same-workspace non-admin callers cannot access another user's session (Forbidden).
func checkSessionOwnership(ctx context.Context, sess biz.Session) error {
	if workspace.IsSystem(ctx) {
		return nil
	}
	if err := workspace.AssertWorkspace(workspace.IDFromContext(ctx), sess.WorkspaceID); err != nil {
		return apierror.NotFound(apierror.DomainSession, "session not found")
	}
	if isSessionAdmin(ctx) {
		return nil
	}
	authUserID := sessionCallerUserID(ctx)
	if authUserID == ctxuser.DefaultUserID {
		return nil
	}
	if sess.UserID != "" && authUserID != sess.UserID {
		return apierror.Forbidden(apierror.DomainSession, "session does not belong to the authenticated user")
	}
	return nil
}

// enforceBatchScope locks batch session queries/mutations to the caller's
// workspace (and own user_id for non-admin callers).
func enforceBatchScope(ctx context.Context, scope biz.SessionBatchScope) biz.SessionBatchScope {
	if workspace.IsSystem(ctx) {
		return scope
	}
	scope.WorkspaceID = workspace.IDFromContext(ctx)
	if !isSessionAdmin(ctx) {
		if authUserID := sessionCallerUserID(ctx); authUserID != ctxuser.DefaultUserID {
			scope.UserID = authUserID
		}
	}
	return scope
}
