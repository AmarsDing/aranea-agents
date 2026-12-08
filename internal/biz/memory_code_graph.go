package biz

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type codeGraphEdge struct {
	targetNodeKey string
	targetSymbol  string
	targetFile    string
	weight        float64
}

// CodeGraphIndex is a lightweight, zero-dependency in-memory view over a
// graphify-out/graph.json code knowledge graph (tree-sitter AST symbols +
// directed/typed call/import/test edges), bridging structural repository topology
// with coding memory (RepoMem paradigm).
type CodeGraphIndex struct {
	fileToSymbols      map[string][]string
	symbolToFile       map[string]string
	symbolToFiles      map[string][]string
	neighbors          map[string][]string
	qualifiedNeighbors map[string][]codeGraphEdge
	bareNeighbors      map[string][]codeGraphEdge
}

type graphifyRawGraph struct {
	Nodes []struct {
		ID         string `json:"id"`
		Label      string `json:"label"`
		Name       string `json:"name"`
		SourceFile string `json:"source_file"`
		File       string `json:"file"`
		Kind       string `json:"kind"`
	} `json:"nodes"`
	Links []struct {
		Source   string `json:"source"`
		Target   string `json:"target"`
		Relation string `json:"relation"`
		Type     string `json:"type"`
		Kind     string `json:"kind"`
	} `json:"links"`
	Edges []struct {
		Source   string `json:"source"`
		Target   string `json:"target"`
		Relation string `json:"relation"`
		Type     string `json:"type"`
		Kind     string `json:"kind"`
	} `json:"edges"`
}

func codeGraphEdgeWeight(relType string) float64 {
	switch strings.ToLower(strings.TrimSpace(relType)) {
	case "calls", "called_by", "tests", "tested_by", "invokes":
		return 1.0
	case "implements", "extends", "overrides":
		return 0.85
	case "imports", "uses", "references":
		return 0.65
	default:
		return 0.50
	}
}

func qualifiedSymbolKey(file, sym string) string {
	lf := strings.ToLower(strings.TrimSpace(file))
	ls := strings.ToLower(strings.TrimSpace(sym))
	if lf == "" {
		return ls
	}
	return lf + "::" + ls
}

// DefaultMaxCodeGraphBytes bounds the graphify graph.json size the coding
// memory path will load into memory (override: ARANEA_GRAPHIFY_MAX_BYTES).
// The whole file is read and decoded at once; the aranea-agents graph alone is
// ~635 MB, which would stall a dispatch and spike resident memory by gigabytes.
// Large repositories should build a module sub-graph instead (AGENTS.md §9.3).
const DefaultMaxCodeGraphBytes int64 = 64 << 20

// ErrCodeGraphTooLarge is returned when a graph file exceeds the size bound.
var ErrCodeGraphTooLarge = errors.New("code graph file exceeds size limit")

