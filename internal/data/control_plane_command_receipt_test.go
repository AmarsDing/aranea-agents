package data

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/data/testhelper"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

func newCommandReceiptTestStore(t *testing.T) (biz.CommandStore, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	requireCommandTestPostgres(t)
	db := testhelper.SetupTestPGRaw(t)
	lg := loggateway.NewNoop()
	for _, path := range []string{
		"sql/migrations/20261010_event_delivery_outbox.sql",
		"sql/migrations/20261303_session_seq_counters.sql",
		"sql/migrations/20261342_control_plane_command_receipt.sql",
	} {
		if err := executeSQLFileWithDialect(ctx, db, path, DialectPostgres, lg); err != nil {
			t.Fatalf("apply %s: %v", path, err)
		}
	}
	d := &Data{rawDB: db, readDB: db, rwDB: NewReadWriteDB(db, db), lg: lg, dialect: DialectPostgres}
	return NewCommandReceiptRepoFromData(d), db
}

func requireCommandTestPostgres(t *testing.T) {
	t.Helper()
	if os.Getenv("ARANEA_TEST_PG_DSN") == "" {
		t.Fatal("ARANEA_TEST_PG_DSN is required for command receipt tests")
	}
	db, err := sql.Open("postgres", testhelper.TestPGDSN())
	if err != nil {
		t.Fatalf("open command test postgres: %v", err)
	}
	defer db.Close()
	var database string
	var role string
	var superuser bool
	if err := db.QueryRowContext(context.Background(), `SELECT current_database(), current_user, rolsuper FROM pg_roles WHERE rolname=current_user`).Scan(&database, &role, &superuser); err != nil {
		t.Fatalf("verify command test postgres: %v", err)
	}
	host, port, ok := commandTestPostgresEndpoint(testhelper.TestPGDSN())
	if !ok || (host != "127.0.0.1" && host != "localhost" && host != "::1") {
		t.Fatal("command receipt tests require an explicit loopback DSN")
	}
	sharedTest := port == "5436" && role == "aranea_test_app"
	standaloneTest := port == "55433" || port == "55434"
	if !sharedTest && !standaloneTest {
		t.Fatal("command receipt tests require the dedicated shared test role or an isolated test server")
	}
	if database != "aranea_test" || superuser {
		t.Fatalf("command receipt tests require the isolated aranea_test database with a non-superuser role")
	}
}

func commandTestPostgresEndpoint(dsn string) (string, string, bool) {
	if u, err := url.Parse(dsn); err == nil && u.Scheme != "" {
		port := u.Port()
		if port == "" {
			port = "5432"
		}
		return u.Hostname(), port, true
	}
	values := make(map[string]string)
	for len(strings.TrimSpace(dsn)) > 0 {
		dsn = strings.TrimLeft(dsn, " \t\r\n")
		equals := strings.IndexByte(dsn, '=')
		if equals <= 0 {
			return "", "", false
		}
		key := dsn[:equals]
		dsn = dsn[equals+1:]
		var value strings.Builder
		if strings.HasPrefix(dsn, "'") {
			dsn = dsn[1:]
			for len(dsn) > 0 {
				if dsn[0] == '\\' && len(dsn) > 1 {
					value.WriteByte(dsn[1])
					dsn = dsn[2:]
					continue
				}
				if dsn[0] == '\'' {
					dsn = dsn[1:]
					break
				}
				value.WriteByte(dsn[0])
				dsn = dsn[1:]
			}
		} else {
			end := strings.IndexAny(dsn, " \t\r\n")
			if end < 0 {
				end = len(dsn)
			}
			value.WriteString(dsn[:end])
			dsn = dsn[end:]
		}
		values[key] = value.String()
	}
	port := values["port"]
	if port == "" {
		port = "5432"
	}
	return values["host"], port, true
}

func commandTestBuilder(status biz.CommandStatus, calls *atomic.Int32) biz.CommandEventBuilder {
	return func(receipt biz.CommandReceipt, seq int64) (biz.EventDeliveryOutboxRow, error) {
		if calls != nil {
			calls.Add(1)
		}
		eventID := fmt.Sprintf("cp:%s:%d:%s:%s", receipt.SessionID, seq, status, receipt.ID)
		payload, err := json.Marshal(map[string]any{
			"event_id": eventID, "receipt_id": receipt.ID, "status": status,
			"result_event_seq": receipt.ResultEventSeq,
		})
		if err != nil {
			return biz.EventDeliveryOutboxRow{}, err
		}
		return biz.EventDeliveryOutboxRow{
			SessionID: receipt.SessionID,
			Seq:       seq,
			EventID:   eventID,
			Kind:      "command." + string(status),
			EntityID:  receipt.ID,
			Payload:   payload,
			CreatedAt: time.Now().UTC(),
		}, nil
	}
}

