package biz

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/safego"
)

// RepoGitInspector supplies live repository drift & file-existence signals
// for EvaluateCodeStaleness (preventing production no-op staleness checks).
type RepoGitInspector interface {
	InspectRepoFiles(ctx context.Context, repo, repoPath, commitSHA string, files []string) (commitsSince int, existingFiles map[string]bool)
}

// CodingTaskRecallInput holds scope and task signals for pre-dispatch coding
// memory recall (Fleet / AgentBridge / Worktree).
type CodingTaskRecallInput struct {
	Request   CodingRecallRequest
	RepoPath  string
	ScopeType string
	ScopeID   string
	UserID    string
	Limit     int
	MaxRunes  int
	MinScore  float64
}

// CodingTaskRecallResult returns the formatted <coding_memory> prompt block
// together with the structured hits for UI/audit observability.
type CodingTaskRecallResult struct {
	Cue  string
	Hits []CodingMemoryHit
}

// CodingMemoryUsecase orchestrates end-to-end production coding memory:
//   - RecordTaskOutcome: verified coding task → CodeMemoryBridge → unified
//     FactWritePipeline (PII/secret redaction + envelope + non-global-supersede)
//     → optional vector index sync
//   - RecallTaskCue: pre-dispatch task → L3 hybrid recall → strict repo
//     isolation & verified-pass ranking → whole-block <coding_memory> cue
type CodingMemoryUsecase struct {
	bridge       *CodeMemoryBridge
	pipeline     *FactWritePipeline
	recaller     MemoryL3Recaller
	indexSync    MemoryFactIndexSyncer
	gitInspector RepoGitInspector
	outcomes     CodingMemoryOutcomeStore
	observer     CodingRecallObserver
	lg           loggateway.Logger

	graphMu        sync.RWMutex
	codeGraphs     map[string]*CodeGraphIndex
	codeGraphMtime map[string]int64
	graphLoading   map[string]bool
	warmStarted    map[string]bool
	graphRoot      string // optional base dir holding temp/<repo>/generated/graphify-out/graph.json
}

// WarmStartFromGitLog ingests RepoMem historical commits/hotspots from `git log`
// output once per logical repo so newly onboarded repositories immediately have
// searchable historical fix & architecture memory.
func (uc *CodingMemoryUsecase) WarmStartFromGitLog(ctx context.Context, repo, scopeType, scopeID, gitLogOut string) (FactWriteBatchResult, error) {
	if uc == nil || uc.pipeline == nil {
		return FactWriteBatchResult{}, nil
	}
	key := NormalizeLogicalRepoID(repo)
	if key == "" || strings.TrimSpace(gitLogOut) == "" {
		return FactWriteBatchResult{}, nil
	}
	uc.graphMu.Lock()
	if uc.warmStarted == nil {
		uc.warmStarted = make(map[string]bool)
	}
	if uc.warmStarted[key] {
		uc.graphMu.Unlock()
		return FactWriteBatchResult{}, nil
	}
	uc.warmStarted[key] = true
	uc.graphMu.Unlock()

	// Durable cross-restart dedup: if this repo already has persisted coding
	// memories in the store, skip re-ingesting git log commits after restarts.
	if uc.recaller != nil {
		if existing, rerr := uc.recaller.RecallFacts(ctx, L3RecallQuery{
			ScopeType:      scopeType,
			ScopeID:        strings.TrimSpace(scopeID),
			Query:          key,
			Limit:          1,
			FactKindPrefix: "code_",
			CodeRepo:       key,
		}); rerr == nil && len(existing) > 0 {
			return FactWriteBatchResult{}, nil
		}
	}

	cands := ParseGitLogForRepoMem(key, scopeType, scopeID, gitLogOut, 15)
	if len(cands) == 0 {
		return FactWriteBatchResult{}, nil
	}
	res := uc.pipeline.Apply(ctx, cands)
	if uc.indexSync != nil && len(res.FactRows) > 0 {
		if batcher, ok := uc.indexSync.(MemoryFactIndexBatchSyncer); ok {
			_, _ = batcher.SyncFactIndexBatchFromRows(ctx, res.FactRows)
		} else {
			for _, raw := range res.FactRows {
				_ = uc.indexSync.SyncFactIndexFromRow(ctx, raw)
			}
		}
	}
	return res, nil
}

