package biz

import (
	"context"
	"regexp"
	"strings"
	"time"
)

const (
	MemoryLayerL3 = "L3"
)

// ConsolidateAttachment carries metadata for one multimodal attachment bound
// to a turn message so AutoMemoryWorker / MultimodalMemoryBridge can ingest
// images, documents, or audio without coupling biz to storage paths.
type ConsolidateAttachment struct {
	ArtifactID string
	Name       string
	MimeType   string
	SHA256     string
	ByteSize   int
	Caption    string // optional pre-existing caption/transcript
}

// ConsolidateMessage is one turn message considered for memory extraction.
type ConsolidateMessage struct {
	Role      string
	Content   string
	MessageID string
	// ToolName 仅对 role=tool 的消息有意义（P3 M2 Agent Case 提取消费）；
	// 由 Worker 从 ChatMessage.OptionsJSON 解析填充，其他路径留空。
	ToolName string
	// Attachments carries optional multimodal attachments (images/docs/audio)
	// associated with this turn message for unified multimodal memory ingestion.
	Attachments []ConsolidateAttachment
	// CreatedAt is when the message was sent (RFC3339; empty when unknown).
	// The extractor uses it to turn "yesterday" into an absolute date.
	CreatedAt string
}

// ConversationDate returns the send time of the latest message that carries
// one, or the zero time.
func ConversationDate(messages []ConsolidateMessage) time.Time {
	var latest time.Time
	for _, m := range messages {
		raw := strings.TrimSpace(m.CreatedAt)
		if raw == "" {
			continue
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, raw); err == nil {
				if t.After(latest) {
					latest = t
				}
				break
			}
		}
	}
	return latest
}

// danglingSubjectPrefixes are openings that leave a memory statement's
// subject unresolved once it is read away from the conversation.
var danglingSubjectPrefixes = []string{
	"他", "她", "它", "他们", "她们", "这个", "那个", "这", "那", "此",
	"he ", "she ", "it ", "they ", "this ", "that ", "these ", "those ",
}

// HasDanglingSubject reports whether statement starts with a bare pronoun or
// demonstrative. Such facts fail far more often on later recall than
// self-contained ones (Veracium, arXiv 2607.21962: 24% vs 2%).
func HasDanglingSubject(statement string) bool {
	s := strings.ToLower(strings.TrimSpace(statement))
	for _, p := range danglingSubjectPrefixes {
		if strings.HasPrefix(s, p) {
			// "这周/那年/此前" style time words are fine.
			rest := strings.TrimPrefix(s, p)
			if strings.HasPrefix(rest, "周") || strings.HasPrefix(rest, "年") || strings.HasPrefix(rest, "月") ||
				strings.HasPrefix(rest, "天") || strings.HasPrefix(rest, "前") || strings.HasPrefix(rest, "后") ||
				strings.HasPrefix(rest, "时") || strings.HasPrefix(rest, "次") ||
				strings.HasPrefix(rest, "些") && p == "这" {
				return false
			}
			return true
		}
	}
	return false
}

// ConsolidateInput is the async consolidator payload after a turn completes.
type ConsolidateInput struct {
	SessionID string
	AgentID   string
	UserID    string
	AppName   string
	Messages  []ConsolidateMessage
}

// MemoryTriple is a structured entity-relation triple co-extracted alongside
// L3 facts (V3 extraction prompt) for L4 KG + memory_entity_facts persistence.
type MemoryTriple struct {
	Subject     string
	Relation    string
	Object      string
	ValidFrom   string
	Confidence  float64
	FactIndices []int
}

// MemoryProposal is one derived memory write candidate from a consolidator.
type MemoryProposal struct {
	Layer             string
	Statement         string
	Topics            []string
	SourceMessageID   string
	ExtractionQuality float64
	PIITypes          []string
	IsPIISensitive    bool
	// SubjectType classifies the fact: person|preference|constraint|event|concept|other.
	SubjectType string
	// Scope is "user" for cross-session facts, "agent" for agent-specific behavior.
	Scope string
	// Confidence ranges 0.0-1.0; zero means the extractor did not assess it.
	Confidence float64
	// Triples carries optional V3 co-extracted entity-relation triples attached
	// to this extraction batch (typically on proposals[0]).
	Triples []MemoryTriple
	// SlotKey is the extractor's single-valued attribute key (may be empty).
	SlotKey string
}

const (
	ExtractionQualityFunctionCall = 1.0
	ExtractionQualityJSONMode     = 0.85
	ExtractionQualityHeuristic    = 0.50
)

// MemoryConsolidator extracts structured memory proposals from recent messages.
type MemoryConsolidator interface {
	Extract(ctx context.Context, in ConsolidateInput) ([]MemoryProposal, error)
}

var defaultHeuristicPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?:my name is|I(?:'m| am) called)\s+([A-Z][a-z]+(?: [A-Z][a-z]+)?)`),
	regexp.MustCompile(`(?i)I(?:'m| am)\s+(?:a |an )?([a-z]+(?:\s+[a-z]+)?)\s*(?:\.|,|$)`),
	regexp.MustCompile(`(?i)I\s+(?:prefer|like|love|hate|dislike)\s+([^.!?\n]+)`),
	regexp.MustCompile(`(?i)(?:please|always|never)\s+(?:call me|refer to me as)\s+([^.!?\n]+)`),
	regexp.MustCompile(`(?:我叫|我的名字是|我的名字叫|本人名叫)\s*([^\s,.，。！!？?]+)`),
	regexp.MustCompile(`(?:我喜欢|我爱好|我偏好|我讨厌|我不喜欢|我反感)\s*([^.!?\n，。！？]+)`),
	regexp.MustCompile(`(?:请|永远|永远不要|不要)\s*(?:叫我|称呼我为|用)\s*([^.!?\n，。！？]+)`),
}

