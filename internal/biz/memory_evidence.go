package biz

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aranea-agents/pkg/loggateway"
)

// Verbatim evidence layer (2026-12-07).
//
// L3 facts are an LLM's lossy rewrite of what was said; once a detail is not
// extracted (an event, a tense, an intermediate number) it is gone. This layer
// keeps what the user and the assistant actually said, cut into small,
// self-describing chunks (who, when), and retrieves them with a lexical plus a
// vector lane fused by reciprocal rank, returning each hit with its adjacent
// turns. The top systems of AML Cycle 2 across text and multimodal tracks
// (Resurface, mnemotree, starwingMem, Khipu) are built on this shape; see
// docs/aranea-agents/plan/2026-12-07-记忆模块深度检查与前沿提升方案.md §1.4.

// EvidenceChunk is one verbatim slice of a chat message.
type EvidenceChunk struct {
	ID        string
	UserID    string
	AgentID   string
	SessionID string
	MessageID string
	Role      string // user | assistant
	// TurnOrder orders messages inside a session (neighbour expansion).
	TurnOrder  int
	ChunkIndex int
	Content    string
	// SaidAt is when the message was sent (RFC3339); empty when unknown.
	SaidAt string
}

// EvidenceHit is a recalled chunk. Neighbor marks an adjacent turn added for
// context rather than matched by the query.
type EvidenceHit struct {
	EvidenceChunk
	Score    float64
	Neighbor bool
}

// EvidenceQuery scopes one evidence recall.
type EvidenceQuery struct {
	UserID  string
	AgentID string
	// ExcludeSessionID skips the live session, whose recent turns are already
	// in the prompt as history.
	ExcludeSessionID string
	Query            string
	QueryEmbedding   []float32
	Limit            int
	// NeighborRadius is how many adjacent messages to attach per matched hit.
	NeighborRadius int
}

// EvidenceStore persists and retrieves verbatim chunks.
// Stability:evolving
type EvidenceStore interface {
	// ExistingEvidenceIDs returns which of ids are already stored.
	ExistingEvidenceIDs(ctx context.Context, ids []string) (map[string]bool, error)
	// UpsertEvidence stores chunks; embeddings[i] (optional) belongs to chunks[i].
	UpsertEvidence(ctx context.Context, chunks []EvidenceChunk, embeddings [][]float32) error
	RecallEvidence(ctx context.Context, q EvidenceQuery) ([]EvidenceHit, error)
	DeleteEvidenceBySession(ctx context.Context, sessionID string) error
}

// EvidenceMessage is the minimal message view the indexer consumes.
type EvidenceMessage struct {
	ID        string
	Role      string
	Content   string
	TurnOrder int
	CreatedAt string
}

// EvidenceEmbedder embeds one text (the memory embedding service).
type EvidenceEmbedder interface {
	Embed(ctx context.Context, text string) ([]float32, error)
}

const (
	evidenceChunkWords   = 300
	evidenceChunkOverlap = 40
	evidenceMaxMsgRunes  = 12000
	evidenceEmbedTimeout = 3 * time.Second
)

// EvidenceUsecase indexes and recalls the verbatim evidence layer.
type EvidenceUsecase struct {
	store    EvidenceStore
	embedder EvidenceEmbedder
	lg       loggateway.Logger
}

// NewEvidenceUsecase returns nil when store is nil (layer disabled).
func NewEvidenceUsecase(store EvidenceStore, embedder EvidenceEmbedder, lg loggateway.Logger) *EvidenceUsecase {
	if store == nil {
		return nil
	}
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &EvidenceUsecase{store: store, embedder: embedder, lg: lg.With(loggateway.Domain("memory_evidence"))}
}

