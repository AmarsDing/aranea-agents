package biz

import (
	"context"
	"strings"
)

// ReflectiveAction is the closed-loop controller decision per hop (MemR3).
type ReflectiveAction string

const (
	ReflectiveActionAnswer   ReflectiveAction = "answer"
	ReflectiveActionRetrieve ReflectiveAction = "retrieve"
)

// ReflectiveEvidence is one normalized grounded evidence unit tracked inside
// the MemR3 Global Evidence-Gap Tracker (E_k).
type ReflectiveEvidence struct {
	ID       string
	Domain   MemoryDomain
	Content  string
	Score    float64
	Entities []string
}

// EvidenceGapState tracks grounded evidence E_k and unresolved information
// gaps G_k across bounded reflective retrieval hops.
type EvidenceGapState struct {
	Query          string
	Evidence       []ReflectiveEvidence
	UnresolvedGaps []string
	HopsExecuted   int
	StoppedEarly   bool
}

// ReflectiveHopFetcher executes one retrieval hop for a given query string.
type ReflectiveHopFetcher func(ctx context.Context, query string, limit int) ([]ReflectiveEvidence, error)

// SufficiencyVerdict tells the controller whether current evidence is sufficient
// or specifies targeted follow-up gap queries (entities / code symbols / visual cues).
type SufficiencyVerdict struct {
	Action         ReflectiveAction
	MissingGaps    []string
	FollowupQuery  string
	Confidence     float64
}

// EvidenceSufficiencyEvaluator abstracts the reflective router (can be backed
// by a 15ms calibrated JEV System-One `evidence_sufficiency` decision model or
// a deterministic heuristic fallback).
type EvidenceSufficiencyEvaluator interface {
	EvaluateSufficiency(ctx context.Context, state EvidenceGapState) SufficiencyVerdict
}

// HeuristicSufficiencyTopScore is the top-evidence score at which the
// production recall path stops after hop 1. The JEV evidence_enough shadow
// records the same threshold as its incumbent verdict.
const HeuristicSufficiencyTopScore = 0.55

// HeuristicSufficiencyEvaluator provides a zero-latency deterministic router
// when JEV is not yet live: stops at Hop 1 whenever top evidence is strong
// (>= 0.55) or sufficient hits cover the query; triggers Hop 2 when evidence
// is sparse/weak and query tokens reveal uncovered entities or code symbols.
type HeuristicSufficiencyEvaluator struct {
	MinTopScore float64
}

var reflectiveStopTokens = map[string]struct{}{
	// English stopwords / question fillers
	"the": {}, "and": {}, "for": {}, "with": {}, "that": {}, "this": {}, "from": {}, "have": {},
	"what": {}, "when": {}, "where": {}, "which": {}, "who": {}, "whom": {}, "whose": {}, "why": {}, "how": {},
	"should": {}, "would": {}, "could": {}, "about": {}, "into": {}, "your": {}, "mine": {}, "please": {},
	"does": {}, "did": {}, "are": {}, "was": {}, "were": {}, "been": {}, "will": {}, "can": {}, "not": {},
	// Chinese stopwords / question fillers / greetings
	"请问": {}, "什么": {}, "怎么": {}, "怎样": {}, "为什么": {}, "现在": {}, "目前": {}, "应该": {},
	"可以": {}, "能够": {}, "需要": {}, "一下": {}, "我们": {}, "你们": {}, "他们": {}, "这个": {},
	"那个": {}, "这些": {}, "那些": {}, "如果": {}, "因为": {}, "所以": {}, "但是": {}, "还是": {},
	"或者": {}, "是否": {}, "有没有": {}, "帮我": {}, "告诉": {}, "知道": {}, "看看": {}, "分析": {},
	"谢谢": {}, "感谢": {}, "好的": {}, "收到": {}, "明白": {}, "了解": {}, "你好": {}, "您好": {},
	"再见": {}, "辛苦": {}, "哈哈": {}, "没事": {}, "不用": {}, "没关系": {}, "没问题": {},
}

func isSalientReflectiveGapToken(tok string) bool {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return false
	}
	if _, stop := reflectiveStopTokens[tok]; stop {
		return false
	}
	runes := []rune(tok)
	hasCJK := false
	for _, r := range runes {
		if r >= 0x4E00 && r <= 0x9FFF {
			hasCJK = true
			break
		}
	}
	if hasCJK {
		// Reject noisy 2-char CJK bigrams containing common function/pronoun particles.
		if len(runes) < 2 {
			return false
		}
		for _, r := range runes {
			switch r {
			case '的', '了', '吗', '呢', '吧', '啊', '哦', '呀', '我', '你', '他', '她', '它', '这', '那', '在', '是', '有', '要', '会', '能', '请', '问', '用', '做', '看', '给', '把', '被', '和', '与', '或', '也', '都', '就', '还', '很', '再', '现', '应', '该':
				return false
			}
		}
		return true
	}
	// ASCII/code/entity tokens: require at least 3 chars to avoid short noise.
	return len(runes) >= 3
}