// CodingMemoryOutcomeStore records how tasks that were given a set of coding
// memories ended (MemoryOutcomeStats in the fact metadata).
type CodingMemoryOutcomeStore interface {
	RecordMemoryOutcome(ctx context.Context, factIDs []string, succeeded bool) error
}

// CodingRecallObserver receives each coding recall's candidates together with
// the subset the applicability gate kept, and later the result of a task that
// received coding memories. It feeds the JEV shadow (code_applicable batch
// and coding_result outcome); it must never block or change the recall.
// Stability:evolving
type CodingRecallObserver interface {
	// cue is the coding guide actually injected; its [fact_id=...] pointers are
	// what a later outcome can see (InjectedCodingFactIDs).
	ObserveCodingRecall(ctx context.Context, req CodingRecallRequest, candidates, kept []CodingMemoryHit, cue string)
	ObserveCodingOutcome(ctx context.Context, injectedFactIDs []string, succeeded bool)
}

// SetRecallObserver wires an optional coding recall observer.
func (uc *CodingMemoryUsecase) SetRecallObserver(o CodingRecallObserver) {
	if uc == nil {
		return
	}
	uc.observer = o
}

// SetOutcomeStore wires the injected-memory outcome ledger (optional).
func (uc *CodingMemoryUsecase) SetOutcomeStore(s CodingMemoryOutcomeStore) {
	if uc == nil {
		return
	}
	uc.outcomes = s
}

// injectedFactIDRe matches the fact pointers CompileCodingGuide writes into
// the coding agent's prompt.
var injectedFactIDRe = regexp.MustCompile(`\[fact_id=([A-Za-z0-9_\-:.]+)\]`)

// InjectedCodingFactIDs extracts the coding memory fact IDs that were injected
// into a dispatched prompt. The prompt is persisted with the task, so no extra
// bookkeeping is needed to know what a task was given.
func InjectedCodingFactIDs(prompt string) []string {
	var out []string
	seen := map[string]struct{}{}
	for _, m := range injectedFactIDRe.FindAllStringSubmatch(prompt, -1) {
		id := strings.TrimSpace(m[1])
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= 10 {
			break
		}
	}
	return out
}

// RecordInjectedOutcome credits (or debits) the coding memories injected into
// prompt with the task's result, so memories that keep accompanying failed
// tasks sink and ones that accompany successes rise (FilterAndRankHits).
func (uc *CodingMemoryUsecase) RecordInjectedOutcome(ctx context.Context, prompt string, succeeded bool) error {
	if uc == nil {
		return nil
	}
	ids := InjectedCodingFactIDs(prompt)
	if len(ids) == 0 {
		return nil
	}
	if uc.observer != nil {
		uc.observer.ObserveCodingOutcome(ctx, ids, succeeded)
	}
	if uc.outcomes == nil {
		return nil
	}
	return uc.outcomes.RecordMemoryOutcome(ctx, ids, succeeded)
}

// SetGitInspector wires a live Git drift / file-existence inspector for
// EvaluateCodeStaleness during RecallTaskCue.
func (uc *CodingMemoryUsecase) SetGitInspector(inspector RepoGitInspector) {
	if uc == nil {
		return
	}
	uc.gitInspector = inspector
}

// NewCodingMemoryUsecase builds a production CodingMemoryUsecase. Any optional
// dependency may be nil (methods degrade cleanly to no-ops).
func NewCodingMemoryUsecase(
	pipeline *FactWritePipeline,
	recaller MemoryL3Recaller,
	indexSync MemoryFactIndexSyncer,
	lg loggateway.Logger,
) *CodingMemoryUsecase {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &CodingMemoryUsecase{
		bridge:     NewCodeMemoryBridge(),
		pipeline:   pipeline,
		recaller:   recaller,
		indexSync:  indexSync,
		lg:         lg.With(loggateway.Domain("coding_memory")),
		codeGraphs: make(map[string]*CodeGraphIndex),
		graphRoot:  strings.TrimSpace(os.Getenv("ARANEA_GRAPHIFY_ROOT")),
	}
}

