package fleet

import (
	"math"
	"sort"
	"sync"
	"time"
)

const maxSavingsLedgerJobs = 5000

// QuotaVerdict classifies a quota window's consumption pace deterministically.
type QuotaVerdict string

const (
	VerdictUnknown   QuotaVerdict = "unknown"
	VerdictOnTrack   QuotaVerdict = "on_track"
	VerdictFast      QuotaVerdict = "fast"      // projected >110% before reset
	VerdictUnderused QuotaVerdict = "underused" // <25% time left and projected >=25% unused
	VerdictExhausted QuotaVerdict = "exhausted"
)

// QuotaWindow describes one compliant budget or rate-limit window (e.g. 5h, 7d, 30d).
type QuotaWindow struct {
	Label         string        `json:"label"`
	UsedPercent   float64       `json:"used_percent"` // 0..100
	WindowLength  time.Duration `json:"window_length"`
	ResetsAt      time.Time     `json:"resets_at"`
	DataUpdatedAt time.Time     `json:"data_updated_at"`
}

// PaceEvaluation holds deterministic pacing metrics including the linear reference tick.
type PaceEvaluation struct {
	Verdict            QuotaVerdict `json:"verdict"`
	ElapsedPercent     float64      `json:"elapsed_percent"`   // linear reference tick (0..100)
	ProjectedEndUsePct float64      `json:"projected_end_pct"` // extrapolated end-of-window %
	DeltaFromLinearPct float64      `json:"delta_from_linear"` // used - elapsed (>0 means faster than linear)
	ProjectedDepleteAt *time.Time   `json:"projected_deplete_at,omitempty"`
}

// EvaluateWindowPace computes deterministic linear pace and depletion forecast.
func EvaluateWindowPace(w QuotaWindow, now time.Time) PaceEvaluation {
	if now.IsZero() {
		now = time.Now()
	}
	if w.WindowLength <= 0 || w.ResetsAt.IsZero() || math.IsNaN(w.UsedPercent) || math.IsInf(w.UsedPercent, 0) {
		return PaceEvaluation{Verdict: VerdictUnknown}
	}
	used := w.UsedPercent
	if used < 0 {
		used = 0
	}
	remaining := w.ResetsAt.Sub(now)
	elapsed := w.WindowLength - remaining
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > w.WindowLength {
		elapsed = w.WindowLength
	}
	elapsedRatio := float64(elapsed) / float64(w.WindowLength)
	elapsedPct := math.Round(elapsedRatio*1000) / 10
	delta := math.Round((used-elapsedPct)*10) / 10

	if used >= 100 {
		return PaceEvaluation{
			Verdict:            VerdictExhausted,
			ElapsedPercent:     elapsedPct,
			ProjectedEndUsePct: math.Round(used*10) / 10,
			DeltaFromLinearPct: delta,
		}
	}
	if remaining <= 0 {
		verdict := VerdictOnTrack
		if used <= 75 {
			verdict = VerdictUnderused
		}
		return PaceEvaluation{
			Verdict:            verdict,
			ElapsedPercent:     100,
			ProjectedEndUsePct: math.Round(used*10) / 10,
			DeltaFromLinearPct: math.Round((used-100)*10) / 10,
		}
	}
	if elapsedRatio < 0.10 {
		return PaceEvaluation{
			Verdict:            VerdictOnTrack,
			ElapsedPercent:     elapsedPct,
			ProjectedEndUsePct: math.Round(used*10) / 10,
			DeltaFromLinearPct: delta,
		}
	}
	projected := used / elapsedRatio
	projectedRounded := math.Round(projected*10) / 10

	eval := PaceEvaluation{
		Verdict:            VerdictOnTrack,
		ElapsedPercent:     elapsedPct,
		ProjectedEndUsePct: projectedRounded,
		DeltaFromLinearPct: delta,
	}
	if projected > 110 {
		eval.Verdict = VerdictFast
		ratePerSec := used / elapsed.Seconds()
		if ratePerSec > 0 {
			secsLeft := (100 - used) / ratePerSec
			t := now.Add(time.Duration(secsLeft * float64(time.Second)))
			eval.ProjectedDepleteAt = &t
		}
	} else if (1-elapsedRatio) < 0.25 && projected <= 75 {
		eval.Verdict = VerdictUnderused
	}
	return eval
}

// AgentQuotaSnapshot pairs an agent ID with its tightest active quota window for ranking.
type AgentQuotaSnapshot struct {
	AgentID string
	Window  QuotaWindow
	Eval    PaceEvaluation
}

// RankAgentsByQuota orders agents from most recommended to least:
// underused -> on_track -> unknown -> fast -> exhausted (soonest reset).
func RankAgentsByQuota(items []AgentQuotaSnapshot, now time.Time) []AgentQuotaSnapshot {
	out := make([]AgentQuotaSnapshot, len(items))
	copy(out, items)
	for i := range out {
		out[i].Eval = EvaluateWindowPace(out[i].Window, now)
	}
	rankTier := func(v QuotaVerdict) int {
		switch v {
		case VerdictUnderused:
			return 0
		case VerdictOnTrack:
			return 1
		case VerdictUnknown:
			return 2
		case VerdictFast:
			return 3
		case VerdictExhausted:
			return 4
		default:
			return 5
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, tj := rankTier(out[i].Eval.Verdict), rankTier(out[j].Eval.Verdict)
		if ti != tj {
			return ti < tj
		}
		if out[i].Eval.Verdict == VerdictExhausted {
			return out[i].Window.ResetsAt.Before(out[j].Window.ResetsAt)
		}
		return out[i].Window.UsedPercent < out[j].Window.UsedPercent
	})
	return out
}

