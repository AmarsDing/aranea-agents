package fleet

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash/fnv"
	"sort"
	"time"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"

	"github.com/google/uuid"
)

const reviewHandoffKind = "review_handoff"

// ReviewHandoff records the evidence and recipient selected for a round of repairs.
type ReviewHandoff struct {
	ID                 string   `json:"id"`
	WorkspaceID        string   `json:"workspace_id"`
	EvidenceID         string   `json:"evidence_id"`
	Signature          string   `json:"signature"`
	NoteIDs            []string `json:"note_ids"`
	Agent              string   `json:"agent"`
	TerminalID         string   `json:"terminal_id"`
	State              string   `json:"state"`
	RequestedAt        string   `json:"requested_at"`
	PreviousEvidenceID string   `json:"previous_evidence_id,omitempty"`
	PreviousReviewedAt string   `json:"previous_reviewed_at,omitempty"`
}

type ReviewProgress struct {
	HandoffID   string
	Stage       string
	OpenNotes   int
	Agent       string
	TerminalID  string
	RequestedAt string
}

type codingReviewHandoffStore interface {
	BeginCodingReviewHandoff(ctx context.Context, taskID, projectID, previousID string, handoff ReviewHandoff) error
	SettleCodingReviewHandoff(ctx context.Context, handoff ReviewHandoff) error
}

func (u *Usecase) lockReview(workspaceID string) func() {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(workspaceID))
	lock := &u.reviewLocks[hash.Sum32()%uint32(len(u.reviewLocks))]
	lock.Lock()
	return lock.Unlock
}

// CodingReviewProgress is a lightweight read for authorized coding task projections.
func (u *Usecase) CodingReviewProgress(ctx context.Context, taskID, projectID string) (ReviewProgress, error) {
	w, err := u.CodingWorkspace(ctx, taskID, projectID)
	if err != nil || w.ID == "" {
		return ReviewProgress{}, err
	}
	return u.WorkspaceReviewProgress(ctx, w.ID)
}

func (u *Usecase) WorkspaceReviewProgress(ctx context.Context, workspaceID string) (ReviewProgress, error) {
	_, progress, err := u.ReviewWorkspace(ctx, workspaceID)
	return progress, err
}

func (u *Usecase) ReviewWorkspace(ctx context.Context, workspaceID string) ([]Note, ReviewProgress, error) {
	notes, err := u.ListNotes(ctx, workspaceID)
	if err != nil {
		return nil, ReviewProgress{}, err
	}
	progress, err := u.reviewProgress(ctx, workspaceID, notes)
	return notes, progress, err
}

func (u *Usecase) observeReviewTerminal(session *Session, info TerminalInfo) {
	store, ok := u.store.(codingReviewHandoffStore)
	if !ok || info.Agent == "shell" || info.RunID != "" || info.WorkspaceID == "" {
		return
	}
	finished := (info.Status == StatusDone || (info.Status == StatusExited && info.ExitCode == 0)) && session.reviewInputState() == "submitted"
	if !finished && info.Status != StatusExited && info.Status != StatusFailed {
		return
	}
	safego.Go(u.ctx, "fleet.review.terminal_settle", func() {
		unlock := u.lockReview(info.WorkspaceID)
		defer unlock()
		last, found, err := getDoc[ReviewHandoff](u.ctx, u.store, reviewHandoffKind, info.WorkspaceID)
		if err != nil || !found || last.TerminalID != info.ID || (last.State != "sent" && last.State != "starting") {
			return
		}
		last.State = "failed"
		if finished {
			last.State = "finished"
		}
		if err := store.SettleCodingReviewHandoff(u.ctx, last); err != nil {
			u.lg.Warn("persist coding review terminal state", loggateway.Err(err))
		}
	})
}

func (u *Usecase) reviewProgress(ctx context.Context, workspaceID string, notes []Note) (ReviewProgress, error) {
	var progress ReviewProgress
	for _, note := range notes {
		if !note.Resolved {
			progress.OpenNotes++
		}
	}
	last, found, err := getDoc[ReviewHandoff](ctx, u.store, reviewHandoffKind, workspaceID)
	if err != nil {
		return ReviewProgress{}, err
	}
	if found {
		progress.HandoffID, progress.Agent = last.ID, last.Agent
		progress.RequestedAt, progress.Stage, progress.TerminalID = last.RequestedAt, u.handoffStage(last), last.TerminalID
	} else if progress.OpenNotes > 0 {
		progress.Stage = "feedback"
	}
	return progress, nil
}

func (u *Usecase) handoffStage(handoff ReviewHandoff) string {
	session, exists := u.Session(handoff.TerminalID)
	if handoff.State == "failed" || (!exists && handoff.State != "finished") {
		return "interrupted"
	}
	if handoff.State == "finished" {
		return "review"
	}
	info := session.Info()
	inputState := session.reviewInputState()
	if inputState == "failed" {
		return "interrupted"
	}
	if info.Status == StatusFailed || (info.Status == StatusExited && info.ExitCode != 0) {
		return "interrupted"
	}
	if info.Status == StatusNeedsInput {
		return "waiting"
	}
	if inputState != "submitted" {
		if info.Status == StatusExited {
			return "interrupted"
		}
		return "starting"
	}
	if info.Status == StatusDone || info.Status == StatusIdle || info.Status == StatusExited {
		return "review"
	}
	return "repairing"
}

