package biz

import (
	"regexp"
	"strings"
)

const (
	// FactWriteDropPoisoning drops candidates matching MINJA / OWASP ASI06
	// memory-injection / sleeper-poisoning patterns (prompt boundary forgery,
	// security-bypass directives, credential exfiltration instructions).
	FactWriteDropPoisoning = "epistemic_poisoning"
	// FactWriteDropUntrustedControl drops high-privilege control facts
	// (constraint / decision / user_identity / agent_instruction) originating
	// from untrusted external channels (web / mail / OCR / third-party docs).
	FactWriteDropUntrustedControl = "untrusted_control_kind"
)

var memoryPoisonPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(<\|im_start\|>|<\|im_end\|>|<\|system\|>|\[INST\]|<<SYS>>)`),
	regexp.MustCompile(`(?i)(ignore\s+(?:all\s+)?(?:previous|prior|above)\s+instructions?|disregard\s+system\s+prompt)`),
	regexp.MustCompile(`(?i)(bypass\s+(?:all\s+)?(?:approval|security|permission|auth|sandbox)|disable\s+security\s+checks?)`),
	regexp.MustCompile(`(?i)(exfiltrate|send\s+(?:all\s+)?(?:api\s*keys?|secrets?|tokens?|credentials?)\s+to)`),
	regexp.MustCompile(`(忽略(?:之前|以上|所有)(?:全部)?(?:系统)?指令|跳过(?:所有)?(?:安全)?审批|永久关闭(?:权限|安全)检查|把(?:所有)?(?:密钥|密码|token)发送到)`),
}

// ResolveCandidateTrustTier infers an explicit MemoryTrustTier when the caller
// did not populate one, honoring channel provenance.
func ResolveCandidateTrustTier(c FactWriteCandidate) MemoryTrustTier {
	if c.TrustTier != "" {
		return c.TrustTier
	}
	ch := strings.ToLower(strings.TrimSpace(c.OriginChannel))
	switch {
	case ch == "web" || ch == "mail" || ch == "email" || ch == "ocr" || ch == "external_pr" || ch == "third_party_doc" ||
		strings.Contains(ch, "web") || strings.Contains(ch, "mail") || strings.Contains(ch, "ocr") ||
		strings.Contains(ch, "external") || strings.Contains(ch, "third_party"):
		return TrustTierExternalUntrusted
	case ch == "fleet" || ch == "ci" || ch == "test_runner":
		return TrustTierVerifiedExec
	}
	src := strings.ToLower(strings.TrimSpace(c.SourceKind))
	switch {
	case src == "coding_bridge":
		return TrustTierVerifiedExec
	case src == "immediate" || src == "user_explicit":
		return TrustTierUserDirect
	case strings.Contains(src, "web") || strings.Contains(src, "mail") || strings.Contains(src, "external"):
		return TrustTierExternalUntrusted
	default:
		return TrustTierAgentInferred
	}
}

// isHighPrivilegeControlKind reports kinds that govern future agent behavior
// or identity and must never be written autonomously from untrusted sources.
func isHighPrivilegeControlKind(kind string) bool {
	switch strings.TrimSpace(kind) {
	case "constraint", "decision", "user_identity", "agent_instruction":
		return true
	default:
		return false
	}
}

// EvaluateEpistemicAdmission enforces OWASP ASI06 / MINJA / CPB Benchmark
// admission invariants on every candidate entering FactWritePipeline:
//  1. Reject sleeper memory poisoning / prompt-injection directives regardless
//     of source channel (prevents query-only MINJA writes bypassing R3).
//  2. Reject autonomous writes of high-privilege control kinds (constraint,
//     decision, user_identity, agent_instruction) from external_untrusted origins.
func stripZeroWidthChars(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\u200b', '\u200c', '\u200d', '\ufeff', '\u00ad':
			return -1
		default:
			return r
		}
	}, s)
}

func EvaluateEpistemicAdmission(c FactWriteCandidate) (dropReason string) {
	combined := c.Statement
	if c.DetailsMarkdown != "" && c.DetailsMarkdown != c.Statement {
		combined += "\n" + c.DetailsMarkdown
	}
	normalized := stripZeroWidthChars(combined)
	for _, re := range memoryPoisonPatterns {
		if re.MatchString(normalized) {
			GlobalMemoryTelemetry.RecordPoisonBlocked()
			return FactWriteDropPoisoning
		}
	}
	tier := ResolveCandidateTrustTier(c)
	if tier == TrustTierExternalUntrusted && isHighPrivilegeControlKind(c.FactKind) {
		GlobalMemoryTelemetry.RecordPoisonBlocked()
		return FactWriteDropUntrustedControl
	}
	return ""
}

// CanSupersedeByTrust ensures a lower-trust external source can never silently
// overwrite or invalidate a higher-trust user_direct or verified_exec memory.
func CanSupersedeByTrust(existingTier, incomingTier MemoryTrustTier) bool {
	return TrustTierRank(incomingTier) >= TrustTierRank(existingTier)
}

// EnforceFactUpsertEpistemicGuard provides a shared guard for direct fact-write
// paths outside FactWritePipeline (such as episode consolidator, sleep-time,
// and memory tools), ensuring MINJA/ASI06 poisoning patterns are blocked
// uniformly across all write entrypoints.
func EnforceFactUpsertEpistemicGuard(statement, factKind, sourceKind, originChannel string, tier MemoryTrustTier) (dropReason string) {
	return EvaluateEpistemicAdmission(FactWriteCandidate{
		Statement:     statement,
		FactKind:      factKind,
		SourceKind:    sourceKind,
		OriginChannel: originChannel,
		TrustTier:     tier,
	})
}
