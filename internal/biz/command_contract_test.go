package biz

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"aranea-agents/pkg/apierror"
)

func TestCommandStatusTransitions(t *testing.T) {
	tests := []struct {
		from CommandStatus
		to   CommandStatus
		want bool
	}{
		{CommandStatusAccepted, CommandStatusCompleted, true},
		{CommandStatusAccepted, CommandStatusFailed, true},
		{CommandStatusAccepted, CommandStatusRejected, true},
		{CommandStatusAccepted, CommandStatusAccepted, false},
		{CommandStatusCompleted, CommandStatusFailed, false},
		{CommandStatusFailed, CommandStatusCompleted, false},
		{CommandStatusRejected, CommandStatusAccepted, false},
		{"", CommandStatusCompleted, false},
		{CommandStatusAccepted, "unknown", false},
	}
	for _, tt := range tests {
		if got := CanTransitionCommandStatus(tt.from, tt.to); got != tt.want {
			t.Errorf("CanTransitionCommandStatus(%q, %q) = %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}
}

func TestCommandStatusTerminal(t *testing.T) {
	for _, status := range []CommandStatus{CommandStatusCompleted, CommandStatusFailed, CommandStatusRejected} {
		if !status.IsTerminal() {
			t.Errorf("%q must be terminal", status)
		}
	}
	for _, status := range []CommandStatus{CommandStatusAccepted, "", "unknown"} {
		if status.IsTerminal() {
			t.Errorf("%q must not be terminal", status)
		}
	}
}

func TestCommandIntentCanonicalize(t *testing.T) {
	intent := (CommandIntent{
		SessionID:      " session-1 ",
		RequestID:      " request-1 ",
		Type:           CommandType(" chat.submit "),
		AggregateID:    " turn-1 ",
		IdempotencyKey: " idem-1 ",
	}).Canonicalize()
	if intent.SessionID != "session-1" || intent.RequestID != "request-1" || intent.Type != "chat.submit" ||
		intent.AggregateID != "turn-1" || intent.IdempotencyKey != "idem-1" {
		t.Fatalf("unexpected canonical intent: %+v", intent)
	}
	if err := intent.Validate(); err != nil {
		t.Fatalf("valid intent rejected: %v", err)
	}
	if err := (CommandIntent{SessionID: "s"}).Validate(); !apierror.IsCode(err, apierror.CodeBadRequest) {
		t.Fatalf("missing request id must be bad request, got %v", err)
	}
	if err := (CommandIntent{SessionID: "s", RequestID: "r"}).Validate(); !apierror.IsCode(err, apierror.CodeBadRequest) {
		t.Fatalf("missing command type must be bad request, got %v", err)
	}
}

func TestCommandIntentCanonicalJSON(t *testing.T) {
	intent := CommandIntent{
		SessionID: "s", RequestID: "r", Type: CommandTypeChatSubmit,
		Payload: json.RawMessage(`{"z":[{"b":2,"a":1}],"n":1}`),
	}
	canonical, err := intent.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(canonical) != `{"session_id":"s","request_id":"r","type":"chat.submit","payload":{"n":1,"z":[{"a":1,"b":2}]}}` {
		t.Fatalf("unexpected canonical JSON: %s", canonical)
	}
	reordered := intent
	reordered.Payload = json.RawMessage(`{"n":1,"z":[{"a":1,"b":2}]}`)
	reorderedJSON, err := reordered.CanonicalJSON()
	if err != nil || !bytes.Equal(canonical, reorderedJSON) || HashCommandIntent(canonical) != HashCommandIntent(reorderedJSON) {
		t.Fatalf("reordered object keys changed identity: %s err=%v", reorderedJSON, err)
	}
	onePointZero := intent
	onePointZero.Payload = json.RawMessage(`{"z":[{"b":2,"a":1}],"n":1.0}`)
	onePointZeroJSON, err := onePointZero.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if HashCommandIntent(canonical) == HashCommandIntent(onePointZeroJSON) {
		t.Fatal("numeric spelling is part of the canonical request identity")
	}
}

func TestCommandIntentCanonicalJSONRejectsDuplicateKeys(t *testing.T) {
	for _, payload := range []string{
		`{"a":1,"a":2}`,
		`{"nested":[{"a":1,"a":2}]}`,
	} {
		intent := CommandIntent{SessionID: "s", RequestID: "r", Type: CommandTypeChatSubmit, Payload: json.RawMessage(payload)}
		if _, err := intent.CanonicalJSON(); !apierror.IsCode(err, apierror.CodeBadRequest) {
			t.Errorf("CanonicalJSON(%s) error = %v, want bad request", payload, err)
		}
	}
}

func TestCommandReceiptErrors(t *testing.T) {
	if !errors.Is(ErrCommandReceiptConflict, apierror.Conflict("CONTROL_PLANE", "")) {
		t.Fatal("receipt conflict must retain its API error code and domain")
	}
	if !errors.Is(ErrCommandReceiptNotFound, apierror.NotFound("CONTROL_PLANE", "")) {
		t.Fatal("receipt not-found must retain its API error code and domain")
	}
}

func TestCommandJSONBoundsAndResultValidation(t *testing.T) {
	oversized := json.RawMessage(`"` + string(bytes.Repeat([]byte("x"), MaxCommandJSONBytes)) + `"`)
	intent := CommandIntent{SessionID: "s", RequestID: "r", Type: CommandTypeChatSubmit, Payload: oversized}
	if err := intent.Validate(); !apierror.IsCode(err, apierror.CodeBadRequest) {
		t.Fatalf("oversized intent error = %v, want bad request", err)
	}
	if err := (CommandResult{Payload: oversized}).Validate(); !apierror.IsCode(err, apierror.CodeBadRequest) {
		t.Fatalf("oversized result error = %v, want bad request", err)
	}
	if err := (CommandResult{Payload: json.RawMessage(`{"broken":`)}).Validate(); !apierror.IsCode(err, apierror.CodeBadRequest) {
		t.Fatalf("malformed result error = %v, want bad request", err)
	}
}

func TestBuildCommandEventOmitsIntentPayload(t *testing.T) {
	receipt := CommandReceipt{
		ID: "receipt-1", SessionID: "s", RequestID: "r", Type: CommandTypeChatSubmit,
		AggregateID: "turn-1", Status: CommandStatusAccepted, IntentEventSeq: 7, ResultEventSeq: 8,
		IntentJSON: []byte(`{"payload":{"content":"secret prompt"}}`),
	}
	row, err := BuildCommandEvent(receipt, 7, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if row.EventID != "command:receipt-1:accepted" || row.Seq != 7 || row.SessionID != "s" {
		t.Fatalf("unexpected command event address: %+v", row)
	}
	if bytes.Contains(row.Payload, []byte("secret prompt")) {
		t.Fatal("command event must not contain the intent payload")
	}
	var envelope struct {
		Type      string `json:"type"`
		Kind      string `json:"kind"`
		SessionID string `json:"session_id"`
		EventID   string `json:"event_id"`
		Payload   struct {
			Status         string `json:"status"`
			ReceiptID      string `json:"receipt_id"`
			ResultEventSeq int64  `json:"result_event_seq"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(row.Payload, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Type != "v2_event" || envelope.Kind != "command.accepted" || envelope.SessionID != "s" || envelope.EventID != row.EventID {
		t.Fatalf("unexpected command event envelope: %+v", envelope)
	}
	if envelope.Payload.Status != string(CommandStatusAccepted) || envelope.Payload.ReceiptID != "receipt-1" || envelope.Payload.ResultEventSeq != 8 {
		t.Fatalf("unexpected command event payload: %s", row.Payload)
	}
}
