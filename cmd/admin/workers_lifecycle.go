package main

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"aranea-agents/pkg/safego"

	"github.com/go-kratos/kratos/v2/log"
)

const (
	// shutdownForceExit exceeds the 30s AfterStop budget (15s post-readiness +
	// 15s command dispatcher) plus 5s background worker drain so the force-exit
	// guard never preempts graceful teardown.
	shutdownForceExit            = 40 * time.Second
	backgroundWorkerDrainTimeout = 5 * time.Second
)

// workerGroup tracks background worker goroutines started by main() so
// shutdown can perform a bounded drain before closing downstream resources.
type workerGroup struct {
	wg sync.WaitGroup
}

func newWorkerGroup() *workerGroup {
	return &workerGroup{}
}

func (g *workerGroup) Go(ctx context.Context, name string, fn func()) {
	if g == nil {
		safego.Go(ctx, name, fn)
		return
	}
	g.wg.Add(1)
	safego.Go(ctx, name, func() {
		defer g.wg.Done()
		fn()
	})
}

// Wait blocks until all tracked worker goroutines exit or timeout elapses.
// Returns true when all goroutines drained cleanly before the deadline.
func (g *workerGroup) Wait(timeout time.Duration) bool {
	if g == nil {
		return true
	}
	done := make(chan struct{})
	safego.Go(context.Background(), "worker.drain_wait", func() {
		g.wg.Wait()
		close(done)
	})
	if timeout <= 0 {
		<-done
		return true
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

// installSignalHandler sets up OS signal handling for graceful shutdown.
func installSignalHandler(
	stopBackgroundWorkers func(),
	app interface{ Stop() error },
	logger log.Logger,
) {
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	safego.Go(context.Background(), "admin.signal_handler", func() {
		defer signal.Stop(ch)
		runShutdownSignalLoop(ch, stopBackgroundWorkers, app, logger, shutdownForceExit, os.Exit)
	})
}

func runShutdownSignalLoop(
	ch <-chan os.Signal,
	stopBackgroundWorkers func(),
	app interface{ Stop() error },
	logger log.Logger,
	forceExitTimeout time.Duration,
	exitFn func(int),
) {
	sig, ok := <-ch
	if !ok {
		return
	}
	logger.Log(log.LevelInfo, "msg", "shutdown signal received", "signal", sig.String())

	// Start force-exit timer and second-signal listener BEFORE any teardown runs
	// so hung shutdown steps can always be interrupted. Stop app (servers/AfterStop)
	// BEFORE stopping background workers/PluginRuntime/appctx so in-flight requests
	// finish cleanly before shared runtime resources are torn down.
	forceTimer := time.NewTimer(forceExitTimeout)
	defer forceTimer.Stop()

	stopDone := make(chan struct{})
	safego.Go(context.Background(), "admin.app_stop", func() {
		defer close(stopDone)
		if app != nil {
			if err := app.Stop(); err != nil {
				logger.Log(log.LevelWarn, "msg", "app stop error", "error", err.Error())
			}
		}
		if stopBackgroundWorkers != nil {
			stopBackgroundWorkers()
		}
	})

	for {
		select {
		case <-stopDone:
			return
		case sig2, ok := <-ch:
			if !ok {
				return
			}
			logger.Log(log.LevelWarn, "msg", "interrupt — forcing exit", "signal", sig2.String())
			exitFn(130)
			return
		case <-forceTimer.C:
			logger.Log(log.LevelWarn, "msg", "graceful shutdown timeout — forcing exit", "timeout", forceExitTimeout.String())
			exitFn(130)
			return
		}
	}
}
