package server

import (
	"context"
	"testing"
	"time"

	chatv1 "aranea-agents/api/kratos/chat/v1"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/ctxuser"
	"aranea-agents/pkg/loggateway"
)

type spyWSTurnExecutor struct {
	ch chan struct {
		wsID   string
		userID string
		input  WSTurnInput
	}
}

func (s *spyWSTurnExecutor) ExecuteTurn(ctx context.Context, input WSTurnInput) error {
	s.ch <- struct {
		wsID   string
		userID string
		input  WSTurnInput
	}{
		wsID:   workspace.IDFromContext(ctx),
		userID: ctxuser.FromContext(ctx),
		input:  input,
	}
	return nil
}

type spyWSResumer struct {
	ch chan struct {
		wsID      string
		userID    string
		sessionID string
		taskID    string
	}
}

func (s *spyWSResumer) ResumeInterruptedTask(ctx context.Context, sessionID, taskID string) error {
	s.ch <- struct {
		wsID      string
		userID    string
		sessionID string
		taskID    string
	}{
		wsID:      workspace.IDFromContext(ctx),
		userID:    ctxuser.FromContext(ctx),
		sessionID: sessionID,
		taskID:    taskID,
	}
	return nil
}

type spyWSEnqueueSender struct {
	ch chan struct {
		wsID   string
		userID string
		req    *chatv1.EnqueueUserMessageRequest
	}
}

func (s *spyWSEnqueueSender) SendChatMessage(_ context.Context, _ *chatv1.SendChatMessageRequest) (*chatv1.SendChatMessageResponse, error) {
	return &chatv1.SendChatMessageResponse{}, nil
}

func (s *spyWSEnqueueSender) EnqueueUserMessage(ctx context.Context, req *chatv1.EnqueueUserMessageRequest) (*chatv1.EnqueueUserMessageResponse, error) {
	s.ch <- struct {
		wsID   string
		userID string
		req    *chatv1.EnqueueUserMessageRequest
	}{
		wsID:   workspace.IDFromContext(ctx),
		userID: ctxuser.FromContext(ctx),
		req:    req,
	}
	return &chatv1.EnqueueUserMessageResponse{Accepted: true}, nil
}

func TestWSMessageHandler_WorkspacePropagationAndEnqueueFields(t *testing.T) {
	execSpy := &spyWSTurnExecutor{ch: make(chan struct {
		wsID   string
		userID string
		input  WSTurnInput
	}, 1)}
	resumerSpy := &spyWSResumer{ch: make(chan struct {
		wsID      string
		userID    string
		sessionID string
		taskID    string
	}, 1)}
	senderSpy := &spyWSEnqueueSender{ch: make(chan struct {
		wsID   string
		userID string
		req    *chatv1.EnqueueUserMessageRequest
	}, 1)}

	srv := &WSServer{
		lg:           loggateway.NewNoop(),
		turnExecutor: execSpy,
		resumer:      resumerSpy,
		sender:       senderSpy,
	}
	wc := &wsConn{
		sessionID:   "sess-ws-1",
		userID:      "42",
		workspaceID: "ws-tenant-a",
	}

	// 1. user_message propagates workspaceID
	srv.handleUserMessage(wc, wsUpstream{
		Type:      "user_message",
		RequestID: "req-u1",
		Payload:   map[string]any{"content": "hello"},
	})
	select {
	case got := <-execSpy.ch:
		if got.wsID != "ws-tenant-a" || got.userID != "42" {
			t.Fatalf("user_message ctx: ws=%q user=%q, want ws-tenant-a / 42", got.wsID, got.userID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for handleUserMessage")
	}

	// 2. resume_task propagates workspaceID
	srv.handleResumeTask(wc, wsUpstream{
		Type:      "resume_task",
		RequestID: "req-r1",
		Payload:   map[string]any{"task_id": "task-123"},
	})
	select {
	case got := <-resumerSpy.ch:
		if got.wsID != "ws-tenant-a" || got.userID != "42" || got.taskID != "task-123" {
			t.Fatalf("resume_task ctx: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for handleResumeTask")
	}

	// 3. enqueue_message propagates workspaceID, RequestId, and Kind
	srv.handleEnqueueMessage(wc, wsUpstream{
		Type:      "enqueue_message",
		RequestID: "pending-user-abc",
		Payload: map[string]any{
			"content": "follow up",
			"kind":    "followup",
		},
	})
	select {
	case got := <-senderSpy.ch:
		if got.wsID != "ws-tenant-a" || got.userID != "42" {
			t.Fatalf("enqueue_message ctx: ws=%q user=%q, want ws-tenant-a / 42", got.wsID, got.userID)
		}
		if got.req.GetRequestId() != "pending-user-abc" {
			t.Fatalf("enqueue_message RequestId=%q, want pending-user-abc", got.req.GetRequestId())
		}
		if got.req.GetKind() != "followup" {
			t.Fatalf("enqueue_message Kind=%q, want followup", got.req.GetKind())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for handleEnqueueMessage")
	}
}
