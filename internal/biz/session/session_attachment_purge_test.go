package session

// session_attachment_purge_test.go — T-3 附件生命周期（2026-10-26 评审
// 二轮）：会话删除级联清理附件的接线钉板。

import (
	"context"
	"fmt"
	"testing"
)

type mockTrashPurgeRepo struct {
	*mockSessionRepo
	purgeFn func(ctx context.Context, cutoff string, limit int) ([]string, error)
}

func (m *mockTrashPurgeRepo) PurgeDeletedSessionsBefore(ctx context.Context, cutoff string, limit int) ([]string, error) {
	if m.purgeFn != nil {
		return m.purgeFn(ctx, cutoff, limit)
	}
	return nil, nil
}

// ① Delete 移入回收站（真软删）必须保留附件，以便 Restore 完整恢复。
func TestSessionUsecase_DeleteKeepsAttachmentsForRecycleBin(t *testing.T) {
	repo := &mockSessionRepo{
		getSessionByIDFn: func(_ context.Context, id string) (Session, error) {
			return Session{ID: id, AgentID: "agent-1", Status: string(SessionStatusCompleted)}, nil
		},
		deleteSessionFn: func(context.Context, string) (int, error) { return 1, nil },
	}

	var purged []string
	uc := newTestUsecase(repo, &mockAgentLookup{}, &mockTeamLookup{})
	uc.SetAttachmentPurger(func(_ context.Context, sessionID string) error {
		purged = append(purged, sessionID)
		return nil
	})

	if err := uc.Delete(context.Background(), "s-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(purged) != 0 {
		t.Fatalf("A1: soft delete (recycle bin) must keep session attachments for restore, got %v", purged)
	}
}

// ①b PurgeExpiredTrash 永久清理过期回收站会话时触发附件清理。
func TestSessionUsecase_PurgeExpiredTrashPurgesAttachments(t *testing.T) {
	repo := &mockSessionRepo{}
	purgerRepo := &mockTrashPurgeRepo{
		mockSessionRepo: repo,
		purgeFn: func(_ context.Context, _ string, _ int) ([]string, error) {
			return []string{"s-old-1", "s-old-2"}, nil
		},
	}
	var purged []string
	uc := newTestUsecase(repo, &mockAgentLookup{}, &mockTeamLookup{})
	uc.sessionMutator = purgerRepo
	uc.SetAttachmentPurger(func(_ context.Context, sessionID string) error {
		purged = append(purged, sessionID)
		return nil
	})

	n, err := uc.PurgeExpiredTrash(context.Background(), 30, 100)
	if err != nil {
		t.Fatalf("purge expired trash: %v", err)
	}
	if n != 2 || len(purged) != 2 || purged[0] != "s-old-1" || purged[1] != "s-old-2" {
		t.Fatalf("expected 2 purged sessions with attachments cleaned, got n=%d purged=%v", n, purged)
	}
}

// ② Archive 不触发附件清理——归档是可恢复冻结，附件必须随会话存活。
func TestSessionUsecase_ArchiveKeepsAttachments(t *testing.T) {
	repo := &mockSessionRepo{
		getSessionByIDFn: func(_ context.Context, id string) (Session, error) {
			return Session{ID: id, AgentID: "agent-1", Status: string(SessionStatusCompleted)}, nil
		},
		archiveSessionFn: func(context.Context, string) (int, error) { return 1, nil },
	}

	var purged []string
	uc := newTestUsecase(repo, &mockAgentLookup{}, &mockTeamLookup{})
	uc.SetAttachmentPurger(func(_ context.Context, sessionID string) error {
		purged = append(purged, sessionID)
		return nil
	})

	if err := uc.Archive(context.Background(), "s-1"); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if len(purged) != 0 {
		t.Fatalf("T-3: archive must NOT purge attachments (restorable freeze), got %v", purged)
	}
}

// ③ purger 失败只告警不回滚——会话已软删，删除主流程返回成功。
func TestSessionUsecase_PurgeFailureDoesNotFailDelete(t *testing.T) {
	repo := &mockSessionRepo{
		getSessionByIDFn: func(_ context.Context, id string) (Session, error) {
			return Session{ID: id, AgentID: "agent-1", Status: string(SessionStatusCompleted)}, nil
		},
		deleteSessionFn: func(context.Context, string) (int, error) { return 1, nil },
	}

	uc := newTestUsecase(repo, &mockAgentLookup{}, &mockTeamLookup{})
	uc.SetAttachmentPurger(func(context.Context, string) error { return fmt.Errorf("disk gone") })

	if err := uc.Delete(context.Background(), "s-1"); err != nil {
		t.Fatalf("T-3: purge failure must not fail the delete, got %v", err)
	}
}

// ④ 保护态会话删除被拒时不触发附件清理（与 FR-7 对照组同语义）。
func TestSessionUsecase_ProtectedSessionDoesNotPurge(t *testing.T) {
	repo := &mockSessionRepo{
		getSessionByIDFn: func(_ context.Context, id string) (Session, error) {
			return Session{ID: id, AgentID: "agent-1", Status: string(SessionStatusRunning)}, nil
		},
	}

	var purged []string
	uc := newTestUsecase(repo, &mockAgentLookup{}, &mockTeamLookup{})
	uc.SetAttachmentPurger(func(_ context.Context, sessionID string) error {
		purged = append(purged, sessionID)
		return nil
	})

	if err := uc.Delete(context.Background(), "s-1"); err == nil {
		t.Fatal("protected session must not delete")
	}
	if len(purged) != 0 {
		t.Fatalf("T-3: rejected delete must not purge, got %v", purged)
	}
}
