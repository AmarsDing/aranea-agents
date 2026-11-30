package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	chatv1 "aranea-agents/api/kratos/chat/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/ctxuser"

	"google.golang.org/protobuf/proto"
)

type chatCommandSubmitterFunc func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error)

func (f chatCommandSubmitterFunc) SubmitChatMessage(ctx context.Context, req *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
	return f(ctx, req)
}

type chatCommandAcceptStore struct {
	biz.CommandStore
	acceptFn func(context.Context, biz.CommandIntent, biz.CommandEventBuilder) (biz.CommandReceipt, bool, error)
	getFn    func(context.Context, string, string) (biz.CommandReceipt, error)
}

func (s *chatCommandAcceptStore) Accept(ctx context.Context, intent biz.CommandIntent, build biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
	return s.acceptFn(ctx, intent, build)
}

func (s *chatCommandAcceptStore) Get(ctx context.Context, sessionID, requestID string) (biz.CommandReceipt, error) {
	if s.getFn == nil {
		return biz.CommandReceipt{}, apierror.Internal("TEST", "unexpected Get")
	}
	return s.getFn(ctx, sessionID, requestID)
}

func mustEncodeChatCommandPayload(t *testing.T, actorUserID string, request *chatv1.SendChatMessageRequest) []byte {
	t.Helper()
	payload, err := encodeChatCommandPayload(actorUserID, request)
	if err != nil {
		t.Fatalf("encode payload: %v", err)
	}
	return payload
}

func TestControlPlaneCommandServiceSubmitChatBindsAuthenticatedActor(t *testing.T) {
	agentKey := "agent-1"
	teamID := "team-1"
	dialogMode := "team"
	provider := "provider-1"
	model := "model-1"
	req := &chatv1.SendChatMessageRequest{
		SessionId: " session-1 ",
		AgentKey:  &agentKey,
		TeamId:    &teamID,
		Content:   "hello",
		Options: &chatv1.SendMessageOptions{
			DialogMode:     &dialogMode,
			Provider:       &provider,
			Model:          &model,
			Attachments:    []*chatv1.AttachmentRef{{Id: "attachment-1"}},
			KnowledgeBases: []string{"kb-1"},
		},
		RequestId: " request-1 ",
	}
	unknownFields := []byte{0xa0, 0x06, 0x01}
	req.ProtoReflect().SetUnknown(unknownFields)
	var accepted biz.CommandIntent
	store := &chatCommandAcceptStore{acceptFn: func(_ context.Context, intent biz.CommandIntent, _ biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
		accepted = intent
		return biz.CommandReceipt{ID: "receipt-1", SessionID: intent.SessionID, RequestID: intent.RequestID, Type: intent.Type, Status: biz.CommandStatusAccepted}, false, nil
	}}
	commands := biz.NewCommandService(store)
	entry := NewControlPlaneCommandService(commands, chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		t.Fatal("chat handler ran before command acceptance")
		return nil, nil
	}))
	ctx := ctxuser.WithUserID(context.Background(), "spoofed-user")
	ctx = auth.NewContext(ctx, &auth.Auth{UserID: 42})
	receipt, err := entry.SubmitChat(ctx, req)
	if err != nil {
		t.Fatalf("SubmitChat: %v", err)
	}
	if receipt.ID != "receipt-1" {
		t.Fatalf("receipt = %+v", receipt)
	}
	if accepted.SessionID != "session-1" || accepted.RequestID != "request-1" || accepted.Type != biz.CommandTypeChatSubmit {
		t.Fatalf("unexpected accepted intent: %+v", accepted)
	}
	if req.SessionId != " session-1 " || req.RequestId != " request-1 " {
		t.Fatalf("SubmitChat mutated caller request: %+v", req)
	}
	actorUserID, request, err := decodeChatCommandPayload(accepted.Payload)
	if err != nil {
		t.Fatalf("decode accepted payload: %v", err)
	}
	if actorUserID != "42" {
		t.Fatalf("actor_user_id = %q, want authenticated user 42", actorUserID)
	}
	if request.GetSessionId() != "session-1" || request.GetRequestId() != "request-1" ||
		request.GetAgentKey() != agentKey || request.GetTeamId() != teamID || request.GetContent() != "hello" {
		t.Fatalf("request fields were not preserved: %+v", request)
	}
	if !bytes.Equal(request.ProtoReflect().GetUnknown(), unknownFields) {
		t.Fatalf("protobuf unknown fields were not preserved: %x", request.ProtoReflect().GetUnknown())
	}
	options := request.GetOptions()
	if options == nil || options.GetDialogMode() != dialogMode || options.GetProvider() != provider || options.GetModel() != model ||
		len(options.GetAttachments()) != 1 || options.GetAttachments()[0].GetId() != "attachment-1" ||
		len(options.GetKnowledgeBases()) != 1 || options.GetKnowledgeBases()[0] != "kb-1" {
		t.Fatalf("message options were not preserved: %+v", options)
	}
}

