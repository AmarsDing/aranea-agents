package biz

import (
	"context"
	"strings"
	"testing"

	"aranea-agents/pkg/loggateway"
)

func TestL4GraphUsecase_WriteFromUserText_UserIsolation(t *testing.T) {
	repo := &mockL4GraphRepo{
		entitySnap: L4EntitySnapshot{
			ID:     "l4-person-ag1-u1-alice",
			UserID: "u1",
			Name:   "Alice",
		},
		entityOk: true,
	}
	uc := NewL4GraphUsecase(repo, loggateway.NewNoop())

	// User u2 writes a different name; must NOT collide with u1's entity snapshot.
	n, err := uc.WriteFromUserText(context.Background(), "ag1", "u2", "My name is Bob")
	if err != nil {
		t.Fatalf("WriteFromUserText(u2): %v", err)
	}
	if n == 0 {
		t.Fatal("expected at least 1 written entity for u2")
	}

	wantAnchor := userProfileEntityID("ag1", "u2")
	if wantAnchor == userProfileEntityID("ag1", "u1") {
		t.Fatalf("anchor IDs collided across users: %s", wantAnchor)
	}
	foundPerson := false
	for _, e := range repo.entities {
		if e.EntityType == "person" {
			foundPerson = true
			if e.ID == repo.entitySnap.ID {
				t.Fatalf("u2 person entity reused u1's entity ID %q", e.ID)
			}
			if e.UserID != "u2" {
				t.Fatalf("person UserID=%q, want u2", e.UserID)
			}
			if !strings.Contains(e.ID, "u2") {
				t.Fatalf("person ID=%q should include userID u2", e.ID)
			}
		}
	}
	if !foundPerson {
		t.Fatal("expected person entity to be written for u2")
	}
}

func TestRecallCompositeLayered_PropagatesUserIDToL2(t *testing.T) {
	l2Stub := &l2RecallerStub{}
	l3Stub := &l3RecallerStub{}
	uc := NewMemoryCompositeRecallUsecase(nil)
	if uc == nil {
		uc = &MemoryCompositeRecallUsecase{}
	}
	uc.SetLayerRecallers(l2Stub, l3Stub)

	_, err := uc.RecallComposite(context.Background(), CompositeRecallQuery{
		AgentID:   "ag-1",
		SessionID: "sess-1",
		UserID:    "user-42",
		Query:     "project status",
		Limit:     5,
	})
	if err != nil {
		t.Fatalf("RecallComposite: %v", err)
	}
	if l2Stub.got.UserID != "user-42" {
		t.Fatalf("L2RecallQuery.UserID=%q, want user-42", l2Stub.got.UserID)
	}
}
