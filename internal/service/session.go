package service

import (
	"context"
	"strings"

	v1 "aranea-agents/api/kratos/session/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/conf"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/ctxuser"
	"aranea-agents/pkg/loggateway"
	"aranea-agents/pkg/strutil"

	emptypb "google.golang.org/protobuf/types/known/emptypb"
)

// SessionService implements kratos session.v1.
type SessionService struct {
	v1.UnimplementedSessionServiceServer

	uc             *biz.SessionUsecase
	forkUc         *biz.SessionForkUsecase
	mon            *biz.MonitorUsecase
	runs           *biz.SessionRunUsecase
	compress       biz.ManualCompressor
	compressStatus biz.CompressStatusReader
	metricsCache   biz.SessionMetricsReader
	// sessionV2 is the v2 reader service; ListActivities delegates to it
	// (steps_v2 via StepToActivity adapter).
	sessionV2 *SessionV2Service
	lg        loggateway.Logger
}

func NewSessionService(
	uc *biz.SessionUsecase,
	forkUc *biz.SessionForkUsecase,
	mon *biz.MonitorUsecase,
	runs *biz.SessionRunUsecase,
	compress biz.ManualCompressor,
	compressStatus biz.CompressStatusReader,
	metricsCache biz.SessionMetricsReader,
	sessionV2 *SessionV2Service,
	lg loggateway.Logger,
) *SessionService {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &SessionService{
		uc:             uc,
		forkUc:         forkUc,
		mon:            mon,
		runs:           runs,
		compress:       compress,
		compressStatus: compressStatus,
		metricsCache:   metricsCache,
		sessionV2:      sessionV2,
		lg:             lg,
	}
}

func toProtoSession(s biz.Session, metrics *biz.SessionMetrics) *v1.Session {
	p := &v1.Session{
		Id:                         s.ID,
		WorkspaceId:                s.WorkspaceID,
		UserId:                     s.UserID,
		OwnerType:                  s.OwnerType,
		AgentId:                    s.AgentID,
		TeamId:                     s.TeamID,
		Title:                      s.Title,
		Summary:                    s.Summary,
		TagsJson:                   s.TagsJSON,
		DialogMode:                 s.DialogMode,
		DefaultProvider:            s.DefaultProvider,
		DefaultModel:               s.DefaultModel,
		DefaultContextWindowTokens: int32(s.DefaultContextWindowTokens),
		LastProvider:               s.LastProvider,
		LastModel:                  s.LastModel,
		LastContextWindowTokens:    int32(s.LastContextWindowTokens),
		Status:                     s.Status,
		StatusReason:               s.StatusReason,
		StatusChangedAt:            s.StatusChangedAt,
		Visibility:                 s.Visibility,
		MessageCount:               int32(s.MessageCount),
		RunCount:                   int32(s.RunCount),
		ModelCallCount:             int32(s.ModelCallCount),
		ToolCallCount:              int32(s.ToolCallCount),
		SkillCallCount:             int32(s.SkillCallCount),
		McpCallCount:               int32(s.MCPCallCount),
		InputTokens:                int32(s.InputTokens),
		OutputTokens:               int32(s.OutputTokens),
		TotalTokens:                int32(s.TotalTokens),
		TotalCostMicroUsd:          s.TotalCostMicroUSD,
		AvgLatencyMs:               s.AvgLatencyMs,
		ErrorCount:                 int32(s.ErrorCount),
		ContextUsedTokens:          int32(s.ContextUsedTokens),
		ContextUsedRatio:           s.ContextUsedRatio,
		MaxContextUsedRatio:        s.MaxContextUsedRatio,
		ContextStatus:              s.ContextStatus,
		FirstMessageAt:             s.FirstMessageAt,
		LastMessageAt:              s.LastMessageAt,
		LastRunAt:                  s.LastRunAt,
		CreatedAt:                  s.CreatedAt,
		UpdatedAt:                  s.UpdatedAt,
		ArchivedAt:                 s.ArchivedAt,
		DeletedAt:                  s.DeletedAt,
		PinnedAt:                   s.PinnedAt,
		RunnerSnapshotJson:         s.RunnerSnapshotJSON,
		MetadataJson:               s.MetadataJSON,
		StateJson:                  s.StateJSON,
		ParentSessionId:            s.ParentSessionID,
		RootSessionId:              s.RootSessionID,
		ForkFromTurnId:             s.ForkFromTurnID,
		AgentDepth:                 int32(s.AgentDepth),
		SessionType:                s.SessionType,
		MemberAgentKey:             s.MemberAgentKey,
		MemberRole:                 s.MemberRole,
		ExecutionStage:             s.ExecutionStage,
		CompletedSteps:             int32(s.CompletedSteps),
		TotalSteps:                 int32(s.TotalSteps),
		ProgressPct:                s.ProgressPct,
	}
	// 如果有 metrics 数据，用新表数据覆盖
	if metrics != nil {
		p.MessageCount = int32(metrics.MessageCount)
		p.RunCount = int32(metrics.RunCount)
		p.ModelCallCount = int32(metrics.ModelCallCount)
		p.ToolCallCount = int32(metrics.ToolCallCount)
		p.SkillCallCount = int32(metrics.SkillCallCount)
		p.McpCallCount = int32(metrics.MCPCallCount)
		p.InputTokens = int32(metrics.InputTokens)
		p.OutputTokens = int32(metrics.OutputTokens)
		p.TotalTokens = int32(metrics.TotalTokens)
		p.TotalCostMicroUsd = metrics.TotalCostMicroUSD
		p.AvgLatencyMs = metrics.AvgLatencyMs
		p.ErrorCount = int32(metrics.ErrorCount)
		p.ContextUsedTokens = int32(metrics.ContextUsedTokens)
		p.ContextUsedRatio = metrics.ContextUsedRatio
		p.MaxContextUsedRatio = metrics.MaxContextUsedRatio
		p.ContextStatus = metrics.ContextStatus
		if metrics.LastMessageAt != "" {
			p.LastMessageAt = metrics.LastMessageAt
		}
	}
	return p
}