func TestCommandReceiptAcceptDuplicateAndRequestMismatch(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	intent := biz.CommandIntent{SessionID: "s1", RequestID: "r1", Type: biz.CommandTypeChatSubmit, AggregateID: "turn-1", Payload: json.RawMessage(`{"content":"hello"}`)}
	var builds atomic.Int32
	first, duplicate, err := store.Accept(ctx, intent, commandTestBuilder(biz.CommandStatusAccepted, &builds))
	if err != nil || duplicate {
		t.Fatalf("first Accept: receipt=%+v duplicate=%v err=%v", first, duplicate, err)
	}
	second, duplicate, err := store.Accept(ctx, intent, commandTestBuilder(biz.CommandStatusAccepted, &builds))
	if err != nil || !duplicate || second.ID != first.ID || second.IntentEventSeq != first.IntentEventSeq {
		t.Fatalf("duplicate Accept: receipt=%+v duplicate=%v err=%v", second, duplicate, err)
	}
	if builds.Load() != 1 {
		t.Fatalf("duplicate built %d intents, want 1", builds.Load())
	}
	changed := intent
	changed.Payload = json.RawMessage(`{"content":"different"}`)
	if _, _, err := store.Accept(ctx, changed, commandTestBuilder(biz.CommandStatusAccepted, nil)); !errors.Is(err, biz.ErrCommandReceiptConflict) {
		t.Fatalf("request id reuse with changed payload must conflict, got %v", err)
	}
	assertCommandCounts(t, db, "s1", 1, 1)
	other, duplicate, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s2", RequestID: "r1", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil || duplicate || other.SessionID != "s2" {
		t.Fatalf("same request id in another session: receipt=%+v duplicate=%v err=%v", other, duplicate, err)
	}
}