func TestControlPlaneCommandServiceSubmitChatRejectsMissingIdentity(t *testing.T) {
	var accepts int
	store := &chatCommandAcceptStore{acceptFn: func(context.Context, biz.CommandIntent, biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
		accepts++
		return biz.CommandReceipt{}, false, nil
	}}
	entry := NewControlPlaneCommandService(biz.NewCommandService(store), chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		return nil, nil
	}))
	authenticated := auth.NewContext(context.Background(), &auth.Auth{UserID: 42})
	tests := []struct {
		name string
		ctx  context.Context
		req  *chatv1.SendChatMessageRequest
		code apierror.Code
	}{
		{name: "nil request", ctx: authenticated, code: apierror.CodeBadRequest},
		{name: "missing session", ctx: authenticated, req: &chatv1.SendChatMessageRequest{RequestId: "r"}, code: apierror.CodeBadRequest},
		{name: "missing request id", ctx: authenticated, req: &chatv1.SendChatMessageRequest{SessionId: "s"}, code: apierror.CodeBadRequest},
		{name: "missing actor", ctx: context.Background(), req: &chatv1.SendChatMessageRequest{SessionId: "s", RequestId: "r"}, code: apierror.CodeUnauthorized},
		{name: "untrusted user context", ctx: ctxuser.WithUserID(context.Background(), "spoofed-user"), req: &chatv1.SendChatMessageRequest{SessionId: "s", RequestId: "r"}, code: apierror.CodeUnauthorized},
		{name: "invalid auth principal", ctx: auth.NewContext(context.Background(), &auth.Auth{}), req: &chatv1.SendChatMessageRequest{SessionId: "s", RequestId: "r"}, code: apierror.CodeUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := entry.SubmitChat(tt.ctx, tt.req); !apierror.IsCode(err, tt.code) {
				t.Fatalf("SubmitChat error = %v, want code %s", err, tt.code)
			}
		})
	}
	if accepts != 0 {
		t.Fatalf("invalid submissions reached Accept %d times", accepts)
	}
}

func TestControlPlaneCommandServiceChatHandlerRestoresActorAndReturnsResult(t *testing.T) {
	message := &chatv1.SendChatMessageRequest{
		SessionId: "session-1",
		RequestId: "request-1",
		AgentKey:  proto.String("agent-1"),
		TeamId:    proto.String("team-1"),
		Content:   "hello",
		Options:   &chatv1.SendMessageOptions{Model: proto.String("model-1")},
	}
	payload := mustEncodeChatCommandPayload(t, "42", message)
	calls := 0
	entry := &ControlPlaneCommandService{chat: chatCommandSubmitterFunc(func(ctx context.Context, got *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		calls++
		if actor := ctxuser.FromContext(ctx); actor != "42" {
			t.Fatalf("handler actor = %q, want 42", actor)
		}
		if !proto.Equal(got, message) {
			t.Fatalf("handler request = %v, want %v", got, message)
		}
		return &chatv1.SubmitChatMessageResponse{Accepted: true, Status: "accepted", MessageId: "message-9", TurnId: "turn-9"}, nil
	})}
	result, err := entry.handleChatSubmit(context.Background(), biz.CommandIntent{
		SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: payload,
	})
	if err != nil {
		t.Fatalf("handleChatSubmit: %v", err)
	}
	if calls != 1 || result.AggregateID != "turn-9" {
		t.Fatalf("calls=%d result=%+v", calls, result)
	}
	var got struct {
		Status    string `json:"status"`
		MessageID string `json:"message_id"`
		TurnID    string `json:"turn_id"`
	}
	if err := json.Unmarshal(result.Payload, &got); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if got.Status != "accepted" || got.MessageID != "message-9" || got.TurnID != "turn-9" {
		t.Fatalf("unexpected result payload: %+v", got)
	}
}

