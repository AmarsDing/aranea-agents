// Package memoryexplore exposes AT2QA-inspired autonomous memory drill-down
// tools for agents: bi-temporal timeline lookup, EverMemOS MemScene reading,
// HippoRAG 2 multi-hop knowledge-graph exploration, and full coding-memory
// detail inspection. All tools are strictly read-only.
package memoryexplore

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/memory"

	"trpc.group/trpc-go/trpc-agent-go/agent"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// ToolSetName is the named toolset identifier for autonomous memory exploration.
const ToolSetName = "memory_explore"

// FactBatchReader is the narrow read-only subset of biz.L3FactReader needed
// to inspect full fact details by ID.
type FactBatchReader interface {
	GetFactRowsByIDs(ctx context.Context, factIDs []string) ([][]byte, error)
}

// Dependencies bundles optional narrow memory stores used by the read-only
// exploration tools. Any nil store causes its corresponding tool to degrade
// gracefully with a structured unavailable envelope.
type Dependencies struct {
	L3Recall      biz.MemoryL3Recaller
	FactReader    FactBatchReader
	SceneStore    biz.MemorySceneStore
	L4EntityStore biz.L4EntityStore
	L4Traverser   biz.L4GraphTraverser
	EntityBridge  biz.EntityFactBridgeStore
	DefaultAgent  string
	DefaultUser   string
}

// ToolSet implements trpctool.ToolSet exposing the 4 read-only memory
// exploration tools.
type ToolSet struct {
	deps Dependencies
}

// NewToolSet constructs a memory exploration ToolSet.
func NewToolSet(deps Dependencies) *ToolSet {
	return &ToolSet{deps: deps}
}

// Name implements trpctool.ToolSet.
func (s *ToolSet) Name() string { return ToolSetName }

// Close implements trpctool.ToolSet.
func (s *ToolSet) Close() error { return nil }

// Tools implements trpctool.ToolSet.
func (s *ToolSet) Tools(_ context.Context) []trpctool.Tool {
	return []trpctool.Tool{
		&timelineTool{deps: s.deps},
		&sceneReadTool{deps: s.deps},
		&graphHopTool{deps: s.deps},
		&codingInspectTool{deps: s.deps},
		&metricCompareTool{deps: s.deps},
	}
}

func resolveAgentUser(ctx context.Context, deps Dependencies, reqAgent, reqUser string) (string, string) {
	agentID := strings.TrimSpace(reqAgent)
	userID := strings.TrimSpace(reqUser)
	if inv, ok := agent.InvocationFromContext(ctx); ok && inv != nil && inv.Session != nil {
		if agentID == "" {
			agentID = strings.TrimSpace(inv.Session.AppName)
		}
		if userID == "" {
			userID = strings.TrimSpace(inv.Session.UserID)
		}
	}
	if agentID == "" {
		agentID = strings.TrimSpace(deps.DefaultAgent)
	}
	if userID == "" {
		userID = strings.TrimSpace(deps.DefaultUser)
	}
	return agentID, userID
}

// --- 1. memory_timeline ---

type timelineTool struct{ deps Dependencies }

func (t *timelineTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "memory_timeline",
		Description: "Search bi-temporal L3 memory facts by query and optional validity time window " +
			"(valid_from / valid_to in RFC3339 or YYYY-MM-DD). Use this when answering temporal questions " +
			"or verifying how a preference/decision evolved over time.",
		InputSchema: &trpctool.Schema{
			Type:     "object",
			Required: []string{"query"},
			Properties: map[string]*trpctool.Schema{
				"query":      {Type: "string", Description: "Natural-language query or entity/topic to search."},
				"valid_from": {Type: "string", Description: "Optional inclusive lower bound (RFC3339 or YYYY-MM-DD)."},
				"valid_to":   {Type: "string", Description: "Optional inclusive upper bound (RFC3339 or YYYY-MM-DD)."},
				"limit":      {Type: "integer", Description: "Maximum facts to return (default 8, max 20)."},
			},
		},
	}
}

