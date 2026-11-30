package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	chatv1 "aranea-agents/api/kratos/chat/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/ctxuser"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type chatCommandSubmitter interface {
	SubmitChatMessage(context.Context, *chatv1.SendChatMessageRequest) (*chatv1.SubmitChatMessageResponse, error)
}

type chatCommandPayload struct {
	ActorUserID string          `json:"actor_user_id"`
	Request     json.RawMessage `json:"request"`
}

func encodeChatCommandPayload(actorUserID string, request *chatv1.SendChatMessageRequest) ([]byte, error) {
	requestBytes, err := proto.Marshal(request)
	if err != nil {
		return nil, err
	}
	requestJSON, err := json.Marshal(requestBytes)
	if err != nil {
		return nil, err
	}
	return json.Marshal(chatCommandPayload{ActorUserID: actorUserID, Request: requestJSON})
}

func decodeChatCommandPayload(payload []byte) (string, *chatv1.SendChatMessageRequest, error) {
	var stored chatCommandPayload
	if err := json.Unmarshal(payload, &stored); err != nil {
		return "", nil, err
	}
	rawRequest := bytes.TrimSpace(stored.Request)
	if len(rawRequest) == 0 || bytes.Equal(rawRequest, []byte("null")) {
		return "", nil, errors.New("chat command request is missing")
	}
	request := &chatv1.SendChatMessageRequest{}
	if rawRequest[0] == '"' {
		var requestBytes []byte
		if err := json.Unmarshal(rawRequest, &requestBytes); err != nil {
			return "", nil, err
		}
		if err := proto.Unmarshal(requestBytes, request); err != nil {
			return "", nil, err
		}
	} else {
		if err := protojson.Unmarshal(rawRequest, request); err != nil {
			return "", nil, err
		}
	}
	return stored.ActorUserID, request, nil
}

type chatCommandResult struct {
	Status    string `json:"status"`
	MessageID string `json:"message_id,omitempty"`
	TurnID    string `json:"turn_id,omitempty"`
}

type ControlPlaneCommandService struct {
	commands *biz.CommandService
	chat     chatCommandSubmitter
}

func NewControlPlaneCommandService(commands *biz.CommandService, chat chatCommandSubmitter) *ControlPlaneCommandService {
	if commands == nil || chat == nil {
		return nil
	}
	svc := &ControlPlaneCommandService{commands: commands, chat: chat}
	commands.RegisterHandler(biz.CommandTypeChatSubmit, svc.handleChatSubmit)
	return svc
}

func (s *ControlPlaneCommandService) SubmitChat(ctx context.Context, req *chatv1.SendChatMessageRequest) (biz.CommandReceipt, error) {
	if s == nil || s.commands == nil || s.chat == nil {
		return biz.CommandReceipt{}, apierror.Unavailable("CONTROL_PLANE", "command service unavailable")
	}
	if req == nil {
		return biz.CommandReceipt{}, apierror.BadRequest("CONTROL_PLANE", "chat request is required")
	}
	sessionID := strings.TrimSpace(req.GetSessionId())
	requestID := strings.TrimSpace(req.GetRequestId())
	if sessionID == "" || requestID == "" {
		return biz.CommandReceipt{}, apierror.BadRequest("CONTROL_PLANE", "session_id and request_id are required")
	}
	actorUserID, err := commandActorUserID(ctx)
	if err != nil {
		return biz.CommandReceipt{}, err
	}
	message := proto.Clone(req).(*chatv1.SendChatMessageRequest)
	message.SessionId = sessionID
	message.RequestId = requestID
	payload, err := encodeChatCommandPayload(actorUserID, message)
	if err != nil {
		return biz.CommandReceipt{}, apierror.Wrap(err, apierror.CodeInternal, "CONTROL_PLANE")
	}
	receipt, err := s.commands.Submit(ctx, biz.CommandIntent{
		SessionID: sessionID,
		RequestID: requestID,
		Type:      biz.CommandTypeChatSubmit,
		Payload:   payload,
	})
	if err == nil || !errors.Is(err, biz.ErrCommandReceiptConflict) {
		return receipt, err
	}
	existing, getErr := s.commands.Get(ctx, sessionID, requestID)
	if getErr != nil || !chatCommandIntentMatches(existing.IntentJSON, actorUserID, message) {
		return receipt, err
	}
	return existing, nil
}

