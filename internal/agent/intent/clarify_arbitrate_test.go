package intent

import (
	"strings"
	"testing"
)

func TestLooksLikeExplicitInstruction(t *testing.T) {
	if !LooksLikeExplicitInstruction("对 core-sw1 的 eth1 执行 ip link show") {
		t.Fatal("named device + command must be explicit")
	}
	if LooksLikeExplicitInstruction("帮我做个应用") {
		t.Fatal("underspecified task must not look explicit")
	}
	if LooksLikeExplicitInstruction("帮我写一份方案") {
		t.Fatal("underspecified write-a-thing must not look explicit")
	}
}

func TestArbitrateClarification_ExplicitStrips(t *testing.T) {
	art := &Artifact{
		RiskFlags:      []string{RiskFlagNeedsClarification},
		Clarifications: []ClarificationQuestion{{Question: "目标？", Mode: "single", Options: []string{"A", "B"}, Recommended: []string{"A"}}},
	}
	got := ArbitrateClarification("对 core-sw1 执行 ip link show", art)
	if got.NeedsClarification() {
		t.Fatal("explicit instruction must not force clarification")
	}
}

func TestArbitrateClarification_UnderspecifiedKeeps(t *testing.T) {
	art := &Artifact{
		RiskFlags:      []string{RiskFlagNeedsClarification},
		Clarifications: []ClarificationQuestion{{Question: "目标平台？", Mode: "single", Options: []string{"Web", "iOS"}, Recommended: []string{"Web"}}},
	}
	got := ArbitrateClarification("帮我做个应用", art)
	if !got.NeedsClarification() {
		t.Fatal("underspecified task must keep clarification")
	}
	if !ShouldSkipAutoResolveClarification("帮我做个应用", got) {
		t.Fatal("underspecified + recommended must hang, not auto-draft")
	}
}

func TestUnderspecifiedClarifyArtifact_S02(t *testing.T) {
	art := UnderspecifiedClarifyArtifact("帮我弄个报告。")
	if !art.NeedsClarification() {
		t.Fatal("synthetic artifact must trigger the clarification gate")
	}
	if len(art.Clarifications) == 0 || len(art.Clarifications[0].Recommended) != 0 {
		t.Fatal("synthetic questions must not carry recommended defaults")
	}
	for _, opt := range art.Clarifications[0].Options {
		if strings.Contains(opt, "还缺") || strings.Contains(opt, "两者都缺") {
			t.Fatalf("clarification option must be a real user choice, not meta-diagnosis: %q", opt)
		}
	}
}

func TestUnderspecifiedClarifyArtifact_DomainSpecific(t *testing.T) {
	game := UnderspecifiedClarifyArtifact("帮我做个游戏")
	if len(game.Clarifications) != 1 || !strings.Contains(game.Clarifications[0].Question, "游戏") {
		t.Fatalf("game prompt should ask game-specific question, got %+v", game.Clarifications)
	}
	if len(game.Clarifications[0].Recommended) != 0 {
		t.Fatal("game clarify question must not carry recommended defaults")
	}
	if len(game.Clarifications[0].Options) < 3 {
		t.Fatalf("expected >=3 actionable game options, got %+v", game.Clarifications[0].Options)
	}

	app := UnderspecifiedClarifyArtifact("帮我做个工具")
	if len(app.Clarifications) != 1 || !strings.Contains(app.Clarifications[0].Question, "形态") {
		t.Fatalf("app prompt should ask app-specific question, got %+v", app.Clarifications)
	}

	// 明确交付载体词优先于主题词：游戏行业报告应走文档/报告提问，应用架构PPT应走视觉/演示提问
	gameReport := UnderspecifiedClarifyArtifact("帮我写个游戏行业市场报告")
	if len(gameReport.Clarifications) != 1 || strings.Contains(gameReport.Clarifications[0].Question, "游戏") {
		t.Fatalf("game market report must ask document/audience question, got %+v", gameReport.Clarifications)
	}
	appPpt := UnderspecifiedClarifyArtifact("帮我做个应用架构PPT")
	if len(appPpt.Clarifications) != 1 || !strings.Contains(appPpt.Clarifications[0].Question, "视觉/演示") {
		t.Fatalf("app architecture PPT must ask visual/presentation question, got %+v", appPpt.Clarifications)
	}
}

func TestArbitrateClarification_HighRiskKept(t *testing.T) {
	art := &Artifact{
		RiskFlags:      []string{RiskFlagNeedsClarification, "destructive"},
		Clarifications: []ClarificationQuestion{{Question: "确认删库？", Mode: "single", Options: []string{"是", "否"}}},
	}
	got := ArbitrateClarification("对 core-sw1 执行 drop table", art)
	if !got.NeedsClarification() {
		t.Fatal("high-risk must keep clarification")
	}
}
