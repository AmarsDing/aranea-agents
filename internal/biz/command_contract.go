package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"
)

const MaxCommandJSONBytes = 1 << 20

type CommandType string

const (
	CommandTypeChatSubmit      CommandType = "chat.submit"
	CommandTypeCodingTaskStart CommandType = "coding_task.start"
	CommandTypeApprovalDecide  CommandType = "approval.decide"
)

type CommandStatus string

const (
	CommandStatusAccepted  CommandStatus = "accepted"
	CommandStatusCompleted CommandStatus = "completed"
	CommandStatusFailed    CommandStatus = "failed"
	CommandStatusRejected  CommandStatus = "rejected"
)

var (
	ErrCommandReceiptConflict = apierror.Conflict("CONTROL_PLANE", "command receipt changed state or request id was reused")
	ErrCommandReceiptNotFound = apierror.NotFound("CONTROL_PLANE", "command receipt not found")
)

func CanTransitionCommandStatus(from, to CommandStatus) bool {
	return from == CommandStatusAccepted && (to == CommandStatusCompleted || to == CommandStatusFailed || to == CommandStatusRejected)
}

func (s CommandStatus) IsTerminal() bool {
	return s == CommandStatusCompleted || s == CommandStatusFailed || s == CommandStatusRejected
}

type CommandIntent struct {
	SessionID      string          `json:"session_id"`
	RequestID      string          `json:"request_id"`
	Type           CommandType     `json:"type"`
	AggregateID    string          `json:"aggregate_id,omitempty"`
	IdempotencyKey string          `json:"idempotency_key,omitempty"`
	Payload        json.RawMessage `json:"payload,omitempty"`
}

func (i CommandIntent) Canonicalize() CommandIntent {
	i.SessionID = strings.TrimSpace(i.SessionID)
	i.RequestID = strings.TrimSpace(i.RequestID)
	i.Type = CommandType(strings.TrimSpace(string(i.Type)))
	i.AggregateID = strings.TrimSpace(i.AggregateID)
	i.IdempotencyKey = strings.TrimSpace(i.IdempotencyKey)
	return i
}

func (i CommandIntent) Validate() error {
	i = i.Canonicalize()
	if i.SessionID == "" || len(i.SessionID) > 128 || i.RequestID == "" || len(i.RequestID) > 128 {
		return apierror.BadRequest("CONTROL_PLANE", "session_id and request_id are required and must be at most 128 bytes")
	}
	if i.Type == "" || len(i.Type) > 64 {
		return apierror.BadRequest("CONTROL_PLANE", "command type is required and must be at most 64 bytes")
	}
	if len(i.AggregateID) > 256 || len(i.IdempotencyKey) > 256 {
		return apierror.BadRequest("CONTROL_PLANE", "command aggregate and idempotency identifiers are too long")
	}
	if len(i.Payload) > MaxCommandJSONBytes {
		return apierror.BadRequest("CONTROL_PLANE", "command payload exceeds the size limit")
	}
	if len(i.Payload) > 0 && !json.Valid(i.Payload) {
		return apierror.BadRequest("CONTROL_PLANE", "command payload must be valid JSON")
	}
	return nil
}

func (i CommandIntent) CanonicalJSON() ([]byte, error) {
	i = i.Canonicalize()
	if err := i.Validate(); err != nil {
		return nil, err
	}
	if len(i.Payload) > 0 {
		normalized, err := normalizeCommandJSON(i.Payload)
		if err != nil {
			return nil, err
		}
		i.Payload = normalized
		if err := i.Validate(); err != nil {
			return nil, err
		}
	}
	encoded, err := json.Marshal(i)
	if err != nil {
		return nil, apierror.Wrap(err, apierror.CodeInternal, "CONTROL_PLANE")
	}
	return encoded, nil
}

func HashCommandIntent(intentJSON []byte) string {
	sum := sha256.Sum256(intentJSON)
	return hex.EncodeToString(sum[:])
}

