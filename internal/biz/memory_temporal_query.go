package biz

import (
	"regexp"
	"strings"
	"time"
)

// TemporalQueryPlan captures StateMem / Graphiti temporal query intent so
// recall can include superseded (valid_until != '') facts when the user asks
// about historical states ("before migration", "previously", "as of 2026-08").
type TemporalQueryPlan struct {
	IsTemporal        bool
	IncludeSuperseded bool
	AsOf              *time.Time
	Cue               string
}

var (
	temporalPastPhraseRe = regexp.MustCompile(`(?i)(以前|曾经|原来|之前|此前|当初|过去|上次|迁移前|改动前|修改前|重构前|上个月|去年|previously|used\s+to|before\s+|prior\s+to|originally|earlier|historically|as\s+of\s+)`)
	temporalISODateRe    = regexp.MustCompile(`\b(20\d{2})[-/.](0?[1-9]|1[0-2])(?:[-/.](0?[1-9]|[12]\d|3[01]))?\b`)
)

// ParseTemporalQueryIntent detects whether a query asks about historical or
// evolving state (StateMemBench) and extracts an optional AsOf anchor date.
func ParseTemporalQueryIntent(query string, now time.Time) TemporalQueryPlan {
	q := strings.TrimSpace(query)
	if q == "" {
		return TemporalQueryPlan{}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	plan := TemporalQueryPlan{}
	if m := temporalPastPhraseRe.FindString(q); m != "" {
		plan.IsTemporal = true
		plan.IncludeSuperseded = true
		plan.Cue = strings.TrimSpace(m)
	}
	if m := temporalISODateRe.FindStringSubmatch(q); len(m) >= 3 {
		year := m[1]
		month := m[2]
		if len(month) == 1 {
			month = "0" + month
		}
		day := "01"
		if len(m) >= 4 && m[3] != "" {
			day = m[3]
			if len(day) == 1 {
				day = "0" + day
			}
		}
		if parsed, err := time.Parse("2006-01-02", year+"-"+month+"-"+day); err == nil {
			t := parsed.UTC()
			plan.AsOf = &t
			plan.IsTemporal = true
			if t.Before(now.AddDate(0, 0, -1)) {
				plan.IncludeSuperseded = true
			}
			if plan.Cue == "" {
				plan.Cue = m[0]
			}
		}
	}
	return plan
}
