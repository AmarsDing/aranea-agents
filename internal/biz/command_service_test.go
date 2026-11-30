package biz

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aranea-agents/pkg/apierror"
)

type commandServiceFakeStore struct {
	acceptFn   func(context.Context, CommandIntent, CommandEventBuilder) (CommandReceipt, bool, error)
	getFn      func(context.Context, string, string) (CommandReceipt, error)
	getByIDFn  func(context.Context, string) (CommandReceipt, error)
	claimFn    func(context.Context, string, []CommandType, time.Duration, int) ([]CommandDispatch, error)
	validateFn func(context.Context, string, string) (CommandDispatch, bool, error)
	renewFn    func(context.Context, string, string, time.Duration) (bool, error)
	completeFn func(context.Context, string, string, CommandResult, CommandEventBuilder) (CommandReceipt, bool, error)
	failFn     func(context.Context, string, string, string, CommandEventBuilder) (CommandReceipt, bool, error)
	rejectFn   func(context.Context, string, string, CommandEventBuilder) (CommandReceipt, bool, error)
}

func (f *commandServiceFakeStore) Accept(ctx context.Context, intent CommandIntent, build CommandEventBuilder) (CommandReceipt, bool, error) {
	if f.acceptFn == nil {
		return CommandReceipt{}, false, apierror.Internal("TEST", "unexpected Accept")
	}
	return f.acceptFn(ctx, intent, build)
}

func (f *commandServiceFakeStore) Get(ctx context.Context, sessionID, requestID string) (CommandReceipt, error) {
	if f.getFn == nil {
		return CommandReceipt{}, apierror.Internal("TEST", "unexpected Get")
	}
	return f.getFn(ctx, sessionID, requestID)
}

func (f *commandServiceFakeStore) GetByID(ctx context.Context, id string) (CommandReceipt, error) {
	if f.getByIDFn == nil {
		return CommandReceipt{}, apierror.Internal("TEST", "unexpected GetByID")
	}
	return f.getByIDFn(ctx, id)
}

func (f *commandServiceFakeStore) Claim(ctx context.Context, workerID string, types []CommandType, leaseTTL time.Duration, limit int) ([]CommandDispatch, error) {
	if f.claimFn == nil {
		return nil, apierror.Internal("TEST", "unexpected Claim")
	}
	return f.claimFn(ctx, workerID, types, leaseTTL, limit)
}

func (f *commandServiceFakeStore) ValidateDispatch(ctx context.Context, id, token string) (CommandDispatch, bool, error) {
	if f.validateFn != nil {
		return f.validateFn(ctx, id, token)
	}
	dispatch := commandServiceTestDispatch()
	if id != dispatch.Receipt.ID {
		return CommandDispatch{}, false, nil
	}
	dispatch.Token = token
	return dispatch, true, nil
}

func (f *commandServiceFakeStore) Renew(ctx context.Context, id, token string, leaseTTL time.Duration) (bool, error) {
	if f.renewFn == nil {
		return false, apierror.Internal("TEST", "unexpected Renew")
	}
	return f.renewFn(ctx, id, token, leaseTTL)
}

func (f *commandServiceFakeStore) Complete(ctx context.Context, id, token string, result CommandResult, build CommandEventBuilder) (CommandReceipt, bool, error) {
	if f.completeFn == nil {
		return CommandReceipt{}, false, apierror.Internal("TEST", "unexpected Complete")
	}
	return f.completeFn(ctx, id, token, result, build)
}

func (f *commandServiceFakeStore) Fail(ctx context.Context, id, token, summary string, build CommandEventBuilder) (CommandReceipt, bool, error) {
	if f.failFn == nil {
		return CommandReceipt{}, false, apierror.Internal("TEST", "unexpected Fail")
	}
	return f.failFn(ctx, id, token, summary, build)
}

func (f *commandServiceFakeStore) Reject(ctx context.Context, id, summary string, build CommandEventBuilder) (CommandReceipt, bool, error) {
	if f.rejectFn == nil {
		return CommandReceipt{}, false, apierror.Internal("TEST", "unexpected Reject")
	}
	return f.rejectFn(ctx, id, summary, build)
}