// EvidenceChunkID is stable for (session, message, chunk) so re-indexing the
// same message is idempotent.
func EvidenceChunkID(sessionID, messageID string, chunkIndex int) string {
	sum := sha1.Sum([]byte(strings.TrimSpace(sessionID) + "|" + strings.TrimSpace(messageID) + "|" + strconv.Itoa(chunkIndex)))
	return "ev-" + hex.EncodeToString(sum[:12])
}

// IndexMessages stores the user and assistant messages of one session that
// are not indexed yet. Content is PII/secret-redacted with the same detectors
// as L3 facts before it is stored or embedded. Returns how many chunks were
// written. Embedding failures still store the chunk (lexical lane only).
func (uc *EvidenceUsecase) IndexMessages(ctx context.Context, userID, agentID, sessionID string, msgs []EvidenceMessage) (int, error) {
	if uc == nil || uc.store == nil {
		return 0, nil
	}
	userID, agentID, sessionID = strings.TrimSpace(userID), strings.TrimSpace(agentID), strings.TrimSpace(sessionID)
	if userID == "" || sessionID == "" {
		return 0, nil
	}
	var chunks []EvidenceChunk
	for _, m := range msgs {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		if role != "user" && role != "assistant" {
			continue
		}
		text := strings.TrimSpace(m.Content)
		if text == "" || strings.TrimSpace(m.ID) == "" {
			continue
		}
		if r := []rune(text); len(r) > evidenceMaxMsgRunes {
			text = string(r[:evidenceMaxMsgRunes])
		}
		if scan := ScanPII(text); scan.PIIFlag {
			text = scan.RedactedStatement
		}
		for i, part := range ChunkEvidenceText(text, evidenceChunkWords, evidenceChunkOverlap) {
			chunks = append(chunks, EvidenceChunk{
				ID:         EvidenceChunkID(sessionID, m.ID, i),
				UserID:     userID,
				AgentID:    agentID,
				SessionID:  sessionID,
				MessageID:  strings.TrimSpace(m.ID),
				Role:       role,
				TurnOrder:  m.TurnOrder,
				ChunkIndex: i,
				Content:    part,
				SaidAt:     normalizeEvidenceTime(m.CreatedAt),
			})
		}
	}
	if len(chunks) == 0 {
		return 0, nil
	}
	ids := make([]string, len(chunks))
	for i, c := range chunks {
		ids[i] = c.ID
	}
	existing, err := uc.store.ExistingEvidenceIDs(ctx, ids)
	if err != nil {
		return 0, err
	}
	fresh := chunks[:0]
	for _, c := range chunks {
		if !existing[c.ID] {
			fresh = append(fresh, c)
		}
	}
	if len(fresh) == 0 {
		return 0, nil
	}
	var embeddings [][]float32
	if uc.embedder != nil {
		embeddings = make([][]float32, len(fresh))
		for i, c := range fresh {
			ectx, cancel := context.WithTimeout(ctx, evidenceEmbedTimeout)
			vec, eerr := uc.embedder.Embed(ectx, evidenceEmbedText(c))
			cancel()
			if eerr != nil {
				uc.lg.Warn("evidence chunk embedding failed; stored for lexical recall only",
					loggateway.StepID("memory.evidence.embed"), loggateway.Err(eerr))
				continue
			}
			embeddings[i] = vec
		}
	}
	if err := uc.store.UpsertEvidence(ctx, fresh, embeddings); err != nil {
		return 0, err
	}
	return len(fresh), nil
}

// evidenceEmbedText prefixes the speaker so "I moved to Hangzhou" said by the
// user and quoted by the assistant do not embed identically.
func evidenceEmbedText(c EvidenceChunk) string {
	return c.Role + ": " + c.Content
}

