package biz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/safego"
)

const (
	defaultCommandLeaseTTL     = 30 * time.Second
	defaultCommandRenewTimeout = 5 * time.Second
	commandTerminalTimeout     = 10 * time.Second
)

var (
	ErrCommandTypeUnsupported   = apierror.FailedPrecondition("CONTROL_PLANE", "command type has no registered handler")
	ErrCommandDispatchInvalid   = apierror.Internal("CONTROL_PLANE", "command dispatch does not match its receipt")
	ErrCommandDispatchLeaseLost = apierror.Conflict("CONTROL_PLANE", "command dispatch lease was lost")
	errCommandHandlerPanic      = errors.New("command handler panicked")
)

type CommandService struct {
	store             CommandStore
	mu                sync.RWMutex
	handlers          map[CommandType]CommandHandler
	leaseTTL          time.Duration
	heartbeatInterval time.Duration
	renewTimeout      time.Duration
}

func NewCommandService(store CommandStore) *CommandService {
	if store == nil {
		return nil
	}
	return &CommandService{
		store:    store,
		handlers: make(map[CommandType]CommandHandler),
		leaseTTL: defaultCommandLeaseTTL,
	}
}

func (s *CommandService) RegisterHandler(commandType CommandType, handler CommandHandler) {
	if s == nil {
		return
	}
	commandType = CommandType(strings.TrimSpace(string(commandType)))
	if commandType == "" || len(commandType) > 64 || handler == nil {
		panic("command handler registration requires a type and handler")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.handlers[commandType]; exists {
		panic(fmt.Sprintf("command handler already registered for %q", commandType))
	}
	s.handlers[commandType] = handler
}

func (s *CommandService) RegisteredTypes() []CommandType {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	types := make([]CommandType, 0, len(s.handlers))
	for commandType := range s.handlers {
		types = append(types, commandType)
	}
	s.mu.RUnlock()
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	return types
}

func (s *CommandService) Submit(ctx context.Context, intent CommandIntent) (CommandReceipt, error) {
	if s == nil || s.store == nil {
		return CommandReceipt{}, apierror.Unavailable("CONTROL_PLANE", "command service unavailable")
	}
	intent = intent.Canonicalize()
	if err := intent.Validate(); err != nil {
		return CommandReceipt{}, err
	}
	if _, err := intent.CanonicalJSON(); err != nil {
		return CommandReceipt{}, err
	}
	if s.handler(intent.Type) == nil {
		return CommandReceipt{}, ErrCommandTypeUnsupported
	}
	receipt, _, err := s.store.Accept(ctx, intent, func(receipt CommandReceipt, seq int64) (EventDeliveryOutboxRow, error) {
		return BuildCommandEvent(receipt, seq, nil, "")
	})
	return receipt, err
}

func (s *CommandService) Get(ctx context.Context, sessionID, requestID string) (CommandReceipt, error) {
	if s == nil || s.store == nil {
		return CommandReceipt{}, apierror.Unavailable("CONTROL_PLANE", "command service unavailable")
	}
	return s.store.Get(ctx, sessionID, requestID)
}

func (s *CommandService) Claim(ctx context.Context, workerID string, limit int) ([]CommandDispatch, error) {
	if s == nil || s.store == nil {
		return nil, apierror.Unavailable("CONTROL_PLANE", "command service unavailable")
	}
	types := s.RegisteredTypes()
	if len(types) == 0 {
		return nil, nil
	}
	return s.store.Claim(ctx, workerID, types, s.leaseDuration(), limit)
}

func (s *CommandService) Dispatch(ctx context.Context, dispatch CommandDispatch) (CommandReceipt, error) {
	if s == nil || s.store == nil {
		return CommandReceipt{}, apierror.Unavailable("CONTROL_PLANE", "command service unavailable")
	}
	dispatch.Intent = dispatch.Intent.Canonicalize()
	if err := s.validateDispatch(dispatch); err != nil {
		return CommandReceipt{}, err
	}
	handler := s.handler(dispatch.Intent.Type)
	if handler == nil {
		return CommandReceipt{}, ErrCommandTypeUnsupported
	}
	if err := ctx.Err(); err != nil {
		return dispatch.Receipt, err
	}
	owned, ok, err := s.store.ValidateDispatch(ctx, dispatch.Receipt.ID, dispatch.Token)
	if err != nil {
		return dispatch.Receipt, err
	}
	if !ok {
		return dispatch.Receipt, ErrCommandDispatchLeaseLost
	}
	canonicalJSON, _ := dispatch.Intent.CanonicalJSON()
	if owned.Token != dispatch.Token || owned.Receipt.ID != dispatch.Receipt.ID || !bytes.Equal(owned.Receipt.IntentJSON, canonicalJSON) {
		return dispatch.Receipt, ErrCommandDispatchInvalid
	}
	dispatch = owned

	execCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	lease := &commandDispatchLease{}
	stopHeartbeat := s.startHeartbeat(execCtx, dispatch, cancel, lease)
	result, handlerErr := invokeCommandHandler(handler, execCtx, dispatch.Intent)
	stopHeartbeat()
	if leaseErr := lease.err(); leaseErr != nil {
		return dispatch.Receipt, leaseErr
	}
	if err := ctx.Err(); err != nil {
		return dispatch.Receipt, err
	}

	terminalCtx, terminalCancel := context.WithTimeout(ctx, commandTerminalTimeout)
	defer terminalCancel()
	if handlerErr != nil {
		receipt, _, err := s.store.Fail(terminalCtx, dispatch.Receipt.ID, dispatch.Token, commandHandlerFailureSummary(handlerErr), func(receipt CommandReceipt, seq int64) (EventDeliveryOutboxRow, error) {
			return BuildCommandEvent(receipt, seq, nil, receipt.Error)
		})
		return receipt, err
	}
	result.AggregateID = strings.TrimSpace(result.AggregateID)
	if err := result.Validate(); err != nil {
		receipt, _, persistErr := s.store.Fail(terminalCtx, dispatch.Receipt.ID, dispatch.Token, "command handler returned an invalid result", func(receipt CommandReceipt, seq int64) (EventDeliveryOutboxRow, error) {
			return BuildCommandEvent(receipt, seq, nil, receipt.Error)
		})
		return receipt, persistErr
	}
	receipt, _, err := s.store.Complete(terminalCtx, dispatch.Receipt.ID, dispatch.Token, result, func(receipt CommandReceipt, seq int64) (EventDeliveryOutboxRow, error) {
		return BuildCommandEvent(receipt, seq, &result, receipt.Error)
	})
	return receipt, err
}

func (s *CommandService) handler(commandType CommandType) CommandHandler {
	s.mu.RLock()
	handler := s.handlers[commandType]
	s.mu.RUnlock()
	return handler
}

func (s *CommandService) validateDispatch(dispatch CommandDispatch) error {
	intent := dispatch.Intent.Canonicalize()
	receipt := dispatch.Receipt
	token := strings.TrimSpace(dispatch.Token)
	canonicalJSON, err := intent.CanonicalJSON()
	if err != nil {
		return ErrCommandDispatchInvalid
	}
	if receipt.ID == "" || token == "" || receipt.Status != CommandStatusAccepted || receipt.IntentEventSeq <= 0 || receipt.DispatchAttempts <= 0 ||
		receipt.RequestHash != HashCommandIntent(canonicalJSON) || !bytes.Equal(receipt.IntentJSON, canonicalJSON) ||
		receipt.SessionID != intent.SessionID || receipt.RequestID != intent.RequestID || receipt.Type != intent.Type || receipt.AggregateID != intent.AggregateID {
		return ErrCommandDispatchInvalid
	}
	return nil
}

func (s *CommandService) leaseDuration() time.Duration {
	if s.leaseTTL <= 0 {
		return defaultCommandLeaseTTL
	}
	return s.leaseTTL
}

func (s *CommandService) startHeartbeat(ctx context.Context, dispatch CommandDispatch, cancel context.CancelFunc, lease *commandDispatchLease) func() {
	interval := s.heartbeatInterval
	if interval <= 0 {
		interval = s.leaseDuration() / 3
	}
	if interval <= 0 {
		interval = time.Millisecond
	}
	timeout := s.renewTimeout
	if timeout <= 0 {
		timeout = defaultCommandRenewTimeout
	}
	if timeout > interval {
		timeout = interval
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	var once sync.Once
	safego.Go(ctx, "command.dispatch.heartbeat."+dispatch.Receipt.ID, func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stop:
				return
			case <-ticker.C:
			}
			renewCtx, renewCancel := context.WithTimeout(ctx, timeout)
			renewed, err := s.store.Renew(renewCtx, dispatch.Receipt.ID, dispatch.Token, s.leaseDuration())
			renewCancel()
			if err != nil || !renewed {
				lease.lose(err)
				cancel()
				return
			}
		}
	})
	return func() {
		once.Do(func() { close(stop) })
		<-done
	}
}

type commandDispatchLease struct {
	mu    sync.Mutex
	lost  bool
	cause error
}

func (l *commandDispatchLease) lose(cause error) {
	l.mu.Lock()
	if !l.lost {
		l.lost = true
		l.cause = cause
	}
	l.mu.Unlock()
}

func (l *commandDispatchLease) err() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.lost {
		return nil
	}
	if l.cause != nil {
		return ErrCommandDispatchLeaseLost.WithCause(l.cause)
	}
	return ErrCommandDispatchLeaseLost
}

func commandHandlerFailureSummary(err error) string {
	if errors.Is(err, errCommandHandlerPanic) {
		return errCommandHandlerPanic.Error()
	}
	var safe interface{ SafeSummary() string }
	if errors.As(err, &safe) {
		if summary := strings.TrimSpace(safe.SafeSummary()); summary != "" {
			return summary
		}
	}
	return "command handler failed"
}

func invokeCommandHandler(handler CommandHandler, ctx context.Context, intent CommandIntent) (result CommandResult, err error) {
	defer func() {
		if recover() != nil {
			result = CommandResult{}
			err = errCommandHandlerPanic
		}
	}()
	return handler(ctx, intent)
}