func TestCommandReceiptAcceptCanonicalPayload(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	firstIntent := biz.CommandIntent{
		SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit,
		Payload: json.RawMessage(`{"b":2,"a":{"d":4,"c":3}}`),
	}
	first, _, err := store.Accept(ctx, firstIntent, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	reordered := firstIntent
	reordered.Payload = json.RawMessage(` { "a" : { "c" : 3, "d" : 4 }, "b" : 2 } `)
	duplicate, reused, err := store.Accept(ctx, reordered, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil || !reused || duplicate.ID != first.ID || !bytes.Equal(duplicate.IntentJSON, first.IntentJSON) {
		t.Fatalf("semantic duplicate: receipt=%+v reused=%v err=%v", duplicate, reused, err)
	}
	assertCommandCounts(t, db, "s", 1, 1)
}

func TestCommandReceiptAcceptBuildErrorRollsBack(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	buildErr := errors.New("marshal failed")
	_, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, func(biz.CommandReceipt, int64) (biz.EventDeliveryOutboxRow, error) {
		return biz.EventDeliveryOutboxRow{}, buildErr
	})
	if !errors.Is(err, buildErr) {
		t.Fatalf("Accept error = %v, want build error", err)
	}
	assertCommandCounts(t, db, "s", 0, 0)
	var counterRows int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM session_seq_counters WHERE session_id='s'`).Scan(&counterRows); err != nil || counterRows != 0 {
		t.Fatalf("counter rows=%d err=%v, want 0", counterRows, err)
	}
}

func TestCommandReceiptClaimTerminalCASAndFencing(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	receipt, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeCodingTaskStart}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := store.Claim(ctx, "worker-1", []biz.CommandType{biz.CommandTypeCodingTaskStart}, time.Minute, 10)
	if err != nil || len(claims) != 1 {
		t.Fatalf("first claim: %+v err=%v", claims, err)
	}
	if claims[0].Token == "" || claims[0].Intent.RequestID != "r" {
		t.Fatalf("claim missing token/intent: %+v", claims[0])
	}
	if early, err := store.Claim(ctx, "worker-2", []biz.CommandType{biz.CommandTypeCodingTaskStart}, time.Minute, 10); err != nil || len(early) != 0 {
		t.Fatalf("live lease must not be reclaimed: %+v err=%v", early, err)
	}
	if _, _, err := store.Complete(ctx, receipt.ID, "wrong-token", biz.CommandResult{}, commandTestBuilder(biz.CommandStatusCompleted, nil)); !errors.Is(err, biz.ErrCommandReceiptConflict) {
		t.Fatalf("wrong token must conflict, got %v", err)
	}
	completed, applied, err := store.Complete(ctx, receipt.ID, claims[0].Token, biz.CommandResult{AggregateID: "task-1"}, commandTestBuilder(biz.CommandStatusCompleted, nil))
	if err != nil || !applied || completed.Status != biz.CommandStatusCompleted || completed.ResultEventSeq <= receipt.IntentEventSeq || completed.AggregateID != "task-1" {
		t.Fatalf("Complete: receipt=%+v applied=%v err=%v", completed, applied, err)
	}
	replayed, applied, err := store.Complete(ctx, receipt.ID, claims[0].Token, biz.CommandResult{AggregateID: "task-1"}, commandTestBuilder(biz.CommandStatusCompleted, nil))
	if err != nil || applied || replayed.Status != biz.CommandStatusCompleted {
		t.Fatalf("terminal replay: receipt=%+v applied=%v err=%v", replayed, applied, err)
	}
	if _, _, err := store.Fail(ctx, receipt.ID, claims[0].Token, "late failure", commandTestBuilder(biz.CommandStatusFailed, nil)); !errors.Is(err, biz.ErrCommandReceiptConflict) {
		t.Fatalf("terminal state must not change, got %v", err)
	}
	var terminalPayload []byte
	if err := db.QueryRowContext(ctx, `SELECT payload FROM event_delivery_outbox WHERE session_id='s' AND kind='command.completed'`).Scan(&terminalPayload); err != nil {
		t.Fatal(err)
	}
	var terminal struct {
		ResultEventSeq int64 `json:"result_event_seq"`
	}
	if err := json.Unmarshal(terminalPayload, &terminal); err != nil {
		t.Fatal(err)
	}
	if terminal.ResultEventSeq != completed.ResultEventSeq {
		t.Fatalf("terminal event seq = %d, receipt seq = %d", terminal.ResultEventSeq, completed.ResultEventSeq)
	}
	assertCommandCounts(t, db, "s", 1, 2)
}

func TestCommandReceiptCrashReclaimFencesOldWorker(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	receipt, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	oldClaims, err := store.Claim(ctx, "old-worker", []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 1)
	if err != nil || len(oldClaims) != 1 {
		t.Fatalf("old claim: %+v err=%v", oldClaims, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE control_plane_command_receipt SET dispatch_lease_until=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, receipt.ID); err != nil {
		t.Fatal(err)
	}
	newClaims, err := store.Claim(ctx, "new-worker", []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 1)
	if err != nil || len(newClaims) != 1 || newClaims[0].Token == oldClaims[0].Token {
		t.Fatalf("reclaim: %+v err=%v", newClaims, err)
	}
	if _, _, err := store.Complete(ctx, receipt.ID, oldClaims[0].Token, biz.CommandResult{}, commandTestBuilder(biz.CommandStatusCompleted, nil)); !errors.Is(err, biz.ErrCommandReceiptConflict) {
		t.Fatalf("stale worker must be fenced, got %v", err)
	}
	if _, applied, err := store.Complete(ctx, receipt.ID, newClaims[0].Token, biz.CommandResult{}, commandTestBuilder(biz.CommandStatusCompleted, nil)); err != nil || !applied {
		t.Fatalf("new owner completion: applied=%v err=%v", applied, err)
	}
	got, err := store.GetByID(ctx, receipt.ID)
	if err != nil || got.DispatchAttempts != 2 {
		t.Fatalf("dispatch attempts=%d err=%v, want 2", got.DispatchAttempts, err)
	}
	assertCommandCounts(t, db, "s", 1, 2)
}

func TestCommandReceiptExpiredLeaseFencesTerminalAndRenew(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	receipt, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := store.Claim(ctx, "worker", []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 1)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim: %+v err=%v", claims, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE control_plane_command_receipt SET dispatch_lease_until=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, receipt.ID); err != nil {
		t.Fatal(err)
	}
	if renewed, err := store.Renew(ctx, receipt.ID, claims[0].Token, time.Minute); err != nil || renewed {
		t.Fatalf("expired lease renewed=%v err=%v", renewed, err)
	}
	if _, _, err := store.Complete(ctx, receipt.ID, claims[0].Token, biz.CommandResult{}, commandTestBuilder(biz.CommandStatusCompleted, nil)); !errors.Is(err, biz.ErrCommandReceiptConflict) {
		t.Fatalf("expired owner completion error = %v, want conflict", err)
	}
	reclaimed, err := store.Claim(ctx, "new-worker", []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 1)
	if err != nil || len(reclaimed) != 1 || reclaimed[0].Token == claims[0].Token {
		t.Fatalf("expired lease reclaim: %+v err=%v", reclaimed, err)
	}
	assertCommandCounts(t, db, "s", 1, 1)
}

func TestCommandReceiptConcurrentAcceptSingleIntent(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	intent := biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit, Payload: json.RawMessage(`{"content":"once"}`)}
	const workers = 8
	ids := make(chan string, workers)
	duplicates := make(chan bool, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			receipt, duplicate, err := store.Accept(ctx, intent, commandTestBuilder(biz.CommandStatusAccepted, nil))
			if err != nil {
				errs <- err
				return
			}
			ids <- receipt.ID
			duplicates <- duplicate
		}()
	}
	wg.Wait()
	close(ids)
	close(duplicates)
	close(errs)
	for err := range errs {
		t.Errorf("concurrent Accept: %v", err)
	}
	var id string
	newCount := 0
	for candidate := range ids {
		if id == "" {
			id = candidate
		} else if candidate != id {
			t.Errorf("receipt ids differ: %q vs %q", id, candidate)
		}
	}
	for duplicate := range duplicates {
		if !duplicate {
			newCount++
		}
	}
	if newCount != 1 {
		t.Errorf("new receipts=%d, want 1", newCount)
	}
	assertCommandCounts(t, db, "s", 1, 1)
}

func TestCommandReceiptTerminalBuildErrorRollsBack(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	receipt, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := store.Claim(ctx, "worker", []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 1)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim: %+v err=%v", claims, err)
	}
	buildErr := errors.New("terminal marshal failed")
	if _, _, err := store.Complete(ctx, receipt.ID, claims[0].Token, biz.CommandResult{}, func(biz.CommandReceipt, int64) (biz.EventDeliveryOutboxRow, error) {
		return biz.EventDeliveryOutboxRow{}, buildErr
	}); !errors.Is(err, buildErr) {
		t.Fatalf("Complete error=%v, want build error", err)
	}
	got, err := store.GetByID(ctx, receipt.ID)
	if err != nil || got.Status != biz.CommandStatusAccepted {
		t.Fatalf("receipt after rollback=%+v err=%v", got, err)
	}
	assertCommandCounts(t, db, "s", 1, 1)
}

func TestCommandReceiptRejectOnlyBeforeDispatch(t *testing.T) {
	ctx := context.Background()
	store, _ := newCommandReceiptTestStore(t)
	receipt, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	rejected, applied, err := store.Reject(ctx, receipt.ID, "not authorized", commandTestBuilder(biz.CommandStatusRejected, nil))
	if err != nil || !applied || rejected.Status != biz.CommandStatusRejected {
		t.Fatalf("Reject: receipt=%+v applied=%v err=%v", rejected, applied, err)
	}
	if _, err := store.Get(ctx, "s", "missing"); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("missing receipt error=%v", err)
	}
}

func TestCommandReceiptClaimFiltersTypesAndRenew(t *testing.T) {
	ctx := context.Background()
	store, _ := newCommandReceiptTestStore(t)
	if _, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "chat", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "coding", Type: biz.CommandTypeCodingTaskStart}, commandTestBuilder(biz.CommandStatusAccepted, nil)); err != nil {
		t.Fatal(err)
	}
	claims, err := store.Claim(ctx, "worker", []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 10)
	if err != nil || len(claims) != 1 || claims[0].Intent.Type != biz.CommandTypeChatSubmit {
		t.Fatalf("filtered claim: %+v err=%v", claims, err)
	}
	if renewed, err := store.Renew(ctx, claims[0].Receipt.ID, claims[0].Token, 5*time.Second); err != nil || !renewed {
		t.Fatalf("Renew: renewed=%v err=%v", renewed, err)
	}
	if renewed, err := store.Renew(ctx, claims[0].Receipt.ID, "stale-token", 5*time.Second); err != nil || renewed {
		t.Fatalf("stale Renew: renewed=%v err=%v", renewed, err)
	}
	if _, _, err := store.Reject(ctx, claims[0].Receipt.ID, "too late", commandTestBuilder(biz.CommandStatusRejected, nil)); !errors.Is(err, biz.ErrCommandReceiptConflict) {
		t.Fatalf("reject after claim must conflict, got %v", err)
	}
	coding, err := store.Claim(ctx, "worker", []biz.CommandType{biz.CommandTypeCodingTaskStart}, time.Minute, 10)
	if err != nil || len(coding) != 1 || coding[0].Intent.Type != biz.CommandTypeCodingTaskStart {
		t.Fatalf("coding claim: %+v err=%v", coding, err)
	}
	unfiltered, err := store.Claim(ctx, "worker", nil, time.Minute, 10)
	if err != nil || len(unfiltered) != 0 {
		t.Fatalf("empty type filter must claim nothing: %+v err=%v", unfiltered, err)
	}
}

func TestCommandReceiptRejectsOffAddressEventRows(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		mutate func(*biz.EventDeliveryOutboxRow, biz.CommandReceipt, int64)
	}{
		{"wrong session", func(row *biz.EventDeliveryOutboxRow, _ biz.CommandReceipt, _ int64) { row.SessionID = "other" }},
		{"wrong seq", func(row *biz.EventDeliveryOutboxRow, _ biz.CommandReceipt, seq int64) { row.Seq = seq + 1 }},
		{"empty event id", func(row *biz.EventDeliveryOutboxRow, _ biz.CommandReceipt, _ int64) { row.EventID = " " }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, db := newCommandReceiptTestStore(t)
			_, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, func(receipt biz.CommandReceipt, seq int64) (biz.EventDeliveryOutboxRow, error) {
				row, buildErr := commandTestBuilder(biz.CommandStatusAccepted, nil)(receipt, seq)
				if buildErr != nil {
					return biz.EventDeliveryOutboxRow{}, buildErr
				}
				tc.mutate(&row, receipt, seq)
				return row, nil
			})
			if err == nil || !apierror.IsCode(err, apierror.CodeInternal) {
				t.Fatalf("off-address Accept error = %v, want internal", err)
			}
			assertCommandCounts(t, db, "s", 0, 0)
		})
	}
}

func TestCommandReceiptAcceptRepairsSequenceCollision(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	now := time.Now().UTC()
	if _, err := db.ExecContext(ctx, `INSERT INTO event_delivery_outbox
		(id, session_id, seq, event_id, kind, entity_id, payload, created_at)
		VALUES ('legacy-event', 's', 1, 'legacy:1', 'legacy', 'legacy', $1, $2)`, []byte(`{}`), now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO session_seq_counters (session_id, next_seq) VALUES ('s', 1)`); err != nil {
		t.Fatal(err)
	}
	receipt, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	if receipt.IntentEventSeq != 3 {
		t.Fatalf("intent seq = %d, want 3 after watermark repair", receipt.IntentEventSeq)
	}
	assertCommandCounts(t, db, "s", 1, 2)
}

