package biz

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
)

// MemoryModality identifies the primary carrier modality of a memory fact.
// It is orthogonal to MemoryDomain and FactKind so text, code, and multimodal
// memories share one L0-L4 storage and security substrate without conflating
// carrier format with conflict-governance semantics.
type MemoryModality string

const (
	MemoryModalityText     MemoryModality = "text"
	MemoryModalityCode     MemoryModality = "code"
	MemoryModalityImage    MemoryModality = "image"
	MemoryModalityAudio    MemoryModality = "audio"
	MemoryModalityVideo    MemoryModality = "video"
	MemoryModalityDocument MemoryModality = "document"
	MemoryModalityMixed    MemoryModality = "mixed"
)

// MemoryDomain partitions memory facts into three governance families:
//   - text: governable user/workspace facts (bi-temporal slot/vector supersede)
//   - code: scoped engineering experiences (repo/version evolution, never globally superseded)
//   - multimodal: content-addressed artifact observations (SHA-256 idempotent, artifact-bound)
type MemoryDomain string

const (
	MemoryDomainText       MemoryDomain = "text"
	MemoryDomainCode       MemoryDomain = "code"
	MemoryDomainMultimodal MemoryDomain = "multimodal"
)

// Canonical non-text fact kinds admitted into the unified FactWritePipeline.
const (
	FactKindNote             = "note"
	FactKindCodeFix          = "code_fix"
	FactKindCodeFeature      = "code_feature"
	FactKindCodePitfall      = "code_pitfall"
	FactKindCodeArchitecture = "code_architecture"
	FactKindVisualObs        = "visual_observation"
	FactKindVisualEntity     = "visual_entity"
	FactKindMediaTranscript  = "media_transcript"
)

// MemoryDomainForFactKind maps a fact_kind to its governance domain.
func MemoryDomainForFactKind(kind string) MemoryDomain {
	switch strings.TrimSpace(kind) {
	case FactKindCodeFix, FactKindCodeFeature, FactKindCodePitfall, FactKindCodeArchitecture,
		EvalFactKindCaseFix, EvalFactKindCaseFeature:
		return MemoryDomainCode
	case FactKindVisualObs, FactKindVisualEntity, FactKindMediaTranscript:
		return MemoryDomainMultimodal
	default:
		return MemoryDomainText
	}
}

// DefaultModalityForFactKind returns the default carrier modality for a fact kind.
func DefaultModalityForFactKind(kind string) MemoryModality {
	switch strings.TrimSpace(kind) {
	case FactKindCodeFix, FactKindCodeFeature, FactKindCodePitfall, FactKindCodeArchitecture,
		EvalFactKindCaseFix, EvalFactKindCaseFeature:
		return MemoryModalityCode
	case FactKindVisualObs, FactKindVisualEntity:
		return MemoryModalityImage
	case FactKindMediaTranscript:
		return MemoryModalityMixed
	default:
		return MemoryModalityText
	}
}

// IsFactKindGloballyGovernable reports whether a fact kind participates in
// cross-fact conflict adjudication (UPDATE/DELETE supersede in FactWritePipeline).
// Code experiences, multimodal observations, and explicit user notes are exempt
// from global slot/vector supersession so newer fixes or screenshots never
// silently tombstone unrelated prior entries.
func IsFactKindGloballyGovernable(kind string) bool {
	switch strings.TrimSpace(kind) {
	case "preference", "profile", "goal", "constraint", "decision", "relationship", "user_identity":
		return true
	default:
		return false
	}
}

// CodeExperienceMeta carries structured engineering metadata stored under
// metadata_json.code for repository-scoped recall, anti-noise ranking, and
// version-range evolution.
type CodeExperienceMeta struct {
	Repo               string   `json:"repo,omitempty"`
	Branch             string   `json:"branch,omitempty"`
	CommitSHA          string   `json:"commit_sha,omitempty"`
	VersionRange       string   `json:"version_range,omitempty"`
	TaskType           string   `json:"task_type,omitempty"` // bug_fix | new_feature | pitfall | architecture
	CodingTaskID       string   `json:"coding_task_id,omitempty"`
	FilePaths          []string `json:"file_paths,omitempty"`
	Symbols            []string `json:"symbols,omitempty"`
	ErrorSignature     string   `json:"error_signature,omitempty"`
	RootCause          string   `json:"root_cause,omitempty"`
	VerificationStatus string   `json:"verification_status,omitempty"` // passed | failed | unverified
	VerificationCmd    string   `json:"verification_cmd,omitempty"`
}