// toProtoSessionLite is the list/tree projection (B5): runner snapshot and
// state JSON can each run to tens of KB per row and no list consumer reads
// them, so collection endpoints never ship them.
func toProtoSessionLite(s biz.Session, metrics *biz.SessionMetrics) *v1.Session {
	p := toProtoSession(s, metrics)
	p.RunnerSnapshotJson = ""
	p.StateJson = ""
	return p
}

// listSessionMetrics batch-loads metrics for a page of sessions (one query
// instead of one per row). Returns nil when the metrics table is disabled.
func (s *SessionService) listSessionMetrics(ctx context.Context, items []biz.Session) map[string]*biz.SessionMetrics {
	if !conf.DAOSessionMetricsTable() || s.metricsCache == nil || len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
	}
	m, err := s.metricsCache.ListSessionMetricsByIDs(ctx, ids)
	if err != nil {
		s.lg.Warn("session metrics batch lookup failed",
			loggateway.StepID("session.metrics"), loggateway.Int("count", len(ids)), loggateway.Err(err))
		return nil
	}
	return m
}

func toProtoTimeline(t biz.SessionTimeline) *v1.SessionTimeline {
	items := make([]*v1.SessionTimelineItem, 0, len(t.Items))
	for i := range t.Items {
		items = append(items, toProtoTimelineItem(t.Items[i]))
	}
	return &v1.SessionTimeline{
		SessionId: t.SessionID,
		Items:     items,
		Summary: &v1.SessionTimelineSummary{
			Total:        int32(t.Summary.Total),
			MessageCount: int32(t.Summary.MessageCount),
			ToolCount:    int32(t.Summary.ToolCount),
			SkillCount:   int32(t.Summary.SkillCount),
			McpCount:     int32(t.Summary.MCPCount),
		},
	}
}

func toProtoTimelineItem(it biz.SessionTimelineItem) *v1.SessionTimelineItem {
	tags := it.Tags
	if tags == nil {
		tags = []string{}
	}
	return &v1.SessionTimelineItem{
		Id:              it.ID,
		Kind:            it.Kind,
		Side:            it.Side,
		Title:           it.Title,
		TitleKey:        it.TitleKey,
		Subtitle:        it.Subtitle,
		ActorId:         it.ActorID,
		ActorName:       it.ActorName,
		Status:          it.Status,
		OccurredAt:      it.OccurredAt,
		DurationMs:      int32(it.DurationMS),
		ContentMarkdown: it.ContentMarkdown,
		Preview:         it.Preview,
		DetailJson:      it.DetailJSON,
		Tags:            tags,
	}
}

func mapSessionErr(err error) error {
	if err == nil {
		return nil
	}
	if apierror.IsCode(err, apierror.CodeNotFound) {
		return apierror.NotFound("SESSION", "session not found")
	}
	return err
}

func searchQueryFromProto(req *v1.SearchSessionsRequest) biz.SessionSearchQuery {
	if req == nil {
		return biz.SessionSearchQuery{}
	}
	return biz.SessionSearchQuery{
		OwnerType:     req.GetOwnerType(),
		AgentID:       req.GetAgentId(),
		TeamID:        req.GetTeamId(),
		Status:        req.GetStatus(),
		ContextStatus: req.GetContextStatus(),
		Keyword:       req.GetKeyword(),
		UserID:        req.GetUserId(),
		RootOnly:      req.GetRootOnly(),
		Limit:         int(req.GetLimit()),
		Offset:        int(req.GetOffset()),
		Page:          int(req.GetPage()),
		PageSize:      int(req.GetPageSize()),
		SortBy:        req.GetSortBy(),
		SortOrder:     req.GetSortOrder(),
	}
}