// Recall embeds the query once and runs the store's hybrid recall.
func (uc *EvidenceUsecase) Recall(ctx context.Context, q EvidenceQuery) ([]EvidenceHit, error) {
	if uc == nil || uc.store == nil {
		return nil, nil
	}
	q.Query = strings.TrimSpace(q.Query)
	if q.Query == "" || strings.TrimSpace(q.UserID) == "" {
		return nil, nil
	}
	if q.QueryEmbedding == nil && uc.embedder != nil {
		ectx, cancel := context.WithTimeout(ctx, evidenceEmbedTimeout)
		vec, err := uc.embedder.Embed(ectx, q.Query)
		cancel()
		if err == nil {
			q.QueryEmbedding = vec
		}
	}
	return uc.store.RecallEvidence(ctx, q)
}

// ChunkEvidenceText splits text into chunks of about maxWords "words", where a
// Latin word and a single CJK character each count as one, overlapping by
// overlap words. Short text stays one chunk. Cuts prefer sentence ends.
func ChunkEvidenceText(text string, maxWords, overlap int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if maxWords <= 0 {
		maxWords = evidenceChunkWords
	}
	if overlap < 0 || overlap >= maxWords {
		overlap = 0
	}
	units := evidenceUnits(text)
	if len(units) <= maxWords+maxWords/6 {
		return []string{text}
	}
	var out []string
	start := 0
	for start < len(units) {
		end := start + maxWords
		if end >= len(units) {
			end = len(units)
		} else {
			// Back off to the nearest sentence end in the last quarter.
			for j := end; j > start+maxWords*3/4; j-- {
				if units[j-1].sentenceEnd {
					end = j
					break
				}
			}
		}
		out = append(out, strings.TrimSpace(text[units[start].from:units[end-1].to]))
		if end >= len(units) {
			break
		}
		next := end - overlap
		if next <= start {
			next = end
		}
		start = next
	}
	return out
}

type evidenceUnit struct {
	from, to    int
	sentenceEnd bool
}

// evidenceUnits tokenizes into word-ish units with byte offsets.
func evidenceUnits(text string) []evidenceUnit {
	var units []evidenceUnit
	i := 0
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch {
		case unicode.IsSpace(r):
			i += size
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			units = append(units, evidenceUnit{from: i, to: i + size})
			i += size
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			j := i
			for j < len(text) {
				r2, s2 := utf8.DecodeRuneInString(text[j:])
				if !(unicode.IsLetter(r2) || unicode.IsDigit(r2) || r2 == '_' || r2 == '\'' || r2 == '-') || unicode.Is(unicode.Han, r2) {
					break
				}
				j += s2
			}
			units = append(units, evidenceUnit{from: i, to: j})
			i = j
		default:
			// Punctuation attaches to the previous unit.
			if len(units) > 0 {
				units[len(units)-1].to = i + size
				if strings.ContainsRune(".!?。！？；;\n", r) {
					units[len(units)-1].sentenceEnd = true
				}
			}
			i += size
		}
	}
	return units
}

func normalizeEvidenceTime(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return raw
}

var evidenceWeekdayCN = []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

// evidenceAbsoluteDateRe recognizes spans that already name a calendar date.
var evidenceAbsoluteDateRe = regexp.MustCompile(`\d{4}\s*[-/年.]\s*\d{1,2}|\d{1,2}\s*月\s*\d{1,2}\s*[日号]|\d{1,2}/\d{1,2}`)

// FormatEvidenceCue renders recalled chunks as a <memory_evidence> block.
// Each line says when and who, how long ago, and spells out relative dates
// inside the quote ("昨天[=2026-11-30]") so the answering model does not have
// to do date arithmetic it is known to get wrong (arXiv 2611.17806). Hits stay
// in relevance order; neighbours follow their parent. Lines are kept whole:
// once the budget is reached the rest are dropped, never cut.
func FormatEvidenceCue(hits []EvidenceHit, now time.Time, loc *time.Location, maxRunes int) string {
	if len(hits) == 0 {
		return ""
	}
	if loc == nil {
		loc = MemoryLocation()
	}
	if maxRunes <= 0 {
		maxRunes = 2400
	}
	const header = "<memory_evidence>\n以下是与当前问题相关的过往对话原话（按相关度排列，方括号内为说话时间）：\n"
	const footer = "</memory_evidence>"
	budget := maxRunes - utf8.RuneCountInString(header) - utf8.RuneCountInString(footer)
	var b strings.Builder
	used := 0
	for _, h := range hits {
		line := formatEvidenceLine(h, now, loc)
		n := utf8.RuneCountInString(line)
		if used+n > budget {
			continue
		}
		b.WriteString(line)
		used += n
	}
	if used == 0 {
		return ""
	}
	return header + b.String() + footer
}