func TestCommandReceiptValidateDispatchFencesOwnership(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	receipt, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := store.Claim(ctx, "worker", []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 1)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim: %+v err=%v", claims, err)
	}
	owned, ok, err := store.ValidateDispatch(ctx, receipt.ID, claims[0].Token)
	if err != nil || !ok || owned.Token != claims[0].Token || owned.Intent.RequestID != "r" {
		t.Fatalf("valid preflight: dispatch=%+v ok=%v err=%v", owned, ok, err)
	}
	if _, ok, err := store.ValidateDispatch(ctx, receipt.ID, "wrong-token"); err != nil || ok {
		t.Fatalf("wrong-token preflight: ok=%v err=%v", ok, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE control_plane_command_receipt SET dispatch_lease_until=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, receipt.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.ValidateDispatch(ctx, receipt.ID, claims[0].Token); err != nil || ok {
		t.Fatalf("expired preflight: ok=%v err=%v", ok, err)
	}
	reclaimed, err := store.Claim(ctx, "new-worker", []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 1)
	if err != nil || len(reclaimed) != 1 {
		t.Fatalf("reclaim: %+v err=%v", reclaimed, err)
	}
	if _, ok, err := store.ValidateDispatch(ctx, receipt.ID, claims[0].Token); err != nil || ok {
		t.Fatalf("stale-token preflight after reclaim: ok=%v err=%v", ok, err)
	}
	if _, ok, err := store.ValidateDispatch(ctx, receipt.ID, reclaimed[0].Token); err != nil || !ok {
		t.Fatalf("new-owner preflight: ok=%v err=%v", ok, err)
	}
	if _, _, err := store.Complete(ctx, receipt.ID, reclaimed[0].Token, biz.CommandResult{}, commandTestBuilder(biz.CommandStatusCompleted, nil)); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.ValidateDispatch(ctx, receipt.ID, reclaimed[0].Token); err != nil || ok {
		t.Fatalf("terminal preflight: ok=%v err=%v", ok, err)
	}
}

func TestCommandReceiptConcurrentClaimsAreDisjoint(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	const commands = 12
	for i := 0; i < commands; i++ {
		if _, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: fmt.Sprintf("r-%d", i), Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil)); err != nil {
			t.Fatal(err)
		}
	}
	const workers = 8
	claims := make(chan biz.CommandDispatch, workers*2)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			got, err := store.Claim(ctx, fmt.Sprintf("worker-%d", worker), []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 2)
			if err != nil {
				errs <- err
				return
			}
			for _, claim := range got {
				claims <- claim
			}
		}(i)
	}
	wg.Wait()
	close(claims)
	close(errs)
	for err := range errs {
		t.Errorf("concurrent Claim: %v", err)
	}
	seen := make(map[string]struct{}, commands)
	tokens := make(map[string]struct{}, commands)
	for claim := range claims {
		if _, exists := seen[claim.Receipt.ID]; exists {
			t.Errorf("receipt %s claimed more than once", claim.Receipt.ID)
		}
		if _, exists := tokens[claim.Token]; exists {
			t.Errorf("dispatch token %s reused", claim.Token)
		}
		seen[claim.Receipt.ID] = struct{}{}
		tokens[claim.Token] = struct{}{}
	}
	if len(seen) != commands {
		t.Fatalf("claimed %d receipts, want %d", len(seen), commands)
	}
	var attempts int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(dispatch_attempts),0) FROM control_plane_command_receipt WHERE session_id='s'`).Scan(&attempts); err != nil || attempts != commands {
		t.Fatalf("dispatch attempts=%d err=%v, want %d", attempts, err, commands)
	}
}

func TestCommandReceiptConcurrentTerminalCASHasOneWinner(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	receipt, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := store.Claim(ctx, "worker", []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 1)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim: %+v err=%v", claims, err)
	}
	const workers = 8
	applied := make(chan bool, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(complete bool) {
			defer wg.Done()
			var didApply bool
			var err error
			if complete {
				_, didApply, err = store.Complete(ctx, receipt.ID, claims[0].Token, biz.CommandResult{}, commandTestBuilder(biz.CommandStatusCompleted, nil))
			} else {
				_, didApply, err = store.Fail(ctx, receipt.ID, claims[0].Token, "failed", commandTestBuilder(biz.CommandStatusFailed, nil))
			}
			applied <- didApply
			errs <- err
		}(i%2 == 0)
	}
	wg.Wait()
	close(applied)
	close(errs)
	winners := 0
	for didApply := range applied {
		if didApply {
			winners++
		}
	}
	for err := range errs {
		if err != nil && !errors.Is(err, biz.ErrCommandReceiptConflict) {
			t.Errorf("concurrent terminal transition: %v", err)
		}
	}
	if winners != 1 {
		t.Fatalf("terminal winners=%d, want 1", winners)
	}
	got, err := store.GetByID(ctx, receipt.ID)
	if err != nil || !got.Status.IsTerminal() || got.ResultEventSeq <= got.IntentEventSeq {
		t.Fatalf("terminal receipt=%+v err=%v", got, err)
	}
	assertCommandCounts(t, db, "s", 1, 2)
}

func TestCommandReceiptFailTruncatesReplaysAndRollsBack(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	receipt, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := store.Claim(ctx, "worker", []biz.CommandType{biz.CommandTypeChatSubmit}, time.Minute, 1)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim: %+v err=%v", claims, err)
	}
	buildErr := errors.New("failure event marshal failed")
	if _, _, err := store.Fail(ctx, receipt.ID, claims[0].Token, "safe failure", func(biz.CommandReceipt, int64) (biz.EventDeliveryOutboxRow, error) {
		return biz.EventDeliveryOutboxRow{}, buildErr
	}); !errors.Is(err, buildErr) {
		t.Fatalf("Fail error=%v, want build error", err)
	}
	got, err := store.GetByID(ctx, receipt.ID)
	if err != nil || got.Status != biz.CommandStatusAccepted {
		t.Fatalf("receipt after failed build=%+v err=%v", got, err)
	}
	assertCommandCounts(t, db, "s", 1, 1)
	longSummary := strings.Repeat("界", maxCommandErrorLength+10)
	var builds atomic.Int32
	failed, applied, err := store.Fail(ctx, receipt.ID, claims[0].Token, longSummary, commandTestBuilder(biz.CommandStatusFailed, &builds))
	if err != nil || !applied || failed.Status != biz.CommandStatusFailed || len([]rune(failed.Error)) != maxCommandErrorLength {
		t.Fatalf("Fail: receipt=%+v applied=%v err=%v", failed, applied, err)
	}
	replayed, applied, err := store.Fail(ctx, receipt.ID, claims[0].Token, "different", commandTestBuilder(biz.CommandStatusFailed, &builds))
	if err != nil || applied || replayed.Status != biz.CommandStatusFailed || replayed.Error != failed.Error {
		t.Fatalf("Fail replay: receipt=%+v applied=%v err=%v", replayed, applied, err)
	}
	if builds.Load() != 1 {
		t.Fatalf("terminal event builds=%d, want 1", builds.Load())
	}
	if _, _, err := store.Complete(ctx, receipt.ID, claims[0].Token, biz.CommandResult{}, commandTestBuilder(biz.CommandStatusCompleted, nil)); !errors.Is(err, biz.ErrCommandReceiptConflict) {
		t.Fatalf("Complete after Fail error=%v, want conflict", err)
	}
	assertCommandCounts(t, db, "s", 1, 2)
}

func TestCommandReceiptRenewExtendsLeaseMonotonically(t *testing.T) {
	ctx := context.Background()
	store, db := newCommandReceiptTestStore(t)
	receipt, _, err := store.Accept(ctx, biz.CommandIntent{SessionID: "s", RequestID: "r", Type: biz.CommandTypeChatSubmit}, commandTestBuilder(biz.CommandStatusAccepted, nil))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := store.Claim(ctx, "worker", []biz.CommandType{biz.CommandTypeChatSubmit}, 30*time.Second, 1)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claim: %+v err=%v", claims, err)
	}
	var previous time.Time
	if err := db.QueryRowContext(ctx, `SELECT dispatch_lease_until FROM control_plane_command_receipt WHERE id=$1`, receipt.ID).Scan(&previous); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if renewed, err := store.Renew(ctx, receipt.ID, claims[0].Token, 5*time.Second); err != nil || !renewed {
			t.Fatalf("Renew %d: renewed=%v err=%v", i, renewed, err)
		}
		var current time.Time
		if err := db.QueryRowContext(ctx, `SELECT dispatch_lease_until FROM control_plane_command_receipt WHERE id=$1`, receipt.ID).Scan(&current); err != nil {
			t.Fatal(err)
		}
		if !current.After(previous) {
			t.Fatalf("renewal moved lease backwards: previous=%s current=%s", previous, current)
		}
		previous = current
	}
}

func assertCommandCounts(t *testing.T, db *sql.DB, sessionID string, wantReceipts, wantEvents int) {
	t.Helper()
	ctx := context.Background()
	var receipts, events int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM control_plane_command_receipt WHERE session_id=$1`, sessionID).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM event_delivery_outbox WHERE session_id=$1`, sessionID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if receipts != wantReceipts || events != wantEvents {
		t.Fatalf("session %s receipts=%d events=%d, want %d/%d", sessionID, receipts, events, wantReceipts, wantEvents)
	}
}
