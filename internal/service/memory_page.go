package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	v1 "aranea-agents/api/kratos/memory/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/jsonutil"
	"aranea-agents/pkg/loggateway"
)

// ── 记忆页重设计 P2（2026-12-08）──
// 设计：docs/aranea-agents/design/2026-12-07-记忆页重设计方案.md §5（B1–B5）。

// pendingListCap 是待决定计数与列表的上限（repo 单次最多取这么多）。
const pendingListCap = 500

// GetMemoryProfile 返回画像卡与按主题归并的场景要点（B1）。
func (s *MemoryService) GetMemoryProfile(ctx context.Context, req *v1.GetMemoryProfileRequest) (*v1.GetMemoryProfileResponse, error) {
	agentID := strings.TrimSpace(req.GetAgentId())
	if err := s.assertAgentMemoryAccess(ctx, agentID); err != nil {
		return nil, err
	}
	out := &v1.GetMemoryProfileResponse{}
	if s.pageReader == nil {
		return out, nil
	}
	cards, err := s.pageReader.ListProfileCardsByAgent(ctx, agentID)
	if err != nil {
		return nil, err
	}
	for _, c := range cards {
		out.Cards = append(out.Cards, &v1.MemoryProfileCard{
			UserId:    c.UserID,
			Content:   c.Content,
			FactCount: int32(c.FactCount),
			Version:   int32(c.Version),
			UpdatedAt: c.UpdatedAt,
		})
	}
	// 场景是用户级的（各 Agent 共用），按这个 Agent 最近一张画像卡的用户取
	var scenes []biz.MemoryScene
	if len(cards) > 0 {
		if scenes, err = s.pageReader.ListScenesByUser(ctx, cards[0].UserID, 16); err != nil {
			return nil, err
		}
	}
	for _, sc := range scenes {
		view := &v1.MemorySceneView{
			SceneId:   sc.SceneID,
			Topic:     sc.Topic,
			Domain:    string(sc.Domain),
			UpdatedAt: formatMemoryTime(sc.UpdatedAt),
		}
		for _, b := range sc.SummaryBullets {
			if b.Superseded || strings.TrimSpace(b.Text) == "" {
				continue
			}
			view.Bullets = append(view.Bullets, &v1.MemorySceneBullet{
				Text:         b.Text,
				SlotKey:      b.SlotKey,
				SourceFactId: b.SourceFactID,
				Confidence:   b.Confidence,
				RecordedAt:   formatMemoryTime(b.RecordedAt),
			})
		}
		out.Scenes = append(out.Scenes, view)
	}
	return out, nil
}

// ListMemoryWriteLog 返回最近的写入决定：记住、合并、搁置、没记及原因（B3）。
func (s *MemoryService) ListMemoryWriteLog(ctx context.Context, req *v1.ListMemoryWriteLogRequest) (*v1.ListMemoryWriteLogResponse, error) {
	agentID := strings.TrimSpace(req.GetAgentId())
	if err := s.assertAgentMemoryAccess(ctx, agentID); err != nil {
		return nil, err
	}
	out := &v1.ListMemoryWriteLogResponse{}
	if s.pageReader == nil {
		return out, nil
	}
	rows, err := s.pageReader.ListFactWriteLog(ctx, agentID, int(req.GetLimit()))
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		e := biz.ParseMemoryWriteLog(r)
		out.Items = append(out.Items, &v1.MemoryWriteLogEntry{
			Ts:           e.Ts,
			Action:       e.Action,
			Reason:       e.Reason,
			TargetFactId: e.TargetFactID,
			FactKind:     e.FactKind,
			Statement:    e.Statement,
			EpisodeId:    e.EpisodeID,
		})
	}
	return out, nil
}

