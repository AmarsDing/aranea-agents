package server

// ws_priority.go — MON-OPT-04: WebSocket 三优先级 send queue.
//
// Replaces the single wc.send channel with three priority lanes:
//   high   — alert.notify, mcp health, v2 terminal lifecycle (*.completed/failed/…) — BlockUpTo
//   normal — non-terminal v2 events, intent_pass, system msgs
//   low    — flow_log, log, usage.*
//
// writePump drains: all pending high → normal → low (round-robin low to avoid starvation).
// Drop policy:
//   high   block (configurable); if still full close connection so client reconnects
//   normal DropNewest + increment dropNormal counter
//   low    DropNewest + increment dropLow counter
//
// Every configurable interval, if any drops occurred since last report, a "monitor.backpressure"
// JSON frame is injected into the normal queue (never into low, in case low is clogged).

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"aranea-agents/internal/conf"
	"aranea-agents/internal/event"
	"aranea-agents/internal/event/contract"
)

// wsPriority classifies a send-queue priority for downstream WS messages.
type wsPriority int

const (
	wsPriorityHigh   wsPriority = 0
	wsPriorityNormal wsPriority = 1
	wsPriorityLow    wsPriority = 2
)

// wsMonitorEventPriority returns the send-queue priority for a monitor event type.
func wsMonitorEventPriority(t contract.MonitorEventType) wsPriority {
	switch t {
	case contract.MonitorEventTypeAlertNotify,
		contract.MonitorEventTypeMCPHealthAlert:
		return wsPriorityHigh
	case contract.MonitorEventTypeFlowLog,
		contract.MonitorEventTypeLog:
		return wsPriorityLow
	default:
		return wsPriorityNormal
	}
}

const (
	wsReplayFrameLimit = defaultOutboxReplayLimit + 1 // rows plus replay_complete
	wsReplayLiveLimit  = 1024
)

// connQueues holds the three priority channels and drop counters for one WS connection.
type connQueues struct {
	high   chan []byte
	normal chan []byte
	low    chan []byte

	// Replay and live frames received during the reconnect barrier are buffered
	// in separate bounded FIFOs: replayStaged holds historical outbox rows plus
	// replay_complete (always drained first), while replayLiveWait holds live
	// session frames arriving during the outbox DB query (drained only after
	// finishReplay clears replaying and replayStaged is empty).
	replayMu       sync.Mutex
	replaying      bool
	replayStaged   []replayFrame
	replayLiveWait []replayFrame

	dropNormal atomic.Uint64
	dropLow    atomic.Uint64
	dropHigh   atomic.Uint64 // connection-close events; usually 0

	// flow is the per-connection flow-log emitter (system domain), created
	// once in newWSConn and reused for ws read/parse/send flow logs. Nil in
	// tests that hand-build wsConn.
	flow *event.TraceEmitter
	// onLaneDrop fires when a normal/low lane drops a message (buffer full).
	// Wired in newWSConn; emits the throttled system.ws.send_drop flow log.
	onLaneDrop func(prio wsPriority)
}

func newConnQueues(cfg conf.RuntimeWSConfig) *connQueues {
	highCap := cfg.HighCap
	if highCap <= 0 {
		highCap = 64
	}
	normalCap := cfg.NormalCap
	if normalCap <= 0 {
		normalCap = 128
	}
	lowCap := cfg.LowCap
	if lowCap <= 0 {
		lowCap = 256
	}
	return &connQueues{
		high:   make(chan []byte, highCap),
		normal: make(chan []byte, normalCap),
		low:    make(chan []byte, lowCap),
	}
}

// flowEmitter returns the per-connection flow emitter, or nil when the
// connection was built without one (tests).
func (q *connQueues) flowEmitter() *event.TraceEmitter {
	if q == nil {
		return nil
	}
	return q.flow
}

// reportLaneDrop notifies the onLaneDrop hook (if wired) about a dropped
// message in the given lane. Called with no locks held; the hook throttles.
func (q *connQueues) reportLaneDrop(prio wsPriority) {
	if q.onLaneDrop != nil {
		q.onLaneDrop(prio)
	}
}

// enqueue routes data to the correct priority lane.
// For high priority: blocks up to cfg.HighBlockTimeout; returns false if the connection
// should be closed (caller must close the channel to signal writePump to exit).
func (q *connQueues) enqueue(cfg conf.RuntimeWSConfig, priority wsPriority, data []byte) (ok bool) {
	switch priority {
	case wsPriorityHigh:
		select {
		case q.high <- data:
			return true
		default:
		}
		// high is full: block with timeout
		timer := time.NewTimer(cfg.HighBlockTimeout)
		defer timer.Stop()
		select {
		case q.high <- data:
			return true
		case <-timer.C:
			q.dropHigh.Add(1)
			return false // caller should close connection
		}
	case wsPriorityNormal:
		select {
		case q.normal <- data:
		default:
			q.dropNormal.Add(1)
			q.reportLaneDrop(wsPriorityNormal)
		}
		return true
	default: // wsPriorityLow
		select {
		case q.low <- data:
		default:
			q.dropLow.Add(1)
			q.reportLaneDrop(wsPriorityLow)
		}
		return true
	}
}