func commandServiceTestDispatch() CommandDispatch {
	intent := CommandIntent{
		SessionID: "session-1", RequestID: "request-1", Type: CommandTypeChatSubmit,
		AggregateID: "turn-1", IdempotencyKey: "idem-1", Payload: json.RawMessage(`{"content":"hello"}`),
	}
	intentJSON, err := intent.CanonicalJSON()
	if err != nil {
		panic(err)
	}
	return CommandDispatch{
		Receipt: CommandReceipt{
			ID: "receipt-1", SessionID: intent.SessionID, RequestID: intent.RequestID,
			RequestHash: HashCommandIntent(intentJSON), IntentJSON: intentJSON,
			Type: intent.Type, AggregateID: intent.AggregateID, Status: CommandStatusAccepted,
			IntentEventSeq: 1, DispatchAttempts: 1,
		},
		Intent: intent,
		Token:  "token-1",
	}
}

func TestCommandServiceSubmitCommitsBeforeDispatchAndRejectsUnsupported(t *testing.T) {
	var handlerCalls atomic.Int32
	var acceptCalls atomic.Int32
	duplicate := false
	receipt := CommandReceipt{ID: "receipt-1", SessionID: "session-1", RequestID: "request-1", Type: CommandTypeChatSubmit, Status: CommandStatusAccepted}
	store := &commandServiceFakeStore{acceptFn: func(_ context.Context, intent CommandIntent, build CommandEventBuilder) (CommandReceipt, bool, error) {
		acceptCalls.Add(1)
		if handlerCalls.Load() != 0 {
			t.Fatal("handler ran before Accept returned")
		}
		if build == nil {
			t.Fatal("Accept received no event builder")
		}
		intent = intent.Canonicalize()
		if intent.SessionID != "session-1" || intent.RequestID != "request-1" {
			t.Fatalf("unexpected intent: %+v", intent)
		}
		return receipt, duplicate, nil
	}}
	svc := NewCommandService(store)
	svc.RegisterHandler(CommandTypeChatSubmit, func(context.Context, CommandIntent) (CommandResult, error) {
		handlerCalls.Add(1)
		return CommandResult{}, nil
	})
	intent := CommandIntent{SessionID: " session-1 ", RequestID: " request-1 ", Type: CommandType(" chat.submit ")}
	got, err := svc.Submit(context.Background(), intent)
	if err != nil || got.ID != receipt.ID || handlerCalls.Load() != 0 {
		t.Fatalf("Submit: receipt=%+v handlerCalls=%d err=%v", got, handlerCalls.Load(), err)
	}
	duplicate = true
	got, err = svc.Submit(context.Background(), intent)
	if err != nil || got.ID != receipt.ID || acceptCalls.Load() != 2 || handlerCalls.Load() != 0 {
		t.Fatalf("duplicate Submit: receipt=%+v acceptCalls=%d handlerCalls=%d err=%v", got, acceptCalls.Load(), handlerCalls.Load(), err)
	}

	unsupported := NewCommandService(store)
	if _, err := unsupported.Submit(context.Background(), CommandIntent{SessionID: "s", RequestID: "r", Type: CommandTypeApprovalDecide}); !errors.Is(err, ErrCommandTypeUnsupported) {
		t.Fatalf("unsupported Submit error = %v", err)
	}
	if acceptCalls.Load() != 2 {
		t.Fatalf("unsupported command reached Accept: calls=%d", acceptCalls.Load())
	}
}

