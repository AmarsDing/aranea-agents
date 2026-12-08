package service

import (
	chatv1 "aranea-agents/api/kratos/chat/v1"
	rt "aranea-agents/internal/runtime"
	"aranea-agents/pkg/apierror"
	"context"
	"strings"
	"time"

	trpcrunner "trpc.group/trpc-go/trpc-agent-go/runner"
)

// GetRunStatus returns the current run lifecycle state for a session.
func (s *ChatService) GetRunStatus(ctx context.Context, req *chatv1.GetRunStatusRequest) (*chatv1.RunStatus, error) {
	sessionID := strings.TrimSpace(req.GetSessionId())
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainChat, "session_id is required")
	}
	if err := s.assertSessionAccess(ctx, sessionID); err != nil {
		return nil, err
	}
	resp := &chatv1.RunStatus{Status: "idle"}
	if runID, status, errMsg, updatedAt, ok := s.orch.GetRunStatus(ctx, sessionID); ok {
		resp.RunId = runID
		resp.Status = status
		resp.ErrorMessage = errMsg
		resp.UpdatedAt = updatedAt
	} else if snap, ok := s.orch.hydrateRunStatusFromSession(ctx, sessionID); ok {

		if strings.TrimSpace(snap.RunID) == "" {
			if terminalRunStatus(snap.Status) && runStatusSnapshotFresh(snap.UpdatedAt, rt.TerminalStatusTTL) {
				resp.Status = snap.Status
				resp.ErrorMessage = snap.ErrorMessage
				resp.UpdatedAt = snap.UpdatedAt
			}
			// else: stale leftover without run_id (SP-1e) — answer the idle
			// zero-state instead of 404, so idle sessions stop leaving red
			// entries in the network panel (C11); the dirty snapshot is still
			// never served.
		} else {
			resp.RunId = snap.RunID
			resp.Status = snap.Status
			resp.ErrorMessage = snap.ErrorMessage
			resp.UpdatedAt = snap.UpdatedAt
		}

		if strings.TrimSpace(snap.Status) == "awaiting_user" {
			resp.AwaitKind = snap.AwaitKind
			resp.AwaitToolKey = snap.AwaitToolKey
			resp.AwaitToolCallId = snap.AwaitToolCallID
		}
	}
	// After restart / shutdown interrupt, stateJson may still say running while
	// the session row is interrupted/completed and no in-memory run exists.
	// Refuse that lie so clients do not poll a dead run forever (live44 2026-10-29).
	if strings.EqualFold(strings.TrimSpace(resp.Status), "running") {
		if sessStatus := s.sessionLifecycleStatus(ctx, sessionID); sessionStatusBlocksRunning(sessStatus) {
			resp.Status = "idle"
			resp.ErrorMessage = ""
		}
	}
	if runnerIface, _, active := s.orch.ActiveRunner(sessionID); active {
		if runner, ok := runnerIface.(trpcrunner.Runner); ok {
			applyFrameworkRunStatus(resp, runner, sessionID)
		}
	}
	if meta := s.orch.resolveAwaitMeta(ctx, sessionID, resp.Status); strings.TrimSpace(resp.Status) == "awaiting_user" {
		resp.AwaitKind = meta.Kind
		resp.AwaitToolKey = meta.ToolKey
		resp.AwaitToolCallId = meta.ToolCallID
	}
	return resp, nil
}

func (s *ChatService) sessionLifecycleStatus(ctx context.Context, sessionID string) string {
	if s == nil || s.sessions == nil || strings.TrimSpace(sessionID) == "" {
		return ""
	}
	sess, err := s.sessions.Get(ctx, sessionID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(sess.Status)
}

func sessionStatusBlocksRunning(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "interrupted", "completed", "failed", "cancelled", "canceled", "archived":
		return true
	default:
		return false
	}
}

func applyFrameworkRunStatus(resp *chatv1.RunStatus, runner trpcrunner.Runner, requestID string) {
	if resp == nil || runner == nil {
		return
	}
	st, ok := rt.FrameworkRunStatusFromRunner(runner, requestID)
	if !ok {
		return
	}
	resp.InvocationId = st.InvocationID
	resp.AgentName = st.AgentName
	if !st.StartedAt.IsZero() {
		resp.StartedAt = st.StartedAt.Format(time.RFC3339)
	}
	if !st.LastEventAt.IsZero() {
		resp.LastEventAt = st.LastEventAt.Format(time.RFC3339)
	}
	resp.EventCount = int32(st.EventCount)
}

// AwaitUserReply submits a human reply for a run that is paused in awaiting_user state.
func (s *ChatService) AwaitUserReply(ctx context.Context, req *chatv1.AwaitUserReplyRequest) (*chatv1.AwaitUserReplyResponse, error) {
	sessionID := strings.TrimSpace(req.GetSessionId())
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainChat, "session_id is required")
	}
	reply := strings.TrimSpace(req.GetReply())
	if reply == "" {
		return nil, apierror.BadRequest(apierror.DomainChat, "reply is required")
	}
	// S-1: ownership gate — without this any caller could inject a forged
	// reply into another user's awaiting run (pending-message injection class).
	if err := s.assertSessionAccess(ctx, sessionID); err != nil {
		return nil, err
	}
	runID := ""
	if req.RunId != nil {
		runID = strings.TrimSpace(*req.RunId)
	}

	outcome, err := s.orch.submitAwaitReply(ctx, sessionID, awaitReply{
		runID:         runID,
		token:         reply,
		resumeContent: reply,
	})
	if err != nil {
		return nil, err
	}
	return &chatv1.AwaitUserReplyResponse{Accepted: outcome != awaitReplyRejected}, nil
}