// getSessionMetrics returns metrics from the session_metrics table if the feature is enabled.
func (s *SessionService) getSessionMetrics(ctx context.Context, sessionID string) *biz.SessionMetrics {
	if !conf.DAOSessionMetricsTable() || s.metricsCache == nil {
		return nil
	}
	metrics, err := s.metricsCache.GetSessionMetrics(ctx, sessionID)
	if err != nil {
		s.lg.Warn("session metrics lookup failed",
			loggateway.StepID("session.metrics"), loggateway.Str("session_id", sessionID), loggateway.Err(err))
		return nil
	}
	return metrics
}

// assertSessionAccess 验证 caller workspace 是否可访问目标 session（P2-C IDOR 防护）。
// Session 是 tenant-owned 私有数据，使用 workspace.AssertWorkspace（空 resourceWS =
// DefaultWorkspaceID，私有）。
//
// 校验逻辑：
//  1. sessionID 为空 → 跳过（让 biz 层做参数校验）
//  2. 系统 caller（workspace.IsSystem）→ 绕过（cron/admin 后台任务）
//  3. 查 session → session.WorkspaceID；session 不存在或查询失败 → NotFound（不泄露存在性）
//  4. workspace.AssertWorkspace 校验；不匹配 → NotFound（不泄露存在性）
func (s *SessionService) assertSessionAccess(ctx context.Context, sessionID string) error {
	return s.assertSessionAccessOpts(ctx, sessionID, false)
}

func (s *SessionService) assertSessionAccessIncludingDeleted(ctx context.Context, sessionID string) error {
	return s.assertSessionAccessOpts(ctx, sessionID, true)
}

func (s *SessionService) assertSessionAccessOpts(ctx context.Context, sessionID string, includeDeleted bool) error {
	if sessionID == "" {
		return nil
	}
	if workspace.IsSystem(ctx) {
		return nil
	}
	// Unit tests that only wire sessionV2 may leave uc nil; refuse rather than NPE,
	// and treat as not found so callers don't leak via panic.
	if s.uc == nil {
		return apierror.NotFound(apierror.DomainSession, "session not found")
	}
	var sess biz.Session
	var err error
	if includeDeleted {
		sess, err = s.uc.GetIncludingDeleted(ctx, sessionID)
	} else {
		sess, err = s.uc.Get(ctx, sessionID)
	}
	if err != nil {
		if apierror.IsCode(err, apierror.CodeNotFound) {
			return apierror.NotFound(apierror.DomainSession, "session not found")
		}
		return err
	}
	if err := checkSessionOwnership(ctx, sess); err != nil {
		s.lg.Warn("session access denied",
			loggateway.StepID("session.idor"),
			loggateway.Str("session_id", sessionID),
			loggateway.Str("caller_ws", workspace.IDFromContext(ctx)))
		return err
	}
	return nil
}

// SearchSessions implements GET /v1/sessions.
func (s *SessionService) SearchSessions(ctx context.Context, req *v1.SearchSessionsRequest) (*v1.SearchSessionsResponse, error) {
	q := searchQueryFromProto(req)
	q.Lightweight = true
	// P2-C + A2: 系统 caller 看全部；非系统 caller 只看自己 workspace 的 session；
	// 非管理员用户强制按本人过滤，防止同工作区越权列出他人会话。
	if !workspace.IsSystem(ctx) {
		q.WorkspaceID = workspace.IDFromContext(ctx)
		if !isSessionAdmin(ctx) {
			if authUserID := sessionCallerUserID(ctx); authUserID != ctxuser.DefaultUserID {
				q.UserID = authUserID
			}
		}
	}
	res, err := s.uc.Search(ctx, q)
	if err != nil {
		return nil, err
	}
	out := &v1.SearchSessionsResponse{
		Total:  int32(res.Total),
		Limit:  int32(res.Limit),
		Offset: int32(res.Offset),
		Items:  make([]*v1.Session, 0, len(res.Items)),
	}
	metrics := s.listSessionMetrics(ctx, res.Items)
	for i := range res.Items {
		out.Items = append(out.Items, toProtoSessionLite(res.Items[i], metrics[res.Items[i].ID]))
	}
	return out, nil
}