type timelineArgs struct {
	Query     string `json:"query"`
	ValidFrom string `json:"valid_from"`
	ValidTo   string `json:"valid_to"`
	Limit     int    `json:"limit"`
}

func (t *timelineTool) Call(ctx context.Context, jsonArgs []byte) (any, error) {
	if t.deps.L3Recall == nil {
		return map[string]any{"ok": false, "error": "memory_timeline store unavailable"}, nil
	}
	var args timelineArgs
	if err := json.Unmarshal(jsonArgs, &args); err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("invalid args: %v", err)}, nil
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return map[string]any{"ok": false, "error": "query is required"}, nil
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	fromTS, hasFrom := parseFlexibleTime(args.ValidFrom, false)
	toTS, hasTo := parseFlexibleTime(args.ValidTo, true)

	agentID, userID := resolveAgentUser(ctx, t.deps, "", "")
	scopeType, scopeID := "user", userID
	if scopeID == "" {
		scopeType, scopeID = "agent", agentID
	}
	recallLimit := limit * 2
	if recallLimit > 32 {
		recallLimit = 32
	}
	raws, err := t.deps.L3Recall.RecallFacts(ctx, biz.L3RecallQuery{
		ScopeType:         scopeType,
		ScopeID:           scopeID,
		UserID:            userID,
		Query:             query,
		Limit:             int32(recallLimit),
		IncludeSuperseded: true,
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}

	results := make([]map[string]any, 0, len(raws))
	for _, raw := range raws {
		var row struct {
			ID         string  `json:"id"`
			FactKind   string  `json:"fact_kind"`
			Statement  string  `json:"statement"`
			Status     string  `json:"status"`
			Score      float64 `json:"score"`
			Scores     *struct {
				Total float64 `json:"total"`
			} `json:"scores"`
			Confidence float64 `json:"confidence"`
			ValidFrom  string  `json:"valid_from"`
			ValidUntil string  `json:"valid_until"`
			CreatedAt  string  `json:"created_at"`
			UpdatedAt  string  `json:"updated_at"`
		}
		if json.Unmarshal(raw, &row) != nil || strings.TrimSpace(row.Statement) == "" {
			continue
		}
		startStr := strings.TrimSpace(row.ValidFrom)
		if startStr == "" {
			startStr = strings.TrimSpace(row.CreatedAt)
		}
		if startStr == "" {
			startStr = strings.TrimSpace(row.UpdatedAt)
		}
		startTS, hasStart := parseFlexibleTime(startStr, false)
		endTS, hasEnd := parseFlexibleTime(row.ValidUntil, true)
		if hasFrom || hasTo {
			// Bi-temporal interval overlap: [startTS, endTS] overlaps [fromTS, toTS].
			// Active facts (valid_until == "") remain valid through +infinity.
			if hasFrom && hasEnd && endTS.Before(fromTS) {
				continue
			}
			if hasTo && hasStart && startTS.After(toTS) {
				continue
			}
		}
		score := row.Score
		if score <= 0 && row.Scores != nil && row.Scores.Total > 0 {
			score = row.Scores.Total
		}
		results = append(results, map[string]any{
			"id":          row.ID,
			"fact_kind":   row.FactKind,
			"statement":   row.Statement,
			"status":      row.Status,
			"score":       score,
			"confidence":  row.Confidence,
			"valid_from":  row.ValidFrom,
			"valid_until": row.ValidUntil,
			"created_at":  row.CreatedAt,
			"updated_at":  row.UpdatedAt,
		})
		if len(results) >= limit {
			break
		}
	}
	return map[string]any{
		"ok":    true,
		"query": query,
		"count": len(results),
		"facts": results,
	}, nil
}

// --- 2. memory_scene_read ---

type sceneReadTool struct{ deps Dependencies }

func (t *sceneReadTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "memory_scene_read",
		Description: "Read a consolidated thematic MemoryScene by topic (from the <memory_index> pointer list), " +
			"or omit topic to list all available topics. Returns the full curated summary bullets and source fact IDs.",
		InputSchema: &trpctool.Schema{
			Type: "object",
			Properties: map[string]*trpctool.Schema{
				"topic": {Type: "string", Description: "Optional scene topic key (e.g. user_preferences, engineering_experience). Omit to list all topics."},
				"limit": {Type: "integer", Description: "Maximum topics when listing (default 12, max 30)."},
			},
		},
	}
}