// HeuristicConsolidator applies regex patterns without an LLM call.
type HeuristicConsolidator struct {
	patterns []*regexp.Regexp
}

func NewHeuristicConsolidator() *HeuristicConsolidator {
	return &HeuristicConsolidator{patterns: defaultHeuristicPatterns}
}

func (c *HeuristicConsolidator) Extract(_ context.Context, in ConsolidateInput) ([]MemoryProposal, error) {
	if c == nil {
		return nil, nil
	}
	seen := make(map[string]struct{})
	var out []MemoryProposal
	for _, msg := range in.Messages {
		if strings.TrimSpace(msg.Role) != "user" {
			continue
		}
		text := strings.TrimSpace(msg.Content)
		if text == "" {
			continue
		}
		for _, pat := range c.patterns {
			m := pat.FindStringSubmatch(text)
			if len(m) <= 1 {
				continue
			}
			stmt := strings.TrimSpace(m[1])
			if stmt == "" {
				continue
			}
			key := strings.ToLower(stmt)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, MemoryProposal{
				Layer:             MemoryLayerL3,
				Statement:         stmt,
				SourceMessageID:   strings.TrimSpace(msg.MessageID),
				ExtractionQuality: ExtractionQualityHeuristic,
				SubjectType:       "preference",
				Scope:             "user",
			})
		}
	}
	return out, nil
}

// ChainConsolidator tries primary then fallback (typically LLM → heuristic).
type ChainConsolidator struct {
	Primary  MemoryConsolidator
	Fallback MemoryConsolidator
}

func NewChainConsolidator(primary, fallback MemoryConsolidator) *ChainConsolidator {
	return &ChainConsolidator{Primary: primary, Fallback: fallback}
}

func (c *ChainConsolidator) Extract(ctx context.Context, in ConsolidateInput) ([]MemoryProposal, error) {
	return c.extract(ctx, in, nil)
}

func (c *ChainConsolidator) extract(ctx context.Context, in ConsolidateInput, hook func(primaryErr error)) ([]MemoryProposal, error) {
	if c == nil {
		return nil, nil
	}
	var primaryErr error
	if c.Primary != nil {
		props, err := c.Primary.Extract(ctx, in)
		if err == nil && len(props) > 0 {
			return props, nil
		}
		primaryErr = err
	}
	if c.Fallback != nil {
		props, err := c.Fallback.Extract(ctx, in)
		if primaryErr != nil && err == nil && len(props) > 0 && hook != nil {
			hook(primaryErr)
		}
		return props, err
	}
	return nil, primaryErr
}

// ExtractWithFallbackHook runs consolidation and invokes hook when primary fails but fallback succeeds.
func ExtractWithFallbackHook(c MemoryConsolidator, ctx context.Context, in ConsolidateInput, hook func(primaryErr error)) ([]MemoryProposal, error) {
	if chain, ok := c.(*ChainConsolidator); ok {
		return chain.extract(ctx, in, hook)
	}
	return c.Extract(ctx, in)
}

// FeedbackConsolidator builds one L3 proposal from user thumbs up/down feedback.
type FeedbackConsolidator struct{}

func NewFeedbackConsolidator() *FeedbackConsolidator { return &FeedbackConsolidator{} }

func (c *FeedbackConsolidator) Extract(_ context.Context, in ConsolidateInput) ([]MemoryProposal, error) {
	if c == nil {
		return nil, nil
	}
	for _, msg := range in.Messages {
		if strings.TrimSpace(msg.Role) != "feedback" {
			continue
		}
		stmt := strings.TrimSpace(msg.Content)
		if stmt == "" {
			return nil, nil
		}
		return []MemoryProposal{{
			Layer:             MemoryLayerL3,
			Statement:         stmt,
			Topics:            []string{"feedback", "preference"},
			SourceMessageID:   strings.TrimSpace(msg.MessageID),
			ExtractionQuality: ExtractionQualityJSONMode,
			SubjectType:       "preference",
			Scope:             "user",
		}}, nil
	}
	return nil, nil
}

func BuildFeedbackStatement(rating, comment, assistantPreview string) string {
	switch strings.TrimSpace(rating) {
	case "negative":
		if comment != "" {
			return "User disliked an assistant response and noted: " + comment
		}
		if assistantPreview != "" {
			return "User disliked an assistant response about: " + assistantPreview
		}
		return "User marked an assistant response as unsatisfactory"
	case "positive":
		if comment != "" {
			return "User approved an assistant response and noted: " + comment
		}
	}
	return ""
}

// ResolveProposalMessageID maps an extracted statement back to the originating user message when possible.
func ResolveProposalMessageID(statement string, messages []ConsolidateMessage) string {
	stmt := strings.ToLower(strings.TrimSpace(statement))
	if stmt == "" {
		return lastUserConsolidateMessageID(messages)
	}
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if strings.TrimSpace(msg.Role) != "user" {
			continue
		}
		content := strings.ToLower(strings.TrimSpace(msg.Content))
		if content == "" {
			continue
		}
		if strings.Contains(content, stmt) || strings.Contains(stmt, content) {
			return strings.TrimSpace(msg.MessageID)
		}
	}
	return lastUserConsolidateMessageID(messages)
}

func lastUserConsolidateMessageID(messages []ConsolidateMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.TrimSpace(messages[i].Role) == "user" {
			if id := strings.TrimSpace(messages[i].MessageID); id != "" {
				return id
			}
		}
	}
	return ""
}