// DecideMemoryFactPending 在记忆页直接决定一条搁置的改写（B2，方案 §8 D1）。
// 与审批中心回调共用 MemoryFactPendingDecider：已决定过的再决定返回 applied=false，不重复写入。
func (s *MemoryService) DecideMemoryFactPending(ctx context.Context, req *v1.DecideMemoryFactPendingRequest) (*v1.DecideMemoryFactPendingResponse, error) {
	if s.factPendingStore == nil {
		return nil, apierror.Internal(apierror.DomainMemory, "memory fact pending store not wired")
	}
	id := strings.TrimSpace(req.GetId())
	if id == "" {
		return nil, apierror.BadRequest(apierror.DomainMemory, "id is required")
	}
	decision, ok := biz.NormalizeMemoryFactDecision(req.GetDecision())
	if !ok {
		return nil, apierror.BadRequest(apierror.DomainMemory, "decision must be approve, deny, approve_session or approve_always")
	}
	rec, found, err := s.factPendingStore.GetPending(ctx, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, apierror.NotFound(apierror.DomainMemory, "pending memory write not found")
	}
	// 读权限按 Agent 校验；决定会改写记忆，再按写权限校验同一个 Agent 作用域。
	if err := s.assertAgentMemoryAccess(ctx, rec.AgentID); err != nil {
		return nil, err
	}
	if _, err := authorizeMemoryScope(ctx, "agent", rec.AgentID, true); err != nil {
		return nil, err
	}
	var dec *biz.MemoryFactPendingDecider
	if s.pendingDecider != nil {
		dec = s.pendingDecider()
	}
	if dec == nil {
		return nil, apierror.Unavailable(apierror.DomainMemory, "memory fact pending decider not wired")
	}
	approver := memoryPageApprover(ctx)
	applied, replayErr := dec.Decide(ctx, id, decision, approver, strings.TrimSpace(req.GetComment()))
	out := &v1.DecideMemoryFactPendingResponse{Applied: applied}
	if replayErr != nil {
		// 决定已经记下，只是批准后重放写入失败：把原因带回界面，不整体报错
		out.ReplayError = replayErr.Error()
		s.lg.Warn("memory page decide: replay failed",
			loggateway.StepID("memory.page_decide_replay"),
			loggateway.Str("pending_id", id),
			loggateway.Err(replayErr))
	}
	if after, ok, gerr := s.factPendingStore.GetPending(ctx, id); gerr == nil && ok {
		items := s.pendingItems(ctx, []biz.MemoryFactPendingRecord{after})
		if len(items) == 1 {
			out.Item = items[0]
		}
	}
	return out, nil
}

// memoryPageApprover 是记忆页决定的审批人标识，写进审计与搁置记录。
func memoryPageApprover(ctx context.Context) string {
	if a, ok := auth.FromContext(ctx); ok && a != nil && a.UserID != 0 {
		return "memory-page:user:" + strconv.FormatInt(a.UserID, 10)
	}
	return "memory-page"
}

// pendingItems 把搁置记录转成接口条目，并补上提议来源与被改那条记忆的现状（B2）。
func (s *MemoryService) pendingItems(ctx context.Context, recs []biz.MemoryFactPendingRecord) []*v1.MemoryFactPendingItem {
	targets := map[string]*v1.MemoryFactBrief{}
	if s.admin != nil {
		var ids []string
		seen := map[string]bool{}
		for _, r := range recs {
			if k := strings.TrimSpace(r.FactKey); k != "" && !seen[k] {
				seen[k] = true
				ids = append(ids, k)
			}
		}
		if len(ids) > 0 {
			rows, err := s.admin.GetFactRowsByIDs(ctx, ids)
			if err != nil {
				s.lg.Warn("memory page: pending target facts lookup failed (best-effort)",
					loggateway.StepID("memory.page_pending_targets"), loggateway.Err(err))
			}
			for _, raw := range rows {
				m, perr := jsonutil.ParseMap(raw)
				if perr != nil || m == nil {
					continue
				}
				id := jsonutil.IfaceStr(m, "id")
				targets[id] = &v1.MemoryFactBrief{
					Id:            id,
					AgentId:       jsonutil.IfaceStr(m, "agent_id"),
					ScopeType:     jsonutil.IfaceStr(m, "scope_type"),
					Statement:     jsonutil.IfaceStr(m, "statement"),
					FactKind:      jsonutil.IfaceStr(m, "fact_kind"),
					Status:        jsonutil.IfaceStr(m, "status"),
					Confidence:    jsonutil.IfaceF64(m, "confidence"),
					RecalledCount: jsonutil.IfaceI32(m, "recalled_count"),
					InjectedCount: jsonutil.IfaceI32(m, "injected_count"),
					CreatedAt:     jsonutil.IfaceStr(m, "created_at"),
				}
			}
		}
	}
	out := make([]*v1.MemoryFactPendingItem, 0, len(recs))
	for _, r := range recs {
		srcKind, factKind, sessionID, episodeID := biz.MemoryFactPendingSource(r)
		out = append(out, &v1.MemoryFactPendingItem{
			Id:                r.ID,
			AgentId:           r.AgentID,
			FactKey:           r.FactKey,
			Verdict:           r.Verdict,
			ProposedBody:      r.ProposedBody,
			PriorBody:         r.PriorBody,
			AdjudicatorReason: r.AdjudicatorReason,
			Status:            r.Status,
			Approver:          r.Approver,
			CreatedAt:         r.CreatedAt,
			DecidedAt:         r.DecidedAt,
			SourceKind:        srcKind,
			SourceSessionId:   sessionID,
			SourceEpisodeId:   episodeID,
			ProposedKind:      factKind,
			Target:            targets[strings.TrimSpace(r.FactKey)],
		})
	}
	return out
}

