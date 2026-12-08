package biz

import (
	"context"
	"strings"
	"unicode"
)

// Reranker scores query-passage relevance for memory recall.
// Implementations may use lexical similarity, Cross-Encoder models, or external APIs.
// Stability:evolving
type Reranker interface {
	// Score returns a relevance score between 0 and 1 for the query-passage pair.
	Score(query, passage string) float64
}

// BatchReranker is an optional extension allowing neural cross-encoders (e.g.
// Infinity / bge-reranker-v2-m3 / Cohere) to score all top-N candidates in a
// single RPC instead of N serial HTTP calls.
// Stability:evolving
type BatchReranker interface {
	Reranker
	ScoreBatch(ctx context.Context, query string, passages []string) []float64
}

// CrossEncoderReranker scores query-passage relevance (bilingual EN + CJK
// bigram lexical proxy when no external neural cross-encoder is configured).
type CrossEncoderReranker struct{}

func NewCrossEncoderReranker() *CrossEncoderReranker { return &CrossEncoderReranker{} }

// Compile-time check: CrossEncoderReranker implements Reranker and BatchReranker.
var (
	_ Reranker      = (*CrossEncoderReranker)(nil)
	_ BatchReranker = (*CrossEncoderReranker)(nil)
)

func (CrossEncoderReranker) Score(query, passage string) float64 {
	return bigramJaccard(strings.ToLower(strings.TrimSpace(query)), strings.ToLower(strings.TrimSpace(passage)))
}

func (r CrossEncoderReranker) ScoreBatch(_ context.Context, query string, passages []string) []float64 {
	out := make([]float64, len(passages))
	for i, p := range passages {
		out[i] = r.Score(query, p)
	}
	return out
}

// lexicalTokensMixed splits text into lowercase ASCII word tokens AND CJK
// character bigrams (falling back to single CJK runes for 1-char runs) so
// Chinese/Japanese/Korean sentences without spaces produce rich lexical units.
func lexicalTokensMixed(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	var asciiBuf []rune
	var cjkRun []rune
	flushASCII := func() {
		if len(asciiBuf) > 0 {
			out = append(out, string(asciiBuf))
			asciiBuf = asciiBuf[:0]
		}
	}
	flushCJK := func() {
		if len(cjkRun) == 1 {
			out = append(out, string(cjkRun[0]))
		} else if len(cjkRun) > 1 {
			for i := 0; i < len(cjkRun)-1; i++ {
				out = append(out, string(cjkRun[i:i+2]))
			}
		}
		cjkRun = cjkRun[:0]
	}
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r):
			flushASCII()
			cjkRun = append(cjkRun, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			flushCJK()
			asciiBuf = append(asciiBuf, unicode.ToLower(r))
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return out
}

func bigramJaccard(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	ta := lexicalTokensMixed(a)
	tb := lexicalTokensMixed(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	// If either side contains CJK bigrams already or has <2 tokens, use
	// unigram-set Jaccard over the mixed token stream so CJK sentences match
	// accurately without double-bigram sparsity.
	if hasCJKRunes(a) || hasCJKRunes(b) || len(ta) < 2 || len(tb) < 2 {
		return unigramJaccard(ta, tb)
	}
	ga := wordBigramsFromTokens(ta)
	gb := wordBigramsFromTokens(tb)
	if len(ga) == 0 || len(gb) == 0 {
		return 0
	}
	inter := 0
	for k := range ga {
		if _, ok := gb[k]; ok {
			inter++
		}
	}
	union := len(ga) + len(gb) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func hasCJKRunes(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

// unigramJaccard computes Jaccard similarity over token sets.
func unigramJaccard(ta, tb []string) float64 {
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	setB := make(map[string]struct{}, len(tb))
	for _, t := range tb {
		setB[t] = struct{}{}
	}
	setA := make(map[string]struct{}, len(ta))
	inter := 0
	for _, t := range ta {
		if _, dup := setA[t]; dup {
			continue
		}
		setA[t] = struct{}{}
		if _, ok := setB[t]; ok {
			inter++
		}
	}
	union := len(setA) + len(setB) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func wordBigramsFromTokens(tokens []string) map[string]struct{} {
	out := make(map[string]struct{})
	if len(tokens) == 1 {
		out[tokens[0]] = struct{}{}
		return out
	}
	for i := 0; i < len(tokens)-1; i++ {
		out[tokens[i]+" "+tokens[i+1]] = struct{}{}
	}
	return out
}
