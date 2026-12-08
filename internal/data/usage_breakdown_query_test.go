package data

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/data/testhelper"
)

func TestBreakdownQueryWhere_EmptyExceptDates(t *testing.T) {
	q := biz.UsageBreakdownQuery{StartDate: "2025-01-01", EndDate: "2025-01-31"}
	where, args := breakdownQueryWhere(q)
	if !strings.Contains(where, "date_key >= ?") {
		t.Errorf("where missing date_key >= ?: %q", where)
	}
	if !strings.Contains(where, "date_key <= ?") {
		t.Errorf("where missing date_key <= ?: %q", where)
	}
	if !strings.Contains(where, sqlUsageBillableKind) {
		t.Errorf("where missing billable-kind filter: %q", where)
	}
	if len(args) != 2 {
		t.Errorf("args len = %d, want 2", len(args))
	}
}

func TestBreakdownQueryWhere_WithProviderAndSearch(t *testing.T) {
	q := biz.UsageBreakdownQuery{
		StartDate:    "2025-01-01",
		EndDate:      "2025-01-31",
		ProviderCode: "openai",
		Search:       "gpt",
	}
	where, args := breakdownQueryWhere(q)
	// usageProviderWhere expands aliases; single code → "provider_code = ?"
	if !strings.Contains(where, "provider_code = ?") && !strings.Contains(where, "provider_code IN") {
		t.Errorf("where missing provider_code clause: %q", where)
	}
	if !strings.Contains(where, "(provider_code LIKE ? OR model_api_id LIKE ?)") {
		t.Errorf("where missing search LIKE clause: %q", where)
	}
	// 2 dates + N provider args + 2 LIKE args.
	// usageProviderWhere("openai") typically returns 1 code → 1 provider arg.
	// So total = 2 + 1 + 2 = 5 (most common case).
	if len(args) < 5 {
		t.Errorf("args len = %d, want >= 5 (2 dates + >=1 provider + 2 LIKE)", len(args))
	}
	// Verify search args are wrapped in wildcards (last 2 args)
	last := args[len(args)-1].(string)
	secondLast := args[len(args)-2].(string)
	if !strings.Contains(last, "%gpt%") {
		t.Errorf("last search arg not wrapped in wildcards: %v", last)
	}
	if !strings.Contains(secondLast, "%gpt%") {
		t.Errorf("second-to-last search arg not wrapped in wildcards: %v", secondLast)
	}
}

func TestBreakdownQueryWhere_SearchOnly(t *testing.T) {
	q := biz.UsageBreakdownQuery{
		StartDate: "2025-01-01",
		EndDate:   "2025-01-31",
		Search:    "claude",
	}
	where, args := breakdownQueryWhere(q)
	if !strings.Contains(where, "(provider_code LIKE ? OR model_api_id LIKE ?)") {
		t.Errorf("where missing OR search clause: %q", where)
	}
	// 2 dates + 2 LIKE args
	if len(args) != 4 {
		t.Errorf("args len = %d, want 4", len(args))
	}
}

func TestBreakdownSortClause_Whitelist(t *testing.T) {
	tests := []struct {
		name      string
		field     string
		dir       string
		wantField string
		wantDir   string
	}{
		{"call_count_desc", "call_count", "desc", "SUM(call_count)", "DESC"},
		{"total_tokens_asc", "total_tokens", "asc", "SUM(total_tokens)", "ASC"},
		{"total_cost_micro_usd_desc", "total_cost_micro_usd", "desc", "SUM(total_cost_micro_usd)", "DESC"},
		{"success_rate_desc", "success_rate", "desc", "SUM(success_count)", "DESC"},
		{"avg_latency_ms_asc", "avg_latency_ms", "asc", "SUM(avg_latency_ms * request_count)", "ASC"},
		{"unknown_field_defaults_to_call_count", "evil; DROP TABLE", "desc", "SUM(call_count)", "DESC"},
		{"invalid_dir_defaults_to_desc", "call_count", "sideways", "SUM(call_count)", "DESC"},
		{"empty_field_defaults_to_call_count", "", "desc", "SUM(call_count)", "DESC"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := breakdownSortClause(tt.field, tt.dir)
			if !strings.Contains(got, tt.wantField) {
				t.Errorf("sort clause %q missing field %q", got, tt.wantField)
			}
			if !strings.Contains(got, tt.wantDir) {
				t.Errorf("sort clause %q missing dir %q", got, tt.wantDir)
			}
			// 防 SQL 注入：未知字段不应原样出现在 SQL 中
			if strings.Contains(got, "DROP TABLE") {
				t.Errorf("sort clause %q contains injection attempt", got)
			}
		})
	}
}