// RegisterCodeGraph binds a preloaded graphify CodeGraphIndex for repo so
// RecordTaskOutcome extracts AST symbols and RecallTaskCue expands 1-hop callers.
func (uc *CodingMemoryUsecase) RegisterCodeGraph(repo string, idx *CodeGraphIndex) {
	if uc == nil || idx == nil {
		return
	}
	key := NormalizeLogicalRepoID(repo)
	if key == "" {
		return
	}
	uc.graphMu.Lock()
	if uc.codeGraphs == nil {
		uc.codeGraphs = make(map[string]*CodeGraphIndex)
	}
	uc.codeGraphs[key] = idx
	uc.graphMu.Unlock()
}

// codeGraphForRepo returns the graphify index for repo. With wait=false (the
// dispatch path, which sits in front of a coding agent's first token) it
// never parses a graph inline: a missing or changed file is loaded on a
// background goroutine and the previously cached index, possibly nil, is
// returned meanwhile. wait=true (asynchronous outcome recording) loads inline.
// Files above MaxCodeGraphBytes are skipped and remembered until they change.
func (uc *CodingMemoryUsecase) codeGraphForRepo(repo string, wait bool) *CodeGraphIndex {
	if uc == nil {
		return nil
	}
	key := NormalizeLogicalRepoID(repo)
	if key == "" {
		return nil
	}
	// Check disk candidates first so newly generated or refreshed graph.json
	// files hot-reload by mtime, and never permanently cache a nil miss.
	candidates := []string{}
	if uc.graphRoot != "" {
		candidates = append(candidates, filepath.Join(uc.graphRoot, key, "generated", "graphify-out", "graph.json"))
	}
	candidates = append(candidates,
		filepath.Join("..", "temp", key, "generated", "graphify-out", "graph.json"),
		filepath.Join("temp", key, "generated", "graphify-out", "graph.json"),
	)
	for _, p := range candidates {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		mtime := info.ModTime().UnixNano()
		uc.graphMu.RLock()
		cachedIdx := uc.codeGraphs[key]
		cachedMtime := uc.codeGraphMtime[key]
		uc.graphMu.RUnlock()
		if cachedMtime == mtime && (cachedIdx != nil || info.Size() > MaxCodeGraphBytes()) {
			return cachedIdx
		}
		if !wait {
			uc.loadCodeGraphAsync(key, p, mtime)
			return cachedIdx
		}
		if g := uc.loadCodeGraph(key, p, mtime); g != nil {
			return g
		}
	}
	uc.graphMu.RLock()
	idx := uc.codeGraphs[key]
	uc.graphMu.RUnlock()
	return idx
}

// loadCodeGraph parses one candidate file and caches the result under key. An
// oversize file caches its mtime with a nil index so it is not retried.
func (uc *CodingMemoryUsecase) loadCodeGraph(key, path string, mtime int64) *CodeGraphIndex {
	g, err := LoadCodeGraphFromFile(path)
	uc.graphMu.Lock()
	defer uc.graphMu.Unlock()
	if uc.codeGraphs == nil {
		uc.codeGraphs = make(map[string]*CodeGraphIndex)
	}
	if uc.codeGraphMtime == nil {
		uc.codeGraphMtime = make(map[string]int64)
	}
	switch {
	case err == nil && g != nil:
		uc.codeGraphs[key] = g
		uc.codeGraphMtime[key] = mtime
		return g
	case errors.Is(err, ErrCodeGraphTooLarge):
		uc.codeGraphMtime[key] = mtime
		uc.lg.Warn("code graph skipped: file too large; build a module sub-graph instead",
			loggateway.Str("repo", key), loggateway.Err(err))
	}
	return nil
}

func (uc *CodingMemoryUsecase) loadCodeGraphAsync(key, path string, mtime int64) {
	uc.graphMu.Lock()
	if uc.graphLoading == nil {
		uc.graphLoading = make(map[string]bool)
	}
	if uc.graphLoading[key] {
		uc.graphMu.Unlock()
		return
	}
	uc.graphLoading[key] = true
	uc.graphMu.Unlock()
	safego.GoBackground("coding_memory.code_graph_load", func() {
		defer func() {
			uc.graphMu.Lock()
			delete(uc.graphLoading, key)
			uc.graphMu.Unlock()
		}()
		uc.loadCodeGraph(key, path, mtime)
	})
}

