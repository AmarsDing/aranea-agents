package discussion

import (
	"strings"
	"testing"
)

func TestRecommendFormatAndDiscussionStateMachines(t *testing.T) {
	if f, _ := RecommendFormat("帮我起草一份多租户网关 RFC 提案"); f != FormatReview {
		t.Fatalf("expected review format, got %s", f)
	}
	if f, _ := RecommendFormat("排查为什么 Redis 延迟飙升和瓶颈根因"); f != FormatResearch {
		t.Fatalf("expected research format, got %s", f)
	}
	if f, _ := RecommendFormat("用轮询还是定时器做截止提醒"); f != FormatRoundtable {
		t.Fatalf("expected roundtable format, got %s", f)
	}

	members := []Member{
		{ID: "m1", DisplayName: "Claude", IsModerator: true},
		{ID: "m2", DisplayName: "Codex"},
		{ID: "m3", DisplayName: "Gemini"},
	}
	aliases := AnonymousAliases(members)
	if aliases["m1"] != "成员 A" || aliases["m3"] != "成员 C" {
		t.Fatalf("unexpected anonymous aliases: %+v", aliases)
	}

	// Roundtable converges early when all maintain in round 2.
	posts := []Post{
		{Round: 1, MemberID: "m1"}, {Round: 1, MemberID: "m2"}, {Round: 1, MemberID: "m3"},
		{Round: 2, MemberID: "m1", Stance: StanceMaintain},
		{Round: 2, MemberID: "m2", Stance: StanceMaintain},
		{Round: 2, MemberID: "m3", Stance: StanceMaintain},
	}
	step := NextRoundtableStep(members, posts, 5)
	if step.Kind != "ask_moderator_summary" || step.Reason != "consensus_reached" {
		t.Fatalf("expected early summary on consensus, got %+v", step)
	}

	// Draft & review finishes early when all reviewers approve draft 1.
	revPosts := []Post{
		{Round: 1, MemberID: "m1", Stage: "draft"},
		{Round: 2, MemberID: "m2", Stage: "review", Verdict: VerdictApprove},
		{Round: 2, MemberID: "m3", Stage: "review", Verdict: VerdictApprove},
	}
	revStep := NextReviewStep(members, revPosts, 2)
	if revStep.Kind != "ask_moderator_summary" || revStep.Reason != "all_reviewers_approved" {
		t.Fatalf("expected review finalization, got %+v", revStep)
	}

	// Research splits -> researchers -> synthesis
	resStep1 := NextResearchStep(members, nil)
	if resStep1.Kind != "ask_split" {
		t.Fatalf("expected ask_split, got %+v", resStep1)
	}
	brief := BuildCodingTaskBriefFromConclusion("限流方案", FormatRoundtable, "采用 Redis 滑动窗口")
	if !strings.Contains(brief, "Redis 滑动窗口") {
		t.Fatalf("unexpected task brief: %s", brief)
	}
}