// MaxCodeGraphBytes returns the configured graph size bound.
func MaxCodeGraphBytes() int64 {
	if raw := strings.TrimSpace(os.Getenv("ARANEA_GRAPHIFY_MAX_BYTES")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return DefaultMaxCodeGraphBytes
}

// LoadCodeGraphFromFile parses a graphify graph.json into a queryable index,
// refusing files larger than MaxCodeGraphBytes.
func LoadCodeGraphFromFile(path string) (*CodeGraphIndex, error) {
	path = strings.TrimSpace(path)
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxCodeGraphBytes() {
		return nil, fmt.Errorf("%w: %s is %d bytes", ErrCodeGraphTooLarge, filepath.Base(path), info.Size())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseCodeGraphJSON(raw)
}

// ParseCodeGraphJSON parses graphify JSON bytes into a CodeGraphIndex.
func ParseCodeGraphJSON(raw []byte) (*CodeGraphIndex, error) {
	var g graphifyRawGraph
	if err := json.Unmarshal(raw, &g); err != nil {
		return nil, err
	}
	idx := &CodeGraphIndex{
		fileToSymbols:      map[string][]string{},
		symbolToFile:       map[string]string{},
		symbolToFiles:      map[string][]string{},
		neighbors:          map[string][]string{},
		qualifiedNeighbors: map[string][]codeGraphEdge{},
		bareNeighbors:      map[string][]codeGraphEdge{},
	}
	type nodeInfo struct {
		sym  string
		file string
		qkey string
	}
	idToNode := make(map[string]nodeInfo, len(g.Nodes))
	for _, n := range g.Nodes {
		sym := strings.TrimSpace(n.Label)
		if sym == "" {
			sym = strings.TrimSpace(n.Name)
		}
		if sym == "" {
			sym = strings.TrimSpace(n.ID)
		}
		if sym == "" {
			continue
		}
		sf := NormalizeRepoRelativePath(n.SourceFile)
		if sf == "" {
			sf = NormalizeRepoRelativePath(n.File)
		}
		qk := qualifiedSymbolKey(sf, sym)
		idToNode[n.ID] = nodeInfo{sym: sym, file: sf, qkey: qk}
		if sf != "" {
			key := strings.ToLower(sf)
			ls := strings.ToLower(sym)
			idx.fileToSymbols[key] = appendUniqueStr(idx.fileToSymbols[key], sym)
			idx.symbolToFile[ls] = sf
			idx.symbolToFiles[ls] = appendUniqueStr(idx.symbolToFiles[ls], sf)
		}
	}
	addEdge := func(u, v, relType string) {
		nu, okU := idToNode[u]
		nv, okV := idToNode[v]
		if !okU || !okV || nu.sym == "" || nv.sym == "" || nu.qkey == nv.qkey {
			return
		}
		w := codeGraphEdgeWeight(relType)
		lu, lv := strings.ToLower(nu.sym), strings.ToLower(nv.sym)
		idx.neighbors[lu] = appendUniqueStr(idx.neighbors[lu], nv.sym)
		idx.neighbors[lv] = appendUniqueStr(idx.neighbors[lv], nu.sym)
		// Preserve directed preference (forward edge gets full weight; reverse
		// edge gets 0.9x so callers/callees both resolve while forward calls win ties).
		idx.qualifiedNeighbors[nu.qkey] = append(idx.qualifiedNeighbors[nu.qkey], codeGraphEdge{
			targetNodeKey: nv.qkey, targetSymbol: nv.sym, targetFile: nv.file, weight: w,
		})
		idx.qualifiedNeighbors[nv.qkey] = append(idx.qualifiedNeighbors[nv.qkey], codeGraphEdge{
			targetNodeKey: nu.qkey, targetSymbol: nu.sym, targetFile: nu.file, weight: w * 0.9,
		})
		idx.bareNeighbors[lu] = append(idx.bareNeighbors[lu], codeGraphEdge{
			targetNodeKey: nv.qkey, targetSymbol: nv.sym, targetFile: nv.file, weight: w,
		})
		idx.bareNeighbors[lv] = append(idx.bareNeighbors[lv], codeGraphEdge{
			targetNodeKey: nu.qkey, targetSymbol: nu.sym, targetFile: nu.file, weight: w * 0.9,
		})
	}
	for _, l := range g.Links {
		rt := l.Relation
		if rt == "" {
			rt = l.Type
		}
		if rt == "" {
			rt = l.Kind
		}
		addEdge(l.Source, l.Target, rt)
	}
	for _, e := range g.Edges {
		rt := e.Relation
		if rt == "" {
			rt = e.Type
		}
		if rt == "" {
			rt = e.Kind
		}
		addEdge(e.Source, e.Target, rt)
	}
	return idx, nil
}

// ResolveDiffSymbols maps changed repository file paths to AST symbols defined
// in those files (eliminating noisy regex symbol guesses).
func (idx *CodeGraphIndex) ResolveDiffSymbols(changedFiles []string, limit int) []string {
	if idx == nil || len(changedFiles) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = 16
	}
	seen := map[string]struct{}{}
	var out []string
	for _, f := range changedFiles {
		nf := strings.ToLower(NormalizeRepoRelativePath(f))
		if nf == "" {
			continue
		}
		for fileKey, syms := range idx.fileToSymbols {
			if fileKey == nf || strings.HasSuffix(fileKey, "/"+nf) || strings.HasSuffix(nf, "/"+fileKey) {
				for _, sym := range syms {
					if _, dup := seen[sym]; dup {
						continue
					}
					seen[sym] = struct{}{}
					out = append(out, sym)
					if len(out) >= limit {
						return out
					}
				}
			}
		}
	}
	return out
}

// ExpandOneHopAffected returns 1-hop caller/callee neighbor symbols and their
// owning files so pre-dispatch recall surfaces upstream/downstream pitfalls.
func (idx *CodeGraphIndex) ExpandOneHopAffected(symbols []string, limit int) (expandedSymbols, expandedFiles []string) {
	return idx.ExpandOneHopAffectedWithFiles(symbols, nil, limit)
}

// ExpandOneHopAffectedWithFiles resolves 1-hop neighbors using file::symbol
// composite keys whenever seedFiles are supplied (eliminating cross-module
// collision on common symbol names like New/Run/Error/Close) and ranks edges
// by type weight (calls/tests > implements > imports).
func (idx *CodeGraphIndex) ExpandOneHopAffectedWithFiles(symbols, seedFiles []string, limit int) (expandedSymbols, expandedFiles []string) {
	if idx == nil || len(symbols) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 12
	}
	normFiles := make([]string, 0, len(seedFiles))
	for _, f := range seedFiles {
		if nf := strings.ToLower(NormalizeRepoRelativePath(f)); nf != "" {
			normFiles = append(normFiles, nf)
		}
	}
	seenSeed := map[string]struct{}{}
	for _, s := range symbols {
		seenSeed[strings.ToLower(strings.TrimSpace(s))] = struct{}{}
	}
	var cands []codeGraphEdge
	for _, s := range symbols {
		ls := strings.ToLower(strings.TrimSpace(s))
		if ls == "" {
			continue
		}
		matchedQualified := false
		for _, nf := range normFiles {
			if edges := idx.qualifiedNeighbors[nf+"::"+ls]; len(edges) > 0 {
				cands = append(cands, edges...)
				matchedQualified = true
			}
		}
		if !matchedQualified {
			// Skip bare lookup on hyper-generic names when multiple files define
			// the same symbol and no file anchor was matched.
			if len(normFiles) > 0 && len(idx.symbolToFiles[ls]) > 1 {
				continue
			}
			cands = append(cands, idx.bareNeighbors[ls]...)
		}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].weight != cands[j].weight {
			return cands[i].weight > cands[j].weight
		}
		return cands[i].targetNodeKey < cands[j].targetNodeKey
	})
	seenSym := map[string]struct{}{}
	seenFile := map[string]struct{}{}
	for _, ed := range cands {
		lnb := strings.ToLower(ed.targetSymbol)
		if _, isSeed := seenSeed[lnb]; isSeed {
			continue
		}
		if _, dup := seenSym[ed.targetNodeKey]; dup {
			continue
		}
		seenSym[ed.targetNodeKey] = struct{}{}
		expandedSymbols = appendUniqueStr(expandedSymbols, ed.targetSymbol)
		if f := ed.targetFile; f != "" {
			if _, fdup := seenFile[f]; !fdup {
				seenFile[f] = struct{}{}
				expandedFiles = append(expandedFiles, f)
			}
		}
		if len(expandedSymbols) >= limit {
			break
		}
	}
	return expandedSymbols, expandedFiles
}