// stageReplay appends a durable replay frame (or its metadata barrier) to the
// bounded replay FIFO. Replay has a fixed row budget separate from live frames,
// so live traffic can never crowd out historical outbox rows or replay_complete.
func (q *connQueues) stageReplay(priority wsPriority, payload []byte) bool {
	q.replayMu.Lock()
	defer q.replayMu.Unlock()
	if len(q.replayStaged) >= wsReplayFrameLimit {
		return false
	}
	q.replayStaged = append(q.replayStaged, replayFrame{priority: priority, payload: payload})
	return true
}

// enqueueReplayAware buffers live session events while replay is in progress.
// The separate replayLiveWait slice keeps live frames strictly behind
// replay_complete and enforces wsReplayLiveLimit independently of outbox rows.
func (q *connQueues) enqueueReplayAware(cfg conf.RuntimeWSConfig, priority wsPriority, payload []byte) bool {
	q.replayMu.Lock()
	if q.replaying {
		if len(q.replayLiveWait) >= wsReplayLiveLimit {
			q.replayMu.Unlock()
			return false
		}
		q.replayLiveWait = append(q.replayLiveWait, replayFrame{priority: priority, payload: payload})
		q.replayMu.Unlock()
		return true
	}
	q.replayMu.Unlock()
	return q.enqueue(cfg, priority, payload)
}

// drainReplay returns the next frame from the reconnect barrier.
// When hold=true and ok=false, replay is still in progress and the caller must
// not drain normal priority lanes ahead of replay_complete.
func (q *connQueues) drainReplay() (frame replayFrame, ok bool, hold bool) {
	q.replayMu.Lock()
	defer q.replayMu.Unlock()
	if len(q.replayStaged) > 0 {
		frame = q.replayStaged[0]
		q.replayStaged[0] = replayFrame{}
		q.replayStaged = q.replayStaged[1:]
		if len(q.replayStaged) == 0 {
			q.replayStaged = nil
		}
		return frame, true, false
	}
	if q.replaying {
		return replayFrame{}, false, true
	}
	if len(q.replayLiveWait) > 0 {
		frame = q.replayLiveWait[0]
		q.replayLiveWait[0] = replayFrame{}
		q.replayLiveWait = q.replayLiveWait[1:]
		if len(q.replayLiveWait) == 0 {
			q.replayLiveWait = nil
		}
		return frame, true, false
	}
	return replayFrame{}, false, false
}

// enqueueSystem routes a system-generated (non-Bus) message to the normal queue.
func (q *connQueues) enqueueSystem(data []byte) {
	select {
	case q.normal <- data:
	default:
		q.dropNormal.Add(1)
		q.reportLaneDrop(wsPriorityNormal)
	}
}

// drainOnce returns the next message to send, prioritising high > normal > low.
// It drains up to cfg.LowDrainPerLoop low-priority messages per outer loop iteration.
// Returns nil if all queues are empty.
func (q *connQueues) drainSelect() (data []byte, priority wsPriority, ok bool) {
	// The reconnect barrier is strictly ordered: staged outbox rows + replay_complete
	// drain first, then live frames buffered during replay, then normal priority lanes.
	if frame, ok, hold := q.drainReplay(); ok {
		return frame.payload, frame.priority, true
	} else if hold {
		return nil, wsPriorityLow, false
	}
	// Always drain high first.
	select {
	case d, open := <-q.high:
		return d, wsPriorityHigh, open
	default:
	}
	// Then normal.
	select {
	case d, open := <-q.normal:
		return d, wsPriorityNormal, open
	default:
	}
	// Then low.
	select {
	case d, open := <-q.low:
		return d, wsPriorityLow, open
	default:
	}
	return nil, wsPriorityLow, false
}

// backpressurePayload builds the monitor.backpressure JSON frame.
func (q *connQueues) backpressurePayload(windowSecs int) []byte {
	droppedNormal := q.dropNormal.Swap(0)
	droppedLow := q.dropLow.Swap(0)
	droppedHigh := q.dropHigh.Load()
	if droppedNormal+droppedLow+droppedHigh == 0 {
		return nil
	}
	msg := map[string]any{
		"direction": "server_to_client",
		"channel":   "system",
		"type":      "monitor.backpressure",
		"payload": map[string]any{
			"dropped_high":   droppedHigh,
			"dropped_normal": droppedNormal,
			"dropped_low":    droppedLow,
			"window_seconds": windowSecs,
			"advice":         "reduce subscribed channels or pause non-critical streams",
		},
	}
	data, _ := json.Marshal(msg)
	return data
}
