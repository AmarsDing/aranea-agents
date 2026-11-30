package service

import (
	"context"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

const defaultCommandDispatcherPollInterval = time.Second

type commandDispatchService interface {
	RegisteredTypes() []biz.CommandType
	Claim(ctx context.Context, workerID string, limit int) ([]biz.CommandDispatch, error)
	Dispatch(ctx context.Context, dispatch biz.CommandDispatch) (biz.CommandReceipt, error)
}

type CommandDispatcher struct {
	commands     commandDispatchService
	lg           loggateway.Logger
	pollInterval time.Duration
	workerID     string
	startOnce    sync.Once
	stateMu      sync.Mutex
	started      bool
	done         chan struct{}
}

func NewCommandDispatcher(commands *biz.CommandService, lg loggateway.Logger) *CommandDispatcher {
	if commands == nil {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &CommandDispatcher{
		commands:     commands,
		lg:           lg.With(loggateway.Domain("command_dispatcher")),
		pollInterval: defaultCommandDispatcherPollInterval,
		workerID:     resolveWorkerID(),
		done:         make(chan struct{}),
	}
}

func (d *CommandDispatcher) Start(ctx context.Context) {
	if d == nil || d.commands == nil || ctx.Err() != nil {
		return
	}
	types := d.commands.RegisteredTypes()
	if len(types) == 0 {
		d.lg.Info("command dispatcher not started: no handlers registered", loggateway.StepID("command.dispatcher"))
		return
	}
	d.startOnce.Do(func() {
		d.stateMu.Lock()
		d.started = true
		if d.done == nil {
			d.done = make(chan struct{})
		}
		d.stateMu.Unlock()
		d.lg.Info("command dispatcher starting",
			loggateway.StepID("command.dispatcher"),
			loggateway.Str("worker_id", d.workerID),
			loggateway.Int("command_types", len(types)),
			loggateway.Str("poll_interval", d.pollInterval.String()),
		)
		safego.Go(ctx, "command-dispatcher", func() {
			defer close(d.done)
			interval := d.pollInterval
			if interval <= 0 {
				interval = defaultCommandDispatcherPollInterval
			}
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				d.processOnce(ctx)
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		})
	})
}

func (d *CommandDispatcher) Done() <-chan struct{} {
	if d == nil {
		done := make(chan struct{})
		close(done)
		return done
	}
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	if !d.started {
		done := make(chan struct{})
		close(done)
		return done
	}
	return d.done
}

func (d *CommandDispatcher) Wait(ctx context.Context) error {
	select {
	case <-d.Done():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *CommandDispatcher) processOnce(ctx context.Context) {
	if d == nil || d.commands == nil || ctx.Err() != nil {
		return
	}
	if len(d.commands.RegisteredTypes()) == 0 {
		return
	}
	claims, err := d.commands.Claim(ctx, d.workerID, 1)
	if err != nil {
		if ctx.Err() == nil {
			d.lg.Warn("command claim failed", loggateway.StepID("command.dispatcher.claim"), loggateway.Err(err))
		}
		return
	}
	if len(claims) == 0 {
		return
	}
	dispatch := claims[0]
	receipt, err := d.commands.Dispatch(ctx, dispatch)
	if err != nil {
		if ctx.Err() == nil {
			d.lg.Warn("command dispatch failed",
				loggateway.StepID("command.dispatcher.dispatch"),
				loggateway.Str("receipt_id", dispatch.Receipt.ID),
				loggateway.Str("command_type", string(dispatch.Intent.Type)),
				loggateway.Int("dispatch_attempt", dispatch.Receipt.DispatchAttempts),
				loggateway.Err(err),
			)
		}
		return
	}
	d.lg.Info("command dispatch persisted",
		loggateway.StepID("command.dispatcher.dispatch"),
		loggateway.Str("receipt_id", receipt.ID),
		loggateway.Str("command_type", string(dispatch.Intent.Type)),
		loggateway.Str("status", string(receipt.Status)),
	)
}
