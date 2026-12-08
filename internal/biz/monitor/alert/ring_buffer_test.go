package alert

import (
	"testing"
	"time"
)

func TestMetricRingBuffer_SeedBucketPreservesOrderAndLiveIncrements(t *testing.T) {
	rb := NewMetricRingBuffer()
	now := time.Now().UTC().Truncate(time.Minute)

	// Simulate a live completion arriving at "now" BEFORE RebuildRingBuffer replays
	// historical buckets (now-10m .. now).
	rb.RecordCompletion("error", 120)
	rb.RecordCompletion("ok", 80)

	// Replay historical buckets out of order relative to the existing "now" bucket.
	rb.seedBucket(now.Add(-10*time.Minute).Unix(), 5, 1)
	rb.seedBucket(now.Add(-5*time.Minute).Unix(), 4, 2)
	// Replay for "now" with a smaller count (DB lag) must not wipe live counts.
	rb.seedBucket(now.Unix(), 1, 0)

	// Verify buckets remain strictly sorted ascending with no duplicates.
	rb.mu.Lock()
	for i := 1; i < len(rb.buckets); i++ {
		if rb.buckets[i].startUnix <= rb.buckets[i-1].startUnix {
			t.Fatalf("buckets out of order at %d: %d <= %d", i, rb.buckets[i].startUnix, rb.buckets[i-1].startUnix)
		}
	}
	rb.mu.Unlock()

	// 15-minute window must include all three buckets: (5+4+2)=11 total, (1+2+1)=4 errors.
	got := rb.SumLastN(15)
	if got.Total != 11 || got.Errors != 4 {
		t.Fatalf("SumLastN(15) = %+v, want Total=11 Errors=4", got)
	}

	// 6-minute window must include now-5m and now: (4+2)=6 total, (2+1)=3 errors.
	got6 := rb.SumLastN(6)
	if got6.Total != 6 || got6.Errors != 3 {
		t.Fatalf("SumLastN(6) = %+v, want Total=6 Errors=3", got6)
	}
}
