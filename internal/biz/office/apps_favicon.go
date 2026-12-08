package office

import (
	"bytes"
	"context"
	"encoding/base64"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	faviconFetchTimeout = 5 * time.Second
	maxFaviconHTMLBytes = 256 << 10 // 256 KB
	maxFaviconRawBytes  = 200 << 10 // 200 KB raw image
	maxIconDataURILen   = 350 << 10 // ~350 KB base64 data URI
	faviconUserAgent    = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	reHTMLTitle   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reHTMLLinkTag = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	reHTMLAttr    = regexp.MustCompile(`(?is)([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+))`)
	reSVGScript   = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`)
	reWhitespace  = regexp.MustCompile(`\s+`)
)

type iconCandidate struct {
	href  string
	score int
}

// WebIconResult 网页图标与标题抓取结果。
type WebIconResult struct {
	IconData    string
	PageTitle   string
	ResolvedURL string
}

// FetchWebIcon 抓取网页标题和最佳 favicon（返回 data:image/...;base64,...）。
// 仅接受 http/https URL；抓不到图标时不报错（IconData 留空，前端回退显示首字母/默认图标）。
func FetchWebIcon(ctx context.Context, client *http.Client, rawURL string) (*WebIconResult, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, ErrAppInvalidURL
	}
	if client == nil {
		client = &http.Client{
			Timeout: faviconFetchTimeout,
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return http.ErrUseLastResponse
				}
				return nil
			},
		}
	}

	res := &WebIconResult{ResolvedURL: u.String()}
	var candidates []iconCandidate

	// 1. 先尝试请求目标页面 HTML，提取 <title> 和 <link rel="*icon*">
	pageReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err == nil {
		pageReq.Header.Set("User-Agent", faviconUserAgent)
		pageReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		if pageResp, doErr := client.Do(pageReq); doErr == nil {
			func() {
				defer pageResp.Body.Close()
				if pageResp.Request != nil && pageResp.Request.URL != nil {
					res.ResolvedURL = pageResp.Request.URL.String()
				}
				body, _ := io.ReadAll(io.LimitReader(pageResp.Body, maxFaviconHTMLBytes))
				ct := strings.ToLower(pageResp.Header.Get("Content-Type"))
				// 如果用户直接填了个图片链接，直接用它
				if mime := detectImageMIME(body, ct); mime != "" && len(body) <= maxFaviconRawBytes {
					res.IconData = encodeImageDataURI(body, mime)
					return
				}
				if strings.Contains(ct, "html") || strings.Contains(ct, "xml") || ct == "" {
					res.PageTitle = extractHTMLTitle(string(body))
					baseURL := u
					if pageResp.Request != nil && pageResp.Request.URL != nil {
						baseURL = pageResp.Request.URL
					}
					candidates = append(candidates, extractIconCandidates(string(body), baseURL)...)
				}
			}()
		}
	}
	if res.IconData != "" {
		return res, nil
	}

	// 2. 补充站点根目录常见图标兜底路径
	base, err := url.Parse(res.ResolvedURL)
	if err != nil || base.Host == "" {
		base = u
	}
	origin := base.Scheme + "://" + base.Host
	candidates = append(candidates,
		iconCandidate{href: origin + "/apple-touch-icon.png", score: 25},
		iconCandidate{href: origin + "/favicon.svg", score: 24},
		iconCandidate{href: origin + "/favicon.png", score: 22},
		iconCandidate{href: origin + "/favicon.ico", score: 10},
	)

	// 按优先级排序并去重
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})
	seen := make(map[string]struct{}, len(candidates))
	for _, c := range candidates {
		if c.href == "" {
			continue
		}
		// 页面里直接内联了 data:image/... 图标
		if strings.HasPrefix(strings.ToLower(c.href), "data:image/") {
			if validateIconDataURI(c.href) == nil {
				res.IconData = c.href
				return res, nil
			}
			continue
		}
		if _, dup := seen[c.href]; dup {
			continue
		}
		seen[c.href] = struct{}{}

		iconURL, perr := url.Parse(c.href)
		if perr != nil || (iconURL.Scheme != "http" && iconURL.Scheme != "https") || iconURL.Host == "" {
			continue
		}
		if dataURI := fetchSingleIcon(ctx, client, iconURL.String()); dataURI != "" {
			res.IconData = dataURI
			return res, nil
		}
	}

	return res, nil
}

func fetchSingleIcon(ctx context.Context, client *http.Client, iconURL string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, iconURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", faviconUserAgent)
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFaviconRawBytes+1))
	if err != nil || len(body) == 0 || len(body) > maxFaviconRawBytes {
		return ""
	}
	mime := detectImageMIME(body, resp.Header.Get("Content-Type"))
	if mime == "" {
		return ""
	}
	return encodeImageDataURI(body, mime)
}

func extractHTMLTitle(doc string) string {
	m := reHTMLTitle.FindStringSubmatch(doc)
	if len(m) < 2 {
		return ""
	}
	title := html.UnescapeString(m[1])
	title = strings.TrimSpace(reWhitespace.ReplaceAllString(title, " "))
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	return title
}

func extractIconCandidates(doc string, baseURL *url.URL) []iconCandidate {
	tags := reHTMLLinkTag.FindAllString(doc, 64)
	out := make([]iconCandidate, 0, len(tags))
	for _, tag := range tags {
		attrs := parseHTMLAttrs(tag)
		rel := strings.ToLower(strings.TrimSpace(attrs["rel"]))
		href := strings.TrimSpace(html.UnescapeString(attrs["href"]))
		if rel == "" || href == "" {
			continue
		}
		if !isIconRel(rel) {
			continue
		}
		resolved := href
		if !strings.HasPrefix(strings.ToLower(href), "data:") {
			ref, err := url.Parse(href)
			if err != nil {
				continue
			}
			resolved = baseURL.ResolveReference(ref).String()
		}
		score := scoreIconCandidate(rel, attrs["type"], attrs["sizes"], resolved)
		out = append(out, iconCandidate{href: resolved, score: score})
	}
	return out
}

func parseHTMLAttrs(tag string) map[string]string {
	matches := reHTMLAttr.FindAllStringSubmatch(tag, -1)
	attrs := make(map[string]string, len(matches))
	for _, m := range matches {
		k := strings.ToLower(m[1])
		v := m[2]
		if v == "" {
			v = m[3]
		}
		if v == "" {
			v = m[4]
		}
		attrs[k] = v
	}
	return attrs
}

func isIconRel(rel string) bool {
	tokens := strings.Fields(rel)
	hasIcon := false
	for _, tok := range tokens {
		switch tok {
		case "icon", "apple-touch-icon", "apple-touch-icon-precomposed":
			hasIcon = true
		case "mask-icon":
			return false
		}
	}
	return hasIcon
}

func scoreIconCandidate(rel, typ, sizes, href string) int {
	score := 50
	lowerHref := strings.ToLower(href)
	lowerType := strings.ToLower(typ)

	if strings.Contains(rel, "apple-touch-icon") {
		score += 25
	}
	if strings.Contains(lowerType, "svg") || strings.HasSuffix(lowerHref, ".svg") {
		score += 30
	} else if strings.Contains(lowerType, "png") || strings.HasSuffix(lowerHref, ".png") {
		score += 20
	} else if strings.Contains(lowerType, "webp") || strings.HasSuffix(lowerHref, ".webp") {
		score += 18
	} else if strings.HasSuffix(lowerHref, ".ico") {
		score += 5
	}

	// 解析 sizes="64x64" / "180x180" / "any"
	if strings.EqualFold(strings.TrimSpace(sizes), "any") {
		score += 25
	} else if sizes != "" {
		best := 0
		for _, tok := range strings.Fields(sizes) {
			parts := strings.SplitN(strings.ToLower(tok), "x", 2)
			if len(parts) == 2 {
				if n, err := strconv.Atoi(parts[0]); err == nil && n > best {
					best = n
				}
			}
		}
		switch {
		case best >= 64 && best <= 256:
			score += 24
		case best >= 32:
			score += 16
		case best > 256:
			score += 12
		case best > 0:
			score += 4
		}
	}
	return score
}

func detectImageMIME(data []byte, contentType string) string {
	if len(data) < 4 {
		return ""
	}
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}):
		return "image/png"
	case bytes.Equal(data[:4], []byte{0x00, 0x00, 0x01, 0x00}):
		return "image/x-icon"
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg"
	case len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))):
		return "image/gif"
	case len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return "image/webp"
	}
	// SVG（文本）
	trimmed := bytes.TrimSpace(data)
	if bytes.HasPrefix(trimmed, []byte{0xEF, 0xBB, 0xBF}) {
		trimmed = bytes.TrimSpace(trimmed[3:])
	}
	head := strings.ToLower(string(trimmed[:min(len(trimmed), 256)]))
	if strings.Contains(head, "<svg") && (strings.HasPrefix(head, "<svg") || strings.HasPrefix(head, "<?xml") || strings.Contains(strings.ToLower(contentType), "svg")) {
		return "image/svg+xml"
	}
	return ""
}

func encodeImageDataURI(data []byte, mime string) string {
	if mime == "image/svg+xml" {
		cleaned := reSVGScript.ReplaceAll(data, nil)
		data = cleaned
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func validateIconDataURI(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	if len(s) > maxIconDataURILen {
		return ErrAppInvalidIconData
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "data:image/") || !strings.Contains(lower[:min(len(lower), 64)], ";base64,") {
		return ErrAppInvalidIconData
	}
	return nil
}
