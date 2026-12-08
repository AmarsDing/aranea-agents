package discussion

import (
	"fmt"
	"regexp"
	"strings"
)

// Format identifies one of the 3 structured multi-agent read-only discussion workflows.
type Format string

const (
	FormatRoundtable Format = "roundtable" // blind R1 + stance convergence + moderator summary
	FormatReview     Format = "review"     // author drafts -> blind reviewers approve/revise -> final
	FormatResearch   Format = "research"   // moderator splits subtopics -> parallel researchers -> synthesis
)

// Stance records whether a roundtable participant held or revised their position.
type Stance string

const (
	StanceMaintain Stance = "maintain"
	StanceRevised  Stance = "revised"
)

// Verdict records a draft reviewer's deterministic conclusion.
type Verdict string

const (
	VerdictApprove Verdict = "approve"
	VerdictRevise  Verdict = "revise"
)

// Member describes one participant (2-5 models/agents) in a group discussion.
type Member struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	AgentKey    string `json:"agent_key"`
	Model       string `json:"model"`
	Position    string `json:"position,omitempty"`
	IsModerator bool   `json:"is_moderator,omitempty"`
}

// Post is one recorded speech in a discussion.
type Post struct {
	Round    int     `json:"round"`
	MemberID string  `json:"member_id"`
	Stage    string  `json:"stage"` // round | draft | review | revise | split | research | summary
	Content  string  `json:"content"`
	Stance   Stance  `json:"stance,omitempty"`
	Verdict  Verdict `json:"verdict,omitempty"`
}

// StepAction tells the orchestrator what to invoke next.
type StepAction struct {
	Kind      string   `json:"kind"` // ask_members | ask_moderator_summary | ask_author | ask_reviewers | ask_split | ask_researchers | done
	Round     int      `json:"round"`
	MemberIDs []string `json:"member_ids,omitempty"`
	Reason    string   `json:"reason,omitempty"`
}

var (
	reDraftEN    = regexp.MustCompile(`\b(?:rfc|design doc|draft|proposal)\b`)
	reResearchEN = regexp.MustCompile(`\b(?:investigate|root cause|benchmark)\b`)
)

// RecommendFormat deterministically recommends a discussion format from topic keywords
// using word-boundary matching for English cues (avoids false positives like "overdraft").
func RecommendFormat(topic string) (Format, string) {
	t := strings.ToLower(strings.TrimSpace(topic))
	draftZH := []string{"起草", "写一份", "文档", "提案", "初稿"}
	researchZH := []string{"为什么", "排查", "调研", "根因", "瓶颈", "调查"}

	draftPos := earliestCuePos(t, draftZH, reDraftEN)
	researchPos := earliestCuePos(t, researchZH, reResearchEN)

	if draftPos >= 0 && (researchPos < 0 || draftPos <= researchPos) {
		return FormatReview, "检测到起草/文档类意图，推荐「起草评审」流程"
	}
	if researchPos >= 0 {
		return FormatResearch, "检测到排查/调研类意图，推荐「分工调研」流程"
	}
	return FormatRoundtable, "默认推荐「圆桌讨论」多视角并发收敛"
}

// AnonymousAliases maps member IDs to unique neutral labels ("成员 A".."成员 Z", "成员 A1"...)
// without collisions even beyond 26 members (P2-6).
func AnonymousAliases(members []Member) map[string]string {
	out := make(map[string]string, len(members))
	for i, m := range members {
		var label string
		if i < 26 {
			label = fmt.Sprintf("成员 %c", 'A'+rune(i))
		} else {
			label = fmt.Sprintf("成员 %c%d", 'A'+rune(i%26), i/26)
		}
		out[m.ID] = label
	}
	return out
}

// NextRoundtableStep computes the next action for a roundtable discussion.
func NextRoundtableStep(members []Member, posts []Post, maxRounds int) StepAction {
	if len(members) == 0 {
		return StepAction{Kind: "done", Reason: "no_members"}
	}
	if maxRounds <= 0 {
		maxRounds = 3
	}
	if hasStage(posts, "summary") {
		return StepAction{Kind: "done", Reason: "summary_completed"}
	}
	modID := moderatorID(members)
	allIDs := memberIDs(members)

	for r := 1; r <= maxRounds; r++ {
		missing := missingMembersInRound(allIDs, posts, r)
		if len(missing) > 0 {
			return StepAction{Kind: "ask_members", Round: r, MemberIDs: missing}
		}
		if r >= 2 && allMaintainedInRound(allIDs, posts, r) {
			return StepAction{Kind: "ask_moderator_summary", Round: r + 1, MemberIDs: []string{modID}, Reason: "consensus_reached"}
		}
	}
	return StepAction{Kind: "ask_moderator_summary", Round: maxRounds + 1, MemberIDs: []string{modID}, Reason: "max_rounds_reached"}
}

