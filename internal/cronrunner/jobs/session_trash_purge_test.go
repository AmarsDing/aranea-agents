package jobs

import (
	"context"
	"testing"
	"time"
)

type fakeTrashPurger struct {
	cutoffs []string
	batches [][]string
}

func (f *fakeTrashPurger) PurgeDeletedSessionsBefore(_ context.Context, cutoff string, _ int) ([]string, error) {
	f.cutoffs = append(f.cutoffs, cutoff)
	if len(f.batches) == 0 {
		return nil, nil
	}
	b := f.batches[0]
	f.batches = f.batches[1:]
	return b, nil
}

func TestSessionTrashPurge_PurgeOnceUsesRetentionCutoffAndDrainsBatches(t *testing.T) {
	full := make([]string, sessionTrashPurgeBatch)
	for i := range full {
		full[i] = "s"
	}
	f := &fakeTrashPurger{batches: [][]string{full, {"a", "b"}}}
	w := NewSessionTrashPurge(time.Hour, 30, f, nil)
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	n, err := w.PurgeOnce(context.Background(), now)
	if err != nil {
		t.Fatalf("PurgeOnce: %v", err)
	}
	if n != sessionTrashPurgeBatch+2 {
		t.Fatalf("purged = %d, want %d", n, sessionTrashPurgeBatch+2)
	}
	if len(f.cutoffs) != 2 || f.cutoffs[0] != "2026-12-01T10:00:00Z" {
		t.Fatalf("cutoffs = %v, want two calls at 2026-12-01T10:00:00Z", f.cutoffs)
	}
}

type fakeTrashPurgerWithArchive struct {
	fakeTrashPurger
	archiveCutoff string
}

func (f *fakeTrashPurgerWithArchive) ArchiveIdleCronSessionsBefore(_ context.Context, cutoff string) (int, error) {
	f.archiveCutoff = cutoff
	return 4, nil
}

func TestSessionTrashPurge_ArchiveCronOnce(t *testing.T) {
	t.Setenv("SESSION_CRON_ARCHIVE_DAYS", "")
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	plain := NewSessionTrashPurge(time.Hour, 30, &fakeTrashPurger{}, nil)
	if n, err := plain.ArchiveCronOnce(context.Background(), now); err != nil || n != 0 {
		t.Fatalf("purger without archiver: n=%d err=%v, want 0,nil", n, err)
	}

	f := &fakeTrashPurgerWithArchive{}
	w := NewSessionTrashPurge(time.Hour, 30, f, nil)
	n, err := w.ArchiveCronOnce(context.Background(), now)
	if err != nil || n != 4 {
		t.Fatalf("ArchiveCronOnce: n=%d err=%v", n, err)
	}
	if f.archiveCutoff != "2026-12-28T10:00:00Z" {
		t.Fatalf("archive cutoff = %q, want default 3 days before now", f.archiveCutoff)
	}
}

func TestSessionTrashRetentionDaysEnv(t *testing.T) {
	t.Setenv("SESSION_TRASH_RETENTION_DAYS", "7")
	if got := SessionTrashRetentionDays(); got != 7 {
		t.Fatalf("retention = %d, want 7", got)
	}
	t.Setenv("SESSION_TRASH_RETENTION_DAYS", "bad")
	if got := SessionTrashRetentionDays(); got != defaultSessionTrashRetentionDays {
		t.Fatalf("retention = %d, want default", got)
	}
}