func DecodeCommandIntent(intentJSON []byte) (CommandIntent, error) {
	var intent CommandIntent
	if err := json.Unmarshal(intentJSON, &intent); err != nil {
		return CommandIntent{}, apierror.Wrap(err, apierror.CodeInternal, "CONTROL_PLANE")
	}
	intent = intent.Canonicalize()
	if err := intent.Validate(); err != nil {
		return CommandIntent{}, err
	}
	return intent, nil
}

func normalizeCommandJSON(payload []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	value, err := decodeCommandJSONValue(decoder)
	if err != nil {
		return nil, apierror.BadRequest("CONTROL_PLANE", "command payload must be valid JSON without duplicate object keys")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, apierror.BadRequest("CONTROL_PLANE", "command payload must contain one JSON value")
	}
	normalized, err := json.Marshal(value)
	if err != nil {
		return nil, apierror.Wrap(err, apierror.CodeInternal, "CONTROL_PLANE")
	}
	return normalized, nil
}

func decodeCommandJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delim {
	case '{':
		object := make(map[string]any)
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("JSON object key is not a string")
			}
			if _, exists := object[key]; exists {
				return nil, errors.New("duplicate JSON object key")
			}
			value, err := decodeCommandJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
			if err != nil {
				return nil, err
			}
			return nil, errors.New("invalid JSON object terminator")
		}
		return object, nil
	case '[':
		array := make([]any, 0)
		for decoder.More() {
			value, err := decodeCommandJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		if end, err := decoder.Token(); err != nil || end != json.Delim(']') {
			if err != nil {
				return nil, err
			}
			return nil, errors.New("invalid JSON array terminator")
		}
		return array, nil
	default:
		return nil, errors.New("unexpected JSON delimiter")
	}
}

