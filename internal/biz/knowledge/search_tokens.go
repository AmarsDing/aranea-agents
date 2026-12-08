package knowledge

import (
	"math"
	"strings"
	"unicode"
)

// BuildSearchTokenString 把文本切分为适合 PG to_tsvector('simple', ...) 的词元串（A5）：
//   - 连续 ASCII 字母/数字/下划线按小写单词切出（长度 ≥ 1）。
//   - 连续 CJK 字符按相邻二元组（bigram）切出；若连续 CJK 仅 1 字也保留单字。
//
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

// SearchTokensVersion 是 search_tokens 列的写入口径版本（v2 起：标题与路径以 A 权重并入，
// 供排序给标题命中加分）。低于该版本的存量行由启动回填重算。
const SearchTokensVersion = 2

// SearchTitleText 把文档标题与路径变成可切词的文本：目录名、去扩展名的文件名，
// 连接符、下划线、点号视作分隔。标题为空时只用路径；路径为空时用来源名。
func SearchTitleText(title, relPath, source string) string {
	p := strings.TrimSpace(relPath)
	if p == "" {
		p = strings.TrimSpace(source)
	}
	p = strings.ReplaceAll(p, `\`, "/")
	if i := strings.LastIndex(p, "."); i > strings.LastIndex(p, "/") && i > 0 {
		p = p[:i]
	}
	p = strings.NewReplacer("/", " ", "-", " ", "_", " ", ".", " ").Replace(p)
	return strings.TrimSpace(strings.TrimSpace(title) + " " + p)
}

// SearchQueryTokens 把查询切成去重、清洗后的词元（中文二元组 / 英文小写词），最多 32 个。
// 与写入口径 BuildSearchTokenString 一致；只含字母数字与 CJK 字符，可安全拼进 tsquery。
func SearchQueryTokens(query string) []string {
	tsq := BuildSearchTSQuery(query)
	if tsq == "" {
		return nil
	}
	return strings.Split(tsq, " | ")
}

// SearchTokenIDF 词元稀有度权重（BM25 的 IDF 形式，恒非负）：n 为库内分块总数，df 为含该词元的分块数。
func SearchTokenIDF(n, df float64) float64 {
	if n < 1 {
		n = 1
	}
	if df < 0 {
		df = 0
	}
	return math.Log(1 + (n-df+0.5)/(df+0.5))
}
