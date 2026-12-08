package biz

import (
	"regexp"
	"strings"
)

// FactMark represents a fact extracted from agent response via <fact> XML tags.
type FactMark struct {
	Type       string
	Confidence string
	Content    string
}

// factBlockRegex matches complete <fact ...>...</fact> tags regardless of
// attribute order or quote style (single/double quotes), while leaving unclosed
// tags untouched.
var (
	factBlockRegex = regexp.MustCompile(`<fact\b([^>]*)>\s*([\s\S]*?)\s*</fact>`)
	factAttrRegex  = regexp.MustCompile(`\b(type|confidence)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

func parseFactAttrs(attrStr string) (factType, confidence string) {
	for _, m := range factAttrRegex.FindAllStringSubmatch(attrStr, -1) {
		val := m[2]
		if val == "" {
			val = m[3]
		}
		switch strings.ToLower(m[1]) {
		case "type":
			factType = strings.TrimSpace(val)
		case "confidence":
			confidence = strings.TrimSpace(val)
		}
	}
	if factType == "" {
		factType = "domain_knowledge"
	}
	if confidence == "" {
		confidence = "medium"
	}
	return factType, confidence
}

// ParseFactMarks extracts <fact> tags from agent response text.
// Returns the clean response (without tags) and extracted facts.
func ParseFactMarks(response string) (clean string, facts []FactMark) {
	facts = ExtractFactMarksOnly(response)
	// Remove tags from response for user display
	clean = factBlockRegex.ReplaceAllString(response, "")
	clean = strings.TrimSpace(clean)
	return
}

// HasFactMarks checks if the response contains any <fact> tags.
func HasFactMarks(response string) bool {
	return strings.Contains(response, "<fact")
}

// StripFactMarks removes complete <fact>...</fact> tag pairs from text
// without extracting them. Use at display/persist boundaries where facts
// have already been extracted upstream and only the user-visible text is
// needed. Unclosed tags (e.g. truncated streams) are left untouched.
func StripFactMarks(text string) string {
	if !HasFactMarks(text) {
		return text
	}
	return strings.TrimSpace(factBlockRegex.ReplaceAllString(text, ""))
}

// ExtractFactMarksOnly extracts facts without modifying the original response.
// Useful when you need to check facts but preserve the original text.
func ExtractFactMarksOnly(response string) []FactMark {
	var facts []FactMark
	matches := factBlockRegex.FindAllStringSubmatch(response, -1)
	for _, m := range matches {
		if len(m) >= 3 {
			content := strings.TrimSpace(m[2])
			if content == "" {
				continue
			}
			factType, confidence := parseFactAttrs(m[1])
			facts = append(facts, FactMark{
				Type:       factType,
				Confidence: confidence,
				Content:    content,
			})
		}
	}
	return facts
}