type CommandReceipt struct {
	ID               string        `json:"id"`
	SessionID        string        `json:"session_id"`
	RequestID        string        `json:"request_id"`
	RequestHash      string        `json:"request_hash,omitempty"`
	IntentJSON       []byte        `json:"-"`
	Type             CommandType   `json:"type"`
	AggregateID      string        `json:"aggregate_id,omitempty"`
	Status           CommandStatus `json:"status"`
	IntentEventSeq   int64         `json:"intent_event_seq"`
	ResultEventSeq   int64         `json:"result_event_seq,omitempty"`
	Error            string        `json:"error,omitempty"`
	DispatchAttempts int           `json:"dispatch_attempts"`
	AcceptedAt       time.Time     `json:"accepted_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
}

type CommandEventBuilder func(receipt CommandReceipt, seq int64) (EventDeliveryOutboxRow, error)

func BuildCommandEvent(receipt CommandReceipt, seq int64, result *CommandResult, errorSummary string) (EventDeliveryOutboxRow, error) {
	if receipt.ID == "" || receipt.SessionID == "" || seq <= 0 {
		return EventDeliveryOutboxRow{}, apierror.Internal("CONTROL_PLANE", "command event address is invalid")
	}
	if receipt.Status != CommandStatusAccepted && !receipt.Status.IsTerminal() {
		return EventDeliveryOutboxRow{}, apierror.Internal("CONTROL_PLANE", "command event status is invalid")
	}
	if result != nil {
		if err := result.Validate(); err != nil {
			return EventDeliveryOutboxRow{}, err
		}
	}
	eventID := "command:" + receipt.ID + ":" + string(receipt.Status)
	payload := struct {
		EventID        string         `json:"event_id"`
		ReceiptID      string         `json:"receipt_id"`
		SessionID      string         `json:"session_id"`
		RequestID      string         `json:"request_id"`
		Type           CommandType    `json:"type"`
		AggregateID    string         `json:"aggregate_id,omitempty"`
		Status         CommandStatus  `json:"status"`
		IntentEventSeq int64          `json:"intent_event_seq"`
		ResultEventSeq int64          `json:"result_event_seq,omitempty"`
		Result         *CommandResult `json:"result,omitempty"`
		Error          string         `json:"error,omitempty"`
	}{
		EventID: eventID, ReceiptID: receipt.ID, SessionID: receipt.SessionID,
		RequestID: receipt.RequestID, Type: receipt.Type, AggregateID: receipt.AggregateID,
		Status: receipt.Status, IntentEventSeq: receipt.IntentEventSeq,
		ResultEventSeq: receipt.ResultEventSeq, Result: result, Error: errorSummary,
	}
	envelope := struct {
		Type      string `json:"type"`
		Kind      string `json:"kind"`
		SessionID string `json:"session_id,omitempty"`
		EventID   string `json:"event_id,omitempty"`
		Payload   any    `json:"payload"`
	}{
		Type:      "v2_event",
		Kind:      "command." + string(receipt.Status),
		SessionID: receipt.SessionID,
		EventID:   eventID,
		Payload:   payload,
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return EventDeliveryOutboxRow{}, apierror.Wrap(err, apierror.CodeInternal, "CONTROL_PLANE")
	}
	// Intent payload stays in the receipt; critical events carry metadata and explicit results only.
	return EventDeliveryOutboxRow{
		SessionID: receipt.SessionID,
		Seq:       seq,
		EventID:   eventID,
		Kind:      "command." + string(receipt.Status),
		EntityID:  receipt.ID,
		Payload:   encoded,
		CreatedAt: time.Now().UTC(),
	}, nil
}

type CommandDispatch struct {
	Receipt CommandReceipt
	Intent  CommandIntent
	Token   string
}

type CommandResult struct {
	AggregateID string          `json:"aggregate_id,omitempty"`
	Payload     json.RawMessage `json:"payload,omitempty"`
}

func (r CommandResult) Validate() error {
	if len(r.AggregateID) > 256 {
		return apierror.BadRequest("CONTROL_PLANE", "command result aggregate identifier is too long")
	}
	if len(r.Payload) > MaxCommandJSONBytes {
		return apierror.BadRequest("CONTROL_PLANE", "command result payload exceeds the size limit")
	}
	if len(r.Payload) > 0 && !json.Valid(r.Payload) {
		return apierror.BadRequest("CONTROL_PLANE", "command result payload must be valid JSON")
	}
	return nil
}

type CommandHandlerError struct {
	Summary string
}

func (e *CommandHandlerError) Error() string {
	return e.Summary
}

func (e *CommandHandlerError) SafeSummary() string {
	return e.Summary
}

// CommandHandler effects must be idempotent by request ID. Only CommandHandlerError
// summaries are persisted; other errors are replaced with a generic failure.
type CommandHandler func(ctx context.Context, intent CommandIntent) (CommandResult, error)

// CommandReceiptStore persists command acceptance and fenced terminal transitions.
// Stability: stable
type CommandReceiptStore interface {
	Accept(ctx context.Context, intent CommandIntent, build CommandEventBuilder) (CommandReceipt, bool, error)
	Get(ctx context.Context, sessionID, requestID string) (CommandReceipt, error)
	GetByID(ctx context.Context, id string) (CommandReceipt, error)
	Complete(ctx context.Context, id, token string, result CommandResult, build CommandEventBuilder) (CommandReceipt, bool, error)
	Fail(ctx context.Context, id, token, errorSummary string, build CommandEventBuilder) (CommandReceipt, bool, error)
	Reject(ctx context.Context, id, errorSummary string, build CommandEventBuilder) (CommandReceipt, bool, error)
}

// CommandDispatchStore claims accepted commands with expiring ownership tokens.
// Stability: stable
type CommandDispatchStore interface {
	Claim(ctx context.Context, workerID string, types []CommandType, leaseTTL time.Duration, limit int) ([]CommandDispatch, error)
	ValidateDispatch(ctx context.Context, id, token string) (CommandDispatch, bool, error)
	Renew(ctx context.Context, id, token string, leaseTTL time.Duration) (bool, error)
}

type CommandStore interface {
	CommandReceiptStore
	CommandDispatchStore
}
