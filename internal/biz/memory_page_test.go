package biz

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseMemoryWriteLog(t *testing.T) {
	cases := []struct {
		name string
		row  MemoryWriteLogRow
		want MemoryWriteLogEntry
	}{
		{
			name: "add",
			row:  MemoryWriteLogRow{CreatedAt: "t1", Action: "fact_write.add", Reason: "kind=goal stmt=The user wants a 3D Snake game", TargetID: "ep1"},
			want: MemoryWriteLogEntry{Ts: "t1", Action: "add", FactKind: "goal", Statement: "The user wants a 3D Snake game", EpisodeID: "ep1"},
		},
		{
			name: "merge into an existing fact",
			row:  MemoryWriteLogRow{Action: "fact_write.merge", Reason: "target=f-9 kind=preference stmt=用户偏好简洁"},
			want: MemoryWriteLogEntry{Action: "merge", TargetFactID: "f-9", FactKind: "preference", Statement: "用户偏好简洁"},
		},
		{
			name: "held for approval",
			row:  MemoryWriteLogRow{Action: "fact_write.pending", Reason: "verdict=UPDATE target=f-1 origin=slot_supersede kind=profile stmt=用户是游戏开发公司的总经理"},
			want: MemoryWriteLogEntry{Action: "pending", Reason: "slot_supersede", TargetFactID: "f-1", FactKind: "profile", Statement: "用户是游戏开发公司的总经理"},
		},
		{
			name: "dropped by the kind whitelist",
			row:  MemoryWriteLogRow{Action: "fact_write.drop", Reason: "kind_whitelist kind=fact stmt=公司共有 139 名员工"},
			want: MemoryWriteLogEntry{Action: "drop", Reason: "kind_whitelist", FactKind: "fact", Statement: "公司共有 139 名员工"},
		},
		{
			name: "unknown action keeps the raw reason",
			row:  MemoryWriteLogRow{Action: "fact_write_pending.approved", Reason: "decision=approve"},
			want: MemoryWriteLogEntry{Action: "other", Reason: "decision=approve"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseMemoryWriteLog(tc.row); got != tc.want {
				t.Fatalf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestTodayStartIn_UsesTheGivenZone(t *testing.T) {
	sh, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	// 2026-12-07 23:30 美东 = 2026-12-08 12:30 北京：今天从北京 12-08 00:00（UTC 12-07 16:00）算起，
	// 而不是 UTC 零点（12-08 00:00）。
	now := time.Date(2026, 12, 8, 4, 30, 0, 0, time.UTC)
	got := todayStartIn(now, sh)
	want := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestMemoryFactPendingSource(t *testing.T) {
	payload, _ := json.Marshal(memoryFactPendingPayload{
		Candidate: FactWriteCandidate{
			Statement: "用户是医疗公司的总经理", FactKind: "profile", SourceKind: "episode",
			SourceEpisodeID: "ep-1", SourceSessionID: "s-1",
		},
		TargetFactID: "f-1",
	})
	kind, factKind, session, episode := MemoryFactPendingSource(MemoryFactPendingRecord{PayloadJSON: string(payload)})
	if kind != "episode" || factKind != "profile" || session != "s-1" || episode != "ep-1" {
		t.Fatalf("got %q %q %q %q", kind, factKind, session, episode)
	}
	if k, _, _, _ := MemoryFactPendingSource(MemoryFactPendingRecord{PayloadJSON: "{bad"}); k != "" {
		t.Fatalf("broken payload should yield empty source, got %q", k)
	}
}

func TestFactWriteAuditMetadata_RecordsAgentAndSession(t *testing.T) {
	raw := factWriteAuditMetadata(FactWriteCandidate{AgentID: "agent___spirit__", SourceSessionID: "s-1", ScopeType: "user"})
	var m map[string]string
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	if m["agent_id"] != "agent___spirit__" || m["session_id"] != "s-1" || m["scope_type"] != "user" {
		t.Fatalf("metadata %v", m)
	}
	if got := factWriteAuditMetadata(FactWriteCandidate{}); got != "" {
		t.Fatalf("empty candidate should give empty metadata, got %q", got)
	}
}

func TestGroupDuplicatePairs(t *testing.T) {
	groups := GroupDuplicatePairs([]MemoryDuplicatePair{
		{A: "a", B: "b", Similarity: 0.98},
		{A: "c", B: "d", Similarity: 0.88},
		{A: "b", B: "e", Similarity: 0.90}, // 和 a-b 连成一组
		{A: "x", B: "x", Similarity: 1},    // 自己和自己不算
	})
	if len(groups) != 2 {
		t.Fatalf("want 2 groups, got %+v", groups)
	}
	if got := groups[0]; len(got.FactIDs) != 3 || got.FactIDs[0] != "a" || got.Similarity != 0.98 {
		t.Fatalf("first group %+v", got)
	}
	if got := groups[1]; len(got.FactIDs) != 2 || got.FactIDs[0] != "c" || got.Similarity != 0.88 {
		t.Fatalf("second group %+v", got)
	}
}
