package server

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"aranea-agents/internal/biz"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

// WSV2Subscriber listens on a v2 EventBus and forwards events to WS clients
// subscribed to a given spirit_session_id.
//
// Each v2 Event is wrapped in a wsEnvelope{Type:"v2_event"} before being pushed
// to the hub. The v2 frontend consumes the envelope's payload directly; the
// legacy v1 push path (ActivityEvent via activityEventPump) was removed in
// Phase 3b-D Tier 4, so "v2_event" is the only chat-event envelope on the wire.
//
// Phase 1: created and tested standalone (not wired via Wire). Production
// wiring will be done in a follow-up once V2Bus is injected into the Wire
// graph. See docs/superpowers/plans/2026-07-02-llm-activity-ordering-phase1.md
// Task 16.
type WSV2Subscriber struct {
	bus       biz.EventBus
	hub       WSMessageBroadcaster
	lg        loggateway.Logger
	cancel    context.CancelFunc
	cancelSub func()
	wg        sync.WaitGroup
}

// WSMessageBroadcaster is the minimal interface to push raw bytes to WS clients
// subscribed to a given spirit session.
// Implemented by *WSServer.BroadcastToSession and the test fakeHub.
type WSMessageBroadcaster interface {
	BroadcastToSession(spiritSessionID string, msg []byte)
	// BroadcastCriticalToSession delivers terminal lifecycle events on the
	// high-priority WS lane (BlockUpTo; close conn on timeout). B-06.
	BroadcastCriticalToSession(spiritSessionID string, msg []byte)
}

// NewWSV2Subscriber constructs and starts a subscriber goroutine.
// The caller must call Close to stop the goroutine and avoid leaks.
// A nil logger is replaced with a Noop logger.
//
// Subscribe is called synchronously in the constructor so that events
// published after NewWSV2Subscriber returns are not missed (avoids the
// pub/sub race where Publish fires before Subscribe registers).
func NewWSV2Subscriber(bus biz.EventBus, hub WSMessageBroadcaster, lg loggateway.Logger) *WSV2Subscriber {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	// Subscribe synchronously so we don't miss events published between
	// constructor return and goroutine startup.
	ch, cancelSub := bus.Subscribe(biz.EventSubscribeOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	s := &WSV2Subscriber{
		bus:       bus,
		hub:       hub,
		lg:        lg.With(loggateway.Domain("ws_v2_subscriber")),
		cancel:    cancel,
		cancelSub: cancelSub,
	}
	s.wg.Add(1)
	// 红线 #13：订阅转发 goroutine 走 safego，panic recover + 告警而非静默断流。
	safego.Go(ctx, "ws-v2-subscriber", func() { s.run(ctx, ch) })
	return s
}

// run is the subscriber loop: drains the bus channel and forwards each event.
func (s *WSV2Subscriber) run(ctx context.Context, ch <-chan biz.Event) {
	defer s.wg.Done()
	defer s.cancelSub()
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			s.forward(e)
		}
	}
}

