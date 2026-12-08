package usage

import (
	"testing"
	"time"
)

func TestNormalizeQuery_ExtendedRanges(t *testing.T) {
	u := &Usecase{}
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	qAll := u.normalizeQuery(Query{Range: "all"}, now)
	if qAll.StartDate != "" || qAll.EndDate != "" {
		t.Fatalf("expected empty dates for range=all, got %s..%s", qAll.StartDate, qAll.EndDate)
	}

	q90 := u.normalizeQuery(Query{Range: "90d"}, now)
	if q90.StartDate != "2026-09-09" || q90.EndDate != "2026-12-07" {
		t.Fatalf("unexpected 90d range: %s..%s", q90.StartDate, q90.EndDate)
	}

	q53w := u.normalizeQuery(Query{Range: "53w"}, now)
	if q53w.StartDate != "2025-12-02" || q53w.EndDate != "2026-12-07" {
		t.Fatalf("unexpected 53w range: %s..%s", q53w.StartDate, q53w.EndDate)
	}

	bAll := u.normalizeBreakdownQuery(BreakdownQuery{Range: "all"}, now)
	if bAll.StartDate != "" || bAll.EndDate != "" {
		t.Fatalf("expected empty dates for breakdown range=all, got %s..%s", bAll.StartDate, bAll.EndDate)
	}
}
