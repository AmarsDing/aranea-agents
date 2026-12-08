package jobs

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

// SessionTrashPurger permanently removes recycle-bin sessions whose deleted_at
// is older than cutoff (RFC3339, UTC), returning the purged session IDs.
type SessionTrashPurger interface {
	PurgeDeletedSessionsBefore(ctx context.Context, cutoffRFC3339 string, limit int) ([]string, error)
}

// CronSessionArchiver archives scheduled-task sessions idle since before
// cutoff (C7 retention). Optional: implemented by the session repo.
type CronSessionArchiver interface {
	ArchiveIdleCronSessionsBefore(ctx context.Context, cutoffRFC3339 string) (int, error)
}

const (
	defaultSessionTrashRetentionDays = 30
	defaultCronSessionArchiveDays    = 3
	sessionTrashPurgeBatch           = 200
	// sessionTrashPurgeMaxBatches caps one tick so a large backlog cannot hog the DB.
	sessionTrashPurgeMaxBatches = 20
)

// SessionTrashPurge periodically hard-deletes sessions that have stayed in the
// recycle bin longer than the retention window (A1 真回收站：删除只软删，
// 过保留期后才级联硬删)。
type SessionTrashPurge struct {
	interval      time.Duration
	retentionDays int
	purger        SessionTrashPurger
	lg            loggateway.Logger
}

// NewSessionTrashPurge builds the worker. retentionDays <= 0 uses
// SESSION_TRASH_RETENTION_DAYS or the 30-day default.
func NewSessionTrashPurge(interval time.Duration, retentionDays int, purger SessionTrashPurger, lg loggateway.Logger) *SessionTrashPurge {
	if interval <= 0 {
		interval = time.Hour
	}
	if retentionDays <= 0 {
		retentionDays = SessionTrashRetentionDays()
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &SessionTrashPurge{interval: interval, retentionDays: retentionDays, purger: purger, lg: lg}
}

func (w *SessionTrashPurge) Start(ctx context.Context) {
	if w == nil || w.purger == nil {
		return
	}
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	w.runOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runOnce(ctx)
		}
	}
}

func (w *SessionTrashPurge) runOnce(ctx context.Context) {
	safego.Go(ctx, "session_trash.purge", func() {
		n, err := w.PurgeOnce(ctx, time.Now())
		if err != nil {
			w.lg.Warn("session trash purge failed", loggateway.Err(err))
		} else if n > 0 {
			w.lg.Info("session trash purge removed sessions", loggateway.Int("count", n))
		}
		if archived, aerr := w.ArchiveCronOnce(ctx, time.Now()); aerr != nil {
			w.lg.Warn("cron session archive failed", loggateway.Err(aerr))
		} else if archived > 0 {
			w.lg.Info("cron session archive archived sessions", loggateway.Int("count", archived))
		}
	})
}

// ArchiveCronOnce archives idle scheduled-task sessions when the purger also
// implements CronSessionArchiver; exported for tests.
func (w *SessionTrashPurge) ArchiveCronOnce(ctx context.Context, now time.Time) (int, error) {
	archiver, ok := w.purger.(CronSessionArchiver)
	if !ok {
		return 0, nil
	}
	cutoff := now.UTC().AddDate(0, 0, -CronSessionArchiveDays()).Format(time.RFC3339)
	return archiver.ArchiveIdleCronSessionsBefore(ctx, cutoff)
}

// PurgeOnce purges expired trash relative to now; exported for tests.
func (w *SessionTrashPurge) PurgeOnce(ctx context.Context, now time.Time) (int, error) {
	cutoff := now.UTC().AddDate(0, 0, -w.retentionDays).Format(time.RFC3339)
	total := 0
	for i := 0; i < sessionTrashPurgeMaxBatches; i++ {
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
		ids, err := w.purger.PurgeDeletedSessionsBefore(ctx, cutoff, sessionTrashPurgeBatch)
		if err != nil {
			return total, err
		}
		total += len(ids)
		if len(ids) < sessionTrashPurgeBatch {
			break
		}
	}
	return total, nil
}

// SessionTrashRetentionDays reads SESSION_TRASH_RETENTION_DAYS (default 30).
func SessionTrashRetentionDays() int {
	raw := strings.TrimSpace(os.Getenv("SESSION_TRASH_RETENTION_DAYS"))
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return n
	}
	return defaultSessionTrashRetentionDays
}

// SessionTrashPurgeDisabled reports the SESSION_TRASH_PURGE_DISABLED kill switch.
func SessionTrashPurgeDisabled() bool {
	raw := strings.TrimSpace(strings.ToLower(os.Getenv("SESSION_TRASH_PURGE_DISABLED")))
	return raw == "1" || raw == "true" || raw == "yes"
}

// CronSessionArchiveDays reads SESSION_CRON_ARCHIVE_DAYS (default 3).
func CronSessionArchiveDays() int {
	raw := strings.TrimSpace(os.Getenv("SESSION_CRON_ARCHIVE_DAYS"))
	if n, err := strconv.Atoi(raw); err == nil && n > 0 {
		return n
	}
	return defaultCronSessionArchiveDays
}
