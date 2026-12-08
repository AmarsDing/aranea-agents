package intent

import (
	"strings"

	"aranea-agents/internal/biz"
)

// ArbitrateClarification is the dual-source clarify decision (Q2).
// Intent may propose needs_clarification; memory/recommended-defaults must
// not silently rewrite the lane:
//   - explicit instruction (named device/URL/IP) → strip clarify (armB)
//   - underspecified "帮我做个…" → keep clarify; caller must hang, not auto-resolve (armA)
//
// High-risk flags always keep clarify.
func ArbitrateClarification(userText string, art *Artifact) *Artifact {
	if art == nil || !art.NeedsClarification() {
		return art
	}
	if art.HasHighRiskFlag() {
		return art
	}
	if LooksLikeExplicitInstruction(userText) {
		return art.CloneWithoutClarification()
	}
	return art
}

// ShouldSkipAutoResolveClarification reports armA: recommended defaults
// must not "draft as usual" over a vague request. The gate should hang.
func ShouldSkipAutoResolveClarification(userText string, art *Artifact) bool {
	if art == nil || !art.NeedsClarification() {
		return false
	}
	return LooksLikeUnderspecifiedTask(userText)
}

// UnderspecifiedClarifyArtifact is the single-writer clarify commit when
// the user asked for a nameless deliverable. Intent LLM proposing
// needs_clarification is optional — Wave 4 arbitration never ran on
// 0831-r2 S02 because intent never proposed clarify.
//
// 根据用户输入按领域给出「可直接点选的具体方案」问题，禁止把系统内部诊断词
// （如"还缺对象/受众""两者都缺"）直接当成选项呈现给用户；且刻意不填
// Recommended，保持 armA 必须挂起等待用户决策的不变量。
func UnderspecifiedClarifyArtifact(userText string) *Artifact {
	trimmed := strings.TrimSpace(userText)
	lower := strings.ToLower(trimmed)

	q := buildDomainClarifyQuestion(lower)
	return &Artifact{
		RefinedGoal:    trimmed,
		IntentKind:     "task",
		Ambiguities:    []string{q.ambiguity},
		RiskFlags:      []string{RiskFlagNeedsClarification},
		Clarifications: []ClarificationQuestion{q.question},
	}
}

type domainClarifySpec struct {
	ambiguity string
	question  ClarificationQuestion
}

func buildDomainClarifyQuestion(lowerText string) domainClarifySpec {
	// 优先识别明确的交付载体词（文档/报告/演示文稿/视觉物料），
	// 避免「帮我写个游戏行业市场报告」「帮我做个应用架构 PPT」被领域主题词误判成开发游戏或应用。
	switch {
	case containsAnySubstr(lowerText, []string{"图片", "海报", "图标", "logo", "视频", "动画", "ppt", "演示文稿"}):
		return domainClarifySpec{
			ambiguity: "缺少视觉风格与使用场景",
			question: ClarificationQuestion{
				Question: "这份视觉/演示内容主要用于什么场景，期望什么风格？",
				Mode:     biz.ClarificationModeSingle,
				Options: []string{
					"商务汇报 / 正式展示（简洁专业风）",
					"社媒宣传 / 活动推广（吸睛高对比）",
					"科技感 / 极简现代风",
					"插画 / 创意轻松风",
				},
			},
		}
	case containsAnySubstr(lowerText, []string{"报告", "方案", "总结", "文档", "文章", "计划", "指南", "手册", "周报", "月报", "稿件", "企划", "调研"}):
		return domainClarifySpec{
			ambiguity: "交付物缺少目标受众、风格或篇幅要求",
			question: ClarificationQuestion{
				Question: "这份内容主要给谁看，期望什么风格和篇幅？",
				Mode:     biz.ClarificationModeSingle,
				Options: []string{
					"自己或内部团队使用（精炼要点版）",
					"面向领导或客户汇报（结构完整正式版）",
					"对外发布或展示（通俗易读版）",
				},
			},
		}
	case containsAnySubstr(lowerText, []string{"游戏", "小游戏", "game", "rpg", "闯关", "对战"}):
		return domainClarifySpec{
			ambiguity: "缺少游戏类型与运行形态偏好",
			question: ClarificationQuestion{
				Question: "你想做什么类型和运行形态的游戏？",
				Mode:     biz.ClarificationModeSingle,
				Options: []string{
					"2D 休闲网页小游戏（如贪吃蛇 / 2048 / 俄罗斯方块，单文件直接打开）",
					"3D 网页交互小游戏（Three.js 浏览器运行）",
					"文字冒险 / 剧情解谜 / RPG 游戏",
					"街机动作 / 射击 / 跑酷游戏",
				},
			},
		}
	case containsAnySubstr(lowerText, []string{"应用", "工具", "网站", "网页", "系统", "程序", "脚本", "插件", "小程序", "app", "tool", "web", "cli"}):
		return domainClarifySpec{
			ambiguity: "缺少应用运行形态与核心能力定位",
			question: ClarificationQuestion{
				Question: "你想做成什么形态、优先实现哪类核心能力？",
				Mode:     biz.ClarificationModeSingle,
				Options: []string{
					"单文件网页原型（浏览器直接打开可用）",
					"完整前后端 Web 应用",
					"命令行 / 本地自动化脚本工具",
					"桌面小工具或浏览器插件",
				},
			},
		}
	default:
		return domainClarifySpec{
			ambiguity: "交付物缺少目标受众、风格或篇幅要求",
			question: ClarificationQuestion{
				Question: "这份内容主要给谁看，期望什么风格和篇幅？",
				Mode:     biz.ClarificationModeSingle,
				Options: []string{
					"自己或内部团队使用（精炼要点版）",
					"面向领导或客户汇报（结构完整正式版）",
					"对外发布或展示（通俗易读版）",
				},
			},
		}
	}
}