type sceneReadArgs struct {
	Topic string `json:"topic"`
	Limit int    `json:"limit"`
}

func (t *sceneReadTool) Call(ctx context.Context, jsonArgs []byte) (any, error) {
	if t.deps.SceneStore == nil {
		return map[string]any{"ok": false, "error": "memory_scene store unavailable"}, nil
	}
	var args sceneReadArgs
	if len(jsonArgs) > 0 {
		if err := json.Unmarshal(jsonArgs, &args); err != nil {
			return map[string]any{"ok": false, "error": fmt.Sprintf("invalid args: %v", err)}, nil
		}
	}
	_, userID := resolveAgentUser(ctx, t.deps, "", "")
	if userID == "" {
		return map[string]any{"ok": false, "error": "unable to resolve user scope"}, nil
	}
	topic := strings.TrimSpace(args.Topic)
	if topic != "" {
		scene, found, err := t.deps.SceneStore.GetSceneByTopic(ctx, "user", userID, topic)
		if err != nil {
			return map[string]any{"ok": false, "error": err.Error()}, nil
		}
		if !found {
			return map[string]any{"ok": false, "error": "scene topic not found", "topic": topic}, nil
		}
		return map[string]any{
			"ok":              true,
			"scene_id":        scene.SceneID,
			"topic":           scene.Topic,
			"domain":          string(scene.Domain),
			"summary_bullets": scene.SummaryBullets,
			"source_fact_ids": scene.SourceFactIDs,
			"updated_at":      scene.UpdatedAt.Format(time.RFC3339),
		}, nil
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 12
	}
	if limit > 30 {
		limit = 30
	}
	scenes, err := t.deps.SceneStore.ListScenes(ctx, "user", userID, limit)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	items := make([]map[string]any, 0, len(scenes))
	for _, sc := range scenes {
		items = append(items, map[string]any{
			"scene_id":     sc.SceneID,
			"topic":        sc.Topic,
			"domain":       string(sc.Domain),
			"bullet_count": len(sc.SummaryBullets),
		})
	}
	return map[string]any{"ok": true, "count": len(items), "scenes": items}, nil
}

// --- 3. memory_graph_hop ---

type graphHopTool struct{ deps Dependencies }

func (t *graphHopTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "memory_graph_hop",
		Description: "Perform multi-hop Personalized PageRank (HippoRAG 2) expansion on the L4 knowledge graph " +
			"starting from seed entity names or IDs, returning connected entities, relations, and linked L3 fact IDs.",
		InputSchema: &trpctool.Schema{
			Type: "object",
			Properties: map[string]*trpctool.Schema{
				"seed_entity_ids": {Type: "array", Items: &trpctool.Schema{Type: "string"}, Description: "Optional seed entity UUIDs."},
				"seed_names":      {Type: "array", Items: &trpctool.Schema{Type: "string"}, Description: "Optional entity names to resolve as seeds."},
				"max_hops":        {Type: "integer", Description: "Traversal depth (1-3, default 2)."},
				"top_k":           {Type: "integer", Description: "Max ranked entities to return (default 8, max 20)."},
			},
		},
	}
}

type graphHopArgs struct {
	SeedEntityIDs []string `json:"seed_entity_ids"`
	SeedNames     []string `json:"seed_names"`
	MaxHops       int      `json:"max_hops"`
	TopK          int      `json:"top_k"`
}