func TestCommandServiceHandlerRegistrationAndTypedClaim(t *testing.T) {
	store := &commandServiceFakeStore{claimFn: func(_ context.Context, workerID string, types []CommandType, leaseTTL time.Duration, limit int) ([]CommandDispatch, error) {
		if workerID != "worker-1" || limit != 1 || leaseTTL != defaultCommandLeaseTTL {
			t.Fatalf("unexpected claim: worker=%q types=%v leaseTTL=%v limit=%d", workerID, types, leaseTTL, limit)
		}
		want := []CommandType{CommandTypeApprovalDecide, CommandTypeChatSubmit}
		if !reflect.DeepEqual(types, want) {
			t.Fatalf("claim types = %v, want %v", types, want)
		}
		return []CommandDispatch{commandServiceTestDispatch()}, nil
	}}
	svc := NewCommandService(store)
	svc.RegisterHandler(CommandTypeChatSubmit, func(context.Context, CommandIntent) (CommandResult, error) { return CommandResult{}, nil })
	svc.RegisterHandler(CommandTypeApprovalDecide, func(context.Context, CommandIntent) (CommandResult, error) { return CommandResult{}, nil })
	claims, err := svc.Claim(context.Background(), "worker-1", 1)
	if err != nil || len(claims) != 1 {
		t.Fatalf("Claim: claims=%+v err=%v", claims, err)
	}

	empty := NewCommandService(store)
	claims, err = empty.Claim(context.Background(), "worker-1", 1)
	if err != nil || len(claims) != 0 {
		t.Fatalf("empty registry claim: claims=%+v err=%v", claims, err)
	}
}

func TestCommandServiceRegisterHandlerRejectsDuplicates(t *testing.T) {
	svc := NewCommandService(&commandServiceFakeStore{})
	handler := func(context.Context, CommandIntent) (CommandResult, error) { return CommandResult{}, nil }
	svc.RegisterHandler(CommandTypeChatSubmit, handler)
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate registration must panic")
		}
	}()
	svc.RegisterHandler(CommandTypeChatSubmit, handler)
}

func TestCommandServiceDispatchCompletesWithResult(t *testing.T) {
	dispatch := commandServiceTestDispatch()
	dispatch.Intent.Type = CommandType(" chat.submit ")
	var completed CommandReceipt
	store := &commandServiceFakeStore{completeFn: func(_ context.Context, id, token string, result CommandResult, build CommandEventBuilder) (CommandReceipt, bool, error) {
		if id != dispatch.Receipt.ID || token != dispatch.Token || result.AggregateID != "task-9" || string(result.Payload) != `{"ok":true}` || build == nil {
			t.Fatalf("unexpected Complete: id=%q token=%q result=%+v", id, token, result)
		}
		completed = dispatch.Receipt
		completed.Status = CommandStatusCompleted
		completed.AggregateID = result.AggregateID
		completed.ResultEventSeq = 2
		return completed, true, nil
	}}
	svc := NewCommandService(store)
	svc.leaseTTL = time.Hour
	svc.RegisterHandler(dispatch.Intent.Type, func(_ context.Context, intent CommandIntent) (CommandResult, error) {
		if intent.RequestID != dispatch.Intent.RequestID {
			t.Fatalf("handler intent = %+v", intent)
		}
		return CommandResult{AggregateID: " task-9 ", Payload: json.RawMessage(`{"ok":true}`)}, nil
	})
	got, err := svc.Dispatch(context.Background(), dispatch)
	if err != nil || got.Status != CommandStatusCompleted || got.ResultEventSeq != 2 {
		t.Fatalf("Dispatch: receipt=%+v err=%v", got, err)
	}
}