func formatEvidenceLine(h EvidenceHit, now time.Time, loc *time.Location) string {
	speaker := "用户"
	if h.Role == "assistant" {
		speaker = "助手"
	}
	content := strings.Join(strings.Fields(h.Content), " ")
	stamp := ""
	if t, err := time.Parse(time.RFC3339, h.SaidAt); err == nil {
		lt := t.In(loc)
		stamp = fmt.Sprintf("%s %s %s", lt.Format("2006-01-02"), evidenceWeekdayCN[lt.Weekday()], lt.Format("15:04"))
		if ago := humanizeAgo(now.In(loc), lt); ago != "" {
			stamp += " · " + ago
		}
		content = AnnotateRelativeDates(content, lt)
	}
	prefix := "- "
	if h.Neighbor {
		prefix = "  ↳ "
	}
	if stamp == "" {
		return fmt.Sprintf("%s%s：%s\n", prefix, speaker, content)
	}
	return fmt.Sprintf("%s[%s] %s：%s\n", prefix, stamp, speaker, content)
}

// FormatRecordedAt renders when a memory was recorded and how long ago, e.g.
// "记于 2026-12-01 · 6 天前". Empty when raw is not a timestamp.
func FormatRecordedAt(raw string, now time.Time, loc *time.Location) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if loc == nil {
		loc = MemoryLocation()
	}
	var t time.Time
	var err error
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if t, err = time.Parse(layout, raw); err == nil {
			break
		}
	}
	if err != nil {
		return ""
	}
	lt := t.In(loc)
	out := "记于 " + lt.Format("2006-01-02")
	if ago := humanizeAgo(now.In(loc), lt); ago != "" {
		out += " · " + ago
	}
	return out
}

// humanizeAgo renders the distance between two times as calendar days.
func humanizeAgo(now, then time.Time) string {
	dn := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	dt := time.Date(then.Year(), then.Month(), then.Day(), 0, 0, 0, 0, now.Location())
	days := int(dn.Sub(dt).Hours() / 24)
	switch {
	case days < 0:
		return ""
	case days == 0:
		return "今天"
	case days == 1:
		return "昨天"
	case days < 60:
		return strconv.Itoa(days) + " 天前"
	case days < 730:
		return strconv.Itoa(days/30) + " 个月前"
	default:
		return strconv.Itoa(days/365) + " 年前"
	}
}

// AnnotateRelativeDates appends the absolute date after each relative date
// expression in text, resolved against anchor (when it was said): "昨天" ->
// "昨天[=2026-11-30]". The original wording is kept. Reuses the resolver the
// evaluation stack already ships (memory_eval_time.go).
func AnnotateRelativeDates(text string, anchor time.Time) string {
	hits := resolveEvalDateExprs(text, anchor)
	if len(hits) == 0 {
		return text
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].start < hits[j].start })
	var b strings.Builder
	last := 0
	for _, h := range hits {
		if h.start < last || h.end > len(text) || h.start >= h.end {
			continue
		}
		span := text[h.start:h.end]
		// An expression that already is an absolute date needs no annotation.
		if evidenceAbsoluteDateRe.MatchString(span) {
			continue
		}
		b.WriteString(text[last:h.end])
		b.WriteString("[=" + h.day.Format("2006-01-02") + "]")
		last = h.end
	}
	b.WriteString(text[last:])
	return b.String()
}
