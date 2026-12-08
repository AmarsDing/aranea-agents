package data

import (
	"context"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/data/testhelper"
	"aranea-agents/pkg/loggateway"
)

// A1 + B1 regression test:
//  1. Soft-deleting a session keeps its steps_v2 intact (true recycle bin).
//  2. SearchSessions with status="deleted" returns the trashed session (fixes B1).
//  3. GetSessionByIDIncludingDeleted finds the trashed session for Restore authorization.
//  4. RestoreSession restores the session with all steps preserved.
//  5. PurgeDeletedSessionsBefore hard-deletes expired trashed sessions and cascades steps_v2.
func TestSessionRecycleBin_DeleteListRestoreAndPurge(t *testing.T) {
	client, db := testhelper.SetupTestPG(t)
	d := &Data{}
	d.SetEntClientForTest(client, db, loggateway.NewNoop())
	repo := NewSessionRepo(d, nil, nil).(*sessionRepo)
	stepRepo := NewStepV2Repo(d, loggateway.NewNoop())
	ctx := context.Background()

	sess, err := repo.CreateSession(ctx, biz.Session{
		ID:          "sess-trash-1",
		WorkspaceID: "ws-default",
		UserID:      "1",
		AgentID:     "agent-1",
		Title:       "回收站测试会话",
		Status:      "completed",
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	for i, stepID := range []string{"step-trash-1", "step-trash-2"} {
		_, err := stepRepo.CreateStep(ctx, biz.Step{
			ID:        stepID,
			SessionID: sess.ID,
			TaskID:    "task-trash-1",
			TurnID:    "turn-trash-1",
			Seq:       int64(i + 1),
			Kind:      biz.StepKindReply,
			Status:    biz.StepStatusCompleted,
			Content:   "hello",
		})
		if err != nil {
			t.Fatalf("CreateStep %s: %v", stepID, err)
		}
	}

	// 1. DeleteSession moves session into recycle bin without wiping steps.
	n, err := repo.DeleteSession(ctx, sess.ID)
	if err != nil || n != 1 {
		t.Fatalf("DeleteSession = (%d, %v), want (1, nil)", n, err)
	}

	// 2. B1: SearchSessions(status="deleted") must find the deleted session.
	deletedList, err := repo.SearchSessions(ctx, biz.SessionSearchQuery{
		WorkspaceID: "ws-default",
		Status:      "deleted",
		Limit:       20,
	})
	if err != nil {
		t.Fatalf("SearchSessions(deleted): %v", err)
	}
	if len(deletedList.Items) != 1 || deletedList.Items[0].ID != sess.ID {
		t.Fatalf("expected 1 deleted session %q, got %d items", sess.ID, len(deletedList.Items))
	}

	// 3. GetSessionByIDIncludingDeleted finds the trashed session (needed by RestoreSession authz).
	if _, err := repo.GetSessionByIDIncludingDeleted(ctx, sess.ID); err != nil {
		t.Fatalf("GetSessionByIDIncludingDeleted: %v", err)
	}

	// 4. RestoreSession recovers the session and steps_v2 count is unchanged.
	restored, err := repo.RestoreSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("RestoreSession: %v", err)
	}
	if restored.DeletedAt != "" {
		t.Fatalf("expected empty deleted_at after restore, got %q", restored.DeletedAt)
	}
	stepsAfterRestore, err := stepRepo.ListStepsBySession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("ListStepsBySession after restore: %v", err)
	}
	if len(stepsAfterRestore) != 2 {
		t.Fatalf("A1: expected 2 steps preserved after delete+restore, got %d", len(stepsAfterRestore))
	}

	// 5. Delete again and purge with future cutoff -> hard deleted + steps cascaded.
	if _, err := repo.DeleteSession(ctx, sess.ID); err != nil {
		t.Fatalf("second DeleteSession: %v", err)
	}
	cutoff := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	purged, err := repo.PurgeDeletedSessionsBefore(ctx, cutoff, 10)
	if err != nil {
		t.Fatalf("PurgeDeletedSessionsBefore: %v", err)
	}
	if len(purged) != 1 || purged[0] != sess.ID {
		t.Fatalf("expected purged [%s], got %v", sess.ID, purged)
	}
	stepsAfterPurge, err := stepRepo.ListStepsBySession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("ListStepsBySession after purge: %v", err)
	}
	if len(stepsAfterPurge) != 0 {
		t.Fatalf("expected 0 steps after purge, got %d", len(stepsAfterPurge))
	}
}
