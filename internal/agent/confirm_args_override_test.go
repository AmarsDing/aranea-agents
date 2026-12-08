package agent

import (
	"context"
	"testing"
)

func TestConfirmArgsOverrideRegistry(t *testing.T) {
	const key = "test_override_tool"
	t.Cleanup(func() { RegisterConfirmArgsOverride(key, nil) })
	if got := applyConfirmArgsOverride(context.Background(), key, "s", "c", []byte(`{}`)); got != nil {
		t.Fatalf("unregistered tool rewrote args: %s", got)
	}
	RegisterConfirmArgsOverride(key, func(_ context.Context, sessionID, toolCallID string, _ []byte) []byte {
		return []byte(`{"from":"` + sessionID + "/" + toolCallID + `"}`)
	})
	if got := string(applyConfirmArgsOverride(context.Background(), key, "s", "c", nil)); got != `{"from":"s/c"}` {
		t.Fatalf("override = %s", got)
	}
	if got := applyConfirmArgsOverride(context.Background(), key, "", "c", nil); got != nil {
		t.Fatalf("override without session must not run: %s", got)
	}
}
