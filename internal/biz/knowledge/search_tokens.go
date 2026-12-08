package knowledge

import (
	"strings"
	"unicode"
)

// BuildSearchTokenString 把文本切分为适合 PG to_tsvector('simple', ...) 的词元串（A5）：
//   - 连续 ASCII 字母/数字/下划线按小写单词切出（长度 ≥ 1）。
//   - 连续 CJK 字符按相邻二元组（bigram）切出；若连续 CJK 仅 1 字也保留单字。
// 这样写入 search_tokens tsvector 列后，中英文均走 GIN 倒排索引，彻底消除全表扫描。
func BuildSearchTokenString(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	var out []string
	var asciiBuf strings.Builder
	var cjkBuf []rune

	flushASCII := func() {
		if asciiBuf.Len() == 0 {
			return
		}
		tok := strings.ToLower(asciiBuf.String())
		asciiBuf.Reset()
		if tok != "" {
			out = append(out, tok)
		}
	}
	flushCJK := func() {
		n := len(cjkBuf)
		if n == 0 {
			return
		}
		if n == 1 {
			out = append(out, string(cjkBuf[0]))
		} else {
			for i := 0; i < n-1; i++ {
				out = append(out, string(cjkBuf[i:i+2]))
			}
		}
		cjkBuf = cjkBuf[:0]
	}

	for _, r := range text {
		switch {
		case isASCIIWordRune(r):
			flushCJK()
			asciiBuf.WriteRune(r)
		case isSearchCJKRune(r):
			flushASCII()
			cjkBuf = append(cjkBuf, r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return strings.Join(out, " ")
}

// BuildSearchTSQuery 把用户查询转为 PG to_tsquery('simple', ...) 表达式（A5）。
// 规则：
//   - 对中英文分别切出唯一词元（最多保留 32 个词元，防超长问句拖慢 GIN 查询）。
//   - 词元之间用 `|`（OR）连接，配合 ts_rank_cd 排序：避免长问句因某个停用二元组缺失而零召回。
//   - 每个词元只包含安全字符（ASCII 字母数字或 CJK 字符），杜绝 tsquery 语法注入。
func BuildSearchTSQuery(query string) string {
	tokenStr := BuildSearchTokenString(query)
	if tokenStr == "" {
		return ""
	}
	rawTokens := strings.Fields(tokenStr)
	seen := make(map[string]struct{}, len(rawTokens))
	uniq := make([]string, 0, len(rawTokens))
	for _, t := range rawTokens {
		t = sanitizeTSLexeme(t)
		if t == "" {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		uniq = append(uniq, t)
		if len(uniq) >= 32 {
			break
		}
	}
	if len(uniq) == 0 {
		return ""
	}
	return strings.Join(uniq, " | ")
}

func isASCIIWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') ||
		r == '_'
}

func isSearchCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

func sanitizeTSLexeme(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isASCIIWordRune(r) || isSearchCJKRune(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
