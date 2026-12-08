package biz

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestChunkEvidenceText(t *testing.T) {
	if got := ChunkEvidenceText("  short message  ", 300, 40); len(got) != 1 || got[0] != "short message" {
		t.Fatalf("short text must stay one chunk, got %v", got)
	}
	var words []string
	for i := 0; i < 700; i++ {
		words = append(words, "w"+string(rune('a'+i%26)))
		if i%50 == 49 {
			words[len(words)-1] += "."
		}
	}
	text := strings.Join(words, " ")
	chunks := ChunkEvidenceText(text, 300, 40)
	if len(chunks) < 3 {
		t.Fatalf("700 words must split into >=3 chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		n := len(strings.Fields(c))
		if n > 320 {
			t.Fatalf("chunk %d has %d words", i, n)
		}
	}
	// Consecutive chunks overlap.
	last := strings.Fields(chunks[0])
	tail := last[len(last)-5:]
	if !strings.Contains(chunks[1], strings.Join(tail, " ")) {
		t.Fatalf("chunks must overlap: tail %v not in next chunk", tail)
	}

	// CJK: each character counts as a unit.
	cjk := strings.Repeat("我们今天讨论了项目预算和发布计划。", 40) // 680 runes
	cc := ChunkEvidenceText(cjk, 300, 40)
	if len(cc) < 2 {
		t.Fatalf("long CJK text must split, got %d chunk", len(cc))
	}
	for _, c := range cc {
		if utf8.RuneCountInString(c) > 340 {
			t.Fatalf("CJK chunk too long: %d runes", utf8.RuneCountInString(c))
		}
	}
}

func TestAnnotateRelativeDates(t *testing.T) {
	anchor := time.Date(2026, 12, 1, 15, 0, 0, 0, time.Local)
	got := AnnotateRelativeDates("我昨天去了杭州，明天回上海", anchor)
	if !strings.Contains(got, "昨天[=2026-11-30]") || !strings.Contains(got, "明天[=2026-12-02]") {
		t.Fatalf("relative dates not annotated: %q", got)
	}
	if !strings.Contains(got, "去了杭州") {
		t.Fatalf("original wording must be kept: %q", got)
	}
	if plain := AnnotateRelativeDates("没有日期的句子", anchor); plain != "没有日期的句子" {
		t.Fatalf("text without dates must be unchanged: %q", plain)
	}
}

func TestFormatEvidenceCue(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, loc)
	hits := []EvidenceHit{
		{EvidenceChunk: EvidenceChunk{Role: "user", Content: "我昨天把预算定成了 200 万", SaidAt: "2026-12-01T06:30:00Z"}, Score: 0.03},
		{EvidenceChunk: EvidenceChunk{Role: "assistant", Content: "好的，已记下 200 万的预算", SaidAt: "2026-12-01T06:31:00Z"}, Neighbor: true},
	}
	cue := FormatEvidenceCue(hits, now, loc, 2000)
	for _, want := range []string{"<memory_evidence>", "[2026-12-01 周二 14:30 · 6 天前] 用户：我昨天[=2026-11-30]把预算定成了 200 万", "  ↳ [2026-12-01 周二 14:31 · 6 天前] 助手：", "</memory_evidence>"} {
		if !strings.Contains(cue, want) {
			t.Fatalf("cue lacks %q:\n%s", want, cue)
		}
	}
	// Lines are never cut: a tiny budget drops lines instead.
	if small := FormatEvidenceCue(hits, now, loc, 120); strings.Contains(small, "200 万的预") && !strings.Contains(small, "200 万的预算") {
		t.Fatalf("line was cut mid-way:\n%s", small)
	}
	if FormatEvidenceCue(nil, now, loc, 2000) != "" {
		t.Fatal("no hits -> no block")
	}
}

type fakeEvidenceStore struct {
	rows       map[string]EvidenceChunk
	embedded   map[string]bool
	recallQ    EvidenceQuery
	upsertCall int
}

func newFakeEvidenceStore() *fakeEvidenceStore {
	return &fakeEvidenceStore{rows: map[string]EvidenceChunk{}, embedded: map[string]bool{}}
}

func (f *fakeEvidenceStore) ExistingEvidenceIDs(_ context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		if _, ok := f.rows[id]; ok {
			out[id] = true
		}
	}
	return out, nil
}

func (f *fakeEvidenceStore) UpsertEvidence(_ context.Context, chunks []EvidenceChunk, embs [][]float32) error {
	f.upsertCall++
	for i, c := range chunks {
		f.rows[c.ID] = c
		if i < len(embs) && len(embs[i]) > 0 {
			f.embedded[c.ID] = true
		}
	}
	return nil
}

