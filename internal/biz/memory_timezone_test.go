package biz

import (
	"strings"
	"testing"
	"time"
)

// A message said at 10:00 Beijing time on 11-28 is 02:00Z. Rendered in a
// UTC-5 host zone it became 11-27 21:00 and "昨天" became 11-26; memory dates
// must come from the memory zone, not from the host.
func TestMemoryDatesUseMemoryZoneNotHostZone(t *testing.T) {
	if got := resolveMemoryLocation("", "").String(); got != DefaultMemoryTimezone {
		t.Fatalf("default zone = %s", got)
	}
	if got := resolveMemoryLocation("Europe/Berlin", "America/New_York").String(); got != "Europe/Berlin" {
		t.Fatalf("ARANEA_MEMORY_TZ must win, got %s", got)
	}
	if got := resolveMemoryLocation("Not/AZone", "").String(); got != DefaultMemoryTimezone {
		t.Fatalf("invalid zone must fall back, got %s", got)
	}

	sh := resolveMemoryLocation("", "")
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, sh)
	said := normalizeEvidenceTime("2026-11-28T10:00:00+08:00")
	hits := []EvidenceHit{{EvidenceChunk: EvidenceChunk{ID: "e1", Role: "user", Content: "昨天去体检，医生说我有点轻度脂肪肝。", SaidAt: said}}}
	cue := FormatEvidenceCue(hits, now, nil, 2000)
	if !strings.Contains(cue, "2026-11-28") || !strings.Contains(cue, "昨天[=2026-11-27]") {
		t.Fatalf("evidence must be dated in the memory zone:\n%s", cue)
	}
	if rec := FormatRecordedAt("2026-11-28T02:00:00Z", now, nil); !strings.HasPrefix(rec, "记于 2026-11-28") {
		t.Fatalf("recorded-at = %q", rec)
	}
	// An explicit zone is still honoured.
	ny, _ := time.LoadLocation("America/New_York")
	if rec := FormatRecordedAt("2026-11-28T02:00:00Z", now, ny); !strings.HasPrefix(rec, "记于 2026-11-27") {
		t.Fatalf("explicit zone ignored: %q", rec)
	}
}