// CreateSession implements POST /v1/sessions.
func (s *SessionService) CreateSession(ctx context.Context, req *v1.CreateSessionRequest) (*v1.Session, error) {
	in := biz.Session{
		WorkspaceID:     req.GetWorkspaceId(),
		UserID:          req.GetUserId(),
		OwnerType:       req.GetOwnerType(),
		AgentID:         req.GetAgentId(),
		TeamID:          req.GetTeamId(),
		Title:           req.GetTitle(),
		DialogMode:      req.GetDialogMode(),
		DefaultProvider: req.GetDefaultProvider(),
		DefaultModel:    req.GetDefaultModel(),
		TagsJSON:        req.GetTagsJson(),
		MetadataJSON:    req.GetMetadataJson(),
	}
	// P2-C: 租户 caller 创建的 session 绑定到 caller workspace（覆盖客户端传入值）；
	// 系统 caller 保留 req.WorkspaceId（允许 cron/admin 显式指定目标 workspace）。
	if !workspace.IsSystem(ctx) {
		in.WorkspaceID = workspace.IDFromContext(ctx)
		// A2: 非管理员创建的会话属主恒为调用者（不信任客户端 user_id），否则
		// 列表按本人过滤后会看不到自己刚建的会话，也会被同工作区他人读到。
		if uid := sessionCallerUserID(ctx); uid != ctxuser.DefaultUserID {
			if !isSessionAdmin(ctx) || strings.TrimSpace(in.UserID) == "" {
				in.UserID = uid
			}
		}
	}
	created, err := s.uc.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbCreate, "session"),
		Resource:   "session",
		ResourceID: created.ID,
		Summary:    "title=" + created.Title,
	})
	return toProtoSession(created, s.getSessionMetrics(ctx, created.ID)), nil
}

// DeleteSessionsByAgent implements DELETE /v1/sessions.
// FR-13（89 批次3）：running/awaiting_confirmation 会话被跳过不删；skipped 列表
// 不进 proto 响应（emptypb.Empty 无对应字段），以 Warn 日志留证供审计。
func (s *SessionService) DeleteSessionsByAgent(ctx context.Context, req *v1.DeleteSessionsByAgentRequest) (*emptypb.Empty, error) {
	deleted, skipped, err := s.uc.DeleteByAgent(ctx, req.GetAgentId())
	if err != nil {
		return nil, err
	}
	if len(skipped) > 0 {
		s.lg.Warn("delete sessions by agent: active sessions skipped",
			loggateway.StepID("service.session.delete_by_agent"),
			loggateway.Str("agent_id", req.GetAgentId()),
			loggateway.Int("deleted", deleted),
			loggateway.Int("skipped", len(skipped)),
			loggateway.Str("skipped_ids", strings.Join(skipped, ",")),
		)
	}
	return &emptypb.Empty{}, nil
}

// GetSession implements GET /v1/sessions/{id}.
func (s *SessionService) GetSession(ctx context.Context, req *v1.GetSessionRequest) (*v1.Session, error) {
	if err := s.assertSessionAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	out, err := s.uc.Get(ctx, req.GetId())
	if err != nil {
		return nil, mapSessionErr(err)
	}
	// B5：runner 快照是运行时内部状态（单条可达数十 KB），没有任何 HTTP 消费方，不外发。
	p := toProtoSession(out, s.getSessionMetrics(ctx, out.ID))
	p.RunnerSnapshotJson = ""
	return p, nil
}

// ForkSession implements POST /v1/sessions/{id}/fork（79-runtime-governance R6）。
func (s *SessionService) ForkSession(ctx context.Context, req *v1.ForkSessionRequest) (*v1.Session, error) {
	if s.forkUc == nil {
		return nil, apierror.Internal("SESSION", "session fork not available")
	}
	if err := s.assertSessionAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	out, err := s.forkUc.Fork(ctx, req.GetId(), req.GetTurnId(), req.GetTitle())
	if err != nil {
		// 不套 mapSessionErr——fork 的 NotFound 可能是「turn not found」，
		// 需保留 biz 原始消息以便前端区分。
		return nil, err
	}
	// 与 CreateSession 同标准：fork 派生新会话（含历史前缀复制）属治理面
	// 可见的创建行为，审计记录来源会话与分叉点。
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbCreate, "session"),
		Resource:   "session",
		ResourceID: out.ID,
		Summary:    "fork from session=" + req.GetId() + " turn=" + req.GetTurnId() + " title=" + out.Title,
	})
	return toProtoSession(out, nil), nil
}