// overviewTotals 汇总概览链路条与用量（B4）。各项尽力而为：某项读失败只记日志、那一项为 0。
func (s *MemoryService) overviewTotals(ctx context.Context, agentID string) *v1.MemoryOverviewTotals {
	t := &v1.MemoryOverviewTotals{}
	warn := func(step string, err error) {
		s.lg.Warn("memory page: overview totals partial", loggateway.StepID(step), loggateway.Err(err))
	}
	if s.pageReader != nil {
		if total, today, err := s.pageReader.CountEvidence(ctx, agentID, biz.MemoryTodayStart(time.Now())); err != nil {
			warn("memory.page_totals_evidence", err)
		} else {
			t.EvidenceChunks, t.EvidenceToday = total, today
		}
		if cards, err := s.pageReader.ListProfileCardsByAgent(ctx, agentID); err != nil {
			warn("memory.page_totals_profile", err)
		} else if len(cards) > 0 {
			t.ProfileVersion = int32(cards[0].Version)
			t.ProfileUpdatedAt = cards[0].UpdatedAt
		}
		if u, err := s.pageReader.SumFactUsage(ctx, agentID); err != nil {
			warn("memory.page_totals_usage", err)
		} else {
			t.RecalledTotal, t.InjectedTotal, t.CitedTotal = u.Recalled, u.Injected, u.Cited
			t.FactsUsed, t.FactsNeverUsed = u.Used, u.NeverUsed
		}
	}
	if s.factPendingStore != nil {
		if recs, err := s.factPendingStore.ListPending(ctx, agentID, biz.MemoryFactPendingStatusPending, pendingListCap); err != nil {
			warn("memory.page_totals_pending", err)
		} else {
			t.PendingCount = int32(len(recs))
		}
	}
	return t
}

// ── 记忆页重设计 P3（2026-12-08）──

// defaultDuplicateSimilarity 是「说的是同一件事」的向量相似度门槛（bge-m3，2026-12-08 开发库实测：
// 0.87 以上是同一件事换个说法 / 换语言，0.86 左右已是相关但不同的事）。
const defaultDuplicateSimilarity = 0.87

// ListMemoryEvidence 返回一条记忆的出处原话和前后文（B6）。
func (s *MemoryService) ListMemoryEvidence(ctx context.Context, req *v1.ListMemoryEvidenceRequest) (*v1.ListMemoryEvidenceResponse, error) {
	fact, err := s.loadAccessibleFact(ctx, req.GetFactId())
	if err != nil {
		return nil, err
	}
	out := &v1.ListMemoryEvidenceResponse{}
	sessionID := jsonutil.IfaceStr(fact, "source_session_id")
	messageID := jsonutil.IfaceStr(fact, "source_message_id")
	if sessionID == "" || messageID == "" {
		out.EmptyReason = "no_source_message"
		return out, nil
	}
	if s.pageReader == nil {
		out.EmptyReason = "no_evidence"
		return out, nil
	}
	radius := int(req.GetRadius())
	if radius <= 0 {
		radius = 1
	}
	chunks, err := s.pageReader.ListEvidenceAround(ctx, sessionID, messageID, radius)
	if err != nil {
		return nil, err
	}
	for _, c := range chunks {
		out.Items = append(out.Items, pbEvidenceChunk(c, c.MessageID == messageID, 0))
	}
	if len(out.Items) == 0 {
		out.EmptyReason = "no_evidence"
	}
	return out, nil
}