func (t *graphHopTool) Call(ctx context.Context, jsonArgs []byte) (any, error) {
	if t.deps.L4Traverser == nil {
		return map[string]any{"ok": false, "error": "memory_graph_hop traverser unavailable"}, nil
	}
	var args graphHopArgs
	if err := json.Unmarshal(jsonArgs, &args); err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("invalid args: %v", err)}, nil
	}
	maxHops := args.MaxHops
	if maxHops <= 0 {
		maxHops = 2
	}
	if maxHops > 3 {
		maxHops = 3
	}
	topK := args.TopK
	if topK <= 0 {
		topK = 8
	}
	if topK > 20 {
		topK = 20
	}

	var seedIDs []string
	agentID, userID := resolveAgentUser(ctx, t.deps, "", "")
	var allowedEntityIDs map[string]struct{}
	if t.deps.L4EntityStore != nil {
		rows, _, err := t.deps.L4EntityStore.ListEntityRows(ctx, "agent", agentID, "", userID, "", "active", "", 200, 0)
		if err == nil {
			allowedEntityIDs = make(map[string]struct{}, len(rows))
			lowerTargets := make([]string, 0, len(args.SeedNames))
			for _, n := range args.SeedNames {
				if trimmed := strings.ToLower(strings.TrimSpace(n)); trimmed != "" {
					lowerTargets = append(lowerTargets, trimmed)
				}
			}
			for _, raw := range rows {
				var ent map[string]any
				if json.Unmarshal(raw, &ent) != nil {
					continue
				}
				id := strings.TrimSpace(fmt.Sprint(ent["id"]))
				if id == "" || id == "<nil>" {
					continue
				}
				allowedEntityIDs[id] = struct{}{}
				if len(args.SeedEntityIDs) == 0 && len(lowerTargets) > 0 {
					name := strings.ToLower(strings.TrimSpace(fmt.Sprint(ent["name"])))
					if name == "" || name == "<nil>" {
						continue
					}
					for _, target := range lowerTargets {
						if strings.Contains(name, target) || strings.Contains(target, name) {
							seedIDs = append(seedIDs, id)
							break
						}
					}
				}
			}
		}
	}
	if len(args.SeedEntityIDs) > 0 {
		for _, rawID := range args.SeedEntityIDs {
			id := strings.TrimSpace(rawID)
			if id == "" {
				continue
			}
			// When L4EntityStore is available, enforce caller (agentID, userID)
			// ownership on explicitly supplied seed_entity_ids to prevent cross-user traversal.
			if allowedEntityIDs != nil {
				if _, ok := allowedEntityIDs[id]; !ok {
					continue
				}
			}
			seedIDs = append(seedIDs, id)
		}
	}
	if len(seedIDs) == 0 {
		return map[string]any{"ok": false, "error": "no matching seed entities found"}, nil
	}

	// Merge subgraphs across up to 3 seeds so multi-seed PPR does not leave
	// secondary seeds disconnected.
	var trav *biz.MemoryGraphTraversal
	seenNodeIDs := map[string]struct{}{}
	seenEdges := map[string]struct{}{}
	maxSeeds := len(seedIDs)
	if maxSeeds > 3 {
		maxSeeds = 3
	}
	var lastTravErr error
	for _, sid := range seedIDs[:maxSeeds] {
		sub, terr := t.deps.L4Traverser.GraphTraverseCTE(ctx, sid, maxHops, 64)
		if terr != nil {
			lastTravErr = terr
			continue
		}
		if sub == nil {
			continue
		}
		if trav == nil {
			cp := *sub
			cp.Nodes = nil
			cp.Edges = nil
			trav = &cp
		}
		for _, nd := range sub.Nodes {
			// Defense-in-depth: when caller-scoped entity set was fetched,
			// never expose traversed nodes outside caller (agentID, userID) scope.
			if allowedEntityIDs != nil {
				if _, allowed := allowedEntityIDs[nd.ID]; !allowed {
					continue
				}
			}
			if _, ok := seenNodeIDs[nd.ID]; !ok {
				seenNodeIDs[nd.ID] = struct{}{}
				trav.Nodes = append(trav.Nodes, nd)
			}
		}
		for _, ed := range sub.Edges {
			if allowedEntityIDs != nil {
				if _, okSrc := allowedEntityIDs[ed.SourceID]; !okSrc {
					continue
				}
				if _, okDst := allowedEntityIDs[ed.TargetID]; !okDst {
					continue
				}
			}
			ek := ed.SourceID + "|" + ed.RelationType + "|" + ed.TargetID
			if _, ok := seenEdges[ek]; !ok {
				seenEdges[ek] = struct{}{}
				trav.Edges = append(trav.Edges, ed)
			}
		}
	}
	if trav == nil {
		errMsg := "empty traversal"
		if lastTravErr != nil {
			errMsg = lastTravErr.Error()
		}
		return map[string]any{"ok": false, "error": errMsg}, nil
	}

	var entityToFacts map[string][]string
	if t.deps.EntityBridge != nil {
		nodeIDs := make([]string, 0, len(trav.Nodes))
		for _, n := range trav.Nodes {
			if n.ID != "" {
				nodeIDs = append(nodeIDs, n.ID)
			}
		}
		entityToFacts, _ = t.deps.EntityBridge.ListFactIDsByEntityIDs(ctx, nodeIDs, 8)
	}

	seedWeights := make(map[string]float64, len(seedIDs))
	for _, id := range seedIDs {
		seedWeights[id] = 1.0
	}
	ppr := memory.RunHippoPPR(trav, seedWeights, entityToFacts, 0.85, 12)

	type scoredItem struct {
		id    string
		score float64
	}
	entScores := make([]scoredItem, 0, len(ppr.EntityScores))
	for id, sc := range ppr.EntityScores {
		entScores = append(entScores, scoredItem{id: id, score: sc})
	}
	sort.Slice(entScores, func(i, j int) bool {
		if entScores[i].score != entScores[j].score {
			return entScores[i].score > entScores[j].score
		}
		return entScores[i].id < entScores[j].id
	})
	if len(entScores) > topK {
		entScores = entScores[:topK]
	}

	nodeByID := make(map[string]biz.MemoryGraphNode, len(trav.Nodes))
	for _, n := range trav.Nodes {
		nodeByID[n.ID] = n
	}
	rankedEntities := make([]map[string]any, 0, len(entScores))
	for _, sc := range entScores {
		n := nodeByID[sc.id]
		rankedEntities = append(rankedEntities, map[string]any{
			"id":          sc.id,
			"name":        n.Name,
			"entity_type": n.EntityType,
			"ppr_score":   sc.score,
		})
	}

	factScores := make([]scoredItem, 0, len(ppr.FactScores))
	for id, sc := range ppr.FactScores {
		factScores = append(factScores, scoredItem{id: id, score: sc})
	}
	sort.Slice(factScores, func(i, j int) bool {
		if factScores[i].score != factScores[j].score {
			return factScores[i].score > factScores[j].score
		}
		return factScores[i].id < factScores[j].id
	})
	if len(factScores) > topK {
		factScores = factScores[:topK]
	}
	// When FactReader is wired, enforce caller ownership + user-scope PII gate
	// on linked facts before returning them so foreign or PII fact IDs never leak.
	var allowedFacts map[string]string
	if t.deps.FactReader != nil && len(factScores) > 0 {
		candIDs := make([]string, len(factScores))
		for i, fs := range factScores {
			candIDs[i] = fs.id
		}
		if frows, ferr := t.deps.FactReader.GetFactRowsByIDs(ctx, candIDs); ferr == nil {
			allowedFacts = make(map[string]string, len(frows))
			for _, raw := range frows {
				var m map[string]any
				if json.Unmarshal(raw, &m) != nil {
					continue
				}
				if !factRowAllowedForCaller(m, agentID, userID) {
					continue
				}
				id, _ := m["id"].(string)
				stmt, _ := m["statement"].(string)
				if strings.TrimSpace(id) != "" {
					allowedFacts[strings.TrimSpace(id)] = strings.TrimSpace(stmt)
				}
			}
		}
	}
	linkedFacts := make([]map[string]any, 0, len(factScores))
	for _, fs := range factScores {
		if allowedFacts != nil {
			stmt, ok := allowedFacts[fs.id]
			if !ok {
				continue
			}
			item := map[string]any{
				"fact_id":   fs.id,
				"ppr_score": fs.score,
			}
			if stmt != "" {
				item["statement"] = stmt
			}
			linkedFacts = append(linkedFacts, item)
			continue
		}
		linkedFacts = append(linkedFacts, map[string]any{
			"fact_id":   fs.id,
			"ppr_score": fs.score,
		})
	}
	return map[string]any{
		"ok":              true,
		"seed_entity_ids": seedIDs,
		"entities":        rankedEntities,
		"linked_facts":    linkedFacts,
		"edge_count":      len(trav.Edges),
	}, nil
}