func chatCommandIntentMatches(intentJSON []byte, actorUserID string, request *chatv1.SendChatMessageRequest) bool {
	intent, err := biz.DecodeCommandIntent(intentJSON)
	if err != nil || intent.Type != biz.CommandTypeChatSubmit {
		return false
	}
	storedActor, storedRequest, err := decodeChatCommandPayload(intent.Payload)
	if err != nil || storedActor != actorUserID {
		return false
	}
	return proto.Equal(storedRequest, request)
}

func (s *ControlPlaneCommandService) handleChatSubmit(ctx context.Context, intent biz.CommandIntent) (biz.CommandResult, error) {
	if s == nil || s.chat == nil {
		return biz.CommandResult{}, apierror.Unavailable("CONTROL_PLANE", "chat command handler unavailable")
	}
	if intent.Type != biz.CommandTypeChatSubmit {
		return biz.CommandResult{}, biz.ErrCommandTypeUnsupported
	}
	actorUserID, request, err := decodeChatCommandPayload(intent.Payload)
	if err != nil {
		return biz.CommandResult{}, &biz.CommandHandlerError{Summary: "invalid chat command payload"}
	}
	actorUserID = strings.TrimSpace(actorUserID)
	if actorUserID == "" || actorUserID == ctxuser.DefaultUserID || len(actorUserID) > 128 ||
		request.GetSessionId() != intent.SessionID || request.GetRequestId() != intent.RequestID {
		return biz.CommandResult{}, &biz.CommandHandlerError{Summary: "invalid chat command payload"}
	}
	response, err := s.chat.SubmitChatMessage(ctxuser.WithUserID(ctx, actorUserID), request)
	if err != nil {
		return biz.CommandResult{}, err
	}
	if response == nil || !response.GetAccepted() {
		return biz.CommandResult{}, &biz.CommandHandlerError{Summary: "chat submission was not accepted"}
	}
	status := strings.ToLower(strings.TrimSpace(response.GetStatus()))
	if status == "duplicate" {
		return biz.CommandResult{}, &biz.CommandHandlerError{Summary: "duplicate chat submission requires reconciliation"}
	}
	if status != "accepted" && status != "queued" {
		return biz.CommandResult{}, &biz.CommandHandlerError{Summary: "chat submission acknowledgment status is unsupported"}
	}
	aggregateID := strings.TrimSpace(response.GetTurnId())
	if aggregateID == "" {
		aggregateID = strings.TrimSpace(response.GetMessageId())
	}
	if aggregateID == "" {
		return biz.CommandResult{}, &biz.CommandHandlerError{Summary: "chat submission acknowledgment is incomplete"}
	}
	resultJSON, err := json.Marshal(chatCommandResult{
		Status:    strings.TrimSpace(response.GetStatus()),
		MessageID: strings.TrimSpace(response.GetMessageId()),
		TurnID:    strings.TrimSpace(response.GetTurnId()),
	})
	if err != nil {
		return biz.CommandResult{}, apierror.Wrap(err, apierror.CodeInternal, "CONTROL_PLANE")
	}
	return biz.CommandResult{AggregateID: aggregateID, Payload: resultJSON}, nil
}

// The dispatcher outlives the request, so the trusted actor must travel with the persisted intent.
func commandActorUserID(ctx context.Context) (string, error) {
	principal, ok := auth.FromContext(ctx)
	if !ok || principal == nil || principal.UserID <= 0 {
		return "", apierror.Unauthorized("CONTROL_PLANE", "authenticated user required")
	}
	return strconv.FormatInt(principal.UserID, 10), nil
}