// MediaAttachmentMeta describes one multimodal artifact linked to a memory
// fact under metadata_json.media. Filesystem paths are never stored here;
// production callers bind via ArtifactID and SHA256.
type MediaAttachmentMeta struct {
	ArtifactID     string `json:"artifact_id,omitempty"`
	Type           string `json:"type"` // image | audio | video | document
	Mime           string `json:"mime,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
	Bytes          int    `json:"bytes,omitempty"`
	Index          int    `json:"index"`
	CaptionModel   string `json:"caption_model,omitempty"`
	CaptionVersion int    `json:"caption_version,omitempty"`
}

// MemoryTrustTier encodes epistemic provenance trust level (OWASP ASI06 /
// MINJA / CPB Benchmark 2026) so untrusted external inputs (web/mail/OCR) can
// never silently poison control-plane constraints or supersede verified facts.
type MemoryTrustTier string

const (
	TrustTierUserDirect        MemoryTrustTier = "user_direct"
	TrustTierVerifiedExec      MemoryTrustTier = "verified_exec"
	TrustTierAgentInferred     MemoryTrustTier = "agent_inferred"
	TrustTierExternalUntrusted MemoryTrustTier = "external_untrusted"
)

// TrustTierRank maps trust tiers to monotonic dominance ranks.
func TrustTierRank(t MemoryTrustTier) int {
	switch t {
	case TrustTierUserDirect:
		return 4
	case TrustTierVerifiedExec:
		return 3
	case TrustTierAgentInferred:
		return 2
	case TrustTierExternalUntrusted:
		return 1
	default:
		return 2
	}
}

// FactMetadataEnvelope is the unified metadata_json payload schema shared
// across text, code, and multimodal memories. It preserves backwards
// compatibility with existing metadata_json keys (such as "media", "case_kind",
// and "case_scope").
type FactMetadataEnvelope struct {
	SchemaVersion int                   `json:"schema_version,omitempty"`
	Modality      MemoryModality        `json:"modality,omitempty"`
	Domain        MemoryDomain          `json:"domain,omitempty"`
	TrustTier     MemoryTrustTier       `json:"trust_tier,omitempty"`
	OriginChannel string                `json:"origin_channel,omitempty"`
	Lifecycle     string                `json:"lifecycle,omitempty"` // branch_local | repo_verified
	EmbedderEpoch string                `json:"embedder_epoch,omitempty"`
	Code          *CodeExperienceMeta   `json:"code,omitempty"`
	Media         []MediaAttachmentMeta `json:"media,omitempty"`
	Observations  []AnalyticObservation `json:"observations,omitempty"`
	// SlotKey names the single-valued attribute the fact sets (home_city,
	// employer, favorite:color). At most one active fact per (scope, slot).
	SlotKey string `json:"slot_key,omitempty"`
	// Outcome counts how tasks that were given this memory ended. Only
	// automated task results land here; human review stays in the
	// positive/negative feedback columns.
	Outcome *MemoryOutcomeStats `json:"outcome,omitempty"`
}

// MemoryOutcomeStats is the injected-memory -> task-result ledger of one fact.
type MemoryOutcomeStats struct {
	Used      int    `json:"used"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
	LastAt    string `json:"last_at,omitempty"`
}

// SuccessRate returns the Laplace-smoothed success rate (0.5 with no data).
func (s *MemoryOutcomeStats) SuccessRate() float64 {
	if s == nil {
		return 0.5
	}
	return float64(s.Succeeded+1) / float64(s.Succeeded+s.Failed+2)
}

// ApplyMemoryOutcome returns metadataJSON with one more task result recorded.
func ApplyMemoryOutcome(metadataJSON string, succeeded bool, at string) string {
	env := ParseFactMetadataEnvelope(metadataJSON)
	stats := MemoryOutcomeStats{}
	if env.Outcome != nil {
		stats = *env.Outcome
	}
	stats.Used++
	if succeeded {
		stats.Succeeded++
	} else {
		stats.Failed++
	}
	stats.LastAt = strings.TrimSpace(at)
	return MergeFactMetadataJSON(metadataJSON, FactMetadataEnvelope{Outcome: &stats})
}

// MergeFactMetadataJSON merges structured envelope fields into an existing
// metadata_json string without clobbering unrelated keys (e.g. eval provenance).
func MergeFactMetadataJSON(existingJSON string, env FactMetadataEnvelope) string {
	doc := make(map[string]any)
	if trimmed := strings.TrimSpace(existingJSON); trimmed != "" && trimmed != "{}" {
		_ = json.Unmarshal([]byte(trimmed), &doc)
	}
	if env.SchemaVersion > 0 {
		doc["schema_version"] = env.SchemaVersion
	} else if _, ok := doc["schema_version"]; !ok {
		doc["schema_version"] = 1
	}
	if env.Modality != "" {
		doc["modality"] = string(env.Modality)
	}
	if env.Domain != "" {
		doc["domain"] = string(env.Domain)
	}
	if env.TrustTier != "" {
		doc["trust_tier"] = string(env.TrustTier)
	}
	if strings.TrimSpace(env.OriginChannel) != "" {
		doc["origin_channel"] = strings.TrimSpace(env.OriginChannel)
	}
	if strings.TrimSpace(env.Lifecycle) != "" {
		doc["lifecycle"] = strings.TrimSpace(env.Lifecycle)
	}
	if strings.TrimSpace(env.EmbedderEpoch) != "" {
		doc["embedder_epoch"] = strings.TrimSpace(env.EmbedderEpoch)
	}
	if env.Code != nil {
		cleaned := sanitizeCodeExperienceMeta(*env.Code)
		doc["code"] = cleaned
	}
	if len(env.Media) > 0 {
		doc["media"] = env.Media
	}
	if len(env.Observations) > 0 {
		doc["observations"] = env.Observations
	}
	if env.Outcome != nil {
		doc["outcome"] = env.Outcome
	}
	if strings.TrimSpace(env.SlotKey) != "" {
		doc["slot_key"] = strings.TrimSpace(env.SlotKey)
	}
	b, err := json.Marshal(doc)
	if err != nil {
		if strings.TrimSpace(existingJSON) != "" {
			return existingJSON
		}
		return "{}"
	}
	return string(b)
}