// UpdateSession implements PATCH /v1/sessions/{id}.
func (s *SessionService) UpdateSession(ctx context.Context, req *v1.UpdateSessionRequest) (*v1.Session, error) {
	if err := s.assertSessionAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	var fields biz.SessionUpdateFields
	var names []string
	if v := req.GetTitle(); v != "" {
		fields.Title = &v
		names = append(names, "title")
	}
	if v := req.GetTagsJson(); v != "" {
		fields.TagsJSON = &v
		names = append(names, "tags")
	}
	if v := req.GetVisibility(); v != "" {
		fields.Visibility = &v
		names = append(names, "visibility")
	}
	if v := req.GetMetadataJson(); v != "" {
		fields.MetadataJSON = &v
		names = append(names, "metadata")
	}
	if v := req.GetDialogMode(); v != "" {
		fields.DialogMode = &v
		names = append(names, "dialog_mode")
	}
	if v := req.GetDefaultProvider(); v != "" {
		fields.DefaultProvider = &v
		names = append(names, "default_provider")
	}
	if v := req.GetDefaultModel(); v != "" {
		fields.DefaultModel = &v
		names = append(names, "default_model")
	}
	// P2-C: workspace_id immutable — Update 不修改 WorkspaceID（不在 fields 中设置）。
	out, err := s.uc.Update(ctx, req.GetId(), fields)
	if err != nil {
		return nil, mapSessionErr(err)
	}
	// B6：按键合并 / 数组追加在库内原子完成，不再整份覆盖。
	if mergeJSON, appendJSON := req.GetMetadataMergeJson(), req.GetMetadataAppendJson(); mergeJSON != "" || appendJSON != "" {
		if err := s.uc.PatchMetadata(ctx, req.GetId(), mergeJSON, appendJSON); err != nil {
			return nil, mapSessionErr(err)
		}
		if mergeJSON != "" {
			names = append(names, "metadata_merge")
		}
		if appendJSON != "" {
			names = append(names, "metadata_append")
		}
		if out, err = s.uc.Get(ctx, req.GetId()); err != nil {
			return nil, mapSessionErr(err)
		}
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbUpdate, "session"),
		Resource:   "session",
		ResourceID: req.GetId(),
		Summary:    "fields=" + strings.Join(names, ","),
	})
	return toProtoSession(out, s.getSessionMetrics(ctx, out.ID)), nil
}

// DeleteSession implements DELETE /v1/sessions/{id}.
func (s *SessionService) DeleteSession(ctx context.Context, req *v1.DeleteSessionRequest) (*emptypb.Empty, error) {
	if err := s.assertSessionAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	// 先取 title 供审计 detail 使用（best-effort，取不到不阻断删除）。
	summary := ""
	if out, err := s.uc.Get(ctx, req.GetId()); err == nil {
		summary = "title=" + out.Title
	}
	if err := s.uc.Delete(ctx, req.GetId()); err != nil {
		return nil, mapSessionErr(err)
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbDelete, "session"),
		Resource:   "session",
		ResourceID: req.GetId(),
		Summary:    summary,
	})
	return &emptypb.Empty{}, nil
}

// ArchiveSession implements POST /v1/sessions/{id}/archive.
func (s *SessionService) ArchiveSession(ctx context.Context, req *v1.ArchiveSessionRequest) (*emptypb.Empty, error) {
	if err := s.assertSessionAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	if err := s.uc.Archive(ctx, req.GetId()); err != nil {
		return nil, mapSessionErr(err)
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbArchive, "session"),
		Resource:   "session",
		ResourceID: req.GetId(),
	})
	return &emptypb.Empty{}, nil
}

// RestoreSession implements POST /v1/sessions/{id}/restore.
func (s *SessionService) RestoreSession(ctx context.Context, req *v1.RestoreSessionRequest) (*v1.Session, error) {
	if err := s.assertSessionAccessIncludingDeleted(ctx, req.GetId()); err != nil {
		return nil, err
	}
	out, err := s.uc.Restore(ctx, req.GetId())
	if err != nil {
		return nil, mapSessionErr(err)
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbUpdate, "session"),
		Resource:   "session",
		ResourceID: req.GetId(),
		Summary:    "action=restore",
	})
	return toProtoSession(out, s.getSessionMetrics(ctx, out.ID)), nil
}

// PinSession implements POST /v1/sessions/{id}/pin.
func (s *SessionService) PinSession(ctx context.Context, req *v1.PinSessionRequest) (*v1.Session, error) {
	if err := s.assertSessionAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	out, err := s.uc.Pin(ctx, req.GetId())
	if err != nil {
		return nil, mapSessionErr(err)
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbPin, "session"),
		Resource:   "session",
		ResourceID: req.GetId(),
		Summary:    "title=" + out.Title,
	})
	return toProtoSession(out, s.getSessionMetrics(ctx, out.ID)), nil
}

// UnpinSession implements POST /v1/sessions/{id}/unpin.
func (s *SessionService) UnpinSession(ctx context.Context, req *v1.UnpinSessionRequest) (*v1.Session, error) {
	if err := s.assertSessionAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	out, err := s.uc.Unpin(ctx, req.GetId())
	if err != nil {
		return nil, mapSessionErr(err)
	}
	recordAudit(ctx, s.mon, biz.AdminAuditEntry{
		Action:     biz.AuditAction(biz.AuditVerbUnpin, "session"),
		Resource:   "session",
		ResourceID: req.GetId(),
		Summary:    "title=" + out.Title,
	})
	return toProtoSession(out, s.getSessionMetrics(ctx, out.ID)), nil
}

