package service

import (
	"context"
	"testing"
)

// TestPersistRunStatus_TerminalClearsAllAwaitMarkers pins C11 (2026-12-07):
// entering a terminal status must drop every await marker — await kind / tool
// key / tool call id used to linger as "tool_confirm" on completed sessions.
func TestPersistRunStatus_TerminalClearsAllAwaitMarkers(t *testing.T) {
	sessions := newRecordingSessionStatePort()
	sessions.mu.Lock()
	sessions.state[stateKeyRunID] = "run-1"
	sessions.state[stateKeyAwaitRunID] = "run-1"
	sessions.state[stateKeyAwaitSince] = "2026-12-07T00:00:00Z"
	sessions.state[stateKeyAwaitKind] = "tool_confirm"
	sessions.state[stateKeyAwaitToolKey] = "shell"
	sessions.state[stateKeyAwaitToolCallID] = "tc-1"
	sessions.mu.Unlock()

	if err := persistRunStatusToSession(sessions, context.Background(), "sess-1", "run-1", "completed", ""); err != nil {
		t.Fatalf("persistRunStatusToSession: %v", err)
	}

	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	for _, k := range []string{stateKeyRunID, stateKeyAwaitRunID, stateKeyAwaitSince, stateKeyAwaitKind, stateKeyAwaitToolKey, stateKeyAwaitToolCallID} {
		if _, ok := sessions.state[k]; ok {
			t.Fatalf("await/run key %q survived terminal status: %v", k, sessions.state)
		}
	}
	if sessions.state[stateKeyRunStatus] != "completed" {
		t.Fatalf("run status = %q, want completed", sessions.state[stateKeyRunStatus])
	}
}
