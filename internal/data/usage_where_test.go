package data

import (
	"strings"
	"testing"

	"aranea-agents/internal/biz"
)

func TestUsageWhere_billableExcludesTeamTurn(t *testing.T) {
	where, _ := usageWhere(DialectPostgres, biz.UsageQuery{StartDate: "2026-05-01"}, true)
	if !strings.Contains(where, "team_turn") {
		t.Fatalf("expected team_turn exclusion in %q", where)
	}
}

func TestUsageWhere_detailIncludesTeamTurn(t *testing.T) {
	where, _ := usageWhere(DialectPostgres, biz.UsageQuery{UsageKind: biz.UsageKindTeamTurn}, false)
	if strings.Contains(where, "<> 'team_turn'") {
		t.Fatalf("detail query should not auto-exclude team_turn: %q", where)
	}
	if !strings.Contains(where, "usage_kind = ?") {
		t.Fatalf("expected usage_kind filter: %q", where)
	}
}

func TestUsageWhere_teamIDFilter(t *testing.T) {
	where, args := usageWhere(DialectPostgres, biz.UsageQuery{TeamID: "team-1"}, true)
	if !strings.Contains(where, "team_id = ?") {
		t.Fatalf("expected team_id filter: %q", where)
	}
	if len(args) == 0 || args[len(args)-1] != "team-1" {
		t.Fatalf("args: %v", args)
	}
}

// 79-runtime-governance 1.5: session drill-down for per-session cache-hit ratio.
func TestUsageWhere_sessionIDFilter(t *testing.T) {
	where, args := usageWhere(DialectPostgres, biz.UsageQuery{SessionID: "sess-1", UsageKind: biz.UsageKindChatTurn}, false)
	if !strings.Contains(where, "session_id = ?") {
		t.Fatalf("expected session_id filter: %q", where)
	}
	if len(args) != 2 || args[0] != biz.UsageKindChatTurn || args[1] != "sess-1" {
		t.Fatalf("args order: %v", args)
	}
	// Empty SessionID must not constrain the query.
	whereAll, _ := usageWhere(DialectPostgres, biz.UsageQuery{}, false)
	if strings.Contains(whereAll, "session_id") {
		t.Fatalf("empty session id must not filter: %q", whereAll)
	}
}

// LBG-6: effort filter extracts metadata_json["effort"] via the dialect-aware
// JSONExtract (Postgres jsonb `->>` form).
func TestUsageWhere_effortFilter(t *testing.T) {
	wherePG, argsPG := usageWhere(DialectPostgres, biz.UsageQuery{Effort: "low", UsageKind: biz.UsageKindChatTurn}, false)
	if !strings.Contains(wherePG, `->> 'effort'`) {
		t.Fatalf("expected postgres jsonb extraction: %q", wherePG)
	}
	if len(argsPG) != 2 || argsPG[0] != biz.UsageKindChatTurn || argsPG[1] != "low" {
		t.Fatalf("args order: %v", argsPG)
	}

	// Empty Effort must not constrain the query.
	whereAll, _ := usageWhere(DialectPostgres, biz.UsageQuery{}, false)
	if strings.Contains(whereAll, "effort") {
		t.Fatalf("empty effort must not filter: %q", whereAll)
	}
}

func TestUsageWhere_teamTurnFilterSkipsBillableExclusion(t *testing.T) {
	where, args := usageWhere(DialectPostgres, biz.UsageQuery{UsageKind: biz.UsageKindTeamTurn}, true)
	if strings.Contains(where, "<> 'team_turn'") {
		t.Fatalf("explicit team_turn filter must skip billable exclusion: %q", where)
	}
	if !strings.Contains(where, "usage_kind = ?") || len(args) != 1 || args[0] != biz.UsageKindTeamTurn {
		t.Fatalf("expected usage_kind = 'team_turn', got where=%q args=%v", where, args)
	}
	dailyWhere, dailyArgs := usageDailyWhere(biz.UsageQuery{UsageKind: biz.UsageKindTeamTurn})
	if strings.Contains(dailyWhere, "<> 'team_turn'") {
		t.Fatalf("daily query with explicit team_turn filter must skip billable exclusion: %q", dailyWhere)
	}
	if !strings.Contains(dailyWhere, "usage_kind = ?") || len(dailyArgs) != 1 || dailyArgs[0] != biz.UsageKindTeamTurn {
		t.Fatalf("expected daily usage_kind = 'team_turn', got where=%q args=%v", dailyWhere, dailyArgs)
	}
}

func TestUsageWhere_failedMatchesLegacyError(t *testing.T) {
	where, args := usageWhere(DialectPostgres, biz.UsageQuery{Status: "failed"}, false)
	if !strings.Contains(where, "status IN ('failed', 'error')") {
		t.Fatalf("failed filter should include legacy 'error' status: %q", where)
	}
	if len(args) != 0 {
		t.Fatalf("expected 0 args for failed status filter, got %v", args)
	}
}

func TestUsageExportLimitVsStandardLimit(t *testing.T) {
	if got := usageLimit(5000); got != 200 {
		t.Fatalf("usageLimit(5000) = %d, want 200", got)
	}
	if got := usageExportLimit(5000); got != 5000 {
		t.Fatalf("usageExportLimit(5000) = %d, want 5000", got)
	}
	if got := usageExportLimit(10000); got != 5000 {
		t.Fatalf("usageExportLimit(10000) = %d, want 5000", got)
	}
	if got := usageExportLimit(350); got != 350 {
		t.Fatalf("usageExportLimit(350) = %d, want 350", got)
	}
}
