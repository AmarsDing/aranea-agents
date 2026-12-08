package sourceauto

import (
	"strings"
	"time"
)

// PostHandoffAction is the deterministic action selected after a task enters ready_for_review.
type PostHandoffAction string

const (
	ActionNoop          PostHandoffAction = "noop"
	ActionAutoAccept    PostHandoffAction = "auto_accept"
	ActionRebaseFacts   PostHandoffAction = "rebase_facts"
	ActionRework        PostHandoffAction = "rework"
	ActionHandbackPR    PostHandoffAction = "handback_pr"
	ActionNotifyOnly    PostHandoffAction = "notify_only"
	ActionEscalateUser  PostHandoffAction = "escalate_user"
	ActionEndObserve    PostHandoffAction = "end_observation"
)

// PRState summarizes open pull request checks and reviews for post-handoff observation.
type PRState struct {
	HasOpenPR                 bool
	AllWritablePRsMerged      bool
	ChecksCompletedWithFail   bool
	CollaboratorChangesReq    bool // OWNER / MEMBER / COLLABORATOR requested changes
	NonCollaboratorChangesReq bool
	HandbackCount             int
}

// ReworkInput supplies all deterministic facts to DecidePostHandoff.
type ReworkInput struct {
	HasBaseline          bool
	Baseline             IssueFacts
	Current              IssueFacts
	LastWrittenStatus    string // status written by Aranea itself (prevents self-triggering auto-accept)
	SharedCountsAsMine   bool
	Cycle                int
	PR                   PRState
	HandoffAt            time.Time
	Now                  time.Time
}

// ReworkDecision is the pure decision outcome.
type ReworkDecision struct {
	Action PostHandoffAction `json:"action"`
	Reason string            `json:"reason"`
}

// DecidePostHandoff implements the 13-rule Antumi post-handoff decision matrix.
// Pure function with zero side effects — fully deterministic and unit-testable.
func DecidePostHandoff(in ReworkInput) ReworkDecision {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	if !in.HandoffAt.IsZero() && now.Sub(in.HandoffAt) >= MaxObservationWindow {
		return ReworkDecision{Action: ActionEndObserve, Reason: "expired"}
	}

	isMine := func(o Ownership) bool {
		return o == OwnershipSole || (in.SharedCountsAsMine && o == OwnershipShared)
	}
	lastW := strings.TrimSpace(in.LastWrittenStatus)
	isSelfWrite := lastW != "" && (strings.EqualFold(strings.TrimSpace(in.Current.StatusName), lastW) ||
		strings.EqualFold(strings.TrimSpace(in.Current.StatusID), lastW))

	if in.HasBaseline {
		// Rules 1 & 2: Entered done category from non-done.
		if in.Current.Category == CategoryDone && in.Baseline.Category != CategoryDone {
			if in.Current.Ownership == OwnershipOther && !isSelfWrite {
				return ReworkDecision{Action: ActionAutoAccept, Reason: "done_by_other"}
			}
			return ReworkDecision{Action: ActionRebaseFacts, Reason: "done_not_auto_accepted"}
		}
		// Rules 3 & 4: Already in done category, moved to a different done status not written by Aranea.
		if in.Current.Category == CategoryDone && in.Baseline.Category == CategoryDone {
			curID, baseID := strings.TrimSpace(in.Current.StatusID), strings.TrimSpace(in.Baseline.StatusID)
			curName, baseName := strings.TrimSpace(in.Current.StatusName), strings.TrimSpace(in.Baseline.StatusName)
			changed := (curID != "" && baseID != "" && curID != baseID) ||
				((curID == "" || baseID == "") && !strings.EqualFold(curName, baseName))
			if changed {
				if !isSelfWrite {
					return ReworkDecision{Action: ActionAutoAccept, Reason: "done_status_advanced"}
				}
				return ReworkDecision{Action: ActionRebaseFacts, Reason: "self_status_write"}
			}
		}
		// Rules 5 & 6: Status regressed or returned from other to me.
		regressed := categoryRank(in.Current.Category) < categoryRank(in.Baseline.Category)
		returnedFromOther := in.Baseline.Ownership == OwnershipOther && isMine(in.Current.Ownership) && in.Current.Category != CategoryDone
		if regressed || returnedFromOther {
			if isMine(in.Current.Ownership) {
				if in.Cycle >= MaxReworkCycles {
					return ReworkDecision{Action: ActionEscalateUser, Reason: "cycle_limit"}
				}
				return ReworkDecision{Action: ActionRework, Reason: "issue_returned"}
			}
			if regressed {
				return ReworkDecision{Action: ActionNotifyOnly, Reason: "returned_elsewhere"}
			}
		}
		// Rule 7: Reassigned to someone else without regression -> update baseline ownership & keep watching.
		if in.Baseline.Ownership != OwnershipOther && in.Current.Ownership == OwnershipOther {
			return ReworkDecision{Action: ActionRebaseFacts, Reason: "reassigned_to_other"}
		}
	}

	// Rule 8: All writable PRs merged and no tracker baseline -> auto-accept.
	if in.PR.AllWritablePRsMerged && !in.HasBaseline {
		return ReworkDecision{Action: ActionAutoAccept, Reason: "all_prs_merged"}
	}

	// Rule 10: Open PR failing checks or collaborator requested changes -> auto handback (up to 3 times).
	if in.PR.HasOpenPR && (in.PR.ChecksCompletedWithFail || in.PR.CollaboratorChangesReq) {
		if in.PR.HandbackCount >= MaxPRHandbacks {
			return ReworkDecision{Action: ActionEscalateUser, Reason: "pull_limit"}
		}
		return ReworkDecision{Action: ActionHandbackPR, Reason: "pr_feedback_or_failed_check"}
	}

	// Rule 11: Non-collaborator requested changes -> notify human only.
	if in.PR.HasOpenPR && in.PR.NonCollaboratorChangesReq {
		return ReworkDecision{Action: ActionNotifyOnly, Reason: "non_collaborator_review"}
	}

	return ReworkDecision{Action: ActionNoop, Reason: "unchanged"}
}

func categoryRank(c StatusCategory) int {
	switch c {
	case CategoryTodo:
		return 0
	case CategoryDoing:
		return 1
	case CategoryDone:
		return 2
	default:
		return 1
	}
}
