package sourceauto

import (
	"fmt"
	"time"
)

// Hard anti-loop guardrails (non-configurable safety ceilings modeled on Antumi).
const (
	DefaultDailyClaimsPerSource = 10
	MaxQuestionsPerCycle        = 3
	ReplyWindow                 = 72 * time.Hour
	MaxCheckFixRetries          = 2
	MaxReworkCycles             = 3
	MaxPRHandbacks              = 3
	MaxObservationWindow        = 30 * 24 * time.Hour
	ReconcileInterval           = 5 * time.Minute
)

// RunState is the explicit finite state machine for an automated issue duty run (AS-FSM-01).
type RunState string

const (
	StateDiscovered      RunState = "discovered"
	StateQueued          RunState = "queued"
	StateAnalyzing       RunState = "analyzing"
	StateAwaitingConfirm RunState = "awaiting_confirm"
	StateExecuting       RunState = "executing"
	StateChecking        RunState = "checking"
	StateOpeningPR       RunState = "opening_pr"
	StateReadyForReview  RunState = "ready_for_review"
	StateReworking       RunState = "reworking"
	StateWaitingUser     RunState = "waiting_user"
	StateAccepted        RunState = "accepted"
	StateAbandoned       RunState = "abandoned"
)

var allowedTransitions = map[RunState]map[RunState]bool{
	StateDiscovered:      {StateQueued: true, StateAbandoned: true},
	StateQueued:          {StateAnalyzing: true, StateAbandoned: true},
	StateAnalyzing:       {StateAwaitingConfirm: true, StateExecuting: true, StateWaitingUser: true, StateAccepted: true, StateAbandoned: true},
	StateAwaitingConfirm: {StateExecuting: true, StateWaitingUser: true, StateAbandoned: true},
	StateExecuting:       {StateChecking: true, StateWaitingUser: true, StateAbandoned: true},
	StateChecking:        {StateExecuting: true, StateOpeningPR: true, StateReadyForReview: true, StateWaitingUser: true, StateAbandoned: true},
	StateOpeningPR:       {StateReadyForReview: true, StateWaitingUser: true, StateAbandoned: true},
	StateReadyForReview:  {StateReworking: true, StateAccepted: true, StateWaitingUser: true, StateAbandoned: true},
	StateReworking:       {StateExecuting: true, StateChecking: true, StateWaitingUser: true, StateAbandoned: true},
	StateWaitingUser:     {StateAnalyzing: true, StateExecuting: true, StateChecking: true, StateOpeningPR: true, StateAccepted: true, StateAbandoned: true},
	StateAccepted:        {},
	StateAbandoned:       {},
}

// ValidateTransition enforces the explicit FSM transition table.
func ValidateTransition(from, to RunState) error {
	if from == to {
		return nil
	}
	if allowedTransitions[from][to] {
		return nil
	}
	return fmt.Errorf("invalid sourceauto FSM transition: %s -> %s", from, to)
}

// StatusCategory normalizes platform-specific issue states into 3 coarse buckets.
type StatusCategory string

const (
	CategoryTodo  StatusCategory = "todo"
	CategoryDoing StatusCategory = "doing"
	CategoryDone  StatusCategory = "done"
)

// Ownership classifies who currently owns the external issue relative to the configured account.
type Ownership string

const (
	OwnershipSole       Ownership = "sole"
	OwnershipShared     Ownership = "shared"
	OwnershipOther      Ownership = "other"
	OwnershipUnassigned Ownership = "unassigned"
	OwnershipUnknown    Ownership = "unknown"
)

// IssueFacts is a normalized snapshot of an external tracker issue at a point in time.
type IssueFacts struct {
	StatusID       string         `json:"status_id"`
	StatusName     string         `json:"status_name"`
	Category       StatusCategory `json:"category"`
	Ownership      Ownership      `json:"ownership"`
	AssigneeIDs    []string       `json:"assignee_ids,omitempty"`
	AssigneeNames  []string       `json:"assignee_names,omitempty"`
	ObservedAt     time.Time      `json:"observed_at"`
}