// RecordTaskOutcome extracts high-signal coding experience candidates from a
// finished coding task and writes them through the unified FactWritePipeline.
func (uc *CodingMemoryUsecase) RecordTaskOutcome(ctx context.Context, out CodingTaskOutcome) (FactWriteBatchResult, error) {
	if uc == nil || uc.pipeline == nil {
		return FactWriteBatchResult{}, nil
	}
	// Enrich AST symbols from graphify code graph when available.
	if cg := uc.codeGraphForRepo(out.Repo, true); cg != nil && len(out.ChangedFiles) > 0 {
		if astSyms := cg.ResolveDiffSymbols(out.ChangedFiles, 12); len(astSyms) > 0 {
			for _, sym := range astSyms {
				out.Symbols = appendUniqueStr(out.Symbols, sym)
			}
		}
	}
	cands := uc.bridge.BuildWriteCandidates(out)
	if len(cands) == 0 {
		return FactWriteBatchResult{}, nil
	}
	res := uc.pipeline.Apply(ctx, cands)
	if uc.indexSync != nil && len(res.FactRows) > 0 {
		if batcher, ok := uc.indexSync.(MemoryFactIndexBatchSyncer); ok {
			if _, err := batcher.SyncFactIndexBatchFromRows(ctx, res.FactRows); err != nil {
				uc.lg.Warn("coding memory batch index sync failed (reconciler will retry)", loggateway.Err(err))
			}
		} else {
			for _, raw := range res.FactRows {
				if err := uc.indexSync.SyncFactIndexFromRow(ctx, raw); err != nil {
					uc.lg.Warn("coding memory row index sync failed (reconciler will retry)", loggateway.Err(err))
				}
			}
		}
	}
	return res, nil
}

// RecallTaskCue retrieves repository-isolated, verified coding experiences
// before dispatching a coding agent task, expanding 1-hop affected symbols via
// graphify (RepoMem) and compiling a structured runtime guide (From Memory to Guide).
func (uc *CodingMemoryUsecase) RecallTaskCue(ctx context.Context, in CodingTaskRecallInput) (CodingTaskRecallResult, error) {
	if uc == nil || uc.recaller == nil {
		return CodingTaskRecallResult{}, nil
	}
	req := in.Request
	if cg := uc.codeGraphForRepo(req.Repo, false); cg != nil {
		seeds := append([]string(nil), req.Symbols...)
		if len(req.FilePaths) > 0 {
			for _, s := range cg.ResolveDiffSymbols(req.FilePaths, 8) {
				seeds = appendUniqueStr(seeds, s)
			}
		}
		expSyms, expFiles := cg.ExpandOneHopAffectedWithFiles(seeds, req.FilePaths, 8)
		for _, s := range expSyms {
			req.Symbols = appendUniqueStr(req.Symbols, s)
		}
		for _, f := range expFiles {
			req.FilePaths = appendUniqueStr(req.FilePaths, f)
		}
	}
	query := uc.bridge.BuildRecallQuery(req)
	if query == "" {
		return CodingTaskRecallResult{}, nil
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 5
	}
	// Over-fetch 3x so repo/domain filtering still leaves enough strong hits.
	fetchLimit := int32(limit * 3)
	if fetchLimit < 15 {
		fetchLimit = 15
	}
	minScore := in.MinScore
	if minScore <= 0 {
		minScore = 0.25
	}
	raws, err := uc.recaller.RecallFacts(ctx, L3RecallQuery{
		ScopeType:      strings.TrimSpace(in.ScopeType),
		ScopeID:        strings.TrimSpace(in.ScopeID),
		UserID:         strings.TrimSpace(in.UserID),
		Query:          query,
		Limit:          fetchLimit,
		MinScore:       minScore,
		FactKindPrefix: "code_",
		CodeRepo:       NormalizeLogicalRepoID(req.Repo),
	})
	if err != nil {
		return CodingTaskRecallResult{}, err
	}
	raws = append(raws, uc.recallCodingAnchorLanes(ctx, in, req)...)
	hits := FilterCodingHitsByLifecycle(mergeCodingHitsByID(parseCodingMemoryHits(raws)), req.Branch)
	// Evaluate code staleness using live Git drift & file-existence checks when
	// available. Avoid double-penalizing hits already marked stale in metadata
	// (FilterAndRankHits already applies -0.25 for VerificationStatus=="stale").
	for i := range hits {
		env := ParseFactMetadataEnvelope(hits[i].MetadataJSON)
		if env.Code != nil && env.Code.VerificationStatus != "stale" {
			commitsSince := 0
			var existingFiles map[string]bool
			if uc.gitInspector != nil {
				commitsSince, existingFiles = uc.gitInspector.InspectRepoFiles(ctx, env.Code.Repo, in.RepoPath, env.Code.CommitSHA, env.Code.FilePaths)
			} else if strings.TrimSpace(in.RepoPath) != "" && len(env.Code.FilePaths) > 0 {
				existingFiles = make(map[string]bool, len(env.Code.FilePaths))
				cleanRoot := filepath.Clean(in.RepoPath)
				for _, fp := range env.Code.FilePaths {
					nf := NormalizeRepoRelativePath(fp)
					if nf == "" || strings.HasPrefix(nf, "..") {
						continue
					}
					full := filepath.Join(cleanRoot, filepath.FromSlash(nf))
					if rel, rerr := filepath.Rel(cleanRoot, full); rerr != nil || strings.HasPrefix(rel, "..") {
						continue
					}
					_, serr := os.Stat(full)
					existingFiles[nf] = (serr == nil)
				}
			}
			if EvaluateCodeStaleness(*env.Code, commitsSince, existingFiles) == "stale" {
				hits[i].Score -= 0.25
			}
		}
	}
	ranked := uc.bridge.FilterAndRankHits(req, hits, limit)
	cue := uc.bridge.CompileCodingGuide(ranked, req, in.MaxRunes)
	if cue == "" {
		cue = uc.bridge.FormatCodingMemoryCue(ranked, in.MaxRunes)
	}
	if uc.observer != nil {
		uc.observer.ObserveCodingRecall(ctx, req, hits, ranked, cue)
	}
	return CodingTaskRecallResult{Cue: cue, Hits: ranked}, nil
}

