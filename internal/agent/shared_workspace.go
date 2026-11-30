package agent

import (
	"context"
	"fmt"

	"aranea-agents/internal/workspace"
)

// PrepareSharedProjectWorkspace derives and installs the trusted Team root.
func PrepareSharedProjectWorkspace(ctx context.Context, deps TRPCBuilderDeps, teamKey, sessionID string) (context.Context, string, error) {
	root, err := workspace.DeriveProjectRoot(toolWorkspaceBase(ctx, deps), workspace.IDFromContext(ctx), teamKey, sessionID)
	if err != nil {
		return ctx, "", err
	}
	if root == "" {
		return ctx, "", fmt.Errorf("shared project workspace root is empty")
	}
	return workspace.WithProjectRoot(ctx, root), root, nil
}
