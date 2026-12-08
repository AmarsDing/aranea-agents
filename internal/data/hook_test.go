package data

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"aranea-agents/internal/biz"
	bizhook "aranea-agents/internal/biz/hook"
	"aranea-agents/internal/data/ent"
	"aranea-agents/pkg/loggateway"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	sqlschema "entgo.io/ent/dialect/sql/schema"
	_ "modernc.org/sqlite"
)

func openHookTestData(t *testing.T) (*Data, *sql.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared&_pragma=foreign_keys(1)", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	drv := entsql.OpenDB(dialect.SQLite, db)
	client := ent.NewClient(ent.Driver(drv))
	t.Cleanup(func() { _ = client.Close() })

	hooksTableOnly := func(next sqlschema.Creator) sqlschema.Creator {
		return sqlschema.CreateFunc(func(ctx context.Context, tables ...*sqlschema.Table) error {
			var keep []*sqlschema.Table
			for _, tbl := range tables {
				if tbl.Name == "hooks" {
					keep = append(keep, tbl)
				}
			}
			return next.Create(ctx, keep...)
		})
	}
	if err := client.Schema.Create(context.Background(), sqlschema.WithHooks(hooksTableOnly)); err != nil {
		t.Fatalf("create hooks schema: %v", err)
	}

	// Create hook_deliveries matching 20260622_hook_delivery_schema.sql
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS hook_deliveries (
			id TEXT PRIMARY KEY,
			hook_key TEXT NOT NULL,
			hook_id TEXT NOT NULL DEFAULT '',
			webhook_url TEXT NOT NULL,
			webhook_secret TEXT NOT NULL DEFAULT '',
			payload_json TEXT NOT NULL DEFAULT '{}',
			status TEXT NOT NULL DEFAULT 'pending',
			attempt_count INTEGER NOT NULL DEFAULT 0,
			max_attempts INTEGER NOT NULL DEFAULT 3,
			last_error TEXT NOT NULL DEFAULT '',
			idempotency_key TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_hook_deliveries_idempotency
			ON hook_deliveries(idempotency_key) WHERE idempotency_key <> ''`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("create hook_deliveries ddl: %v", err)
		}
	}

	d := newDataFromClient(client, loggateway.NewNoop())
	d.rawDB = db
	d.readDB = db
	d.rwDB = NewReadWriteDB(db, db)
	return d, db
}

func TestHookRepo_CallbackPointFilterMatchesCompactAndPrettyJSON(t *testing.T) {
	d, _ := openHookTestData(t)
	repo := NewHookRepo(d)
	ctx := context.Background()

	hooks := []biz.Hook{
		{
			ID:         "h-compact",
			Key:        "compact_bt",
			Name:       "Compact BeforeTool",
			Status:     "active",
			Enabled:    true,
			ConfigJSON: `{"callback_point":"before_tool","action":{"type":"log"}}`,
		},
		{
			ID:         "h-pretty",
			Key:        "pretty_bt",
			Name:       "Pretty BeforeTool",
			Status:     "active",
			Enabled:    true,
			ConfigJSON: "{\n  \"callback_point\": \"before_tool\",\n  \"action\": {\n    \"type\": \"log\"\n  }\n}",
		},
		{
			ID:         "h-other",
			Key:        "other_at",
			Name:       "AfterTool",
			Status:     "active",
			Enabled:    true,
			ConfigJSON: `{"callback_point":"after_tool","action":{"type":"log"}}`,
		},
	}
	for _, h := range hooks {
		if _, err := repo.CreateHook(ctx, h); err != nil {
			t.Fatalf("CreateHook(%s): %v", h.ID, err)
		}
	}

	res, err := repo.ListHooksPaged(ctx, bizhook.ListQuery{
		CallbackPoint: "before_tool",
		Limit:         20,
	})
	if err != nil {
		t.Fatalf("ListHooksPaged: %v", err)
	}
	if res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("expected 2 before_tool hooks (compact + pretty), got total=%d items=%d", res.Total, len(res.Items))
	}

	// Alias query ("BeforeTool") should also normalize and match both.
	resAlias, err := repo.ListHooksPaged(ctx, bizhook.ListQuery{
		CallbackPoint: "BeforeTool",
		Limit:         20,
	})
	if err != nil {
		t.Fatalf("ListHooksPaged alias: %v", err)
	}
	if resAlias.Total != 2 {
		t.Fatalf("expected alias BeforeTool to match 2 hooks, got %d", resAlias.Total)
	}
}

func TestHookDeliveryRepo_InsertReturnsInsertedFlagOnConflict(t *testing.T) {
	d, _ := openHookTestData(t)
	repo := NewHookDeliveryRepo(d)
	ctx := context.Background()

	first := biz.HookDelivery{
		ID:             "del-1",
		HookKey:        "hk",
		HookID:         "h1",
		WebhookURL:     "https://example.com/hook",
		PayloadJSON:    `{"event_id":"e1"}`,
		Status:         biz.HookDeliveryPending,
		MaxAttempts:    3,
		IdempotencyKey: "idem-key-1",
	}
	inserted, err := repo.Insert(ctx, first)
	if err != nil {
		t.Fatalf("first Insert: %v", err)
	}
	if !inserted {
		t.Fatal("expected first Insert to return inserted=true")
	}

	dup := first
	dup.ID = "del-2" // different PK, same idempotency_key
	inserted, err = repo.Insert(ctx, dup)
	if err != nil {
		t.Fatalf("duplicate Insert: %v", err)
	}
	if inserted {
		t.Fatal("expected duplicate Insert on same idempotency_key to return inserted=false")
	}
}