// SmallModelJob records one lightweight side task to quantify API-equivalent savings.
type SmallModelJob struct {
	ID                    string    `json:"id"`
	WorkspaceID           string    `json:"workspace_id,omitempty"`
	Purpose               string    `json:"purpose"` // routing | title | translate | commit | enhance | helper
	SmallModel            string    `json:"small_model"`
	MainModel             string    `json:"main_model"`
	InputTokens           int64     `json:"input_tokens"`
	OutputTokens          int64     `json:"output_tokens"`
	MainContextTokens     int64     `json:"main_context_tokens,omitempty"`
	SmallCostMicroUSD     int64     `json:"small_cost_micro_usd"`
	MainEquivCostMicroUSD int64     `json:"main_equiv_cost_micro_usd"`
	ContextSavedMicroUSD  int64     `json:"context_saved_micro_usd"`
	TotalSavedMicroUSD    int64     `json:"total_saved_micro_usd"`
	RecordedAt            time.Time `json:"recorded_at"`
}

// SmallModelSavingsSummary aggregates ROI across recorded side-model tasks.
type SmallModelSavingsSummary struct {
	JobCount           int              `json:"job_count"`
	SmallSpendMicroUSD int64            `json:"small_spend_micro_usd"`
	TotalSavedMicroUSD int64            `json:"total_saved_micro_usd"`
	ByPurposeMicroUSD  map[string]int64 `json:"by_purpose_micro_usd"`
}

type wsSavingsTotals struct {
	count     int
	spend     int64
	saved     int64
	byPurpose map[string]int64
}

// SmallModelSavingsLedger tracks quantified savings with a bounded recent ring
// plus per-workspace cumulative archived counters so memory stays O(1) and tenants stay isolated (P1-2, P2-9).
type SmallModelSavingsLedger struct {
	mu           sync.Mutex
	jobs         []SmallModelJob
	archivedByWS map[string]*wsSavingsTotals
}

// NewSmallModelSavingsLedger creates a bounded in-memory savings ledger.
func NewSmallModelSavingsLedger() *SmallModelSavingsLedger {
	return &SmallModelSavingsLedger{archivedByWS: make(map[string]*wsSavingsTotals)}
}

// Record calculates model-price delta + main-session cache-read savings (floored at 0).
func (l *SmallModelSavingsLedger) Record(job SmallModelJob, mainCacheReadMicroPer1M int64, includeContextSaving bool) SmallModelJob {
	if job.RecordedAt.IsZero() {
		job.RecordedAt = time.Now().UTC()
	}
	modelDelta := job.MainEquivCostMicroUSD - job.SmallCostMicroUSD
	ctxSaved := int64(0)
	if includeContextSaving && job.MainContextTokens > 0 && mainCacheReadMicroPer1M > 0 {
		ctxSaved = (job.MainContextTokens * mainCacheReadMicroPer1M) / 1_000_000
	}
	total := modelDelta + ctxSaved
	if total < 0 {
		total = 0
	}
	job.ContextSavedMicroUSD = ctxSaved
	job.TotalSavedMicroUSD = total

	l.mu.Lock()
	if l.archivedByWS == nil {
		l.archivedByWS = make(map[string]*wsSavingsTotals)
	}
	if len(l.jobs) >= maxSavingsLedgerJobs {
		evict := l.jobs[0]
		copy(l.jobs, l.jobs[1:])
		l.jobs[len(l.jobs)-1] = job
		bucket := l.archivedByWS[evict.WorkspaceID]
		if bucket == nil {
			bucket = &wsSavingsTotals{byPurpose: make(map[string]int64)}
			l.archivedByWS[evict.WorkspaceID] = bucket
		}
		bucket.count++
		bucket.spend += evict.SmallCostMicroUSD
		bucket.saved += evict.TotalSavedMicroUSD
		bucket.byPurpose[evict.Purpose] += evict.TotalSavedMicroUSD
	} else {
		l.jobs = append(l.jobs, job)
	}
	l.mu.Unlock()
	return job
}

// Summary aggregates total small-model savings by purpose across all recorded jobs.
func (l *SmallModelSavingsLedger) Summary() SmallModelSavingsSummary {
	return l.summaryFiltered("")
}

// SummaryForWorkspace aggregates savings strictly for workspaceID (prevents cross-tenant telemetry leakage, P2-9).
func (l *SmallModelSavingsLedger) SummaryForWorkspace(workspaceID string) SmallModelSavingsSummary {
	if workspaceID == "" {
		return SmallModelSavingsSummary{ByPurposeMicroUSD: make(map[string]int64)}
	}
	return l.summaryFiltered(workspaceID)
}

func (l *SmallModelSavingsLedger) summaryFiltered(wsFilter string) SmallModelSavingsSummary {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := SmallModelSavingsSummary{
		ByPurposeMicroUSD: make(map[string]int64),
	}
	for ws, bucket := range l.archivedByWS {
		if wsFilter != "" && ws != wsFilter {
			continue
		}
		out.JobCount += bucket.count
		out.SmallSpendMicroUSD += bucket.spend
		out.TotalSavedMicroUSD += bucket.saved
		for k, v := range bucket.byPurpose {
			out.ByPurposeMicroUSD[k] += v
		}
	}
	for _, j := range l.jobs {
		if wsFilter != "" && j.WorkspaceID != wsFilter {
			continue
		}
		out.JobCount++
		out.SmallSpendMicroUSD += j.SmallCostMicroUSD
		out.TotalSavedMicroUSD += j.TotalSavedMicroUSD
		out.ByPurposeMicroUSD[j.Purpose] += j.TotalSavedMicroUSD
	}
	return out
}