func TestControlPlaneCommandServiceChatHandlerRejectsTamperedPayload(t *testing.T) {
	calls := 0
	entry := &ControlPlaneCommandService{chat: chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		calls++
		return &chatv1.SubmitChatMessageResponse{Accepted: true}, nil
	})}
	tests := []struct {
		name    string
		payload string
	}{
		{name: "missing actor", payload: `{"request":{"session_id":"session-1","request_id":"request-1"}}`},
		{name: "session mismatch", payload: `{"actor_user_id":"42","request":{"session_id":"other","request_id":"request-1"}}`},
		{name: "request mismatch", payload: `{"actor_user_id":"42","request":{"session_id":"session-1","request_id":"other"}}`},
		{name: "invalid json", payload: `{`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := entry.handleChatSubmit(context.Background(), biz.CommandIntent{
				SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: json.RawMessage(tt.payload),
			})
			if err == nil {
				t.Fatal("tampered payload was accepted")
			}
		})
	}
	if calls != 0 {
		t.Fatalf("tampered payloads reached chat handler %d times", calls)
	}
}

func TestControlPlaneCommandServiceChatHandlerRejectsUnacceptedResponse(t *testing.T) {
	entry := &ControlPlaneCommandService{chat: chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		return &chatv1.SubmitChatMessageResponse{Accepted: false}, nil
	})}
	payload := mustEncodeChatCommandPayload(t, "42", &chatv1.SendChatMessageRequest{SessionId: "session-1", RequestId: "request-1"})
	if _, err := entry.handleChatSubmit(context.Background(), biz.CommandIntent{SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: payload}); err == nil {
		t.Fatal("unaccepted chat response was treated as command success")
	}
}

func TestControlPlaneCommandServiceChatHandlerRejectsIncompleteAcknowledgment(t *testing.T) {
	entry := &ControlPlaneCommandService{chat: chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		return &chatv1.SubmitChatMessageResponse{Accepted: true, Status: "accepted"}, nil
	})}
	payload := mustEncodeChatCommandPayload(t, "42", &chatv1.SendChatMessageRequest{SessionId: "session-1", RequestId: "request-1"})
	_, err := entry.handleChatSubmit(context.Background(), biz.CommandIntent{SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: payload})
	var handlerErr *biz.CommandHandlerError
	if !errors.As(err, &handlerErr) || handlerErr.Summary != "chat submission acknowledgment is incomplete" {
		t.Fatalf("incomplete ACK error = %v, want safe failure", err)
	}
}

func TestControlPlaneCommandServiceChatHandlerRejectsAmbiguousDuplicate(t *testing.T) {
	entry := &ControlPlaneCommandService{chat: chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		return &chatv1.SubmitChatMessageResponse{Accepted: true, Status: "duplicate"}, nil
	})}
	payload := mustEncodeChatCommandPayload(t, "42", &chatv1.SendChatMessageRequest{SessionId: "session-1", RequestId: "request-1"})
	_, err := entry.handleChatSubmit(context.Background(), biz.CommandIntent{SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: payload})
	var handlerErr *biz.CommandHandlerError
	if !errors.As(err, &handlerErr) || handlerErr.Summary != "duplicate chat submission requires reconciliation" {
		t.Fatalf("duplicate ACK error = %v, want safe reconciliation failure", err)
	}
}

func TestControlPlaneCommandServiceChatHandlerPropagatesFailure(t *testing.T) {
	want := errors.New("sensitive provider failure")
	entry := &ControlPlaneCommandService{chat: chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		return nil, want
	})}
	payload := mustEncodeChatCommandPayload(t, "42", &chatv1.SendChatMessageRequest{SessionId: "session-1", RequestId: "request-1"})
	if _, err := entry.handleChatSubmit(context.Background(), biz.CommandIntent{SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: payload}); !errors.Is(err, want) {
		t.Fatalf("handler error = %v, want original failure for command-layer redaction", err)
	}
}