func (e HeuristicSufficiencyEvaluator) EvaluateSufficiency(_ context.Context, st EvidenceGapState) SufficiencyVerdict {
	minTop := e.MinTopScore
	if minTop <= 0 {
		minTop = 0.55
	}
	topScore := 0.0
	var combined strings.Builder
	for _, ev := range st.Evidence {
		if ev.Score > topScore {
			topScore = ev.Score
		}
		combined.WriteString(" ")
		combined.WriteString(strings.ToLower(ev.Content))
	}
	corpus := combined.String()
	// Strong Hop-1 evidence stops immediately unless a genuine ASCII/entity
	// token or an uncovered CJK phrase (not a cross-word bigram artifact) is missing.
	qTokens := lexicalTokensMixed(strings.ToLower(st.Query))
	matched := make([]bool, len(qTokens))
	for i, tok := range qTokens {
		if tok != "" && strings.Contains(corpus, tok) {
			matched[i] = true
		}
	}
	var gaps []string
	var asciiGaps int
	seen := map[string]struct{}{}
	for i, tok := range qTokens {
		if matched[i] || !isSalientReflectiveGapToken(tok) {
			continue
		}
		if _, dup := seen[tok]; dup {
			continue
		}
		seen[tok] = struct{}{}
		if hasCJKRunes(tok) {
			// Skip cross-word CJK bigram artifacts where both adjacent overlapping
			// bigrams (or both constituent characters individually) are already covered
			// in the retrieved corpus.
			runes := []rune(tok)
			if len(runes) == 2 {
				prevMatched := i > 0 && matched[i-1]
				nextMatched := i+1 < len(qTokens) && matched[i+1]
				if (prevMatched && nextMatched) ||
					(strings.ContainsRune(corpus, runes[0]) && strings.ContainsRune(corpus, runes[1])) {
					continue
				}
			}
		} else {
			asciiGaps++
		}
		gaps = append(gaps, tok)
		if len(gaps) >= 4 {
			break
		}
	}
	if len(st.Evidence) > 0 && topScore >= minTop && asciiGaps == 0 && len(gaps) <= 1 {
		return SufficiencyVerdict{Action: ReflectiveActionAnswer, Confidence: topScore}
	}
	if len(gaps) == 0 {
		return SufficiencyVerdict{Action: ReflectiveActionAnswer, Confidence: topScore}
	}
	return SufficiencyVerdict{
		Action:        ReflectiveActionRetrieve,
		MissingGaps:   gaps,
		FollowupQuery: strings.Join(gaps, " "),
		Confidence:    0.6,
	}
}

// ReflectiveRecallController implements bounded 2-step MemR3 closed-loop
// retrieval: Hop 1 fetches initial candidates; only when the sufficiency
// evaluator detects an unresolved gap G_1 does it trigger Hop 2, hard-capped
// at MaxHops (default 2) to protect P95 turn latency.
type ReflectiveRecallController struct {
	evaluator EvidenceSufficiencyEvaluator
	maxHops   int
}

// NewReflectiveRecallController builds a bounded reflective controller.
func NewReflectiveRecallController(eval EvidenceSufficiencyEvaluator, maxHops int) *ReflectiveRecallController {
	if eval == nil {
		eval = HeuristicSufficiencyEvaluator{}
	}
	if maxHops <= 0 {
		maxHops = 2
	}
	if maxHops > 3 {
		maxHops = 3
	}
	return &ReflectiveRecallController{evaluator: eval, maxHops: maxHops}
}

// Recall executes bounded closed-loop retrieval and returns the deduplicated
// evidence list together with the final EvidenceGapState for observability.
func (c *ReflectiveRecallController) Recall(
	ctx context.Context,
	query string,
	limit int,
	fetch ReflectiveHopFetcher,
) (EvidenceGapState, error) {
	st := EvidenceGapState{Query: strings.TrimSpace(query)}
	if c == nil || fetch == nil || st.Query == "" {
		return st, nil
	}
	if limit <= 0 {
		limit = 8
	}
	seenID := map[string]struct{}{}
	merge := func(batch []ReflectiveEvidence) {
		for _, ev := range batch {
			key := strings.TrimSpace(ev.ID)
			if key == "" {
				key = strings.TrimSpace(ev.Content)
			}
			if key == "" {
				continue
			}
			if _, dup := seenID[key]; dup {
				continue
			}
			seenID[key] = struct{}{}
			st.Evidence = append(st.Evidence, ev)
		}
	}

	curQuery := st.Query
	for hop := 1; hop <= c.maxHops; hop++ {
		batch, err := fetch(ctx, curQuery, limit)
		if err != nil {
			if hop == 1 {
				return st, err
			}
			break
		}
		st.HopsExecuted = hop
		merge(batch)
		if hop >= c.maxHops {
			break
		}
		verdict := c.evaluator.EvaluateSufficiency(ctx, st)
		st.UnresolvedGaps = verdict.MissingGaps
		if verdict.Action == ReflectiveActionAnswer || strings.TrimSpace(verdict.FollowupQuery) == "" {
			st.StoppedEarly = true
			break
		}
		curQuery = strings.TrimSpace(verdict.FollowupQuery)
		GlobalMemoryTelemetry.RecordHop2Triggered()
	}
	return st, nil
}