// NextReviewStep computes the next step for a Draft & Review workflow.
func NextReviewStep(members []Member, posts []Post, maxRevisions int) StepAction {
	if len(members) == 0 {
		return StepAction{Kind: "done", Reason: "no_members"}
	}
	if maxRevisions <= 0 {
		maxRevisions = 2
	}
	if hasStage(posts, "summary") {
		return StepAction{Kind: "done", Reason: "finalized"}
	}
	authorID := moderatorID(members)
	reviewerIDs := nonModeratorIDs(members, authorID)
	totalDraftCycles := maxRevisions + 1

	for cycle := 1; cycle <= totalDraftCycles; cycle++ {
		draftRound := cycle*2 - 1
		reviewRound := cycle * 2
		if !memberPostedInRound(authorID, posts, draftRound) {
			return StepAction{Kind: "ask_author", Round: draftRound, MemberIDs: []string{authorID}}
		}
		if len(reviewerIDs) == 0 {
			return StepAction{Kind: "ask_moderator_summary", Round: draftRound + 1, MemberIDs: []string{authorID}, Reason: "no_reviewers"}
		}
		missingRev := missingMembersInRound(reviewerIDs, posts, reviewRound)
		if len(missingRev) > 0 {
			return StepAction{Kind: "ask_reviewers", Round: reviewRound, MemberIDs: missingRev}
		}
		if allApprovedInRound(reviewerIDs, posts, reviewRound) {
			return StepAction{Kind: "ask_moderator_summary", Round: reviewRound + 1, MemberIDs: []string{authorID}, Reason: "all_reviewers_approved"}
		}
	}
	return StepAction{Kind: "ask_moderator_summary", Round: totalDraftCycles*2 + 1, MemberIDs: []string{authorID}, Reason: "max_revisions_reached"}
}

// NextResearchStep computes the next step for a Split Research workflow.
func NextResearchStep(members []Member, posts []Post) StepAction {
	if len(members) == 0 {
		return StepAction{Kind: "done", Reason: "no_members"}
	}
	if hasStage(posts, "summary") {
		return StepAction{Kind: "done", Reason: "report_completed"}
	}
	modID := moderatorID(members)
	researchers := nonModeratorIDs(members, modID)
	if !memberPostedInRound(modID, posts, 1) {
		return StepAction{Kind: "ask_split", Round: 1, MemberIDs: []string{modID}}
	}
	if len(researchers) == 0 {
		return StepAction{Kind: "ask_moderator_summary", Round: 2, MemberIDs: []string{modID}, Reason: "no_researchers"}
	}
	if missing := missingMembersInRound(researchers, posts, 2); len(missing) > 0 {
		return StepAction{Kind: "ask_researchers", Round: 2, MemberIDs: missing}
	}
	return StepAction{Kind: "ask_moderator_summary", Round: 3, MemberIDs: []string{modID}, Reason: "research_complete"}
}

// BuildCodingTaskBriefFromConclusion turns a completed discussion summary/report
// into an executable Fleet coding task prompt.
func BuildCodingTaskBriefFromConclusion(topic string, format Format, summary string) string {
	return fmt.Sprintf("基于多智能体「%s」讨论结论执行开发任务：\n\n## 原议题\n%s\n\n## 讨论结论 / 定稿\n%s\n\n请按上述结论在独立 worktree 中实现改动并补充验证测试。",
		format, strings.TrimSpace(topic), strings.TrimSpace(summary))
}

func earliestCuePos(s string, zhCues []string, enRe *regexp.Regexp) int {
	best := -1
	for _, c := range zhCues {
		if idx := strings.Index(s, c); idx >= 0 && (best < 0 || idx < best) {
			best = idx
		}
	}
	if enRe != nil {
		if loc := enRe.FindStringIndex(s); loc != nil && (best < 0 || loc[0] < best) {
			best = loc[0]
		}
	}
	return best
}

func moderatorID(members []Member) string {
	for _, m := range members {
		if m.IsModerator {
			return m.ID
		}
	}
	if len(members) > 0 {
		return members[0].ID
	}
	return ""
}

func memberIDs(members []Member) []string {
	out := make([]string, len(members))
	for i, m := range members {
		out[i] = m.ID
	}
	return out
}

func nonModeratorIDs(members []Member, modID string) []string {
	var out []string
	for _, m := range members {
		if m.ID != modID {
			out = append(out, m.ID)
		}
	}
	return out
}

func hasStage(posts []Post, stage string) bool {
	for _, p := range posts {
		if p.Stage == stage {
			return true
		}
	}
	return false
}

func memberPostedInRound(id string, posts []Post, round int) bool {
	for _, p := range posts {
		if p.Round == round && p.MemberID == id {
			return true
		}
	}
	return false
}

func missingMembersInRound(ids []string, posts []Post, round int) []string {
	var missing []string
	for _, id := range ids {
		if !memberPostedInRound(id, posts, round) {
			missing = append(missing, id)
		}
	}
	return missing
}

func allMaintainedInRound(ids []string, posts []Post, round int) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		found := false
		for _, p := range posts {
			if p.Round == round && p.MemberID == id && p.Stance == StanceMaintain {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func allApprovedInRound(ids []string, posts []Post, round int) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		found := false
		for _, p := range posts {
			if p.Round == round && p.MemberID == id && p.Verdict == VerdictApprove {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