func (f *fakeEvidenceStore) RecallEvidence(_ context.Context, q EvidenceQuery) ([]EvidenceHit, error) {
	f.recallQ = q
	return nil, nil
}

func (f *fakeEvidenceStore) DeleteEvidenceBySession(context.Context, string) error { return nil }

type fakeEvidenceEmbedder struct {
	fail  string
	calls int
}

func (e *fakeEvidenceEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	e.calls++
	if e.fail != "" && strings.Contains(text, e.fail) {
		return nil, errors.New("embed down")
	}
	return []float32{0.1, 0.2}, nil
}

func TestEvidenceUsecase_IndexMessages(t *testing.T) {
	st := newFakeEvidenceStore()
	emb := &fakeEvidenceEmbedder{fail: "embedding breaks"}
	uc := NewEvidenceUsecase(st, emb, nil)
	msgs := []EvidenceMessage{
		{ID: "m1", Role: "user", Content: "我的邮箱是 someone@example.com，预算 200 万", TurnOrder: 1000, CreatedAt: "2026-12-01T06:30:00Z"},
		{ID: "m2", Role: "assistant", Content: "好的，记下了", TurnOrder: 1001},
		{ID: "m3", Role: "tool", Content: "raw tool output must not be stored", TurnOrder: 1002},
		{ID: "m4", Role: "user", Content: "this embedding breaks", TurnOrder: 2000},
		{ID: "", Role: "user", Content: "no id"},
	}
	n, err := uc.IndexMessages(context.Background(), "u1", "ag1", "s1", msgs)
	if err != nil || n != 3 {
		t.Fatalf("want 3 chunks written, got %d %v", n, err)
	}
	for _, c := range st.rows {
		if strings.Contains(c.Content, "someone@example.com") {
			t.Fatalf("PII must be redacted before storage: %q", c.Content)
		}
		if c.Role == "tool" {
			t.Fatal("tool messages must not be stored")
		}
	}
	if len(st.embedded) != 2 {
		t.Fatalf("embedding failure must still store the chunk lexical-only; embedded=%d", len(st.embedded))
	}
	// Re-indexing the same messages is a no-op (no new embeddings either).
	before := emb.calls
	n, err = uc.IndexMessages(context.Background(), "u1", "ag1", "s1", msgs)
	if err != nil || n != 0 || emb.calls != before {
		t.Fatalf("re-index must be idempotent, got n=%d calls+%d err=%v", n, emb.calls-before, err)
	}
}

func TestEvidenceUsecase_RecallEmbedsQueryOnce(t *testing.T) {
	st := newFakeEvidenceStore()
	emb := &fakeEvidenceEmbedder{}
	uc := NewEvidenceUsecase(st, emb, nil)
	if _, err := uc.Recall(context.Background(), EvidenceQuery{UserID: "u1", AgentID: "ag1", Query: "预算多少"}); err != nil {
		t.Fatal(err)
	}
	if emb.calls != 1 || len(st.recallQ.QueryEmbedding) != 2 {
		t.Fatalf("query must be embedded once and forwarded, calls=%d q=%+v", emb.calls, st.recallQ)
	}
	if hits, _ := uc.Recall(context.Background(), EvidenceQuery{UserID: "", Query: "x"}); hits != nil {
		t.Fatal("no user -> no recall")
	}
}

func TestHasDanglingSubjectAndConversationDate(t *testing.T) {
	for s, want := range map[string]bool{
		"他喜欢喝拿铁":                     true,
		"这个方案被否决了":                   true,
		"It runs on Postgres":        true,
		"用户喜欢喝拿铁":                    false,
		"这周用户在杭州出差":                  false,
		"The user prefers dark mode": false,
		"此前用户住在上海":                   false,
	} {
		if got := HasDanglingSubject(s); got != want {
			t.Errorf("HasDanglingSubject(%q) = %v, want %v", s, got, want)
		}
	}
	d := ConversationDate([]ConsolidateMessage{
		{CreatedAt: "2026-12-01T06:30:00Z"},
		{CreatedAt: ""},
		{CreatedAt: "2026-12-03T01:00:00Z"},
	})
	if d.Format("2006-01-02") != "2026-12-03" {
		t.Fatalf("latest message date expected, got %v", d)
	}
	if !ConversationDate(nil).IsZero() {
		t.Fatal("no messages -> zero time")
	}
}

func TestFormatRecordedAt(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, loc)
	if got := FormatRecordedAt("2026-12-01T06:30:00Z", now, loc); got != "记于 2026-12-01 · 6 天前" {
		t.Fatalf("got %q", got)
	}
	if FormatRecordedAt("not a time", now, loc) != "" || FormatRecordedAt("", now, loc) != "" {
		t.Fatal("non-timestamps must render nothing")
	}
}