func TestControlPlaneCommandServiceChatHandlerReadsLegacyJSONPayload(t *testing.T) {
	message := &chatv1.SendChatMessageRequest{
		SessionId: "session-1",
		RequestId: "request-1",
		Content:   "legacy hello",
		Options:   &chatv1.SendMessageOptions{Model: proto.String("model-1")},
	}
	requestJSON, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("encode legacy request: %v", err)
	}
	payload, err := json.Marshal(chatCommandPayload{ActorUserID: "42", Request: requestJSON})
	if err != nil {
		t.Fatalf("encode legacy payload: %v", err)
	}
	entry := &ControlPlaneCommandService{chat: chatCommandSubmitterFunc(func(_ context.Context, got *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		if !proto.Equal(got, message) {
			t.Fatalf("legacy request = %v, want %v", got, message)
		}
		return &chatv1.SubmitChatMessageResponse{Accepted: true, Status: "queued", MessageId: "message-1", TurnId: "turn-1"}, nil
	})}
	result, err := entry.handleChatSubmit(context.Background(), biz.CommandIntent{
		SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: payload,
	})
	if err != nil || result.AggregateID != "turn-1" {
		t.Fatalf("legacy dispatch: result=%+v err=%v", result, err)
	}
}

func TestControlPlaneCommandServiceSubmitChatAcceptsLegacyReceiptRetry(t *testing.T) {
	message := &chatv1.SendChatMessageRequest{SessionId: "session-1", RequestId: "request-1", Content: "hello"}
	requestJSON, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("encode legacy request: %v", err)
	}
	legacyPayload, err := json.Marshal(chatCommandPayload{ActorUserID: "42", Request: requestJSON})
	if err != nil {
		t.Fatalf("encode legacy payload: %v", err)
	}
	intent := biz.CommandIntent{SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: legacyPayload}
	intentJSON, err := intent.CanonicalJSON()
	if err != nil {
		t.Fatalf("canonicalize legacy intent: %v", err)
	}
	existing := biz.CommandReceipt{
		ID: "receipt-legacy", SessionID: intent.SessionID, RequestID: intent.RequestID, Type: intent.Type,
		Status: biz.CommandStatusAccepted, IntentJSON: intentJSON, RequestHash: biz.HashCommandIntent(intentJSON),
	}
	accepts, gets := 0, 0
	store := &chatCommandAcceptStore{
		acceptFn: func(context.Context, biz.CommandIntent, biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
			accepts++
			return biz.CommandReceipt{}, false, biz.ErrCommandReceiptConflict
		},
		getFn: func(_ context.Context, sessionID, requestID string) (biz.CommandReceipt, error) {
			gets++
			if sessionID != intent.SessionID || requestID != intent.RequestID {
				t.Fatalf("Get ids = %q/%q", sessionID, requestID)
			}
			return existing, nil
		},
	}
	entry := NewControlPlaneCommandService(biz.NewCommandService(store), chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		t.Fatal("retry dispatched before receipt reconciliation")
		return nil, nil
	}))
	ctx := auth.NewContext(context.Background(), &auth.Auth{UserID: 42})
	got, err := entry.SubmitChat(ctx, message)
	if err != nil || got.ID != existing.ID || accepts != 1 || gets != 1 {
		t.Fatalf("legacy retry: receipt=%+v accepts=%d gets=%d err=%v", got, accepts, gets, err)
	}

	changed := proto.Clone(message).(*chatv1.SendChatMessageRequest)
	changed.Content = "different"
	if _, err := entry.SubmitChat(ctx, changed); !errors.Is(err, biz.ErrCommandReceiptConflict) {
		t.Fatalf("changed legacy retry error = %v, want conflict", err)
	}
}

func TestControlPlaneCommandServiceChatHandlerRejectsCorruptBinaryPayload(t *testing.T) {
	calls := 0
	entry := &ControlPlaneCommandService{chat: chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		calls++
		return nil, nil
	})}
	for _, payload := range []string{
		`{"actor_user_id":"42","request":"%%%"}`,
		`{"actor_user_id":"42","request":"/w=="}`,
	} {
		if _, err := entry.handleChatSubmit(context.Background(), biz.CommandIntent{
			SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: json.RawMessage(payload),
		}); err == nil {
			t.Fatalf("corrupt payload was accepted: %s", payload)
		}
	}
	if calls != 0 {
		t.Fatalf("corrupt payloads reached chat handler %d times", calls)
	}
}