// --- 4. coding_memory_inspect ---

type codingInspectTool struct{ deps Dependencies }

func (t *codingInspectTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "coding_memory_inspect",
		Description: "Inspect full details (details_markdown, root cause, diff summary, verification command, " +
			"commit SHA, trust tier) for specific coding or general L3 memory fact IDs.",
		InputSchema: &trpctool.Schema{
			Type:     "object",
			Required: []string{"fact_ids"},
			Properties: map[string]*trpctool.Schema{
				"fact_ids": {Type: "array", Items: &trpctool.Schema{Type: "string"}, Description: "List of L3 fact UUIDs to inspect (max 10)."},
			},
		},
	}
}

type codingInspectArgs struct {
	FactIDs []string `json:"fact_ids"`
}

func (t *codingInspectTool) Call(ctx context.Context, jsonArgs []byte) (any, error) {
	if t.deps.FactReader == nil {
		return map[string]any{"ok": false, "error": "coding_memory_inspect reader unavailable"}, nil
	}
	var args codingInspectArgs
	if err := json.Unmarshal(jsonArgs, &args); err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("invalid args: %v", err)}, nil
	}
	if len(args.FactIDs) == 0 {
		return map[string]any{"ok": false, "error": "fact_ids is required"}, nil
	}
	ids := args.FactIDs
	if len(ids) > 10 {
		ids = ids[:10]
	}
	rows, err := t.deps.FactReader.GetFactRowsByIDs(ctx, ids)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	callerAgent, callerUser := resolveAgentUser(ctx, t.deps, "", "")
	items := make([]map[string]any, 0, len(rows))
	for _, raw := range rows {
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if !factRowAllowedForCaller(m, callerAgent, callerUser) {
			continue
		}
		metaJSON, _ := m["metadata_json"].(string)
		env := biz.ParseFactMetadataEnvelope(metaJSON)
		entry := map[string]any{
			"id":               m["id"],
			"fact_kind":        m["fact_kind"],
			"statement":        m["statement"],
			"details_markdown": m["details_markdown"],
			"confidence":       m["confidence"],
			"trust_tier":       string(env.TrustTier),
			"lifecycle":        env.Lifecycle,
			"updated_at":       m["updated_at"],
		}
		if env.Code != nil {
			entry["code"] = env.Code
		}
		items = append(items, entry)
	}
	return map[string]any{"ok": true, "count": len(items), "items": items}, nil
}

