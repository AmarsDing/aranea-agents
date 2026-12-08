package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/memory"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/strutil"
)

const (
	l4CueMinConfidence      = 0.3
	l4CueTentativeThreshold = 0.6
	// l4CueCandidateLimit bounds how many active entities are fetched per turn
	// for in-memory mention ranking. The personal KG is small by design
	// (L4.md: ≤ 5万 nodes/agent upper bound, realistically dozens), so a
	// bounded recent slice is enough to find mentioned entities while keeping
	// the per-turn read cheap.
	l4CueCandidateLimit = 64
)

// L4MemoryCue builds the L4 knowledge-graph cue. Kept for backward compatibility;
// calls L4MemoryCueWithPPR with nil traverser/bridge.
func L4MemoryCue(ctx context.Context, admin biz.L4EntityStore, ag biz.Agent, policy biz.MemoryRuntimePolicy, query string, lg loggateway.Logger) (string, []string) {
	return L4MemoryCueWithPPR(ctx, admin, nil, nil, ag, policy, "", "", query, lg)
}

// L4FactBatchReader is the narrow read-only subset of biz.L3FactReader used by
// L4MemoryCueWithPPRAndFacts to resolve top HippoRAG 2 PPR fact IDs into real
// grounded statements instead of emitting raw UUIDs or counts alone.
type L4FactBatchReader interface {
	GetFactRowsByIDs(ctx context.Context, factIDs []string) ([][]byte, error)
}

// L4MemoryCueWithPPR builds the L4 knowledge-graph cue using HippoRAG 2
// bipartite Personalized PageRank (Entity <-> Fact) when traverser is wired,
// replacing raw JSON neighborhood dumps with concise multi-hop entity & fact chains.
func L4MemoryCueWithPPR(
	ctx context.Context,
	admin biz.L4EntityStore,
	traverser biz.L4GraphTraverser,
	bridge biz.EntityFactBridgeStore,
	ag biz.Agent,
	policy biz.MemoryRuntimePolicy,
	workspaceID string,
	userID string,
	query string,
	lg loggateway.Logger,
) (string, []string) {
	cue, entityIDs, _ := L4MemoryCueWithPPRAndFacts(ctx, admin, traverser, bridge, nil, ag, policy, workspaceID, userID, query, nil, lg)
	return cue, entityIDs
}