func TestListAllModelsBreakdown_SortBySuccessRateAndLatency_PG(t *testing.T) {
	db := testhelper.SetupTestPGRaw(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE model_token_usage_daily (
		id TEXT PRIMARY KEY,
		date_key TEXT NOT NULL,
		workspace_id TEXT NOT NULL DEFAULT '',
		agent_id TEXT NOT NULL DEFAULT '',
		agent_key TEXT NOT NULL DEFAULT '',
		provider_code TEXT NOT NULL DEFAULT '',
		model_api_id TEXT NOT NULL DEFAULT '',
		usage_kind TEXT NOT NULL DEFAULT 'chat_turn',
		call_count INTEGER NOT NULL DEFAULT 0,
		request_count INTEGER NOT NULL DEFAULT 0,
		success_count INTEGER NOT NULL DEFAULT 0,
		failed_count INTEGER NOT NULL DEFAULT 0,
		cancelled_count INTEGER NOT NULL DEFAULT 0,
		input_tokens INTEGER NOT NULL DEFAULT 0,
		output_tokens INTEGER NOT NULL DEFAULT 0,
		cached_input_tokens INTEGER NOT NULL DEFAULT 0,
		reasoning_tokens INTEGER NOT NULL DEFAULT 0,
		embedding_tokens INTEGER NOT NULL DEFAULT 0,
		total_tokens INTEGER NOT NULL DEFAULT 0,
		total_cost_micro_usd INTEGER NOT NULL DEFAULT 0,
		avg_latency_ms REAL NOT NULL DEFAULT 0,
		avg_tokens_per_second REAL NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO model_token_usage_daily
		(id, date_key, provider_code, model_api_id, usage_kind, call_count, request_count, success_count, total_tokens, total_cost_micro_usd, avg_latency_ms, avg_tokens_per_second)
		VALUES
		('r1', '2026-01-01', 'openai', 'fast-model', 'chat_turn', 10, 10, 9, 1000, 100, 120.0, 40.0),
		('r2', '2026-01-01', 'openai', 'slow-model', 'chat_turn', 10, 10, 5, 1000, 200, 800.0, 15.0)`); err != nil {
		t.Fatal(err)
	}
	repo := &usageRepo{data: &Data{rawDB: db, readDB: db, rwDB: NewReadWriteDB(db, db), dialect: DialectPostgres}}

	resSR, err := repo.ListAllModelsBreakdown(ctx, biz.UsageBreakdownQuery{
		StartDate: "2026-01-01", EndDate: "2026-01-02", SortField: "success_rate", SortDir: "desc", Page: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("ListAllModelsBreakdown sort by success_rate failed: %v", err)
	}
	if len(resSR.Items) != 2 || resSR.Items[0].ModelAPIID != "fast-model" {
		t.Fatalf("unexpected success_rate desc order: %+v", resSR.Items)
	}

	resLat, err := repo.ListAllModelsBreakdown(ctx, biz.UsageBreakdownQuery{
		StartDate: "2026-01-01", EndDate: "2026-01-02", SortField: "avg_latency_ms", SortDir: "desc", Page: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("ListAllModelsBreakdown sort by avg_latency_ms failed: %v", err)
	}
	if len(resLat.Items) != 2 || resLat.Items[0].ModelAPIID != "slow-model" {
		t.Fatalf("unexpected avg_latency_ms desc order: %+v", resLat.Items)
	}
}
