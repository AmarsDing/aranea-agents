package streamgen

import (
	"sync"
	"testing"
)

func TestLabelEmptyWhenNeverBumped(t *testing.T) {
	if got := Label("inv-never"); got != "" {
		t.Fatalf("Label(never bumped) = %q, want empty", got)
	}
	if got := Label(""); got != "" {
		t.Fatalf("Label(empty) = %q, want empty", got)
	}
}

func TestBumpSequence(t *testing.T) {
	id := "inv-bump-seq"
	if got := Bump(id); got != "reconnect-1" {
		t.Fatalf("first Bump = %q, want reconnect-1", got)
	}
	if got := Label(id); got != "reconnect-1" {
		t.Fatalf("Label after first Bump = %q, want reconnect-1", got)
	}
	if got := Bump(id); got != "reconnect-2" {
		t.Fatalf("second Bump = %q, want reconnect-2", got)
	}
	if got := Label(id); got != "reconnect-2" {
		t.Fatalf("Label after second Bump = %q, want reconnect-2", got)
	}
	// 其他 invocation 不受影响。
	if got := Label("inv-bump-other"); got != "" {
		t.Fatalf("Label(other) = %q, want empty", got)
	}
}

func TestBumpEmptyIDNoop(t *testing.T) {
	if got := Bump(""); got != "" {
		t.Fatalf("Bump(empty) = %q, want empty", got)
	}
	if len(entries) != 0 && entries[""] != nil {
		t.Fatal("Bump(empty) must not create an entry")
	}
}

func TestBumpAndLabelConcurrentRaceFree(t *testing.T) {
	const id = "inv-concurrent-race"
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = Bump(id)
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = Label(id)
			}
		}()
	}
	wg.Wait()
	if got := Label(id); got == "" {
		t.Fatal("expected non-empty label after concurrent bumps")
	}
}