// ParseFactMetadataEnvelope decodes the unified metadata fields from raw
// metadata_json. Unknown/extra keys are ignored safely.
func ParseFactMetadataEnvelope(raw string) FactMetadataEnvelope {
	var env FactMetadataEnvelope
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return env
	}
	_ = json.Unmarshal([]byte(trimmed), &env)
	return env
}

var windowsDrivePrefixRe = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// NormalizeLogicalRepoID strips local drive prefixes / home directories so
// repository identity stays portable and does not leak host filesystem layout.
func NormalizeLogicalRepoID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.TrimSuffix(s, ".git")
	s = strings.ReplaceAll(s, "\\", "/")
	s = strings.TrimRight(s, "/")
	// Keep remote org/repo intact (https://github.com/org/repo or git@host:org/repo).
	if idx := strings.Index(s, "://"); idx >= 0 {
		s = s[idx+3:]
		if slash := strings.IndexByte(s, '/'); slash >= 0 {
			s = strings.Trim(s[slash+1:], "/")
		}
		return strings.ToLower(s)
	}
	if strings.HasPrefix(s, "git@") {
		if colon := strings.IndexByte(s, ':'); colon >= 0 {
			return strings.ToLower(strings.Trim(s[colon+1:], "/"))
		}
	}
	// Local absolute path (Windows C:/... or POSIX /...) -> take last 2 path segments or basename.
	if windowsDrivePrefixRe.MatchString(s) || strings.HasPrefix(s, "/") {
		base := strings.TrimSpace(filepath.Base(s))
		if base != "" && base != "." && base != "/" {
			return strings.ToLower(base)
		}
	}
	return strings.ToLower(strings.Trim(s, "/"))
}

// NormalizeRepoRelativePath normalizes a file path to forward slashes and strips
// leading drive/root prefixes so absolute host paths never leak into metadata.
func NormalizeRepoRelativePath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\\", "/")
	s = strings.TrimPrefix(s, "./")
	if windowsDrivePrefixRe.MatchString(s) || strings.HasPrefix(s, "/") {
		// Strip to last 3 segments max to keep meaningful module context without host root.
		parts := strings.Split(strings.Trim(s, "/"), "/")
		if len(parts) > 3 {
			parts = parts[len(parts)-3:]
		}
		return strings.Join(parts, "/")
	}
	return s
}

func sanitizeCodeExperienceMeta(m CodeExperienceMeta) CodeExperienceMeta {
	m.Repo = NormalizeLogicalRepoID(m.Repo)
	m.Branch = strings.TrimSpace(m.Branch)
	m.CommitSHA = strings.TrimSpace(m.CommitSHA)
	m.VersionRange = strings.TrimSpace(m.VersionRange)
	m.TaskType = strings.TrimSpace(m.TaskType)
	m.CodingTaskID = strings.TrimSpace(m.CodingTaskID)
	m.ErrorSignature = strings.TrimSpace(m.ErrorSignature)
	m.RootCause = strings.TrimSpace(m.RootCause)
	m.VerificationStatus = strings.TrimSpace(m.VerificationStatus)
	m.VerificationCmd = strings.TrimSpace(m.VerificationCmd)
	if len(m.FilePaths) > 0 {
		seen := make(map[string]struct{}, len(m.FilePaths))
		clean := make([]string, 0, len(m.FilePaths))
		for _, p := range m.FilePaths {
			np := NormalizeRepoRelativePath(p)
			if np == "" {
				continue
			}
			if _, dup := seen[np]; dup {
				continue
			}
			seen[np] = struct{}{}
			clean = append(clean, np)
		}
		m.FilePaths = clean
	}
	if len(m.Symbols) > 0 {
		seen := make(map[string]struct{}, len(m.Symbols))
		clean := make([]string, 0, len(m.Symbols))
		for _, sym := range m.Symbols {
			sym = strings.TrimSpace(sym)
			if sym == "" {
				continue
			}
			if _, dup := seen[sym]; dup {
				continue
			}
			seen[sym] = struct{}{}
			clean = append(clean, sym)
		}
		m.Symbols = clean
	}
	return m
}