// EvaluateCodeStaleness detects code drift / experience staleness from git
// history and file liveness (MemCoder / H-EPM deprecation lifecycle).
// Returns "stale" when all referenced files were deleted or heavily churned.
func EvaluateCodeStaleness(meta CodeExperienceMeta, commitsSinceOnFiles int, existingFiles map[string]bool) string {
	if meta.VerificationStatus == "stale" {
		return "stale"
	}
	if len(meta.FilePaths) > 0 && existingFiles != nil {
		alive := 0
		for _, f := range meta.FilePaths {
			nf := NormalizeRepoRelativePath(f)
			if existingFiles[nf] || existingFiles[f] {
				alive++
			}
		}
		if alive == 0 {
			return "stale"
		}
	}
	if commitsSinceOnFiles >= 25 && meta.TaskType != "architecture" {
		return "stale"
	}
	if meta.VerificationStatus == "" {
		return "unverified"
	}
	return meta.VerificationStatus
}

// ShouldSupersedeScopedCodeExperience implements scoped version evolution:
// unlike global text supersede, a newer code fix supersedes an older one ONLY
// when they belong to the same repo AND share an error signature or primary file+symbol.
func ShouldSupersedeScopedCodeExperience(oldMeta, newMeta CodeExperienceMeta) bool {
	if oldMeta.Repo == "" || newMeta.Repo == "" || !strings.EqualFold(oldMeta.Repo, newMeta.Repo) {
		return false
	}
	if newMeta.VerificationStatus != "passed" {
		return false
	}
	// Same normalized error signature in the same repo -> newer verified fix supersedes older.
	if oldMeta.ErrorSignature != "" && newMeta.ErrorSignature != "" {
		if strings.EqualFold(strings.TrimSpace(oldMeta.ErrorSignature), strings.TrimSpace(newMeta.ErrorSignature)) {
			return true
		}
	}
	// Same file AND overlapping symbol in the same repo -> version evolution.
	if hasOverlapLower(oldMeta.FilePaths, newMeta.FilePaths) && hasOverlapLower(oldMeta.Symbols, newMeta.Symbols) {
		return true
	}
	return false
}

