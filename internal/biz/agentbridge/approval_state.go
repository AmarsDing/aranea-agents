package agentbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"aranea-agents/internal/biz/decision"
)

type ApprovalStatus string

const (
	ApprovalStatusPending   ApprovalStatus = "pending"
	ApprovalStatusApproved  ApprovalStatus = "approved"
	ApprovalStatusDenied    ApprovalStatus = "denied"
	ApprovalStatusCancelled ApprovalStatus = "cancelled"
	ApprovalStatusExpired   ApprovalStatus = "expired"
)

var (
	ErrApprovalNotFound = errors.New("agentbridge approval not found")
	ErrApprovalConflict = errors.New("agentbridge approval already resolved or expired")
)

func (s ApprovalStatus) IsTerminal() bool {
	return s == ApprovalStatusApproved || s == ApprovalStatusDenied || s == ApprovalStatusCancelled || s == ApprovalStatusExpired
}

func (s ApprovalStatus) CanTransitionTo(next ApprovalStatus) bool {
	return s == ApprovalStatusPending && next.IsTerminal()
}

type Approval struct {
	ID               string
	WorkspaceID      string
	TaskID           string
	SessionID        string
	StepID           string
	AgentKey         string
	Title            string
	OptionsJSON      []byte
	Status           ApprovalStatus
	DecisionKey      string
	DecisionRecordID *int64
	RequestedBy      string
	DecidedBy        string
	RequestedAt      time.Time
	DecidedAt        *time.Time
	ExpiresAt        time.Time
	CancelReason     string
}

type ApprovalDecision struct {
	Status       ApprovalStatus
	ActorKey     string
	DecidedBy    string
	DecidedAt    time.Time
	CancelReason string
	GrantScope   string
}

type ApprovalThreadReader interface {
	ListForThread(ctx context.Context, sessionID, workspaceID string, limit int) ([]Approval, error)
}

type ApprovalRepo interface {
	Now(ctx context.Context) (time.Time, error)
	Create(ctx context.Context, approval Approval) (Approval, error)
	Get(ctx context.Context, id string) (Approval, error)
	GetByStepID(ctx context.Context, stepID string) (Approval, error)
	GetLatestByTask(ctx context.Context, taskID string) (Approval, error)
	ListPendingByTask(ctx context.Context, taskID string) ([]Approval, error)
	ListPending(ctx context.Context, workspaceID string, now time.Time, limit int) ([]Approval, error)
	CountPending(ctx context.Context, workspaceID string, now time.Time) (int64, error)
	ListAllPending(ctx context.Context, after time.Time, afterID string, limit int) ([]Approval, error)
	ListTerminalWithBlockedSteps(ctx context.Context, limit int) ([]Approval, error)
	Decide(ctx context.Context, id string, decision ApprovalDecision) (Approval, bool, error)
	Expire(ctx context.Context, id string, now time.Time) (Approval, bool, error)
	ExpirePending(ctx context.Context, now time.Time, limit int) ([]Approval, error)
}

func (a Approval) Validate() error {
	for name, value := range map[string]string{
		"id": a.ID, "task_id": a.TaskID, "session_id": a.SessionID,
		"step_id": a.StepID, "agent_key": a.AgentKey, "decision_key": a.DecisionKey,
		"requested_by": a.RequestedBy,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("agentbridge approval: %s is required", name)
		}
	}
	if a.WorkspaceID == "" {
		return errors.New("agentbridge approval: workspace_id is required")
	}
	if a.Status != ApprovalStatusPending {
		return fmt.Errorf("agentbridge approval: new approval status must be pending, got %q", a.Status)
	}
	if a.RequestedAt.IsZero() || a.ExpiresAt.IsZero() || !a.ExpiresAt.After(a.RequestedAt) {
		return errors.New("agentbridge approval: invalid requested_at/expires_at window")
	}
	var options []PermissionOption
	if err := json.Unmarshal(a.OptionsJSON, &options); err != nil || len(options) == 0 {
		return errors.New("agentbridge approval: options_json must be a non-empty array")
	}
	return nil
}

func (a Approval) DecisionRecord(d ApprovalDecision) (decision.Record, error) {
	if !a.Status.CanTransitionTo(d.Status) && a.Status != d.Status {
		return decision.Record{}, ErrApprovalConflict
	}
	if strings.TrimSpace(d.ActorKey) == "" || d.DecidedAt.IsZero() {
		return decision.Record{}, errors.New("agentbridge approval: actor_key and decided_at are required")
	}
	if d.Status == ApprovalStatusCancelled && strings.TrimSpace(d.CancelReason) == "" {
		return decision.Record{}, errors.New("agentbridge approval: cancel_reason is required")
	}
	outcome := map[ApprovalStatus]string{
		ApprovalStatusApproved:  "approved",
		ApprovalStatusDenied:    "rejected",
		ApprovalStatusCancelled: "cancelled",
		ApprovalStatusExpired:   "timeout",
	}[d.Status]
	if outcome == "" {
		return decision.Record{}, fmt.Errorf("agentbridge approval: invalid terminal status %q", d.Status)
	}
	actorType := decision.ActorHuman
	if d.Status == ApprovalStatusCancelled || d.Status == ApprovalStatusExpired {
		actorType = decision.ActorSystem
	}
	scenario := "工具确认: external_coding_permission"
	metadata := map[string]any{
		"decision_reason": "external_coding_permission",
		"approval_id":     a.ID,
	}
	if d.GrantScope != "" && d.Status == ApprovalStatusApproved {
		metadata["grant_scope"] = d.GrantScope
	}
	if d.CancelReason != "" {
		metadata["cancel_reason"] = d.CancelReason
	}
	entities := []decision.EntityRef{{Type: "tool", Key: ToolExternalCoding}}
	if a.AgentKey != "" {
		entities = append(entities, decision.EntityRef{Type: "agent", Key: a.AgentKey})
	}
	createdAt := d.DecidedAt.UTC().Format(time.RFC3339Nano)
	rec := decision.Record{
		DecisionKey:     a.DecisionKey,
		Category:        decision.CategoryHITLApproval,
		Scenario:        scenario,
		Outcome:         outcome,
		ActorType:       actorType,
		ActorKey:        d.ActorKey,
		RelatedEntities: entities,
		SourceRef:       decision.SourceRef{TaskID: a.TaskID, SessionID: a.SessionID, StepID: a.StepID},
		Metadata:        metadata,
		WorkspaceID:     a.WorkspaceID,
		CreatedAt:       createdAt,
		UpdatedAt:       createdAt,
	}
	rec.Normalize()
	if err := rec.Validate(); err != nil {
		return decision.Record{}, err
	}
	return rec, nil
}