// codingAnchorLaneLimit bounds each structured lane's candidates.
const codingAnchorLaneLimit = 8

// recallCodingAnchorLanes runs one lexical-only lookup per concrete anchor
// (each target file, the error signature, the symbol set). Folding every
// anchor plus the prompt into one query string dilutes exact identifiers; a
// file path or an error line is precise evidence and deserves its own lane.
// Lanes skip the vector side (EmbedAttempted with no vector) so they add no
// embedding round trips; the applicability gate in FilterAndRankHits decides
// what is finally injected.
func (uc *CodingMemoryUsecase) recallCodingAnchorLanes(ctx context.Context, in CodingTaskRecallInput, req CodingRecallRequest) [][]byte {
	if uc == nil || uc.recaller == nil {
		return nil
	}
	repo := NormalizeLogicalRepoID(req.Repo)
	var lanes []string
	for i, f := range req.FilePaths {
		if i >= 4 {
			break
		}
		if nf := NormalizeRepoRelativePath(f); nf != "" {
			lanes = append(lanes, nf+" "+filepath.Base(nf))
		}
	}
	if sig := strings.TrimSpace(req.ErrorSignature); sig != "" {
		lanes = append(lanes, truncateCodeRunes(sig, 160))
	}
	if len(req.Symbols) > 0 {
		syms := req.Symbols
		if len(syms) > 6 {
			syms = syms[:6]
		}
		lanes = append(lanes, ExpandCodeIdentifiers(strings.Join(syms, " ")))
	}
	// Lanes run concurrently: each one is a store round trip plus a
	// cross-encoder rerank, and they all sit inside the dispatch budget.
	results := make([][][]byte, len(lanes))
	var wg sync.WaitGroup
	for i, q := range lanes {
		if strings.TrimSpace(q) == "" {
			continue
		}
		wg.Add(1)
		go func(i int, q string) {
			defer wg.Done()
			rows, err := uc.recaller.RecallFacts(ctx, L3RecallQuery{
				ScopeType:      strings.TrimSpace(in.ScopeType),
				ScopeID:        strings.TrimSpace(in.ScopeID),
				UserID:         strings.TrimSpace(in.UserID),
				Query:          q,
				Limit:          codingAnchorLaneLimit,
				MinScore:       0.05,
				FactKindPrefix: "code_",
				CodeRepo:       repo,
				EmbedAttempted: true,
			})
			if err == nil {
				results[i] = rows
			}
		}(i, q)
	}
	wg.Wait()
	var out [][]byte
	for _, rows := range results {
		out = append(out, rows...)
	}
	return out
}