func TestCommandServiceDispatchPersistsSafeFailureAndRecoversPanic(t *testing.T) {
	for _, tc := range []struct {
		name    string
		handler CommandHandler
		want    string
	}{
		{"safe error", func(context.Context, CommandIntent) (CommandResult, error) {
			return CommandResult{}, &CommandHandlerError{Summary: "provider rejected command"}
		}, "provider rejected command"},
		{"unsafe error", func(context.Context, CommandIntent) (CommandResult, error) {
			return CommandResult{}, errors.New("provider rejected secret prompt")
		}, "command handler failed"},
		{"panic", func(context.Context, CommandIntent) (CommandResult, error) { panic("sensitive panic value") }, "command handler panicked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dispatch := commandServiceTestDispatch()
			var failed CommandReceipt
			store := &commandServiceFakeStore{failFn: func(_ context.Context, id, token, summary string, build CommandEventBuilder) (CommandReceipt, bool, error) {
				if id != dispatch.Receipt.ID || token != dispatch.Token || summary != tc.want || build == nil {
					t.Fatalf("unexpected Fail: id=%q token=%q summary=%q", id, token, summary)
				}
				failed = dispatch.Receipt
				failed.Status = CommandStatusFailed
				failed.Error = summary
				return failed, true, nil
			}}
			svc := NewCommandService(store)
			svc.leaseTTL = time.Hour
			svc.RegisterHandler(dispatch.Intent.Type, tc.handler)
			got, err := svc.Dispatch(context.Background(), dispatch)
			if err != nil || got.Status != CommandStatusFailed || got.Error != tc.want {
				t.Fatalf("Dispatch: receipt=%+v err=%v", got, err)
			}
			if strings.Contains(got.Error, "sensitive") || strings.Contains(got.Error, "secret prompt") {
				t.Fatal("handler details leaked into command failure")
			}
		})
	}
}

func TestCommandServiceDispatchRejectsOffAddressClaims(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*CommandDispatch)
	}{
		{"session", func(d *CommandDispatch) { d.Intent.SessionID = "other" }},
		{"request", func(d *CommandDispatch) { d.Intent.RequestID = "other" }},
		{"type", func(d *CommandDispatch) { d.Intent.Type = CommandTypeCodingTaskStart }},
		{"aggregate", func(d *CommandDispatch) { d.Intent.AggregateID = "other" }},
		{"receipt status", func(d *CommandDispatch) { d.Receipt.Status = CommandStatusCompleted }},
		{"receipt id", func(d *CommandDispatch) { d.Receipt.ID = "" }},
		{"token", func(d *CommandDispatch) { d.Token = "" }},
		{"intent seq", func(d *CommandDispatch) { d.Receipt.IntentEventSeq = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dispatch := commandServiceTestDispatch()
			tc.mutate(&dispatch)
			var handlerCalls atomic.Int32
			store := &commandServiceFakeStore{}
			svc := NewCommandService(store)
			svc.RegisterHandler(CommandTypeChatSubmit, func(context.Context, CommandIntent) (CommandResult, error) {
				handlerCalls.Add(1)
				return CommandResult{}, nil
			})
			if _, err := svc.Dispatch(context.Background(), dispatch); !errors.Is(err, ErrCommandDispatchInvalid) {
				t.Fatalf("off-address Dispatch error = %v", err)
			}
			if handlerCalls.Load() != 0 {
				t.Fatal("off-address command reached handler")
			}
		})
	}
}

func TestCommandServiceDispatchPreflightFencesStaleAndMutatedCommands(t *testing.T) {
	for _, tc := range []struct {
		name       string
		mutate     func(*CommandDispatch)
		validateFn func(context.Context, string, string) (CommandDispatch, bool, error)
		want       error
	}{
		{
			name: "expired or reclaimed lease",
			validateFn: func(context.Context, string, string) (CommandDispatch, bool, error) {
				return CommandDispatch{}, false, nil
			},
			want: ErrCommandDispatchLeaseLost,
		},
		{
			name: "payload changed after claim",
			mutate: func(dispatch *CommandDispatch) {
				dispatch.Intent.Payload = json.RawMessage(`{"content":"changed"}`)
				intentJSON, err := dispatch.Intent.CanonicalJSON()
				if err != nil {
					panic(err)
				}
				dispatch.Receipt.IntentJSON = intentJSON
				dispatch.Receipt.RequestHash = HashCommandIntent(intentJSON)
			},
			validateFn: func(context.Context, string, string) (CommandDispatch, bool, error) {
				dispatch := commandServiceTestDispatch()
				return dispatch, true, nil
			},
			want: ErrCommandDispatchInvalid,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dispatch := commandServiceTestDispatch()
			if tc.mutate != nil {
				tc.mutate(&dispatch)
			}
			var handlerCalls atomic.Int32
			store := &commandServiceFakeStore{validateFn: tc.validateFn}
			svc := NewCommandService(store)
			svc.RegisterHandler(dispatch.Intent.Type, func(context.Context, CommandIntent) (CommandResult, error) {
				handlerCalls.Add(1)
				return CommandResult{}, nil
			})
			if _, err := svc.Dispatch(context.Background(), dispatch); !errors.Is(err, tc.want) {
				t.Fatalf("Dispatch error = %v, want %v", err, tc.want)
			}
			if handlerCalls.Load() != 0 {
				t.Fatal("stale or mutated command reached handler")
			}
		})
	}
}

