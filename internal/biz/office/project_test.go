package office

import (
	"testing"
	"time"
)

func TestEvaluateProjectMetrics_DualDimensionHealthAndProgress(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	past := time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC)
	soon := time.Date(2026, 12, 11, 18, 0, 0, 0, time.UTC)
	far := time.Date(2026, 12, 28, 18, 0, 0, 0, time.UTC)

	// 1. 进行中 + 超过计划交付日 5 天 -> 自动判定已延期（逾期 5 天）
	pOverdue := &OfficeProject{
		Stage:      ProjectStageActive,
		Health:     ProjectHealthOnTrack,
		TargetDate: &past,
		TaskTotal:  4,
		TaskDone:   2,
	}
	EvaluateProjectMetrics(pOverdue, now)
	if pOverdue.EffectiveHealth != ProjectHealthDelayed || pOverdue.OverdueDays != 5 || pOverdue.EffectiveProgress != 50 {
		t.Fatalf("overdue active project: health=%s overdue=%d pct=%d", pOverdue.EffectiveHealth, pOverdue.OverdueDays, pOverdue.EffectiveProgress)
	}

	// 2. 已暂停项目 -> 冻结自动逾期告警，不显示逾期天数
	pPaused := &OfficeProject{
		Stage:      ProjectStagePaused,
		Health:     ProjectHealthOnTrack,
		TargetDate: &past,
	}
	EvaluateProjectMetrics(pPaused, now)
	if pPaused.EffectiveHealth != ProjectHealthOnTrack || pPaused.OverdueDays != 0 {
		t.Fatalf("paused project should freeze auto-overdue: health=%s overdue=%d", pPaused.EffectiveHealth, pPaused.OverdueDays)
	}

	// 3. 临期（≤3天）且进度不足 70% -> 自动提示有风险
	pSoon := &OfficeProject{
		Stage:       ProjectStageActive,
		Health:      ProjectHealthOnTrack,
		TargetDate:  &soon,
		ProgressPct: 30,
	}
	EvaluateProjectMetrics(pSoon, now)
	if pSoon.EffectiveHealth != ProjectHealthAtRisk {
		t.Fatalf("imminent low-progress project should be at_risk, got %s", pSoon.EffectiveHealth)
	}

	// 4. 排期充裕 + 里程碑未逾期 -> 正常，且进度按里程碑+任务客观汇总
	pHealthy := &OfficeProject{
		Stage:      ProjectStageActive,
		Health:     ProjectHealthOnTrack,
		TargetDate: &far,
		TaskTotal:  2,
		TaskDone:   1,
		Milestones: []*OfficeProjectMilestone{
			{ID: "m1", Done: true},
			{ID: "m2", Done: true},
		},
	}
	EvaluateProjectMetrics(pHealthy, now)
	if pHealthy.EffectiveHealth != ProjectHealthOnTrack || pHealthy.EffectiveProgress != 75 {
		t.Fatalf("healthy project: health=%s pct=%d", pHealthy.EffectiveHealth, pHealthy.EffectiveProgress)
	}

	// 5. 已完成阶段 -> 进度恒为 100%、健康度正常、无逾期
	pDone := &OfficeProject{
		Stage:      ProjectStageCompleted,
		Health:     ProjectHealthDelayed,
		TargetDate: &past,
	}
	EvaluateProjectMetrics(pDone, now)
	if pDone.EffectiveHealth != ProjectHealthOnTrack || pDone.EffectiveProgress != 100 || pDone.OverdueDays != 0 {
		t.Fatalf("completed project: health=%s pct=%d overdue=%d", pDone.EffectiveHealth, pDone.EffectiveProgress, pDone.OverdueDays)
	}
}