func toProtoChatMessageRow(m biz.ChatMessage) *v1.ChatMessageRow {
	return &v1.ChatMessageRow{
		Id:               m.ID,
		SessionId:        m.SessionID,
		ParentMessageId:  m.ParentMessageID,
		TurnId:           m.TurnID,
		TurnNumber:       int32(m.TurnNumber),
		SeqInTurn:        int32(m.SeqInTurn),
		Role:             m.Role,
		ContentMarkdown:  m.ContentMarkdown,
		ModelName:        m.ModelName,
		TokenIn:          int32(m.TokenIn),
		TokenOut:         int32(m.TokenOut),
		LatencyMs:        int32(m.LatencyMS),
		Status:           m.Status,
		AttachmentsCount: int32(m.AttachmentsCount),
		OptionsJson:      m.OptionsJSON,
		ErrorMessage:     m.ErrorMessage,
		CreatedAt:        m.CreatedAt,
	}
}

// ListSessionMessages implements GET /v1/sessions/{id}/messages.
func (s *SessionService) ListSessionMessages(ctx context.Context, req *v1.ListSessionMessagesRequest) (*v1.ListSessionMessagesResponse, error) {
	sessionID := strings.TrimSpace(req.GetId())
	if sessionID == "" {
		return nil, apierror.BadRequest("SESSION", "session id is required")
	}
	if err := s.assertSessionAccess(ctx, sessionID); err != nil {
		return nil, err
	}
	currentRev, err := s.uc.GetSessionRevision(ctx, sessionID)
	if err != nil {
		return nil, mapSessionErr(err)
	}
	if req.AfterRevision != nil && *req.AfterRevision > 0 {
		items, err := s.uc.ListMessagesAfterRevision(ctx, sessionID, *req.AfterRevision)
		if err != nil {
			return nil, mapSessionErr(err)
		}
		out := make([]*v1.ChatMessageRow, 0, len(items))
		for i := range items {
			out = append(out, toProtoChatMessageRow(items[i]))
		}
		return &v1.ListSessionMessagesResponse{Items: out, Total: int32(len(out)), CurrentRevision: currentRev}, nil
	}
	res, err := s.uc.ListMessagesPaged(ctx, sessionID, int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapSessionErr(err)
	}
	out := make([]*v1.ChatMessageRow, 0, len(res.Items))
	for i := range res.Items {
		out = append(out, toProtoChatMessageRow(res.Items[i]))
	}
	return &v1.ListSessionMessagesResponse{Items: out, Total: int32(res.Total), CurrentRevision: currentRev}, nil
}

// SearchSessionMessages implements GET /v1/sessions/messages/search.
func (s *SessionService) SearchSessionMessages(ctx context.Context, req *v1.SearchSessionMessagesRequest) (*v1.SearchSessionMessagesResponse, error) {
	sessionID := strings.TrimSpace(req.GetSessionId())
	if err := s.assertSessionAccess(ctx, sessionID); err != nil {
		return nil, err
	}
	result, err := s.uc.SearchMessages(ctx, biz.MessageSearchQuery{
		SessionID: sessionID,
		Keyword:   strings.TrimSpace(req.GetKeyword()),
		Limit:     int(req.GetLimit()),
		Offset:    int(req.GetOffset()),
	})
	if err != nil {
		return nil, mapSessionErr(err)
	}
	out := make([]*v1.MessageSearchHit, 0, len(result.Items))
	for i := range result.Items {
		h := result.Items[i]
		out = append(out, &v1.MessageSearchHit{
			Id:              h.ID,
			SessionId:       h.SessionID,
			Role:            h.Role,
			ContentMarkdown: h.ContentMarkdown,
			Highlight:       h.Highlight,
			CreatedAt:       h.CreatedAt,
		})
	}
	return &v1.SearchSessionMessagesResponse{Items: out, Total: int32(result.Total)}, nil
}

// GetSessionTimeline implements GET /v1/sessions/{id}/timeline.
func (s *SessionService) GetSessionTimeline(ctx context.Context, req *v1.GetSessionTimelineRequest) (*v1.SessionTimeline, error) {
	if err := s.assertSessionAccess(ctx, req.GetId()); err != nil {
		return nil, err
	}
	q := biz.TimelineQuery{
		Limit:      int(req.GetLimit()),
		Offset:     int(req.GetOffset()),
		KindFilter: req.GetKindFilter(),
		SortOrder:  req.GetSortOrder(),
	}
	out, err := s.uc.Timeline(ctx, req.GetId(), q)
	if err != nil {
		s.lg.Error("GetSessionTimeline failed",
			loggateway.Str("session_id", req.GetId()),
			loggateway.Str("kind_filter", req.GetKindFilter()),
			loggateway.Err(err),
		)
		return nil, mapSessionErr(err)
	}
	return toProtoTimeline(out), nil
}

