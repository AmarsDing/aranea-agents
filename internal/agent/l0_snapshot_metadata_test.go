package agent

import (
	"encoding/json"
	"testing"
)

// 记忆页 P3：L0 快照 metadata 带上本轮注入的事实 id。
func TestL0SnapshotMetadataJSON_InjectedFactIDs(t *testing.T) {
	var m map[string]any
	if err := json.Unmarshal([]byte(l0SnapshotMetadataJSON(2, "inv-1", []string{"f1", "f2"})), &m); err != nil {
		t.Fatal(err)
	}
	ids, _ := m["injected_fact_ids"].([]any)
	if m["invocation_id"] != "inv-1" || len(ids) != 2 || ids[0] != "f1" {
		t.Fatalf("metadata %v", m)
	}
	var empty map[string]any
	if err := json.Unmarshal([]byte(l0SnapshotMetadataJSON(1, "", nil)), &empty); err != nil {
		t.Fatal(err)
	}
	if _, ok := empty["injected_fact_ids"]; ok {
		t.Fatalf("no injected ids should omit the key: %v", empty)
	}
}