// forward serializes the v2 Event as JSON and pushes to the WS hub
// (broadcasting to clients subscribed to the event's SpiritSessionID).
//
// The domain event is first mapped to its explicit wire type (ws_v2_wire.go)
// so the on-the-wire protocol is decoupled from the domain model. Events
// without a wire mapping are dropped (fail-closed) with a warning, rather
// than leaking domain internals via default marshaling.
func (s *WSV2Subscriber) forward(e biz.Event) {
	sessionID := e.SpiritSessionID()
	payload, err := v2EventPayloadToWire(e)
	if err != nil {
		s.lg.Warn("ws v2 event has no wire mapping, dropped",
			loggateway.Str("kind", string(e.EventKind())), loggateway.Err(err))
		return
	}
	envelope := wsEnvelope{
		Type:      "v2_event",
		Kind:      string(e.EventKind()),
		SessionID: sessionID,
		Payload:   payload,
	}
	// B-06: critical frames carry a stable event_id matching the durable outbox
	// cursor. The seq is the Sequencer-assigned delivery seq (shared per-session
	// counter), written back onto the event by insertCriticalOutbox BEFORE bus
	// fanout — so live frames and reconnect replays are identical and the client
	// last_event_id cursor only advances on outbox-replayable frames (H1 fix,
	// 2026-10-18). Frames without a delivery seq (not yet outbox-inserted, or
	// non-critical) intentionally carry no event_id.
	if de, ok := e.(biz.DeliverySeqEvent); ok {
		if seq := de.DeliverySeqValue(); seq > 0 {
			envelope.EventID = biz.DeliveryEventID(e, seq)
		}
	}
	msg, err := json.Marshal(envelope)
	if err != nil {
		s.lg.Warn("ws v2 marshal failed",
			loggateway.Str("kind", string(e.EventKind())), loggateway.Err(err))
		return
	}
	// B-06: critical lifecycle events use the high-priority lane so they are
	// not DropNewest'd when the normal queue is saturated.
	if biz.IsCriticalDeliveryEvent(e) {
		s.hub.BroadcastCriticalToSession(sessionID, msg)
		return
	}
	s.hub.BroadcastToSession(sessionID, msg)
}

// Close stops the subscriber goroutine and waits for it to exit.
// Idempotent: safe to call multiple times (cancel + cancelSub are safe to call
// multiple times per context spec).
func (s *WSV2Subscriber) Close() error {
	s.cancel()
	s.cancelSub()
	s.wg.Wait()
	return nil
}

// wsEnvelope is the wire format for v2 events on the WS channel.
//
// SessionID is duplicated at the envelope root so global (session_id=*)
// subscribers can route without digging into unexported spiritSessionID
// fields inside the payload (E2E-P1-06).
//
// The v2 frontend consumes `payload` directly. The v1 ActivityEvent push path
// (activityEventPump in the removed ws_io_pump.go) was retired in Phase 3b-D
// Tier 4; only "v2_event" envelopes carry chat events now.
type wsEnvelope struct {
	Type      string `json:"type"`                 // 恒为 "v2_event"（v1 推送路径已于 Phase 3b-D Tier 4 移除）
	Kind      string `json:"kind"`                 // EventKind value (e.g. "task.created")
	SessionID string `json:"session_id,omitempty"` // SpiritSessionID for routing
	EventID   string `json:"event_id,omitempty"`   // B-06 outbox cursor for reconnect replay
	Payload   any    `json:"payload"`              // wire payload (see ws_v2_wire.go)
}

// BroadcastToSession enqueues a raw message to all WS connections subscribed to
// the given session. Implements WSMessageBroadcaster for *WSServer.
//
// Non-terminal / system messages use the normal lane (DropNewest under load).
// Global monitor connections (session_id=*) receive a content-degraded frame
// (S-7): payload content fields are stripped, only ids/status/seq remain.
func (s *WSServer) BroadcastToSession(sessionID string, msg []byte) {
	if s == nil || s.store == nil {
		return
	}
	var globalMsg []byte
	if sessionID != "*" && s.store.countGlobalMonitorConns() > 0 {
		globalMsg = redactGlobalMonitorFrame(msg)
	}
	s.store.forEachConnForSessionSplit(sessionID,
		func(wc *wsConn) {
			wc.enqueueReplayAware(s.wsConfig(), wsPriorityNormal, msg)
			wc.wakeWriter()
		},
		func(wc *wsConn) {
			if globalMsg == nil {
				return
			}
			wc.queues.enqueueSystem(globalMsg)
			wc.wakeWriter()
		},
	)
}