func toProtoSessionTurn(t biz.SessionTurn) *v1.SessionTurn {
	return &v1.SessionTurn{
		Id:                  t.ID,
		SessionId:           t.SessionID,
		RunId:               t.RunID,
		TurnNumber:          int32(t.TurnNumber),
		UserMessageId:       t.UserMessageID,
		AssistantMessageId:  t.AssistantMessageID,
		OwnerType:           t.OwnerType,
		AgentId:             t.AgentID,
		TeamId:              t.TeamID,
		Status:              t.Status,
		StartedAt:           t.StartedAt,
		EndedAt:             t.EndedAt,
		DurationMs:          int32(t.DurationMs),
		FirstTokenMs:        int32(t.FirstTokenMs),
		ModelCallCount:      int32(t.ModelCallCount),
		ToolCallCount:       int32(t.ToolCallCount),
		SkillCallCount:      int32(t.SkillCallCount),
		McpCallCount:        int32(t.MCPCallCount),
		InputTokens:         int32(t.InputTokens),
		OutputTokens:        int32(t.OutputTokens),
		TotalTokens:         int32(t.TotalTokens),
		TotalCostMicroUsd:   t.TotalCostMicroUSD,
		FinalProvider:       t.FinalProvider,
		FinalModel:          t.FinalModel,
		FinalContentPreview: strutil.ValidUTF8(t.FinalContentPreview),
		ErrorCode:           t.ErrorCode,
		ErrorMessage:        strutil.ValidUTF8(t.ErrorMessage),
		MetadataJson:        t.MetadataJSON,
		CreatedAt:           t.CreatedAt,
		UpdatedAt:           t.UpdatedAt,
	}
}

