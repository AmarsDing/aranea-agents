package team

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"aranea-agents/internal/sandbox"
	"aranea-agents/internal/workspace"
)

func projectRootFromContext(ctx context.Context) string {
	root, _ := workspace.ProjectRootFromContext(ctx)
	return root
}

func (c *TeamGraphRunCoordinator) resumeContext(ctx context.Context, s *teamGraphRunSession) (context.Context, error) {
	if s == nil {
		return ctx, fmt.Errorf("team graph session is nil")
	}
	if err := validateSharedWorkspaceMetadata(s.definitionJSON, s.workspaceID, s.projectRoot); err != nil {
		return ctx, err
	}
	if strings.TrimSpace(s.workspaceID) != "" {
		ctx = workspace.WithContext(ctx, s.workspaceID)
	}
	if strings.TrimSpace(s.projectRoot) != "" {
		if strings.TrimSpace(s.teamKey) == "" {
			return ctx, fmt.Errorf("shared project workspace team key is missing")
		}
		base, err := workspace.ResolveBase(ctx, c.workspaceRoots)
		if err != nil {
			return ctx, err
		}
		root, err := workspace.ValidateProjectRootIdentity(base, s.workspaceID, s.teamKey, s.sessionID, s.projectRoot)
		if err != nil {
			return ctx, fmt.Errorf("invalid shared project workspace on resume: %w", err)
		}
		ctx = workspace.WithProjectRoot(ctx, root)
		ctx = WithCCGSGameWebProfile(ctx, root)
	}
	return ctx, nil
}

func WithCCGSGameWebProfile(ctx context.Context, projectRoot string) context.Context {
	teamDir := filepath.Dir(filepath.Clean(projectRoot))
	if filepath.Base(filepath.Dir(teamDir)) != "projects" || !strings.HasPrefix(filepath.Base(teamDir), "ccgs-") {
		return ctx
	}
	return sandbox.WithGameWebProfile(ctx)
}

func validateSharedWorkspaceMetadata(definitionJSON, workspaceID, projectRoot string) error {
	raw := strings.TrimSpace(definitionJSON)
	workspaceID = strings.TrimSpace(workspaceID)
	projectRoot = strings.TrimSpace(projectRoot)
	if raw == "" {
		if workspaceID != "" || projectRoot != "" {
			return fmt.Errorf("team definition is missing for shared workspace metadata")
		}
		return nil
	}
	var def Definition
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		return fmt.Errorf("invalid team definition for workspace restore: %w", err)
	}
	if def.SharedProjectWorkspace {
		if workspaceID == "" || projectRoot == "" {
			return fmt.Errorf("shared team workspace metadata is incomplete")
		}
		return nil
	}
	if workspaceID != "" || projectRoot != "" {
		return fmt.Errorf("workspace metadata is present for a non-shared team")
	}
	return nil
}