func TestControlPlaneCommandServiceChatHandlerRejectsUnknownAcknowledgmentStatus(t *testing.T) {
	for _, status := range []string{"", "running", "completed"} {
		t.Run(status, func(t *testing.T) {
			entry := &ControlPlaneCommandService{chat: chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
				return &chatv1.SubmitChatMessageResponse{Accepted: true, Status: status, MessageId: "message-1", TurnId: "turn-1"}, nil
			})}
			payload := mustEncodeChatCommandPayload(t, "42", &chatv1.SendChatMessageRequest{SessionId: "session-1", RequestId: "request-1"})
			_, err := entry.handleChatSubmit(context.Background(), biz.CommandIntent{
				SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: payload,
			})
			var handlerErr *biz.CommandHandlerError
			if !errors.As(err, &handlerErr) || handlerErr.Summary != "chat submission acknowledgment status is unsupported" {
				t.Fatalf("status %q error = %v, want safe failure", status, err)
			}
		})
	}
}

type chatCommandDispatchStore struct {
	biz.CommandStore
	dispatch    biz.CommandDispatch
	completeErr error
}

func (s *chatCommandDispatchStore) ValidateDispatch(_ context.Context, _ string, token string) (biz.CommandDispatch, bool, error) {
	dispatch := s.dispatch
	dispatch.Token = token
	return dispatch, true, nil
}

func (s *chatCommandDispatchStore) Complete(_ context.Context, _, _ string, result biz.CommandResult, _ biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
	if s.completeErr != nil {
		return biz.CommandReceipt{}, false, s.completeErr
	}
	receipt := s.dispatch.Receipt
	receipt.Status = biz.CommandStatusCompleted
	receipt.AggregateID = result.AggregateID
	return receipt, true, nil
}

func (s *chatCommandDispatchStore) Fail(_ context.Context, _, _, summary string, _ biz.CommandEventBuilder) (biz.CommandReceipt, bool, error) {
	receipt := s.dispatch.Receipt
	receipt.Status = biz.CommandStatusFailed
	receipt.Error = summary
	return receipt, true, nil
}

func TestControlPlaneCommandServiceChatRedeliveryAfterAckRequiresReconciliation(t *testing.T) {
	message := &chatv1.SendChatMessageRequest{SessionId: "session-1", RequestId: "request-1", Content: "hello"}
	payload := mustEncodeChatCommandPayload(t, "42", message)
	intent := biz.CommandIntent{SessionID: "session-1", RequestID: "request-1", Type: biz.CommandTypeChatSubmit, Payload: payload}
	intentJSON, err := intent.CanonicalJSON()
	if err != nil {
		t.Fatalf("canonicalize intent: %v", err)
	}
	receipt := biz.CommandReceipt{
		ID: "receipt-1", SessionID: intent.SessionID, RequestID: intent.RequestID, Type: intent.Type,
		Status: biz.CommandStatusAccepted, IntentJSON: intentJSON, RequestHash: biz.HashCommandIntent(intentJSON),
		IntentEventSeq: 1, DispatchAttempts: 1,
	}
	store := &chatCommandDispatchStore{
		dispatch:    biz.CommandDispatch{Receipt: receipt, Intent: intent, Token: "token-1"},
		completeErr: errors.New("crash before terminal commit"),
	}
	calls := 0
	entry := NewControlPlaneCommandService(biz.NewCommandService(store), chatCommandSubmitterFunc(func(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error) {
		calls++
		if calls == 1 {
			return &chatv1.SubmitChatMessageResponse{Accepted: true, Status: "accepted", MessageId: "message-1", TurnId: "turn-1"}, nil
		}
		return &chatv1.SubmitChatMessageResponse{Accepted: true, Status: "duplicate"}, nil
	}))
	if _, err := entry.commands.Dispatch(context.Background(), store.dispatch); err == nil {
		t.Fatal("first dispatch must expose terminal persistence failure")
	}
	redelivery := store.dispatch
	redelivery.Token = "token-2"
	redelivery.Receipt.DispatchAttempts = 2
	got, err := entry.commands.Dispatch(context.Background(), redelivery)
	if err != nil || got.Status != biz.CommandStatusFailed || got.Error != "duplicate chat submission requires reconciliation" || calls != 2 {
		t.Fatalf("redelivery: receipt=%+v calls=%d err=%v", got, calls, err)
	}
}