// L4MemoryCueWithPPRAndFacts extends L4MemoryCueWithPPR by resolving top-ranked
// ppr.FactScores through factReader (enforcing active/non-PII/user isolation
// and skipping alreadyInjectedFactIDs) into a grounded <l4_facts> section.
func L4MemoryCueWithPPRAndFacts(
	ctx context.Context,
	admin biz.L4EntityStore,
	traverser biz.L4GraphTraverser,
	bridge biz.EntityFactBridgeStore,
	factReader L4FactBatchReader,
	ag biz.Agent,
	policy biz.MemoryRuntimePolicy,
	workspaceID string,
	userID string,
	query string,
	alreadyInjectedFactIDs []string,
	lg loggateway.Logger,
) (string, []string, []string) {
	if admin == nil || !policy.InjectL4 {
		return "", nil, nil
	}
	maxPaths := policy.L0L4MaxPaths
	query = strings.TrimSpace(query)

	var parts []string
	// recalledIDs collects the IDs of entities actually injected into the cue.
	var recalledIDs []string
	// injectedFactIDs collects the L3 fact IDs surfaced via HippoRAG PPR <l4_facts>.
	var injectedFactIDs []string
	if policy.L4IdentityInject {
		if raw, err := admin.AgentIdentityJSON(ctx, ag.ID); err == nil && len(raw) > 2 {
			if block := formatL4JSONBlock("L4 agent identity", raw, policy.L4PersonaMaxChars); block != "" {
				parts = append(parts, block)
			}
		}
	}
	if policy.L4StrategyInject {
		if raw, err := admin.AgentStrategyJSON(ctx, ag.ID); err == nil && len(raw) > 2 {
			if block := formatL4JSONBlock("L4 agent strategy", raw, policy.L4PersonaMaxChars); block != "" {
				parts = append(parts, block)
			}
		}
	}

	// Entity selection: do NOT pass `query` as the SQL keyword filter. The
	// recall keyword is a full user sentence / intent-hint blob (up to 120
	// chars), while entity names are short tokens — `name LIKE '%<sentence>%'`
	// can never match, which silently starved the L4 cue to zero rows on every
	// turn. Fetch a bounded candidate slice instead and rank in Go: entities
	// whose name literally appears in the user message first (mention
	// relevance), then confidence desc, then store recency order. The
	// confidence gate below still applies to every candidate.
	rows, _, err := admin.ListEntityRows(ctx, "agent", ag.ID, strings.TrimSpace(workspaceID), strings.TrimSpace(userID), "", "active", "", l4CueCandidateLimit, 0)
	if err != nil {
		lg.Warn("L4 memory query failed", loggateway.StepID("agent.memory_query_fail"), loggateway.Err(err))
	}
	if err == nil && len(rows) > 0 {
		rows = rankL4CueCandidates(rows, query, maxPaths)
	}
	if err == nil && len(rows) > 0 {
		var b strings.Builder
		b.WriteString("## L4 knowledge graph (session memory)\n")
		b.WriteString("The following entities and relations are retrieved from long-term memory. Use them when relevant; do not invent facts beyond this graph.\n")
		for i, raw := range rows {
			if maxPaths > 0 && i >= maxPaths {
				break
			}
			var ent map[string]any
			if json.Unmarshal(raw, &ent) != nil {
				continue
			}
			name := strings.TrimSpace(fmt.Sprint(ent["name"]))
			etype := strings.TrimSpace(fmt.Sprint(ent["entity_type"]))
			desc := strings.TrimSpace(fmt.Sprint(ent["description"]))
			confidence := floatVal(ent["confidence"])
			if name == "" {
				continue
			}
			if confidence < l4CueMinConfidence {
				continue
			}
			fmt.Fprintf(&b, "- [%s] %s", etype, name)
			if desc != "" && desc != "<nil>" {
				fmt.Fprintf(&b, ": %s", desc)
			}
			if confidence < l4CueTentativeThreshold {
				b.WriteString(" (tentative — may be outdated, verify if uncertain)")
			}
			b.WriteByte('\n')
			if id := strings.TrimSpace(fmt.Sprint(ent["id"])); id != "" {
				recalledIDs = append(recalledIDs, id)
			}
		}
		if policy.L4GraphInjectNeighbors && len(rows) > 0 {
			var first map[string]any
			if json.Unmarshal(rows[0], &first) == nil {
				if id := strings.TrimSpace(fmt.Sprint(first["id"])); id != "" {
					hops := policy.L4GraphMaxHops
					if hops <= 0 {
						hops = 2
					}
					maxN := policy.L4GraphMaxNeighbors
					if maxN <= 0 {
						maxN = 6
					}
					pprRendered := false
					if traverser != nil {
						// Merge subgraphs across up to top-3 seed entities so secondary seeds
						// are not dangling nodes in HippoRAG 2 bipartite PPR.
						seedOrder := []string{id}
						for _, rid := range recalledIDs {
							if rid != "" && rid != id && len(seedOrder) < 3 {
								seedOrder = append(seedOrder, rid)
							}
						}
						var merged *biz.MemoryGraphTraversal
						seenNodes := map[string]struct{}{}
						seenEdges := map[string]struct{}{}
						for _, sid := range seedOrder {
							if ssub, terr := traverser.GraphTraverseCTE(ctx, sid, hops, maxN*2); terr == nil && ssub != nil {
								if merged == nil {
									cp := *ssub
									cp.Nodes = nil
									cp.Edges = nil
									merged = &cp
								}
								for _, nd := range ssub.Nodes {
									if _, ok := seenNodes[nd.ID]; !ok {
										seenNodes[nd.ID] = struct{}{}
										merged.Nodes = append(merged.Nodes, nd)
									}
								}
								for _, ed := range ssub.Edges {
									ek := ed.SourceID + "|" + ed.RelationType + "|" + ed.TargetID
									if _, ok := seenEdges[ek]; !ok {
										seenEdges[ek] = struct{}{}
										merged.Edges = append(merged.Edges, ed)
									}
								}
							}
						}
						if merged != nil && len(merged.Edges) > 0 {
							seedWeights := map[string]float64{id: 1.0}
							for idx, sid := range seedOrder {
								if idx > 0 {
									seedWeights[sid] = 0.6
								}
							}
							var entityFacts map[string][]string
							if bridge != nil {
								eids := make([]string, 0, len(merged.Nodes))
								for _, nd := range merged.Nodes {
									eids = append(eids, nd.ID)
								}
								entityFacts, _ = bridge.ListFactIDsByEntityIDs(ctx, eids, 4)
							}
							ppr := memory.RunHippoPPR(merged, seedWeights, entityFacts, 0.85, 12)
							if len(ppr.EntityScores) > 0 {
								listedSet := make(map[string]struct{}, len(recalledIDs)+1)
								listedSet[id] = struct{}{}
								for _, rid := range recalledIDs {
									listedSet[rid] = struct{}{}
								}
								type scoredNode struct {
									id    string
									name  string
									score float64
								}
								var ranked []scoredNode
								for nid, sc := range ppr.EntityScores {
									if _, alreadyListed := listedSet[nid]; alreadyListed {
										continue
									}
									name := nid
									if nd, ok := merged.NodeByID(nid); ok && strings.TrimSpace(nd.Name) != "" {
										name = strings.TrimSpace(nd.Name)
									}
									ranked = append(ranked, scoredNode{id: nid, name: name, score: sc})
								}
								sort.Slice(ranked, func(i, j int) bool {
									if ranked[i].score != ranked[j].score {
										return ranked[i].score > ranked[j].score
									}
									return ranked[i].id < ranked[j].id
								})
								if len(ranked) > maxN {
									ranked = ranked[:maxN]
								}
								if len(ranked) > 0 {
									b.WriteString("\nMulti-hop related entities (HippoRAG PPR):\n")
									for _, rn := range ranked {
										fmt.Fprintf(&b, "- %s (activation=%.2f)", rn.name, rn.score)
										if fids := entityFacts[rn.id]; len(fids) > 0 {
											bestFactScore := 0.0
											for _, fid := range fids {
												if fs := ppr.FactScores[fid]; fs > bestFactScore {
													bestFactScore = fs
												}
											}
											// Never inject raw UUIDs into LLM prompts; surface count & activation only.
											if bestFactScore > 0 {
												fmt.Fprintf(&b, " (grounded_facts=%d, fact_activation=%.2f)", len(fids), bestFactScore)
											} else {
												fmt.Fprintf(&b, " (grounded_facts=%d)", len(fids))
											}
										}
										b.WriteByte('\n')
										recalledIDs = append(recalledIDs, rn.id)
									}
									pprRendered = true
								}
							}
							// Resolve top HippoRAG 2 PPR facts via factReader into grounded
							// <l4_facts> statements (never leaking raw UUIDs, foreign users, or PII).
							if factReader != nil && len(ppr.FactScores) > 0 {
								type scoredFactID struct {
									id    string
									score float64
								}
								skipFacts := make(map[string]struct{}, len(alreadyInjectedFactIDs))
								for _, fid := range alreadyInjectedFactIDs {
									if trimmed := strings.TrimSpace(fid); trimmed != "" {
										skipFacts[trimmed] = struct{}{}
									}
								}
								var candFacts []scoredFactID
								for fid, sc := range ppr.FactScores {
									fid = strings.TrimSpace(fid)
									if fid == "" {
										continue
									}
									if _, dup := skipFacts[fid]; dup {
										continue
									}
									candFacts = append(candFacts, scoredFactID{id: fid, score: sc})
								}
								sort.Slice(candFacts, func(i, j int) bool {
									if candFacts[i].score != candFacts[j].score {
										return candFacts[i].score > candFacts[j].score
									}
									return candFacts[i].id < candFacts[j].id
								})
								if len(candFacts) > 6 {
									candFacts = candFacts[:6]
								}
								if len(candFacts) > 0 {
									fetchIDs := make([]string, len(candFacts))
									for i, cf := range candFacts {
										fetchIDs[i] = cf.id
									}
									if frows, ferr := factReader.GetFactRowsByIDs(ctx, fetchIDs); ferr == nil && len(frows) > 0 {
										stmtByID := make(map[string]string, len(frows))
										trimmedUser := strings.TrimSpace(userID)
										for _, raw := range frows {
											var fm struct {
												ID         string `json:"id"`
												Statement  string `json:"statement"`
												Status     string `json:"status"`
												ValidUntil string `json:"valid_until"`
												DeletedAt  string `json:"deleted_at"`
												UserID     string `json:"user_id"`
												ScopeType  string `json:"scope_type"`
												ScopeID    string `json:"scope_id"`
												PIIFlag    bool   `json:"pii_flag"`
											}
											if json.Unmarshal(raw, &fm) != nil {
												continue
											}
											if fm.PIIFlag || strings.TrimSpace(fm.DeletedAt) != "" || strings.TrimSpace(fm.ValidUntil) != "" {
												continue
											}
											if st := strings.TrimSpace(fm.Status); st != "" && st != "active" {
												continue
											}
											if trimmedUser != "" {
												if ru := strings.TrimSpace(fm.UserID); ru != "" && ru != trimmedUser {
													continue
												}
												if strings.TrimSpace(fm.ScopeType) == "user" && strings.TrimSpace(fm.ScopeID) != "" && strings.TrimSpace(fm.ScopeID) != trimmedUser {
													continue
												}
											}
											if s := strings.TrimSpace(fm.Statement); s != "" && strings.TrimSpace(fm.ID) != "" {
												stmtByID[strings.TrimSpace(fm.ID)] = s
											}
										}
										var lines []string
										for _, cf := range candFacts {
											stmt, ok := stmtByID[cf.id]
											if !ok {
												continue
											}
											lines = append(lines, fmt.Sprintf("- %s (ppr=%.2f)", truncateText(stmt, 220), cf.score))
											injectedFactIDs = append(injectedFactIDs, cf.id)
											if len(lines) >= 4 {
												break
											}
										}
										if len(lines) > 0 {
											b.WriteString("\n<l4_facts>\n")
											for _, ln := range lines {
												b.WriteString(ln)
												b.WriteByte('\n')
											}
											b.WriteString("</l4_facts>\n")
											pprRendered = true
										}
									}
								}
							}
						}
					}
					if !pprRendered {
						if nb, err := admin.NeighborhoodJSON(ctx, id, int32(hops), int32(maxN), ""); err == nil && len(nb) > 2 {
							nbText := truncateText(string(nb), policy.L4PersonaMaxChars)
							b.WriteString("\nNeighborhood (JSON):\n")
							b.WriteString(nbText)
							b.WriteByte('\n')
						}
					}
				}
			}
		}
		if graph := strings.TrimSpace(b.String()); graph != "" {
			parts = append(parts, graph)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n")), recalledIDs, injectedFactIDs
}

func formatL4JSONBlock(title string, raw []byte, maxChars int) string {
	body := strings.TrimSpace(string(raw))
	if body == "" || body == "{}" || body == "null" {
		return ""
	}
	if isVacuousL4JSON(raw) {
		return ""
	}
	body = truncateText(body, maxChars)
	return fmt.Sprintf("## %s\n```json\n%s\n```", title, body)
}

// isVacuousL4JSON reports empty identity/strategy payloads such as
// {"agent_id":"...","identity":null} that must not be injected as a persona.
func isVacuousL4JSON(raw []byte) bool {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	if v, ok := m["identity"]; ok && v == nil {
		return true
	}
	if v, ok := m["strategy"]; ok && v == nil {
		return true
	}
	return false
}

// safeTruncate 保留 maxChars<=0 原样返回的边界语义；核心截断走
// strutil.TruncateRunesEllipsis（P1-3 rune 口径统一）。
func safeTruncate(s string, maxChars int) string {
	if maxChars <= 0 {
		return s
	}
	return strutil.TruncateRunesEllipsis(s, maxChars)
}

func truncateText(s string, maxChars int) string {
	return strutil.TruncateRunesEllipsis(s, maxChars)
}

func floatVal(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

// rankL4CueCandidates filters cue-ineligible entity rows and orders the rest
// for injection: entities whose name literally appears in the user query
// (mention relevance) rank first, then confidence desc; ties keep the store's
// recency order. Returns at most maxPaths rows (maxPaths<=0 → no limit beyond
// the candidate slice). Rows failing JSON parse, with empty names, or below
// l4CueMinConfidence are dropped BEFORE truncation so they never consume an
// injection slot.
func rankL4CueCandidates(rows [][]byte, query string, maxPaths int) [][]byte {
	type cand struct {
		raw       []byte
		nameLower string
		conf      float64
		mentioned bool
		idx       int
	}
	kw := strings.ToLower(strings.TrimSpace(query))
	cands := make([]cand, 0, len(rows))
	for i, raw := range rows {
		var ent map[string]any
		if json.Unmarshal(raw, &ent) != nil {
			continue
		}
		name := strings.TrimSpace(fmt.Sprint(ent["name"]))
		if name == "" {
			continue
		}
		conf := floatVal(ent["confidence"])
		if conf < l4CueMinConfidence {
			continue
		}
		nl := strings.ToLower(name)
		cands = append(cands, cand{
			raw:       raw,
			nameLower: nl,
			conf:      conf,
			mentioned: kw != "" && strings.Contains(kw, nl),
			idx:       i,
		})
	}
	sort.SliceStable(cands, func(a, b int) bool {
		if cands[a].mentioned != cands[b].mentioned {
			return cands[a].mentioned
		}
		if cands[a].conf != cands[b].conf {
			return cands[a].conf > cands[b].conf
		}
		return cands[a].idx < cands[b].idx
	})
	if maxPaths > 0 && len(cands) > maxPaths {
		cands = cands[:maxPaths]
	}
	out := make([][]byte, 0, len(cands))
	for _, c := range cands {
		out = append(out, c.raw)
	}
	return out
}
