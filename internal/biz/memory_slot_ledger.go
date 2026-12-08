package biz

import (
	"context"
	"strings"
	"unicode"
)

// Slot ledger (2026-12-07).
//
// Similarity cannot tell a contradiction from a duplicate: "the user lives in
// Hangzhou" and "the user moved to Shanghai" may score below the contested
// band and both stay active, and then every later recall shows the stale
// value next to the new one (MemStrata arXiv 2606.26511: cosine AUROC 0.59 on
// contradiction vs duplicate; arXiv 2610.10265: 70.3% of prompts expose a
// superseded value without update resolution). Single-valued attributes get a
// slot key; a new fact in an occupied slot deterministically supersedes the
// active one, with the old row kept in the bi-temporal history.

// FactSlotRow is one active fact occupying a slot.
type FactSlotRow struct {
	FactID       string
	Statement    string
	MetadataJSON string
	ValidFrom    string
}

// FactSlotLookup finds the active facts in a (scope, slot), newest first.
// Stability:evolving
type FactSlotLookup interface {
	ListActiveFactsBySlot(ctx context.Context, scopeType, scopeID, userID, slotKey string, limit int) ([]FactSlotRow, error)
}

// NormalizeFactSlotKey lower-cases a slot key and keeps only letters, digits,
// CJK and the separators _ : . - (spaces become _). Bounded to 80 runes.
func NormalizeFactSlotKey(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return ""
	}
	var b strings.Builder
	n := 0
	lastUnderscore := false
	for _, r := range raw {
		if n >= 80 {
			break
		}
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastUnderscore = false
		case r == ':' || r == '.' || r == '-':
			b.WriteRune(r)
			lastUnderscore = false
		case r == '_' || unicode.IsSpace(r):
			if !lastUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				lastUnderscore = true
			}
		default:
			continue
		}
		n++
	}
	return strings.Trim(b.String(), "_:.-")
}

// ResolveFactSlotKey returns the slot a candidate occupies: the extractor's
// key when given, else the rule-based preference slot. Facts that are not
// globally governable (code, media, notes) and hypothetical statements never
// occupy a slot.
func ResolveFactSlotKey(statement, extractorSlot, factKind string) string {
	if !IsFactKindGloballyGovernable(factKind) || IsHypotheticalStatement(statement) {
		return ""
	}
	if k := NormalizeFactSlotKey(extractorSlot); k != "" {
		return k
	}
	return NormalizeFactSlotKey(PreferenceSlotKey(statement))
}

// retractionCues are explicit "no longer true" phrasings. They are stricter
// than HasPreferenceUpdateCue ("now", "changed" also signal replacement, not
// removal) because they gate an autonomous DELETE.
var retractionCues = []string{
	"no longer", "not anymore", "stopped", "quit ", "gave up", "doesn't anymore", "does not anymore",
	"不再", "已经不", "没有再", "不用了", "取消了", "放弃了", "戒掉了", "退出了", "离职了",
}

// HasRetractionCue reports whether a statement explicitly says something
// stopped being true (an independent signal for a DELETE verdict).
func HasRetractionCue(statement string) bool {
	low := strings.ToLower(statement)
	for _, c := range retractionCues {
		if strings.Contains(low, c) {
			return true
		}
	}
	return false
}

// slotStatementKey compares statements ignoring case, spaces and punctuation.
func slotStatementKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// decideSlotSupersede returns the deterministic decision for a candidate that
// occupies a slot already held by active facts: NOOP when the newest holder
// says the same thing, otherwise UPDATE the newest holder.
func decideSlotSupersede(c FactWriteCandidate, holders []FactSlotRow) (FactWriteDecision, bool) {
	if len(holders) == 0 {
		return FactWriteDecision{}, false
	}
	newest := holders[0]
	if strings.TrimSpace(newest.FactID) == "" {
		return FactWriteDecision{}, false
	}
	if slotStatementKey(newest.Statement) == slotStatementKey(c.Statement) {
		return FactWriteDecision{
			Candidate: c, Operation: FactWriteOpNoop, TargetFactID: newest.FactID,
			Adjudicated: true, DecisionReason: "slot_same_value",
		}, true
	}
	return FactWriteDecision{
		Candidate: c, Operation: FactWriteOpUpdate, TargetFactID: newest.FactID,
		Adjudicated: true, DecisionReason: "slot_supersede",
	}, true
}

// withSlotKey returns the candidate with its slot recorded in MetadataJSON so
// the written row can be found by the next fact for the same slot.
func withSlotKey(c FactWriteCandidate, slot string) FactWriteCandidate {
	if slot == "" {
		return c
	}
	c.MetadataJSON = MergeFactMetadataJSON(c.MetadataJSON, FactMetadataEnvelope{SlotKey: slot})
	return c
}