func parseFlexibleTime(raw string, endOfDay bool) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if ts, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return ts, true
	}
	if ts, err := time.Parse(time.RFC3339, s); err == nil {
		return ts, true
	}
	if ts, err := time.Parse("2006-01-02", s); err == nil {
		if endOfDay {
			return ts.Add(24*time.Hour - time.Nanosecond), true
		}
		return ts, true
	}
	return time.Time{}, false
}

func factRowAllowedForCaller(m map[string]any, callerAgent, callerUser string) bool {
	rowUser, _ := m["user_id"].(string)
	rowUser = strings.TrimSpace(rowUser)
	scopeType, _ := m["scope_type"].(string)
	scopeType = strings.TrimSpace(scopeType)
	scopeID, _ := m["scope_id"].(string)
	scopeID = strings.TrimSpace(scopeID)
	if callerUser != "" {
		if rowUser != "" && rowUser != callerUser {
			return false
		}
		if scopeType == "user" && scopeID != "" && scopeID != callerUser {
			return false
		}
	} else if scopeType == "user" && scopeID != "" {
		// Fail closed on user-scoped facts when caller user identity is unknown.
		return false
	}
	if callerAgent != "" {
		if scopeType == "agent" && scopeID != "" && scopeID != callerAgent {
			return false
		}
	} else if scopeType == "agent" && scopeID != "" {
		return false
	}
	// Enforce user-scope PII gate (matches factPIIGateClause & l4_prompt.go).
	if scopeType == "user" && isFactRowPIIFlagged(m) {
		return false
	}
	return true
}

