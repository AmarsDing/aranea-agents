package biz

import "context"

// EvalMessage is one inbound chat message accepted through the Agent Memory
// Challenge Add contract. Content carries the plain-text body; when the
// platform sends multimodal content parts, the text parts are folded into
// Content in order and acknowledged non-text parts ride along in Parts.
// Stability:internal
type EvalMessage struct {
	Role      string
	Content   string
	MessageID string
	Timestamp string
	Parts     []EvalContentPart
}

// EvalContentPart records one acknowledged non-text fragment of a multimodal
// Add message. Ref points at the filesystem evidence copy (EVAL_MEDIA_DIR);
// it is an internal audit reference and never part of the platform wire
// contract. The slice stays nil for text-only traffic, so the textual-run
// behavior is byte-identical.
type EvalContentPart struct {
	Type   string
	Index  int
	Mime   string
	Bytes  int
	Ref    string
	SHA256 string
}

// EvalMemoryItem is one memory-evidence row returned through the Agent Memory
// Challenge Search contract. JSON field names follow the platform contract:
// the cycle-2 API Guide names this field created_at, while cycle-1 and the Add
// request path use timestamp, so both are emitted with the same value.
// Media is internal (`json:"-"`) so plain-text Search JSON stays byte-identical
// unless the handler explicitly enables dual-track multimodal image return.
// Stability:internal
type EvalMemoryItem struct {
	ID        string            `json:"id"`
	Content   string            `json:"content"`
	Score     float64           `json:"score"`
	Timestamp string            `json:"timestamp"`
	CreatedAt string            `json:"created_at"`
	Media     []EvalContentPart `json:"-"`
}

// EvalMemoryStore bridges the Agent Memory Challenge Add/Search contract onto
// L3 facts plus a user-scoped L2 session episode. userID is the sole
// retrieval-isolation boundary: implementations must never return rows
// outside the caller's user scope, and Search must return stored memory
// evidence only (never generated answers).
// Stability:internal
type EvalMemoryStore interface {
	// AddMessages persists one conversation batch under the user scope and
	// returns the number of memory rows stored.
	AddMessages(ctx context.Context, userID, sessionID string, msgs []EvalMessage) (int, error)
	// SearchMemories recalls memory evidence for (userID, query), ranked by
	// the hybrid score, capped at topK rows.
	SearchMemories(ctx context.Context, userID, query string, topK int32, options ...string) ([]EvalMemoryItem, error)
}
