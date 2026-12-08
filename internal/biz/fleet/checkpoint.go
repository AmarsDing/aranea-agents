package fleet

import (
	"context"
	"fmt"
	"strings"

	"aranea-agents/pkg/apierror"
)

const kindCheckpoint = "checkpoint"

// Valid WorktreeCheckpoint statuses (aligned with Orca worktree checkpoints).
const (
	CheckpointTodo       = "todo"
	CheckpointInProgress = "in-progress"
	CheckpointInReview   = "in-review"
	CheckpointBlocked    = "blocked"
	CheckpointCompleted  = "completed"
)

// WorktreeCheckpoint stores a lightweight free-text progress snapshot for a
// worktree so humans and the CEO Overview attention queue can inspect parallel
// branch progress without opening each terminal.
type WorktreeCheckpoint struct {
	WorkspaceID       string `json:"workspace_id"`                  // Fleet Git worktree ID (e.g. "ws-main")
	TenantWorkspaceID string `json:"tenant_workspace_id,omitempty"` // Aranea tenant workspace ID
	Status            string `json:"status"`
	Comment           string `json:"comment"`
	TerminalID        string `json:"terminal_id,omitempty"`
	Agent             string `json:"agent,omitempty"`
	UpdatedAt         string `json:"updated_at"`
}

// SetCheckpoint updates the progress checkpoint for a worktree (preserving existing TenantWorkspaceID).
func (u *Usecase) SetCheckpoint(ctx context.Context, workspaceID, status, comment, terminalID, agent string) (WorktreeCheckpoint, error) {
	return u.SetCheckpointForTenant(ctx, "", workspaceID, status, comment, terminalID, agent)
}

// SetCheckpointForTenant atomically verifies tenant ownership and updates a worktree checkpoint (P3-5).
func (u *Usecase) SetCheckpointForTenant(ctx context.Context, tenantWorkspaceID, workspaceID, status, comment, terminalID, agent string) (WorktreeCheckpoint, error) {
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		return WorktreeCheckpoint{}, apierror.BadRequest(domain, "workspace_id is required")
	}
	normStatus := normalizeCheckpointStatus(status)
	if status != "" && normStatus == "" {
		return WorktreeCheckpoint{}, apierror.BadRequest(domain, "unsupported checkpoint status: "+status)
	}
	u.workspaceMu.Lock()
	defer u.workspaceMu.Unlock()

	existing, found, err := getDoc[WorktreeCheckpoint](ctx, u.store, kindCheckpoint, wsID)
	if err != nil {
		return WorktreeCheckpoint{}, err
	}
	tenantWS := strings.TrimSpace(tenantWorkspaceID)
	if tenantWS != "" && found {
		owner := strings.TrimSpace(existing.TenantWorkspaceID)
		if owner == "" {
			owner = "default"
		}
		if owner != tenantWS {
			return WorktreeCheckpoint{}, apierror.Forbidden(domain, "cross-workspace checkpoint mutation denied")
		}
	}
	if tenantWS == "" {
		tenantWS = strings.TrimSpace(existing.TenantWorkspaceID)
	}
	if normStatus == "" {
		normStatus = existing.Status
		if normStatus == "" {
			normStatus = CheckpointInProgress
		}
	}
	trimmedComment := truncate(strings.TrimSpace(comment), 2000)
	if trimmedComment == "" {
		trimmedComment = existing.Comment
	}
	cp := WorktreeCheckpoint{
		WorkspaceID:       wsID,
		TenantWorkspaceID: tenantWS,
		Status:            normStatus,
		Comment:           trimmedComment,
		TerminalID:        terminalID,
		Agent:             agent,
		UpdatedAt:         nowString(),
	}
	if err := putDoc(ctx, u.store, kindCheckpoint, wsID, cp); err != nil {
		return WorktreeCheckpoint{}, err
	}
	if cp.Status == CheckpointCompleted && existing.Status != CheckpointCompleted {
		u.fireCheckpointCompleted(cp)
	}
	return cp, nil
}

// GetCheckpoint reads the latest checkpoint for a worktree.
func (u *Usecase) GetCheckpoint(ctx context.Context, workspaceID string) (WorktreeCheckpoint, bool, error) {
	return getDoc[WorktreeCheckpoint](ctx, u.store, kindCheckpoint, strings.TrimSpace(workspaceID))
}

// ListCheckpoints returns all stored worktree checkpoints.
func (u *Usecase) ListCheckpoints(ctx context.Context) ([]WorktreeCheckpoint, error) {
	return listDocs[WorktreeCheckpoint](ctx, u.store, kindCheckpoint)
}

func normalizeCheckpointStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "todo":
		return CheckpointTodo
	case "in-progress", "in_progress", "working":
		return CheckpointInProgress
	case "in-review", "in_review", "review":
		return CheckpointInReview
	case "blocked", "waiting":
		return CheckpointBlocked
	case "completed", "done":
		return CheckpointCompleted
	default:
		return ""
	}
}

func formatCheckpointSummary(cp WorktreeCheckpoint) string {
	return fmt.Sprintf("[%s] %s", cp.Status, cp.Comment)
}