func isFactRowPIIFlagged(m map[string]any) bool {
	if v, ok := m["pii_flag"].(bool); ok {
		return v
	}
	if v, ok := m["pii_flag"].(float64); ok {
		return v != 0
	}
	return false
}

// --- 5. memory_metric_compare (ADAMM analytic multimodal comparison) ---

type metricCompareTool struct{ deps Dependencies }

func (t *metricCompareTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "memory_metric_compare",
		Description: "Compare structured numeric metrics (e.g. latency, CPU, cost, count) across recalled " +
			"multimodal or text memory observations chronologically, computing absolute and percentage deltas.",
		InputSchema: &trpctool.Schema{
			Type:     "object",
			Required: []string{"query"},
			Properties: map[string]*trpctool.Schema{
				"query":  {Type: "string", Description: "Topic or dashboard/artifact query to recall observations for."},
				"metric": {Type: "string", Description: "Optional metric substring filter (e.g. 'cpu', 'latency')."},
				"limit":  {Type: "integer", Description: "Maximum memory facts to scan (default 12, max 24)."},
			},
		},
	}
}

type metricCompareArgs struct {
	Query  string `json:"query"`
	Metric string `json:"metric"`
	Limit  int    `json:"limit"`
}

func (t *metricCompareTool) Call(ctx context.Context, jsonArgs []byte) (any, error) {
	if t.deps.L3Recall == nil {
		return map[string]any{"ok": false, "error": "memory_metric_compare store unavailable"}, nil
	}
	var args metricCompareArgs
	if err := json.Unmarshal(jsonArgs, &args); err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("invalid args: %v", err)}, nil
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return map[string]any{"ok": false, "error": "query is required"}, nil
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 12
	}
	if limit > 24 {
		limit = 24
	}
	agentID, userID := resolveAgentUser(ctx, t.deps, "", "")
	scopeType, scopeID := "user", userID
	if scopeID == "" {
		scopeType, scopeID = "agent", agentID
	}
	raws, err := t.deps.L3Recall.RecallFacts(ctx, biz.L3RecallQuery{
		ScopeType:         scopeType,
		ScopeID:           scopeID,
		UserID:            userID,
		Query:             query,
		Limit:             int32(limit),
		IncludeSuperseded: true,
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	var obs []biz.AnalyticObservation
	for _, raw := range raws {
		var row struct {
			Statement       string `json:"statement"`
			DetailsMarkdown string `json:"details_markdown"`
			MetadataJSON    string `json:"metadata_json"`
			ValidFrom       string `json:"valid_from"`
			CreatedAt       string `json:"created_at"`
			UpdatedAt       string `json:"updated_at"`
		}
		if json.Unmarshal(raw, &row) != nil {
			continue
		}
		tsStr := strings.TrimSpace(row.ValidFrom)
		if tsStr == "" {
			tsStr = strings.TrimSpace(row.CreatedAt)
		}
		if tsStr == "" {
			tsStr = strings.TrimSpace(row.UpdatedAt)
		}
		ts, _ := parseFlexibleTime(tsStr, false)
		env := biz.ParseFactMetadataEnvelope(row.MetadataJSON)
		if len(env.Observations) > 0 {
			for _, a := range env.Observations {
				if a.ObservedAt.IsZero() && !ts.IsZero() {
					a.ObservedAt = ts
				}
				obs = append(obs, a)
			}
			continue
		}
		text := strings.TrimSpace(row.DetailsMarkdown)
		if text == "" {
			text = row.Statement
		}
		artID := ""
		if len(env.Media) > 0 {
			artID = env.Media[0].ArtifactID
		}
		obs = append(obs, biz.ExtractAnalyticObservations(text, artID, ts)...)
	}
	deltas := biz.CompareAnalyticObservations(obs, args.Metric)
	return map[string]any{
		"ok":                true,
		"query":             query,
		"observation_count": len(obs),
		"delta_count":       len(deltas),
		"deltas":            deltas,
	}, nil
}