// mergeCodingHitsByID collapses duplicate hits from several lanes, keeping the
// best score per fact.
func mergeCodingHitsByID(hits []CodingMemoryHit) []CodingMemoryHit {
	if len(hits) < 2 {
		return hits
	}
	idx := make(map[string]int, len(hits))
	out := make([]CodingMemoryHit, 0, len(hits))
	for _, h := range hits {
		key := strings.TrimSpace(h.ID)
		if key == "" {
			out = append(out, h)
			continue
		}
		if i, ok := idx[key]; ok {
			if h.Score > out[i].Score {
				out[i].Score = h.Score
			}
			continue
		}
		idx[key] = len(out)
		out = append(out, h)
	}
	return out
}

// ExpandCodeIdentifiers appends the snake_case / camelCase / dotted parts of
// each identifier in s, so "SearchFiltered" also matches text that says
// "search filtered" and "vector.SearchFiltered" also matches "SearchFiltered".
// The original tokens are kept first.
func ExpandCodeIdentifiers(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(fields)*3)
	out := make([]string, 0, len(fields)*3)
	add := func(t string) {
		t = strings.TrimSpace(t)
		if len([]rune(t)) < 2 {
			return
		}
		k := strings.ToLower(t)
		if _, dup := seen[k]; dup {
			return
		}
		seen[k] = struct{}{}
		out = append(out, t)
	}
	for _, f := range fields {
		add(f)
	}
	for _, f := range fields {
		for _, seg := range strings.FieldsFunc(f, func(r rune) bool {
			return r == '.' || r == ':' || r == '/' || r == '_' || r == '-' || r == '(' || r == ')'
		}) {
			add(seg)
			for _, part := range splitCamelCase(seg) {
				add(strings.ToLower(part))
			}
		}
	}
	return strings.Join(out, " ")
}

// splitCamelCase splits "parseHTTPRequest" into [parse HTTP Request].
func splitCamelCase(s string) []string {
	r := []rune(s)
	if len(r) < 2 {
		return nil
	}
	var parts []string
	start := 0
	isUpper := func(c rune) bool { return c >= 'A' && c <= 'Z' }
	isLower := func(c rune) bool { return c >= 'a' && c <= 'z' }
	for i := 1; i < len(r); i++ {
		boundary := isLower(r[i-1]) && isUpper(r[i]) ||
			(i+1 < len(r) && isUpper(r[i-1]) && isUpper(r[i]) && isLower(r[i+1]))
		if boundary {
			parts = append(parts, string(r[start:i]))
			start = i
		}
	}
	parts = append(parts, string(r[start:]))
	if len(parts) < 2 {
		return nil
	}
	return parts
}

func parseCodingMemoryHits(raws [][]byte) []CodingMemoryHit {
	out := make([]CodingMemoryHit, 0, len(raws))
	for _, raw := range raws {
		var row struct {
			ID              string  `json:"id"`
			FactKind        string  `json:"fact_kind"`
			Statement       string  `json:"statement"`
			DetailsMarkdown string  `json:"details_markdown"`
			MetadataJSON    string  `json:"metadata_json"`
			Score           float64 `json:"score"`
			TotalScore      float64 `json:"total_score"`
			Scores          *struct {
				Total float64 `json:"total"`
			} `json:"scores"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			continue
		}
		if MemoryDomainForFactKind(row.FactKind) != MemoryDomainCode {
			continue
		}
		score := row.Score
		if score <= 0 && row.TotalScore > 0 {
			score = row.TotalScore
		}
		if score <= 0 && row.Scores != nil && row.Scores.Total > 0 {
			score = row.Scores.Total
		}
		out = append(out, CodingMemoryHit{
			ID:              row.ID,
			FactKind:        row.FactKind,
			Statement:       row.Statement,
			DetailsMarkdown: row.DetailsMarkdown,
			MetadataJSON:    row.MetadataJSON,
			Score:           score,
		})
	}
	return out
}