func TestCommandServiceDispatchInvalidResultPersistsTerminalFailure(t *testing.T) {
	dispatch := commandServiceTestDispatch()
	var handlerCalls atomic.Int32
	var completeCalls atomic.Int32
	store := &commandServiceFakeStore{failFn: func(_ context.Context, id, token, summary string, build CommandEventBuilder) (CommandReceipt, bool, error) {
		if id != dispatch.Receipt.ID || token != dispatch.Token || summary != "command handler returned an invalid result" {
			t.Fatalf("unexpected Fail: id=%q token=%q summary=%q", id, token, summary)
		}
		receipt := dispatch.Receipt
		receipt.Status = CommandStatusFailed
		receipt.Error = summary
		return receipt, true, nil
	}, completeFn: func(context.Context, string, string, CommandResult, CommandEventBuilder) (CommandReceipt, bool, error) {
		completeCalls.Add(1)
		return CommandReceipt{}, false, nil
	}}
	svc := NewCommandService(store)
	svc.RegisterHandler(dispatch.Intent.Type, func(context.Context, CommandIntent) (CommandResult, error) {
		handlerCalls.Add(1)
		return CommandResult{Payload: json.RawMessage(`{"broken":`)}, nil
	})
	got, err := svc.Dispatch(context.Background(), dispatch)
	if err != nil || got.Status != CommandStatusFailed || handlerCalls.Load() != 1 || completeCalls.Load() != 0 {
		t.Fatalf("invalid result Dispatch: receipt=%+v handlerCalls=%d completeCalls=%d err=%v", got, handlerCalls.Load(), completeCalls.Load(), err)
	}
}

func TestCommandServiceDispatchRejectsMissingHandler(t *testing.T) {
	dispatch := commandServiceTestDispatch()
	svc := NewCommandService(&commandServiceFakeStore{})
	if _, err := svc.Dispatch(context.Background(), dispatch); !errors.Is(err, ErrCommandTypeUnsupported) {
		t.Fatalf("missing handler Dispatch error = %v", err)
	}
}

func TestCommandServiceDispatchLeaseFailureCancelsWithoutTerminalWrite(t *testing.T) {
	for _, tc := range []struct {
		name      string
		renew     func(context.Context, string, string, time.Duration) (bool, error)
		wantCause bool
	}{
		{"lease lost", func(context.Context, string, string, time.Duration) (bool, error) { return false, nil }, false},
		{"renew error", func(context.Context, string, string, time.Duration) (bool, error) {
			return false, errors.New("database unavailable")
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dispatch := commandServiceTestDispatch()
			started := make(chan struct{})
			var terminalCalls atomic.Int32
			store := &commandServiceFakeStore{
				renewFn: tc.renew,
				completeFn: func(context.Context, string, string, CommandResult, CommandEventBuilder) (CommandReceipt, bool, error) {
					terminalCalls.Add(1)
					return CommandReceipt{}, false, nil
				},
				failFn: func(context.Context, string, string, string, CommandEventBuilder) (CommandReceipt, bool, error) {
					terminalCalls.Add(1)
					return CommandReceipt{}, false, nil
				},
			}
			svc := NewCommandService(store)
			svc.leaseTTL = time.Second
			svc.heartbeatInterval = 5 * time.Millisecond
			svc.renewTimeout = 20 * time.Millisecond
			svc.RegisterHandler(dispatch.Intent.Type, func(ctx context.Context, _ CommandIntent) (CommandResult, error) {
				close(started)
				<-ctx.Done()
				return CommandResult{}, ctx.Err()
			})
			_, err := svc.Dispatch(context.Background(), dispatch)
			if !errors.Is(err, ErrCommandDispatchLeaseLost) || terminalCalls.Load() != 0 {
				t.Fatalf("lease-loss Dispatch: err=%v terminalCalls=%d", err, terminalCalls.Load())
			}
			if tc.wantCause && !strings.Contains(err.Error(), "database unavailable") {
				t.Fatalf("renew cause missing from error: %v", err)
			}
		})
	}
}

