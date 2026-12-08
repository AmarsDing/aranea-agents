package biz

import (
	"fmt"
	"sort"
	"strings"
)

// RepoMemCommit represents one parsed historical commit for RepoMem warm-start
// repository memory (Microsoft / ICLR 2026 RepoMem).
type RepoMemCommit struct {
	SHA     string
	Date    string
	Subject string
	Files   []string
}

// ParseGitLogForRepoMem parses `git log --pretty=format:COMMIT|%h|%aI|%s --name-only`
// output into verified warm-start FactWriteCandidates (`code_fix` /
// `code_architecture`) so newly onboarded repositories immediately have
// searchable historical fix & module-hotspot memory.
func ParseGitLogForRepoMem(repo, scopeType, scopeID, gitLogOutput string, maxCandidates int) []FactWriteCandidate {
	normRepo := NormalizeLogicalRepoID(repo)
	if normRepo == "" || strings.TrimSpace(gitLogOutput) == "" {
		return nil
	}
	if maxCandidates <= 0 {
		maxCandidates = 20
	}
	if strings.TrimSpace(scopeType) == "" {
		scopeType = "workspace"
	}

	var commits []RepoMemCommit
	var cur *RepoMemCommit
	fileFreq := map[string]int{}
	for _, rawLine := range strings.Split(gitLogOutput, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "COMMIT|") {
			parts := strings.SplitN(line, "|", 4)
			if len(parts) < 4 {
				cur = nil
				continue
			}
			commits = append(commits, RepoMemCommit{
				SHA:     strings.TrimSpace(parts[1]),
				Date:    strings.TrimSpace(parts[2]),
				Subject: strings.TrimSpace(parts[3]),
			})
			cur = &commits[len(commits)-1]
			continue
		}
		if cur != nil {
			fp := NormalizeRepoRelativePath(line)
			if fp != "" {
				cur.Files = appendUniqueStr(cur.Files, fp)
				fileFreq[fp]++
			}
		}
	}

	out := make([]FactWriteCandidate, 0, repoMemMinInt(len(commits)+1, maxCandidates))
	for _, c := range commits {
		if len(out) >= maxCandidates-1 {
			break
		}
		subjLower := strings.ToLower(c.Subject)
		// Filter out noisy WIP / chore / merge commits; retain high-signal fixes and refactors/architecture.
		kind := ""
		taskType := ""
		switch {
		case strings.HasPrefix(subjLower, "fix") || strings.Contains(subjLower, "bug") || strings.Contains(subjLower, "hotfix") || strings.Contains(subjLower, "修复"):
			kind = FactKindCodeFix
			taskType = "bug_fix"
		case strings.HasPrefix(subjLower, "refactor") || strings.HasPrefix(subjLower, "arch") || strings.Contains(subjLower, "architecture") || strings.Contains(subjLower, "架构") || strings.Contains(subjLower, "重构"):
			kind = FactKindCodeArchitecture
			taskType = "architecture"
		default:
			continue
		}
		files := c.Files
		if len(files) > 8 {
			files = files[:8]
		}
		meta := CodeExperienceMeta{
			Repo:               normRepo,
			CommitSHA:          c.SHA,
			TaskType:           taskType,
			FilePaths:          files,
			VerificationStatus: "passed",
			VerificationCmd:    "git_history:merged",
		}
		metaJSON := MergeFactMetadataJSON("", FactMetadataEnvelope{
			SchemaVersion: 1,
			Modality:      MemoryModalityCode,
			Domain:        MemoryDomainCode,
			TrustTier:     TrustTierVerifiedExec,
			OriginChannel: "git_history",
			Lifecycle:     CodeMemoryLifecycleRepoVerified,
			Code:          &meta,
		})
		stmt := fmt.Sprintf("[%s] %s (%s): %s", normRepo, kind, c.SHA, truncateCodeRunes(c.Subject, 180))
		if len(files) > 0 {
			stmt += " | files=" + strings.Join(files[:repoMemMinInt(len(files), 3)], ",")
		}
		out = append(out, FactWriteCandidate{
			ScopeType:     scopeType,
			ScopeID:       strings.TrimSpace(scopeID),
			FactKind:      kind,
			Statement:     stmt,
			Confidence:    0.82,
			SourceKind:    "repomem_git_log",
			OriginChannel: "git_history",
			TrustTier:     TrustTierVerifiedExec,
			Modality:      MemoryModalityCode,
			MetadataJSON:  metaJSON,
		})
	}

	// Emit one architectural hotspot summary if multiple files recur in history.
	type fileCount struct {
		path  string
		count int
	}
	var hotspots []fileCount
	for fp, cnt := range fileFreq {
		if cnt >= 2 {
			hotspots = append(hotspots, fileCount{path: fp, count: cnt})
		}
	}
	sort.Slice(hotspots, func(i, j int) bool {
		if hotspots[i].count != hotspots[j].count {
			return hotspots[i].count > hotspots[j].count
		}
		return hotspots[i].path < hotspots[j].path
	})
	if len(hotspots) > 0 && len(out) < maxCandidates {
		if len(hotspots) > 6 {
			hotspots = hotspots[:6]
		}
		topFiles := make([]string, 0, len(hotspots))
		parts := make([]string, 0, len(hotspots))
		for _, h := range hotspots {
			topFiles = append(topFiles, h.path)
			parts = append(parts, fmt.Sprintf("%s(%d)", h.path, h.count))
		}
		metaJSON := MergeFactMetadataJSON("", FactMetadataEnvelope{
			SchemaVersion: 1,
			Modality:      MemoryModalityCode,
			Domain:        MemoryDomainCode,
			TrustTier:     TrustTierVerifiedExec,
			OriginChannel: "git_history",
			Lifecycle:     CodeMemoryLifecycleRepoVerified,
			Code: &CodeExperienceMeta{
				Repo:               normRepo,
				TaskType:           "architecture",
				FilePaths:          topFiles,
				VerificationStatus: "passed",
				VerificationCmd:    "git_history:hotspots",
			},
		})
		out = append(out, FactWriteCandidate{
			ScopeType:     scopeType,
			ScopeID:       strings.TrimSpace(scopeID),
			FactKind:      FactKindCodeArchitecture,
			Statement:     fmt.Sprintf("[%s] high-churn hotspot files: %s", normRepo, strings.Join(parts, ", ")),
			Confidence:    0.80,
			SourceKind:    "repomem_git_log",
			OriginChannel: "git_history",
			TrustTier:     TrustTierVerifiedExec,
			Modality:      MemoryModalityCode,
			MetadataJSON:  metaJSON,
		})
	}
	return out
}

func repoMemMinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