func (s *SessionService) ListSessionTurns(ctx context.Context, req *v1.ListSessionTurnsRequest) (*v1.ListSessionTurnsResponse, error) {
	if err := s.assertSessionAccess(ctx, req.GetSessionId()); err != nil {
		return nil, err
	}
	res, err := s.uc.ListTurns(ctx, req.GetSessionId(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, mapSessionErr(err)
	}
	items := make([]*v1.SessionTurn, 0, len(res.Items))
	for i := range res.Items {
		items = append(items, toProtoSessionTurn(res.Items[i]))
	}
	return &v1.ListSessionTurnsResponse{Items: items, Total: int32(res.Total)}, nil
}

func (s *SessionService) CompactSession(ctx context.Context, req *v1.CompactSessionRequest) (*v1.CompactSessionResponse, error) {
	if req.GetSessionId() == "" {
		return nil, apierror.BadRequest("SESSION", "session_id is required")
	}
	if err := s.assertSessionAccess(ctx, req.GetSessionId()); err != nil {
		return nil, err
	}
	result, err := s.compress.CompactSession(ctx, req.GetSessionId(), req.GetPreserveInstruction())
	if err != nil {
		return nil, err
	}
	if result == nil || !result.Compacted {
		return &v1.CompactSessionResponse{Compacted: false}, nil
	}
	return &v1.CompactSessionResponse{
		Compacted:             true,
		FromTurn:              int32(result.FromTurn),
		ToTurn:                int32(result.ToTurn),
		EstimatedTokensBefore: int32(result.EstimatedTokensBefore),
		EstimatedTokensAfter:  int32(result.EstimatedTokensAfter),
		CompressionLevel:      result.CompressionLevel,
	}, nil
}

// GetCompressStatus implements GET /api/v1/sessions/{session_id}/compress-status.
func (s *SessionService) GetCompressStatus(ctx context.Context, req *v1.GetCompressStatusRequest) (*v1.GetCompressStatusReply, error) {
	sessionID := strings.TrimSpace(req.GetSessionId())
	if sessionID == "" {
		return nil, apierror.BadRequest("SESSION", "session_id is required")
	}
	if err := s.assertSessionAccess(ctx, sessionID); err != nil {
		return nil, err
	}
	status, err := s.compressStatus.CompressStatus(ctx, sessionID)
	if err != nil {
		return nil, mapSessionErr(err)
	}
	return &v1.GetCompressStatusReply{Status: status}, nil
}

// ListChildSessions returns child sessions of a parent session (B-2).
func (s *SessionService) ListChildSessions(ctx context.Context, req *v1.ListChildSessionsRequest) (*v1.ListChildSessionsResponse, error) {
	if s == nil || s.uc == nil {
		return nil, apierror.Internal("SESSION", "session service not configured")
	}
	parentSessionID := strings.TrimSpace(req.GetParentSessionId())
	if parentSessionID == "" {
		return nil, apierror.BadRequest("SESSION", "parent_session_id is required")
	}
	if err := s.assertSessionAccess(ctx, parentSessionID); err != nil {
		return nil, err
	}
	sessions, err := s.uc.ListChildSessions(ctx, parentSessionID)
	if err != nil {
		return nil, mapSessionErr(err)
	}
	out := make([]*v1.Session, 0, len(sessions))
	for i := range sessions {
		out = append(out, toProtoSessionLite(sessions[i], nil))
	}
	return &v1.ListChildSessionsResponse{Sessions: out}, nil
}

// GetSessionTree returns the complete recursive session tree rooted at a spirit
// session (Phase B-1). Replaces N+1 ListChildSessions recursion with one query
// when building the SessionTreeSidebar.
func (s *SessionService) GetSessionTree(ctx context.Context, req *v1.GetSessionTreeRequest) (*v1.GetSessionTreeResponse, error) {
	if s == nil || s.uc == nil {
		return nil, apierror.Internal("SESSION", "session service not configured")
	}
	spiritSessionID := strings.TrimSpace(req.GetSpiritSessionId())
	if spiritSessionID == "" {
		return nil, apierror.BadRequest("SESSION", "spirit_session_id is required")
	}
	if err := s.assertSessionAccess(ctx, spiritSessionID); err != nil {
		return nil, err
	}
	tree, err := s.uc.GetSessionTree(ctx, spiritSessionID)
	if err != nil {
		return nil, mapSessionErr(err)
	}
	return &v1.GetSessionTreeResponse{Root: bizSessionTreeToProto(tree)}, nil
}

// bizSessionTreeToProto converts a *biz.SessionTree into a *v1.SessionTreeNode
// by wrapping the root session and recursing over its children (Phase B-1).
// Returns nil when the tree is nil so the response root is unset.
func bizSessionTreeToProto(t *biz.SessionTree) *v1.SessionTreeNode {
	if t == nil {
		return nil
	}
	return &v1.SessionTreeNode{
		Session:  toProtoSessionLite(t.Root, nil),
		Children: bizSessionTreeNodesToProto(t.Children),
	}
}

// bizSessionTreeNodesToProto recursively converts biz session tree nodes to
// proto nodes. Nil entries are skipped to keep the output slice clean.
func bizSessionTreeNodesToProto(nodes []*biz.SessionTreeNode) []*v1.SessionTreeNode {
	out := make([]*v1.SessionTreeNode, 0, len(nodes))
	for _, n := range nodes {
		if n == nil {
			continue
		}
		out = append(out, &v1.SessionTreeNode{
			Session:  toProtoSessionLite(n.Session, nil),
			Children: bizSessionTreeNodesToProto(n.Children),
		})
	}
	return out
}

// ListActivities returns activities for a session/turn (AF-BE-17).
//
// Phase 3b-D Task 4: delegates to the v2 SessionV2Service.ListSteps which
// reads from the steps_v2 table. The v2 steps are converted back to v1
// Activity proto shape for API backward compatibility — the frontend (Task 3)
// will switch to the v2 endpoint directly, after which this adapter can be
// removed (Phase 3b-E roadmap).
func (s *SessionService) ListActivities(ctx context.Context, req *v1.ListActivitiesRequest) (*v1.ListActivitiesResponse, error) {
	if s == nil || s.sessionV2 == nil {
		return nil, apierror.Internal("SESSION", "session service not configured")
	}
	sessionID := strings.TrimSpace(req.GetSessionId())
	if sessionID == "" {
		return nil, apierror.BadRequest("SESSION", "session_id is required")
	}
	if err := s.assertSessionAccess(ctx, sessionID); err != nil {
		return nil, err
	}

	resp, err := s.sessionV2.ListSteps(ctx, &v1.ListStepsV2Request{
		SessionId: sessionID,
		TurnId:    strings.TrimSpace(req.GetTurnId()),
	})
	if err != nil {
		return nil, mapSessionErr(err)
	}

	out := make([]*v1.Activity, 0, len(resp.GetSteps()))
	for _, st := range resp.GetSteps() {
		out = append(out, stepV2ToActivityV1(st))
	}
	return &v1.ListActivitiesResponse{Items: out}, nil
}

// AF-BE-17: serialize Meta so the frontend can read is_final / member_id /
// as_display via the ListActivities RPC. Previously Meta was dropped here,
// causing historical replies loaded via API to lose their is_final flag
// and render as "intermediate" replies in the chat UI.
