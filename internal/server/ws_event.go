package server

import (
	"context"
	"encoding/json"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/event/contract"
	"aranea-agents/pkg/loggateway"
)

const defaultOutboxReplayLimit = 100

// sendConnected sends the initial "connected" downstream message to a new connection.
func (s *WSServer) sendConnected(wc *wsConn, sessionID, lastEventID string) {
	subscribed := wc.subscribedChannels()
	msg := wsDownstream{
		Direction: "server_to_client",
		Channel:   "system",
		Type:      "connected",
		Payload: map[string]any{
			"session_id":          sessionID,
			"server_time":         time.Now().UTC().Format(time.RFC3339Nano),
			"subscribed_channels": subscribed,
			"last_event_id":       lastEventID,
		},
	}
	wc.sendSystemDownstream(msg)
}

// replayOutbox pushes durable critical v2_event frames missed since lastEventID
// (B-06). Session-scoped only; best-effort — failures are logged and ignored.
func (s *WSServer) replayOutbox(wc *wsConn, sessionID, lastEventID string) {
	if s == nil || s.outboxSweep.repo == nil || wc == nil || sessionID == "" || sessionID == "*" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var rows []biz.EventDeliveryOutboxRow
	meta := biz.EventOutboxReplayMetadata{CursorFound: true, SnapshotRequired: true}
	if replay, ok := s.outboxSweep.repo.(biz.EventOutboxReplayReader); ok {
		var err error
		rows, meta, err = replay.ReplayAfter(ctx, sessionID, lastEventID, 0, defaultOutboxReplayLimit)
		if err != nil {
			s.lg.Warn("WS outbox replay failed", loggateway.StepID("ws.outbox_replay"), loggateway.SessionID(sessionID), loggateway.Err(err))
			meta.SnapshotRequired = true
			rows = nil
		}
	} else if lastEventID != "" {
		var err error
		rows, err = s.outboxSweep.repo.ListAfter(ctx, sessionID, lastEventID, 0, defaultOutboxReplayLimit)
		if err != nil {
			s.lg.Warn("WS outbox replay failed", loggateway.StepID("ws.outbox_replay"), loggateway.SessionID(sessionID), loggateway.Err(err))
		}
	}
	if lastEventID == "" {
		rows = nil
		meta.SnapshotRequired = true
	}
	staged := true
	for _, row := range rows {
		if len(row.Payload) == 0 {
			continue
		}
		if !wc.queues.stageReplay(wsPriorityHigh, row.Payload) {
			s.lg.Warn("WS outbox replay stage failed",
				loggateway.StepID("ws.outbox_replay"),
				loggateway.SessionID(sessionID),
				loggateway.Str("event_id", row.EventID))
			meta.SnapshotRequired = true
			staged = false
			break
		}
	}
	if staged {
		wc.wakeWriter()
	}
	newestEventID := ""
	if len(rows) > 0 {
		newestEventID = rows[len(rows)-1].EventID
	}
	metadata, err := json.Marshal(wsDownstream{
		Direction: "server_to_client",
		Channel:   "system",
		Type:      "replay_complete",
		Payload: map[string]any{
			"session_id":        sessionID,
			"last_event_id":     lastEventID,
			"newest_event_id":   newestEventID,
			"oldest_seq":        meta.OldestSeq,
			"newest_seq":        meta.NewestSeq,
			"truncated":         meta.HasMore,
			"cursor_found":      meta.CursorFound,
			"snapshot_required": meta.SnapshotRequired,
		},
	})
	if err == nil {
		wc.queues.stageReplay(wsPriorityHigh, metadata)
	}
	wc.wakeWriter()
}

// setupEventSubscription subscribes the connection to the monitor bus and
// sets wc.unsubscribe. The v1 ActivityEventBus subscription was removed in
// Phase 3b-D Tier 4 — chat events now flow exclusively via the v2 EventBus
// (WSV2Subscriber → BroadcastToSession → conn priority queue).
//
// B-06: critical-event reconnect replay uses the durable outbox via
// replayOutbox (last_event_id); REST snapshot hydrate remains the fallback.
func (s *WSServer) setupEventSubscription(wc *wsConn, globalMode bool) <-chan contract.MonitorEvent {
	var monitorCh <-chan contract.MonitorEvent

	unsubAll := func() {}

	if s.monitorBus != nil {
		monOpts := contract.MonitorSubscribeOptions{
			BufferSize: 128,
			GlobalMode: globalMode,
		}
		if !globalMode {
			monOpts.SessionID = wc.sessionID
		}
		mCh, mUnsub := s.monitorBus.Subscribe(monOpts)
		monitorCh = mCh
		prev := unsubAll
		unsubAll = func() {
			prev()
			mUnsub()
		}
	}

	wc.unsubscribe = unsubAll

	return monitorCh
}