// ListMemoryDuplicates 返回疑似重复的生效记忆分组（B7）。
func (s *MemoryService) ListMemoryDuplicates(ctx context.Context, req *v1.ListMemoryDuplicatesRequest) (*v1.ListMemoryDuplicatesResponse, error) {
	agentID := strings.TrimSpace(req.GetAgentId())
	if err := s.assertAgentMemoryAccess(ctx, agentID); err != nil {
		return nil, err
	}
	out := &v1.ListMemoryDuplicatesResponse{}
	if s.pageReader == nil {
		return out, nil
	}
	minSim := req.GetMinSimilarity()
	if minSim <= 0 || minSim >= 1 {
		minSim = defaultDuplicateSimilarity
	}
	pairs, semantic, err := s.pageReader.ListDuplicatePairs(ctx, agentID, minSim)
	if err != nil {
		return nil, err
	}
	out.Semantic = semantic
	for _, g := range biz.GroupDuplicatePairs(pairs) {
		out.Groups = append(out.Groups, &v1.MemoryDuplicateGroup{FactIds: g.FactIDs, Similarity: g.Similarity})
	}
	return out, nil
}

// MergeMemoryFacts 把几条说同一件事的记忆合成一条：其余标为被 keep_id 替换（B7）。
// 只合并同一个 Agent 名下、仍然生效的记忆。
func (s *MemoryService) MergeMemoryFacts(ctx context.Context, req *v1.MergeMemoryFactsRequest) (*v1.MergeMemoryFactsResponse, error) {
	if s.factSuperseder == nil {
		return nil, apierror.Unavailable(apierror.DomainMemory, "memory fact superseder not wired")
	}
	keep, err := s.loadAccessibleFact(ctx, req.GetKeepId())
	if err != nil {
		return nil, err
	}
	keepID := jsonutil.IfaceStr(keep, "id")
	agentID := jsonutil.IfaceStr(keep, "agent_id")
	if jsonutil.IfaceStr(keep, "status") != "active" {
		return nil, apierror.BadRequest(apierror.DomainMemory, "the memory to keep is not active")
	}
	if _, err := authorizeMemoryScope(ctx, jsonutil.IfaceStr(keep, "scope_type"), jsonutil.IfaceStr(keep, "scope_id"), true); err != nil {
		return nil, err
	}
	out := &v1.MergeMemoryFactsResponse{}
	for _, raw := range req.GetMergeIds() {
		id := strings.TrimSpace(raw)
		if id == "" || id == keepID {
			continue
		}
		other, err := s.loadAccessibleFact(ctx, id)
		if err != nil {
			return nil, err
		}
		if jsonutil.IfaceStr(other, "agent_id") != agentID {
			return nil, apierror.BadRequest(apierror.DomainMemory, "can only merge memories of the same agent")
		}
		if jsonutil.IfaceStr(other, "status") != "active" {
			continue
		}
		if _, err := authorizeMemoryScope(ctx, jsonutil.IfaceStr(other, "scope_type"), jsonutil.IfaceStr(other, "scope_id"), true); err != nil {
			return nil, err
		}
		if err := s.factSuperseder.SupersedeFact(ctx, id, keepID); err != nil {
			return nil, err
		}
		out.Merged++
	}
	return out, nil
}

// loadAccessibleFact 读一条事实并按它的 Agent（没有 Agent 时按作用域）校验读权限。
func (s *MemoryService) loadAccessibleFact(ctx context.Context, factID string) (map[string]any, error) {
	factID = strings.TrimSpace(factID)
	if factID == "" {
		return nil, apierror.BadRequest(apierror.DomainMemory, "fact_id is required")
	}
	if s.admin == nil {
		return nil, apierror.Internal(apierror.DomainMemory, "memory admin not wired")
	}
	raw, err := s.admin.GetFactByID(ctx, factID)
	if err != nil {
		return nil, err
	}
	m, err := jsonutil.ParseMap(raw)
	if err != nil || m == nil {
		return nil, apierror.NotFound(apierror.DomainMemory, "fact not found")
	}
	if agentID := jsonutil.IfaceStr(m, "agent_id"); agentID != "" {
		if err := s.assertAgentMemoryAccess(ctx, agentID); err != nil {
			return nil, err
		}
	} else if _, err := authorizeMemoryScope(ctx, jsonutil.IfaceStr(m, "scope_type"), jsonutil.IfaceStr(m, "scope_id"), false); err != nil {
		return nil, err
	}
	return m, nil
}

func pbEvidenceChunk(c biz.EvidenceChunk, isSource bool, score float64) *v1.MemoryEvidenceChunk {
	return &v1.MemoryEvidenceChunk{
		Id:        c.ID,
		SessionId: c.SessionID,
		MessageId: c.MessageID,
		Role:      c.Role,
		Content:   c.Content,
		SaidAt:    c.SaidAt,
		TurnOrder: int32(c.TurnOrder),
		IsSource:  isSource,
		Score:     score,
	}
}

func formatMemoryTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