// BroadcastCriticalToSession delivers terminal lifecycle events on the high
// priority lane (BlockUpTo). If the high queue still times out, the connection
// is closed so the client reconnects and hydrates authoritative state (B-06).
// Global monitor connections receive the degraded frame (S-7).
func (s *WSServer) BroadcastCriticalToSession(sessionID string, msg []byte) {
	if s == nil || s.store == nil {
		return
	}
	cfg := s.wsConfig()
	var globalMsg []byte
	if sessionID != "*" && s.store.countGlobalMonitorConns() > 0 {
		globalMsg = redactGlobalMonitorFrame(msg)
	}
	s.store.forEachConnForSessionSplit(sessionID,
		func(wc *wsConn) {
			if ok := wc.enqueueReplayAware(s.wsConfig(), wsPriorityHigh, msg); !ok {
				s.lg.With(loggateway.SessionID(sessionID)).Warn("WebSocket 高优先级队列超时，关闭连接",
					loggateway.StepID("ws.critical_queue_timeout"))
				wc.closeSend()
				return
			}
			wc.wakeWriter()
		},
		func(wc *wsConn) {
			if globalMsg == nil {
				return
			}
			if ok := wc.queues.enqueue(cfg, wsPriorityHigh, globalMsg); !ok {
				s.lg.With(loggateway.SessionID(sessionID)).Warn("WebSocket 高优先级队列超时，关闭连接",
					loggateway.StepID("ws.critical_queue_timeout"))
				wc.closeSend()
				return
			}
			wc.wakeWriter()
		},
	)
}

// globalMonitorDenylist lists normalized (lowercase, no underscores) payload
// field names that carry user-authored or model-generated free text. Frames
// fanned out to global monitor connections (session_id=*, admin JWT) must not
// expose these fields (S-7), whether emitted in PascalCase entity structs or
// snake_case Meta maps.
var globalMonitorDenylist = map[string]struct{}{
	"usermessage":   {}, // task user text / user_message meta
	"content":       {}, // step / streaming chunk content
	"deltachunk":    {}, // step.streaming incremental text/reasoning delta
	"reasoning":     {}, // step reasoning
	"toolargs":      {}, // tool call arguments
	"toolresult":    {}, // tool result payload
	"toolerrorcode": {}, // tool error text (failStep writes err.Error())
	"output":        {}, // member report / plan step output
	"inputpreview":  {}, // user prompt preview in orchestration_status / team_run
	"outputpreview": {}, // output_preview meta
	"error":         {}, // error strings can echo user content
	"errormessage":  {}, // error_message meta
	"message":       {}, // heartbeat / notice / error message text
	"description":   {}, // plan step description
	"label":         {}, // plan/graph node label
	"teamsummary":   {}, // team_summary meta
	"summary":       {}, // step/task/approval summary text
	"title":         {}, // task/session/approval title text
	"matchreason":   {}, // memory recall match_reason meta
	"reason":        {}, // free-text reason meta
}

func isGlobalMonitorDeniedKey(k string) bool {
	norm := strings.ToLower(strings.ReplaceAll(k, "_", ""))
	_, deny := globalMonitorDenylist[norm]
	return deny
}

// redactGlobalMonitorFrame parses a marshaled wsEnvelope, strips denylisted
// content keys from the payload (recursively), and re-marshals. Returns nil
// when the frame cannot be safely processed — callers must then skip the
// global fanout (fail closed for unknown shapes).
func redactGlobalMonitorFrame(msg []byte) []byte {
	var env map[string]json.RawMessage
	if err := json.Unmarshal(msg, &env); err != nil {
		return nil
	}
	rawPayload, ok := env["payload"]
	if !ok || len(rawPayload) == 0 {
		return msg
	}
	var payload any
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return nil
	}
	redactJSONValue(payload)
	out, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	env["payload"] = json.RawMessage(out)
	full, err := json.Marshal(env)
	if err != nil {
		return nil
	}
	return full
}

func redactJSONValue(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if isGlobalMonitorDeniedKey(k) {
				delete(t, k)
				continue
			}
			redactJSONValue(child)
		}
	case []any:
		for _, child := range t {
			redactJSONValue(child)
		}
	}
}