func TestCommandServiceDispatchParentCancellationDoesNotFailCommand(t *testing.T) {
	dispatch := commandServiceTestDispatch()
	started := make(chan struct{})
	var terminalCalls atomic.Int32
	store := &commandServiceFakeStore{
		completeFn: func(context.Context, string, string, CommandResult, CommandEventBuilder) (CommandReceipt, bool, error) {
			terminalCalls.Add(1)
			return CommandReceipt{}, false, nil
		},
		failFn: func(context.Context, string, string, string, CommandEventBuilder) (CommandReceipt, bool, error) {
			terminalCalls.Add(1)
			return CommandReceipt{}, false, nil
		},
	}
	svc := NewCommandService(store)
	svc.leaseTTL = time.Hour
	svc.RegisterHandler(dispatch.Intent.Type, func(ctx context.Context, _ CommandIntent) (CommandResult, error) {
		close(started)
		<-ctx.Done()
		return CommandResult{}, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(20*time.Millisecond, cancel)
	defer timer.Stop()
	_, err := svc.Dispatch(ctx, dispatch)
	if !errors.Is(err, context.Canceled) || terminalCalls.Load() != 0 {
		t.Fatalf("canceled Dispatch: err=%v terminalCalls=%d", err, terminalCalls.Load())
	}
}

func TestCommandServiceDispatchRedeliveryRequiresIdempotentHandler(t *testing.T) {
	dispatch := commandServiceTestDispatch()
	var mu sync.Mutex
	invocations := make(map[string]int)
	effects := make(map[string]int)
	var completeCalls atomic.Int32
	store := &commandServiceFakeStore{completeFn: func(_ context.Context, _, _ string, _ CommandResult, _ CommandEventBuilder) (CommandReceipt, bool, error) {
		if completeCalls.Add(1) == 1 {
			return CommandReceipt{}, false, errors.New("crash before terminal commit")
		}
		receipt := dispatch.Receipt
		receipt.Status = CommandStatusCompleted
		return receipt, true, nil
	}}
	svc := NewCommandService(store)
	svc.leaseTTL = time.Hour
	svc.RegisterHandler(dispatch.Intent.Type, func(_ context.Context, intent CommandIntent) (CommandResult, error) {
		mu.Lock()
		invocations[intent.RequestID]++
		if effects[intent.RequestID] == 0 {
			effects[intent.RequestID]++
		}
		mu.Unlock()
		return CommandResult{}, nil
	})
	if _, err := svc.Dispatch(context.Background(), dispatch); err == nil {
		t.Fatal("first dispatch must expose terminal persistence failure")
	}
	redelivery := dispatch
	redelivery.Token = "token-2"
	redelivery.Receipt.DispatchAttempts = 2
	got, err := svc.Dispatch(context.Background(), redelivery)
	if err != nil || got.Status != CommandStatusCompleted {
		t.Fatalf("redelivery: receipt=%+v err=%v", got, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if invocations[dispatch.Intent.RequestID] != 2 || effects[dispatch.Intent.RequestID] != 1 {
		t.Fatalf("handler invocations = %d, effective effects = %d; want 2/1", invocations[dispatch.Intent.RequestID], effects[dispatch.Intent.RequestID])
	}
}