// CompileCodingGuide compiles recalled coding experiences into a structured
// runtime guide (inspired by "From Memory to Guide" & ReasoningBank) separating
// verified fix recipes, negative anti-patterns/pitfalls, and architectural
// contracts instead of dumping raw unorganized diffs.
// codingGuideTopCardRunes bounds the inline card of the best-ranked memory.
const codingGuideTopCardRunes = 1200

func (b *CodeMemoryBridge) CompileCodingGuide(hits []CodingMemoryHit, req CodingRecallRequest, maxRunes int) string {
	if len(hits) == 0 {
		return ""
	}
	if maxRunes <= 0 {
		maxRunes = 4000
	}
	var fixes, pitfalls, arch []CodingMemoryHit
	for _, h := range hits {
		switch h.FactKind {
		case FactKindCodePitfall:
			pitfalls = append(pitfalls, h)
		case FactKindCodeArchitecture:
			arch = append(arch, h)
		default:
			fixes = append(fixes, h)
		}
	}
	header := fmt.Sprintf("<coding_memory>\n<!-- repo=%s -->\n%s", NormalizeLogicalRepoID(req.Repo), codingMemoryApplicabilityNote)
	const footer = "</coding_memory>"
	budget := maxRunes - utf8.RuneCountInString(header) - utf8.RuneCountInString(footer)
	if budget <= 0 {
		return ""
	}
	// Atomic item-level packing: never mid-line truncate a coding experience.
	// Each entry includes its fact ID pointer so the agent can call
	// coding_memory_inspect for full DetailsMarkdown / diffs on demand.
	var out strings.Builder
	used := 0
	appendSection := func(title string, items []CodingMemoryHit) {
		if len(items) == 0 {
			return
		}
		secHeader := title + "\n"
		if used > 0 {
			secHeader = "\n" + secHeader
		}
		secHeaderLen := utf8.RuneCountInString(secHeader)
		sectionWritten := false
		for _, h := range items {
			env := ParseFactMetadataEnvelope(h.MetadataJSON)
			line := strings.TrimSpace(h.Statement)
			if env.Code != nil {
				var extras []string
				if env.Code.RootCause != "" {
					extras = append(extras, "root_cause="+truncateCodeRunes(env.Code.RootCause, 120))
				}
				if env.Code.VerificationCmd != "" {
					extras = append(extras, "verify=`"+env.Code.VerificationCmd+"`")
				}
				if env.Code.CommitSHA != "" {
					extras = append(extras, "commit="+env.Code.CommitSHA)
				}
				if len(extras) > 0 {
					line += " (" + strings.Join(extras, "; ") + ")"
				}
			}
			if fid := strings.TrimSpace(h.ID); fid != "" {
				line += " [fact_id=" + fid + "]"
			}
			bullet := "- " + line + "\n"
			// The best-ranked memory carries its full task card (task, what
			// failed first, final verdict, diff) when the budget allows; the
			// rest stay one line with a fact_id pointer for drill-down.
			if h.ID == hits[0].ID {
				if card := strings.TrimSpace(h.DetailsMarkdown); card != "" && card != strings.TrimSpace(h.Statement) {
					card = truncateCodeRunes(card, codingGuideTopCardRunes)
					withCard := bullet + "  " + strings.ReplaceAll(card, "\n", "\n  ") + "\n"
					cardNeed := utf8.RuneCountInString(withCard)
					if !sectionWritten {
						cardNeed += secHeaderLen
					}
					if used+cardNeed <= budget {
						bullet = withCard
					}
				}
			}
			need := utf8.RuneCountInString(bullet)
			if !sectionWritten {
				need += secHeaderLen
			}
			if used+need > budget {
				break
			}
			if !sectionWritten {
				out.WriteString(secHeader)
				used += secHeaderLen
				sectionWritten = true
			}
			out.WriteString(bullet)
			used += utf8.RuneCountInString(bullet)
		}
	}
	appendSection("### Anti-Patterns & Pitfalls (Avoid Repeating)", pitfalls)
	appendSection("### Verified Fixes & Recipes", fixes)
	appendSection("### Architecture & Contracts", arch)
	if out.Len() == 0 {
		return ""
	}
	return header + out.String() + footer
}

func appendUniqueStr(slice []string, item string) []string {
	for _, s := range slice {
		if s == item {
			return slice
		}
	}
	return append(slice, item)
}

func hasOverlapLower(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	set := make(map[string]struct{}, len(a))
	for _, x := range a {
		if lx := strings.ToLower(strings.TrimSpace(x)); lx != "" {
			set[lx] = struct{}{}
		}
	}
	for _, y := range b {
		if _, ok := set[strings.ToLower(strings.TrimSpace(y))]; ok {
			return true
		}
	}
	return false
}

// Keep sort referenced for deterministic callers if needed.
var _ = sort.Strings