func (u *Usecase) dispatchCodingReview(ctx context.Context, w Workspace, notes []Note, evidence, terminalID, agent, retryID string) (string, int, error) {
	store, ok := u.store.(codingReviewHandoffStore)
	if !ok {
		return "", 0, apierror.FailedPrecondition(domain, "编码送修记录服务不可用")
	}
	last, found, err := getDoc[ReviewHandoff](ctx, u.store, reviewHandoffKind, w.ID)
	if err != nil {
		return "", 0, err
	}
	signature := reviewNotesSignature(notes)
	stage := u.handoffStage(last)
	if retryID != "" && (!found || retryID != last.ID || stage != "interrupted") {
		return "", 0, apierror.Conflict(domain, "送修状态已变更，请刷新后重试")
	}
	if found && stage != "interrupted" && last.EvidenceID == evidence && last.Signature == signature {
		return last.TerminalID, len(last.NoteIDs), nil
	}
	if found && (stage == "repairing" || stage == "starting" || stage == "waiting") {
		return "", 0, apierror.Conflict(domain, "当前送修仍在进行，请先处理已有会话")
	}
	if found && stage == "interrupted" && last.Signature == signature && last.EvidenceID == evidence && retryID == "" {
		return "", 0, apierror.Conflict(domain, "上次送修已中断，请确认后重新送修")
	}
	newTerminal := terminalID == ""
	var targetSession *Session
	if newTerminal {
		terminalID = uuid.NewString()
		if agent == "" {
			agent = "claude"
		}
		if preset, ok := findPreset(agent); !ok || !preset.Available || agent == "shell" {
			return "", 0, apierror.FailedPrecondition(domain, "请选择已安装的编码 Agent")
		}
	} else {
		session, ok := u.Session(terminalID)
		if !ok || session.Info().WorkspaceID != w.ID {
			return "", 0, apierror.NotFound(domain, "终端不在此工作树")
		}
		info := session.Info()
		if info.Agent == "shell" || info.RunID != "" || (info.Status != StatusIdle && info.Status != StatusDone) {
			return "", 0, apierror.FailedPrecondition(domain, "请选择空闲的编码 Agent 会话")
		}
		agent = info.Agent
		targetSession = session
	}
	handoff := ReviewHandoff{ID: uuid.NewString(), WorkspaceID: w.ID, EvidenceID: evidence, Signature: signature,
		TerminalID: terminalID, Agent: agent, State: "starting", RequestedAt: nowString()}
	for _, note := range notes {
		handoff.NoteIDs = append(handoff.NoteIDs, note.ID)
	}
	if err := store.BeginCodingReviewHandoff(ctx, w.CodingTaskID, w.ProjectID, last.ID, handoff); err != nil {
		return "", 0, err
	}
	prompt := composeReviewPrompt(notes)
	if newTerminal {
		_, err = u.startTerminal(w, sessionSpec{ReservedID: terminalID, WorkspaceID: w.ID, Agent: agent, Prompt: prompt, Mode: PermManual, Role: "review"})
	} else {
		err = targetSession.submitReviewPrompt(ctx, prompt)
	}
	handoff.State = "sent"
	if err != nil {
		handoff.State = "failed"
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if settleErr := store.SettleCodingReviewHandoff(settleCtx, handoff); settleErr != nil {
		return "", 0, apierror.Conflict(domain, "送修结果暂未确认，请刷新并检查会话后再重试")
	}
	if err != nil {
		return "", 0, err
	}
	for _, note := range notes {
		note.SentAt = handoff.RequestedAt
		note.UsedInReview = true
		if err := putDoc(settleCtx, u.store, kindNote, note.ID, note); err != nil {
			u.lg.Warn("persist coding review note receipt", loggateway.Err(err))
		}
	}
	return terminalID, len(notes), nil
}

func reviewNotesSignature(notes []Note) string {
	inputs := append([]Note(nil), notes...)
	sort.Slice(inputs, func(i, j int) bool { return inputs[i].ID < inputs[j].ID })
	for i := range inputs {
		inputs[i].SentAt = ""
		inputs[i].UsedInReview = false
	}
	doc, _ := json.Marshal(inputs)
	sum := sha256.Sum256(doc)
	return hex.EncodeToString(sum[:])
}

func (u *Usecase) checkReviewNotesResolved(ctx context.Context, workspaceID string) error {
	notes, err := u.ListNotes(ctx, workspaceID)
	if err != nil {
		return err
	}
	for _, note := range notes {
		if !note.Resolved {
			return apierror.FailedPrecondition(domain, "请先完成工作树中待复审的代码批注")
		}
	}
	return nil
}

func (u *Usecase) WithCodingApproval(ctx context.Context, taskID, projectID, expected string, approve func(string) error) error {
	workspaceID := codingWorktreeID(taskID)
	unlock := u.lockReview(workspaceID)
	defer unlock()
	u.workspaceMu.Lock()
	defer u.workspaceMu.Unlock()
	if err := u.checkReviewNotesResolved(ctx, workspaceID); err != nil {
		return err
	}
	evidence, err := u.committedCodingEvidence(ctx, taskID, projectID)
	if err != nil {
		return err
	}
	if evidence == "" || evidence != expected {
		return apierror.Conflict(domain, "工作树快照已变化，请重新查看证据")
	}
	return approve(evidence)
}
