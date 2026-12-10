package office

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"

	"github.com/google/uuid"
)

// ============================================================================
// 工作台 › 项目域（五阶段生命周期 + 独立三态健康度 + 里程碑 + 一次性示例预置）
// 设计：docs/aranea-agents/design/2026-12-09-工作台项目管理规范与阶段设计.md
// ============================================================================

const (
	// 生命周期五阶段（维度一）
	ProjectStagePlanning  = "planning"  // 规划中
	ProjectStageActive    = "active"    // 进行中
	ProjectStageReview    = "review"    // 待验收
	ProjectStagePaused    = "paused"    // 已暂停（冻结自动逾期告警）
	ProjectStageCompleted = "completed" // 已完成

	// 进度健康度三态（维度二，与阶段正交）
	ProjectHealthOnTrack = "on_track" // 正常
	ProjectHealthAtRisk  = "at_risk"  // 有风险
	ProjectHealthDelayed = "delayed"  // 已延期

	// 项目类型
	ProjectCategoryProductRD     = "product_rd"     // 产品研发
	ProjectCategoryBusinessOps   = "business_ops"   // 业务经营
	ProjectCategoryInfraInternal = "infra_internal" // 基建与内部专项

	// 优先级
	ProjectPriorityUrgent = "urgent"
	ProjectPriorityHigh   = "high"
	ProjectPriorityNormal = "normal"

	// 负责人类型
	ProjectOwnerMe    = "me"
	ProjectOwnerAgent = "agent"
	ProjectOwnerTeam  = "team"

	projectNameMax        = 120
	projectCodeMax        = 24
	projectGoalMax        = 4000
	projectRiskNoteMax    = 2000
	projectRefMax         = 128
	projectPathMax        = 512
	projectMilestoneMax   = 160
	projectMilestonesCap  = 30
	projectDefaultLimit   = 100
	projectMaxLimit       = 200
)

var (
	ErrOfficeProjectUnavailable      = apierror.Unavailable(DomainOffice, "project repository not configured")
	ErrOfficeProjectNotFound         = apierror.NotFound(DomainOffice, "project not found")
	ErrOfficeProjectNameRequired     = apierror.BadRequest(DomainOffice, "project name is required")
	ErrOfficeProjectStageInvalid     = apierror.BadRequest(DomainOffice, "project stage must be planning, active, review, paused or completed")
	ErrOfficeProjectHealthInvalid    = apierror.BadRequest(DomainOffice, "project health must be on_track, at_risk or delayed")
	ErrOfficeProjectCategoryInvalid  = apierror.BadRequest(DomainOffice, "project category must be product_rd, business_ops or infra_internal")
	ErrOfficeProjectPriorityInvalid  = apierror.BadRequest(DomainOffice, "project priority must be urgent, high or normal")
	ErrOfficeProjectOwnerKindInvalid = apierror.BadRequest(DomainOffice, "project owner_kind must be me, agent or team")
	ErrOfficeProjectDateRangeInvalid = apierror.BadRequest(DomainOffice, "project target_date cannot be earlier than start_date")
	ErrOfficeMilestoneNotFound       = apierror.NotFound(DomainOffice, "project milestone not found")
	ErrOfficeMilestoneTitleRequired  = apierror.BadRequest(DomainOffice, "milestone title is required")
	ErrOfficeMilestonesFull          = apierror.BadRequest(DomainOffice, "a project can hold at most 30 milestones")
)

// OfficeProjectMilestone 项目关键里程碑节点。
type OfficeProjectMilestone struct {
	ID         string
	ProjectID  string
	UserID     string
	Title      string
	TargetDate *time.Time
	Done       bool
	DoneAt     *time.Time
	SortOrder  int
	CreatedAt  time.Time
}

// OfficeProject 工作台项目实体。
type OfficeProject struct {
	ID                string
	WorkspaceID       string
	UserID            string
	Code              string
	Name              string
	Category          string
	Stage             string
	Health            string
	EffectiveHealth   string // 读路径由 EvaluateProjectMetrics 计算填充
	OverdueDays       int    // 读路径计算填充
	Priority          string
	Goal              string
	RiskNote          string
	CompanyID         string
	CompanyName       string
	OwnerKind         string
	OwnerID           string
	OwnerName         string
	CodingProjectName string
	RepoPath          string
	ProgressPct       int
	EffectiveProgress int // 读路径结合任务/里程碑完成率计算填充
	StartDate         *time.Time
	TargetDate        *time.Time
	CompletedAt       *time.Time
	TaskTotal         int
	TaskDone          int
	TaskDoing         int
	MilestoneTotal    int
	MilestoneDone     int
	Milestones        []*OfficeProjectMilestone
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// OfficeProjectFilter 项目列表查询过滤。
type OfficeProjectFilter struct {
	Stage               string // 生命周期阶段精确过滤
	Health              string // 有效健康度过滤（on_track | at_risk | delayed）
	CompanyID           string
	Category            string
	CompanyAssignedOnly bool
	CompanyWorkspaceID  string // 由用例设置，范围取已鉴权的工作区
}

// OfficeProjectRepo 项目与里程碑仓储接口（属主隔离在 SQL 内按 user_id 硬判）。
// Stability:evolving
type OfficeProjectRepo interface {
	EnsureSampleProjectsTx(ctx context.Context, userID, workspaceID string, samples []*OfficeProject, seededAt time.Time) error
	CreateOfficeProjectTx(ctx context.Context, p *OfficeProject) error
	GetOfficeProject(ctx context.Context, id, userID string) (*OfficeProject, error)
	ListOfficeProjects(ctx context.Context, userID string, filter OfficeProjectFilter, limit int) ([]*OfficeProject, error)
	UpdateOfficeProject(ctx context.Context, p *OfficeProject) error
	DeleteOfficeProject(ctx context.Context, id, userID string) error

	AddOfficeProjectMilestone(ctx context.Context, m *OfficeProjectMilestone) error
	GetOfficeProjectMilestone(ctx context.Context, id, userID string) (*OfficeProjectMilestone, error)
	UpdateOfficeProjectMilestone(ctx context.Context, m *OfficeProjectMilestone) error
	DeleteOfficeProjectMilestone(ctx context.Context, id, userID string) error
}

// NewProjectMilestoneInput 新建项目时附带的初始里程碑入参。
type NewProjectMilestoneInput struct {
	Title      string
	TargetDate *time.Time
	Done       bool
}

// NewOfficeProjectInput 新建项目入参。
type NewOfficeProjectInput struct {
	Code              string
	Name              string
	Category          string
	Stage             string
	Health            string
	Priority          string
	Goal              string
	RiskNote          string
	CompanyID         string
	CompanyName       string
	OwnerKind         string
	OwnerID           string
	OwnerName         string
	CodingProjectName string
	RepoPath          string
	ProgressPct       int
	StartDate         *time.Time
	TargetDate        *time.Time
	Milestones        []NewProjectMilestoneInput
}

// UpdateOfficeProjectInput 修改项目入参（nil 字段不改）。
type UpdateOfficeProjectInput struct {
	Code              *string
	Name              *string
	Category          *string
	Stage             *string
	Health            *string
	Priority          *string
	Goal              *string
	RiskNote          *string
	CompanyID         *string
	CompanyName       *string
	OwnerKind         *string
	OwnerID           *string
	OwnerName         *string
	CodingProjectName *string
	RepoPath          *string
	ProgressPct       *int
	StartDate         *time.Time
	ClearStartDate    bool
	TargetDate        *time.Time
	ClearTargetDate   bool
}

// SetOfficeProjectStageInput 快捷阶段/健康度流转入参。
type SetOfficeProjectStageInput struct {
	Stage      string  // 空 = 不改阶段（仅改健康度/说明/排期）
	Health     *string // 非 nil = 更新登记健康度
	RiskNote   *string // 非 nil = 更新延期/风险原因
	TargetDate *time.Time
}

// UpdateProjectMilestoneInput 修改里程碑入参。
type UpdateProjectMilestoneInput struct {
	Title           *string
	Done            *bool
	TargetDate      *time.Time
	ClearTargetDate bool
}

func normalizeProjectStage(raw string, def string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return def, nil
	}
	switch s {
	case ProjectStagePlanning, ProjectStageActive, ProjectStageReview, ProjectStagePaused, ProjectStageCompleted:
		return s, nil
	default:
		return "", ErrOfficeProjectStageInvalid
	}
}

func normalizeProjectHealth(raw string, def string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(raw))
	if h == "" {
		return def, nil
	}
	switch h {
	case ProjectHealthOnTrack, ProjectHealthAtRisk, ProjectHealthDelayed:
		return h, nil
	default:
		return "", ErrOfficeProjectHealthInvalid
	}
}

func normalizeProjectCategory(raw string, def string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(raw))
	if c == "" {
		return def, nil
	}
	switch c {
	case ProjectCategoryProductRD, ProjectCategoryBusinessOps, ProjectCategoryInfraInternal:
		return c, nil
	default:
		return "", ErrOfficeProjectCategoryInvalid
	}
}

func normalizeProjectPriority(raw string, def string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" {
		return def, nil
	}
	switch p {
	case ProjectPriorityUrgent, ProjectPriorityHigh, ProjectPriorityNormal:
		return p, nil
	default:
		return "", ErrOfficeProjectPriorityInvalid
	}
}

func normalizeProjectOwnerKind(raw string, def string) (string, error) {
	k := strings.ToLower(strings.TrimSpace(raw))
	if k == "" {
		return def, nil
	}
	switch k {
	case ProjectOwnerMe, ProjectOwnerAgent, ProjectOwnerTeam:
		return k, nil
	default:
		return "", ErrOfficeProjectOwnerKindInvalid
	}
}

func clampPct(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func dayFloorUTC(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

func validateProjectDates(start, target *time.Time) error {
	if start != nil && target != nil {
		if dayFloorUTC(*target).Before(dayFloorUTC(*start)) {
			return ErrOfficeProjectDateRangeInvalid
		}
	}
	return nil
}

// EvaluateProjectMetrics 计算项目的双维度有效健康度（叠加自动逾期）、逾期天数与客观进度百分比。
func EvaluateProjectMetrics(p *OfficeProject, now time.Time) {
	if p == nil {
		return
	}
	p.MilestoneTotal = len(p.Milestones)
	msDone := 0
	for _, m := range p.Milestones {
		if m.Done {
			msDone++
		}
	}
	p.MilestoneDone = msDone

	// 1. 客观有效进度
	totalUnits := p.TaskTotal + p.MilestoneTotal
	doneUnits := p.TaskDone + p.MilestoneDone
	switch {
	case p.Stage == ProjectStageCompleted:
		p.EffectiveProgress = 100
	case totalUnits > 0:
		pct := int(math.Round(float64(doneUnits) * 100.0 / float64(totalUnits)))
		if doneUnits == 0 && p.ProgressPct > 0 {
			pct = clampPct(p.ProgressPct)
		}
		p.EffectiveProgress = clampPct(pct)
	default:
		p.EffectiveProgress = clampPct(p.ProgressPct)
	}

	// 2. 自动逾期天数 & 有效健康度（已完成 / 已暂停冻结自动逾期判定）
	today := dayFloorUTC(now)
	if p.Stage == ProjectStageCompleted {
		p.OverdueDays = 0
		p.EffectiveHealth = ProjectHealthOnTrack
		return
	}
	if p.Stage == ProjectStagePaused {
		p.OverdueDays = 0
		if p.Health == ProjectHealthAtRisk || p.Health == ProjectHealthDelayed {
			p.EffectiveHealth = p.Health
		} else {
			p.EffectiveHealth = ProjectHealthOnTrack
		}
		return
	}

	overdueDays := 0
	if p.TargetDate != nil {
		targetDay := dayFloorUTC(*p.TargetDate)
		if today.After(targetDay) {
			overdueDays = int(today.Sub(targetDay) / (24 * time.Hour))
		}
	}
	hasOverdueMilestone := false
	for _, m := range p.Milestones {
		if !m.Done && m.TargetDate != nil {
			msDay := dayFloorUTC(*m.TargetDate)
			if today.After(msDay) {
				hasOverdueMilestone = true
				if d := int(today.Sub(msDay) / (24 * time.Hour)); overdueDays == 0 && d > overdueDays {
					overdueDays = d
				}
			}
		}
	}
	p.OverdueDays = overdueDays

	switch {
	case overdueDays > 0 || hasOverdueMilestone || p.Health == ProjectHealthDelayed:
		p.EffectiveHealth = ProjectHealthDelayed
	case p.Health == ProjectHealthAtRisk:
		p.EffectiveHealth = ProjectHealthAtRisk
	case p.TargetDate != nil && int(dayFloorUTC(*p.TargetDate).Sub(today)/(24*time.Hour)) <= 3 && p.EffectiveProgress < 70:
		p.EffectiveHealth = ProjectHealthAtRisk
	default:
		p.EffectiveHealth = ProjectHealthOnTrack
	}
}

// buildDefaultSampleProjects 构建覆盖全部五阶段（规划中/进行中/待验收/已暂停/已完成）与三态健康度的 8 条可删改模拟项目。
func buildDefaultSampleProjects(userID, workspaceID string, now time.Time) []*OfficeProject {
	day := func(offset int) *time.Time {
		d := dayFloorUTC(now).AddDate(0, 0, offset).Add(10 * time.Hour)
		return &d
	}
	p1ID := "prj_" + uuid.NewString()
	p2ID := "prj_" + uuid.NewString()
	p3ID := "prj_" + uuid.NewString()
	p4ID := "prj_" + uuid.NewString()
	p5ID := "prj_" + uuid.NewString()
	p6ID := "prj_" + uuid.NewString()
	p7ID := "prj_" + uuid.NewString()
	p8ID := "prj_" + uuid.NewString()
	doneAt8 := day(-3)

	return []*OfficeProject{
		{
			ID:                p1ID,
			WorkspaceID:       workspaceID,
			UserID:            userID,
			Code:              "CCGS-M2",
			Name:              "大荒志核心战斗与动作原型 M2",
			Category:          ProjectCategoryProductRD,
			Stage:             ProjectStageActive,
			Health:            ProjectHealthDelayed,
			Priority:          ProjectPriorityUrgent,
			Goal:              "完成主角连招状态机、受击反馈与首领战 AI 行为树可玩 Demo 交付。",
			RiskNote:          "受击物理碰撞与动画帧事件联调超出预期 4 天，需优先收敛首领战技能判定。",
			CompanyName:       "游戏开发公司（CCGS Game Studio）",
			OwnerKind:         ProjectOwnerMe,
			OwnerName:         "我",
			CodingProjectName: "大荒志文档",
			RepoPath:          `E:\gamework\Docs`,
			ProgressPct:       35,
			StartDate:         day(-24),
			TargetDate:        day(-4),
			CreatedAt:         now.Add(-8 * time.Minute),
			UpdatedAt:         now,
			Milestones: []*OfficeProjectMilestone{
				{ID: "pms_" + uuid.NewString(), ProjectID: p1ID, UserID: userID, Title: "核心战斗数值与连招表定稿", TargetDate: day(-16), Done: true, DoneAt: day(-16), SortOrder: 1, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p1ID, UserID: userID, Title: "主角动作状态机与碰撞盒联调", TargetDate: day(-5), Done: false, SortOrder: 2, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p1ID, UserID: userID, Title: "首领战可玩关卡闭环验收", TargetDate: day(-4), Done: false, SortOrder: 3, CreatedAt: now},
			},
		},
		{
			ID:          p4ID,
			WorkspaceID: workspaceID,
			UserID:      userID,
			Code:        "NT-RISK3",
			Name:        "量化策略实盘风控熔断引擎三期",
			Category:    ProjectCategoryProductRD,
			Stage:       ProjectStageActive,
			Health:      ProjectHealthDelayed,
			Priority:    ProjectPriorityUrgent,
			Goal:        "上线分钟级组合最大回撤硬熔断、滑点异常告警与影子仓位实时对账面板。",
			RiskNote:    "极端行情历史 Tick 回放压测发现并发锁竞争，已排期重构撮合事件消费队列。",
			OwnerKind:   ProjectOwnerMe,
			OwnerName:   "我",
			ProgressPct: 55,
			StartDate:   day(-18),
			TargetDate:  day(-2),
			CreatedAt:   now.Add(-7 * time.Minute),
			UpdatedAt:   now.Add(-30 * time.Second),
			Milestones: []*OfficeProjectMilestone{
				{ID: "pms_" + uuid.NewString(), ProjectID: p4ID, UserID: userID, Title: "多账户净值与回撤实时聚合器", TargetDate: day(-10), Done: true, DoneAt: day(-10), SortOrder: 1, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p4ID, UserID: userID, Title: "极端行情回放 10x 吞吐压测", TargetDate: day(-2), Done: false, SortOrder: 2, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p4ID, UserID: userID, Title: "实盘影子双跑 72 小时零误差签收", TargetDate: day(2), Done: false, SortOrder: 3, CreatedAt: now},
			},
		},
		{
			ID:          p5ID,
			WorkspaceID: workspaceID,
			UserID:      userID,
			Code:        "HCF-LIVE",
			Name:        "数字人多语种直播带货自动场控",
			Category:    ProjectCategoryBusinessOps,
			Stage:       ProjectStageActive,
			Health:      ProjectHealthAtRisk,
			Priority:    ProjectPriorityHigh,
			Goal:        "实现英/日双语数字人主播 24h 轮播、弹幕意图秒级追问回复与商品卡自动弹窗联动。",
			RiskNote:    "日语 TTS 情感韵律在长句促销口播下偶发尾音截断，距交付仅剩 2 天需重点盯防。",
			CompanyName: "数字内容与媒体传播公司",
			OwnerKind:   ProjectOwnerMe,
			OwnerName:   "我",
			ProgressPct: 50,
			StartDate:   day(-14),
			TargetDate:  day(2),
			CreatedAt:   now.Add(-6 * time.Minute),
			UpdatedAt:   now.Add(-1 * time.Minute),
			Milestones: []*OfficeProjectMilestone{
				{ID: "pms_" + uuid.NewString(), ProjectID: p5ID, UserID: userID, Title: "直播间高频问答话术库构建", TargetDate: day(-9), Done: true, DoneAt: day(-9), SortOrder: 1, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p5ID, UserID: userID, Title: "弹幕实时意图分类与违禁词过滤", TargetDate: day(-3), Done: true, DoneAt: day(-3), SortOrder: 2, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p5ID, UserID: userID, Title: "双语数字人口型同步与低延迟推流", TargetDate: day(1), Done: false, SortOrder: 3, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p5ID, UserID: userID, Title: "连续 8 小时无人值守连播演练", TargetDate: day(2), Done: false, SortOrder: 4, CreatedAt: now},
			},
		},
		{
			ID:          p2ID,
			WorkspaceID: workspaceID,
			UserID:      userID,
			Code:        "MEDIA-Q4",
			Name:        "短视频内容矩阵冬季增长战役",
			Category:    ProjectCategoryBusinessOps,
			Stage:       ProjectStageActive,
			Health:      ProjectHealthOnTrack,
			Priority:    ProjectPriorityHigh,
			Goal:        "打通多平台爆款选题雷达、脚本自动分镜与每日排期复盘闭环，提升自然流转化。",
			CompanyName: "数字内容与媒体传播公司",
			OwnerKind:   ProjectOwnerMe,
			OwnerName:   "我",
			ProgressPct: 65,
			StartDate:   day(-10),
			TargetDate:  day(12),
			CreatedAt:   now.Add(-5 * time.Minute),
			UpdatedAt:   now.Add(-2 * time.Minute),
			Milestones: []*OfficeProjectMilestone{
				{ID: "pms_" + uuid.NewString(), ProjectID: p2ID, UserID: userID, Title: "跨平台选题采集源与评分标准上线", TargetDate: day(-7), Done: true, DoneAt: day(-7), SortOrder: 1, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p2ID, UserID: userID, Title: "多模态脚本与封面生成流水线跑通", TargetDate: day(-2), Done: true, DoneAt: day(-2), SortOrder: 2, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p2ID, UserID: userID, Title: "首轮 30 条矩阵内容投放与转化复盘", TargetDate: day(12), Done: false, SortOrder: 3, CreatedAt: now},
			},
		},
		{
			ID:          p6ID,
			WorkspaceID: workspaceID,
			UserID:      userID,
			Code:        "CCGS-PV1",
			Name:        "大荒志首曝实机宣传片剪辑与配乐交付",
			Category:    ProjectCategoryBusinessOps,
			Stage:       ProjectStageReview,
			Health:      ProjectHealthOnTrack,
			Priority:    ProjectPriorityHigh,
			Goal:        "输出 2 分 15 秒 4K 60帧首曝实机 PV、多平台竖屏切片包及中英双语字幕母版。",
			CompanyName: "游戏开发公司（CCGS Game Studio）",
			OwnerKind:   ProjectOwnerMe,
			OwnerName:   "我",
			ProgressPct: 90,
			StartDate:   day(-20),
			TargetDate:  day(5),
			CreatedAt:   now.Add(-4 * time.Minute),
			UpdatedAt:   now.Add(-3 * time.Minute),
			Milestones: []*OfficeProjectMilestone{
				{ID: "pms_" + uuid.NewString(), ProjectID: p6ID, UserID: userID, Title: "分镜脚本与实机机位录制完成", TargetDate: day(-14), Done: true, DoneAt: day(-14), SortOrder: 1, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p6ID, UserID: userID, Title: "民族管弦配乐混音与打击音效贴片", TargetDate: day(-5), Done: true, DoneAt: day(-5), SortOrder: 2, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p6ID, UserID: userID, Title: "4K 成片调色导出并提请老板终审", TargetDate: day(-1), Done: true, DoneAt: day(-1), SortOrder: 3, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p6ID, UserID: userID, Title: "终审拍板定版与宣发渠道物料封包", TargetDate: day(5), Done: false, SortOrder: 4, CreatedAt: now},
			},
		},
		{
			ID:                p3ID,
			WorkspaceID:       workspaceID,
			UserID:            userID,
			Code:              "MED-KB1",
			Name:              "专科患者随访知识库与合规审校一期",
			Category:          ProjectCategoryInfraInternal,
			Stage:             ProjectStagePlanning,
			Health:            ProjectHealthAtRisk,
			Priority:          ProjectPriorityNormal,
			Goal:              "构建脱敏临床科普资料库与红线词审校规范，支撑随访问答准确率 ≥ 95%。",
			RiskNote:          "首批脱敏指南语料尚待医学顾问确认边界，排期存在顺延风险。",
			CompanyName:       "医疗公司",
			OwnerKind:         ProjectOwnerMe,
			OwnerName:         "我",
			CodingProjectName: "工作区文档",
			RepoPath:          `E:\teamwork\docs`,
			ProgressPct:       15,
			StartDate:         day(-2),
			TargetDate:        day(18),
			CreatedAt:         now.Add(-3 * time.Minute),
			UpdatedAt:         now.Add(-4 * time.Minute),
			Milestones: []*OfficeProjectMilestone{
				{ID: "pms_" + uuid.NewString(), ProjectID: p3ID, UserID: userID, Title: "医学科普语料脱敏标准与红线清单评审", TargetDate: day(3), Done: false, SortOrder: 1, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p3ID, UserID: userID, Title: "首批 200 篇专科问答入库与检索评测", TargetDate: day(18), Done: false, SortOrder: 2, CreatedAt: now},
			},
		},
		{
			ID:          p7ID,
			WorkspaceID: workspaceID,
			UserID:      userID,
			Code:        "ECOM-S1",
			Name:        "跨境选品供应链海外仓询价专项",
			Category:    ProjectCategoryBusinessOps,
			Stage:       ProjectStagePaused,
			Health:      ProjectHealthOnTrack,
			Priority:    ProjectPriorityNormal,
			Goal:        "完成北美西岸 3 家备选海外仓一件代发费率对比与首批试单合同草拟。",
			RiskNote:    "受航运旺季附加费波动影响暂时挂起，待下月初新季度报价单出炉后恢复推进。",
			OwnerKind:   ProjectOwnerMe,
			OwnerName:   "我",
			ProgressPct: 50,
			StartDate:   day(-25),
			TargetDate:  day(-5),
			CreatedAt:   now.Add(-2 * time.Minute),
			UpdatedAt:   now.Add(-5 * time.Minute),
			Milestones: []*OfficeProjectMilestone{
				{ID: "pms_" + uuid.NewString(), ProjectID: p7ID, UserID: userID, Title: "海外仓服务商资质初筛与询价单发出", TargetDate: day(-18), Done: true, DoneAt: day(-18), SortOrder: 1, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p7ID, UserID: userID, Title: "新季度海运与尾程派送锁价谈判", TargetDate: day(15), Done: false, SortOrder: 2, CreatedAt: now},
			},
		},
		{
			ID:          p8ID,
			WorkspaceID: workspaceID,
			UserID:      userID,
			Code:        "OPS-GW2",
			Name:        "多模型汇聚本地网关与配额治理上线",
			Category:    ProjectCategoryInfraInternal,
			Stage:       ProjectStageCompleted,
			Health:      ProjectHealthOnTrack,
			Priority:    ProjectPriorityHigh,
			Goal:        "统一纳管多供应商推理套餐虚拟密钥、熔断降级与分角色成本日限额。",
			OwnerKind:   ProjectOwnerMe,
			OwnerName:   "我",
			ProgressPct: 100,
			StartDate:   day(-28),
			TargetDate:  day(-2),
			CompletedAt: doneAt8,
			CreatedAt:   now.Add(-1 * time.Minute),
			UpdatedAt:   *doneAt8,
			Milestones: []*OfficeProjectMilestone{
				{ID: "pms_" + uuid.NewString(), ProjectID: p8ID, UserID: userID, Title: "虚拟密钥 SHA-256 持久化与鉴权切流", TargetDate: day(-15), Done: true, DoneAt: day(-15), SortOrder: 1, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p8ID, UserID: userID, Title: "多编码终端并发路由与熔断演练", TargetDate: day(-6), Done: true, DoneAt: day(-6), SortOrder: 2, CreatedAt: now},
				{ID: "pms_" + uuid.NewString(), ProjectID: p8ID, UserID: userID, Title: "生产环境全量验收结项归档", TargetDate: day(-3), Done: true, DoneAt: day(-3), SortOrder: 3, CreatedAt: now},
			},
		},
	}
}

func sortProjectsForWorkbench(items []*OfficeProject) {
	healthRank := map[string]int{
		ProjectHealthDelayed: 0,
		ProjectHealthAtRisk:  1,
		ProjectHealthOnTrack: 2,
	}
	stageRank := map[string]int{
		ProjectStageActive:    0,
		ProjectStageReview:    1,
		ProjectStagePlanning:  2,
		ProjectStagePaused:    3,
		ProjectStageCompleted: 4,
	}
	prioRank := map[string]int{
		ProjectPriorityUrgent: 0,
		ProjectPriorityHigh:   1,
		ProjectPriorityNormal: 2,
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		// 已完成与已暂停永远排在活跃阶段之后
		aInactive := a.Stage == ProjectStageCompleted || a.Stage == ProjectStagePaused
		bInactive := b.Stage == ProjectStageCompleted || b.Stage == ProjectStagePaused
		if aInactive != bInactive {
			return !aInactive
		}
		if hrA, hrB := healthRank[a.EffectiveHealth], healthRank[b.EffectiveHealth]; hrA != hrB {
			return hrA < hrB
		}
		if srA, srB := stageRank[a.Stage], stageRank[b.Stage]; srA != srB {
			return srA < srB
		}
		if prA, prB := prioRank[a.Priority], prioRank[b.Priority]; prA != prB {
			return prA < prB
		}
		return a.UpdatedAt.After(b.UpdatedAt)
	})
}

func (u *MailMessageUsecase) requireProjects() (OfficeProjectRepo, error) {
	if u.projects == nil {
		return nil, ErrOfficeProjectUnavailable
	}
	return u.projects, nil
}

// ListProjects 列出本人项目（首次访问幂等预置 3 条示例项目；按有效健康度与阶段智能排序）。
func (u *MailMessageUsecase) ListProjects(ctx context.Context, userID, workspaceID string, filter OfficeProjectFilter, limit int) ([]*OfficeProject, error) {
	repo, err := u.requireProjects()
	if err != nil {
		return nil, err
	}
	var normFilter OfficeProjectFilter
	if filter.Stage != "" {
		st, err := normalizeProjectStage(filter.Stage, "")
		if err != nil {
			return nil, err
		}
		normFilter.Stage = st
	}
	var wantHealth string
	if filter.Health != "" {
		h, err := normalizeProjectHealth(filter.Health, "")
		if err != nil {
			return nil, err
		}
		wantHealth = h
	}
	if filter.Category != "" {
		cat, err := normalizeProjectCategory(filter.Category, "")
		if err != nil {
			return nil, err
		}
		normFilter.Category = cat
	}
	normFilter.CompanyID = strings.TrimSpace(filter.CompanyID)

	now := u.now()
	if workspaceID == "" {
		workspaceID = "default"
	}
	if filter.CompanyAssignedOnly {
		normFilter.CompanyWorkspaceID = workspaceID
	} else {
		_ = repo.EnsureSampleProjectsTx(ctx, userID, workspaceID, buildDefaultSampleProjects(userID, workspaceID, now), now)
	}

	if limit <= 0 {
		limit = projectDefaultLimit
	}
	if limit > projectMaxLimit {
		limit = projectMaxLimit
	}
	rows, err := repo.ListOfficeProjects(ctx, userID, normFilter, limit)
	if err != nil {
		return nil, err
	}
	out := make([]*OfficeProject, 0, len(rows))
	for _, p := range rows {
		EvaluateProjectMetrics(p, now)
		if wantHealth != "" && p.EffectiveHealth != wantHealth {
			continue
		}
		out = append(out, p)
	}
	sortProjectsForWorkbench(out)
	return out, nil
}

// GetProject 读取本人单个项目详情（含里程碑、任务统计与动态健康度）。
func (u *MailMessageUsecase) GetProject(ctx context.Context, id, userID string) (*OfficeProject, error) {
	repo, err := u.requireProjects()
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrOfficeProjectNotFound
	}
	p, err := repo.GetOfficeProject(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	EvaluateProjectMetrics(p, u.now())
	return p, nil
}

// CreateProject 新建项目（可同时创建初始里程碑）。
func (u *MailMessageUsecase) CreateProject(ctx context.Context, userID, workspaceID string, in NewOfficeProjectInput) (*OfficeProject, error) {
	repo, err := u.requireProjects()
	if err != nil {
		return nil, err
	}
	name := clipRunes(strings.TrimSpace(in.Name), projectNameMax)
	if name == "" {
		return nil, ErrOfficeProjectNameRequired
	}
	category, err := normalizeProjectCategory(in.Category, ProjectCategoryProductRD)
	if err != nil {
		return nil, err
	}
	stage, err := normalizeProjectStage(in.Stage, ProjectStageActive)
	if err != nil {
		return nil, err
	}
	health, err := normalizeProjectHealth(in.Health, ProjectHealthOnTrack)
	if err != nil {
		return nil, err
	}
	priority, err := normalizeProjectPriority(in.Priority, ProjectPriorityNormal)
	if err != nil {
		return nil, err
	}
	ownerKind, err := normalizeProjectOwnerKind(in.OwnerKind, ProjectOwnerMe)
	if err != nil {
		return nil, err
	}
	if err := validateProjectDates(in.StartDate, in.TargetDate); err != nil {
		return nil, err
	}
	if len(in.Milestones) > projectMilestonesCap {
		return nil, ErrOfficeMilestonesFull
	}

	now := u.now()
	if workspaceID == "" {
		workspaceID = "default"
	}
	projID := "prj_" + uuid.NewString()
	var completedAt *time.Time
	if stage == ProjectStageCompleted {
		completedAt = &now
	}

	milestones := make([]*OfficeProjectMilestone, 0, len(in.Milestones))
	for idx, m := range in.Milestones {
		mTitle := clipRunes(strings.TrimSpace(m.Title), projectMilestoneMax)
		if mTitle == "" {
			continue
		}
		var doneAt *time.Time
		if m.Done {
			doneAt = &now
		}
		milestones = append(milestones, &OfficeProjectMilestone{
			ID:         "pms_" + uuid.NewString(),
			ProjectID:  projID,
			UserID:     userID,
			Title:      mTitle,
			TargetDate: m.TargetDate,
			Done:       m.Done,
			DoneAt:     doneAt,
			SortOrder:  idx + 1,
			CreatedAt:  now,
		})
	}

	proj := &OfficeProject{
		ID:                projID,
		WorkspaceID:       workspaceID,
		UserID:            userID,
		Code:              strings.ToUpper(clipRunes(strings.TrimSpace(in.Code), projectCodeMax)),
		Name:              name,
		Category:          category,
		Stage:             stage,
		Health:            health,
		Priority:          priority,
		Goal:              clipRunes(strings.TrimSpace(in.Goal), projectGoalMax),
		RiskNote:          clipRunes(strings.TrimSpace(in.RiskNote), projectRiskNoteMax),
		CompanyID:         clipRunes(strings.TrimSpace(in.CompanyID), projectRefMax),
		CompanyName:       clipRunes(strings.TrimSpace(in.CompanyName), projectNameMax),
		OwnerKind:         ownerKind,
		OwnerID:           clipRunes(strings.TrimSpace(in.OwnerID), projectRefMax),
		OwnerName:         clipRunes(strings.TrimSpace(in.OwnerName), officeTaskNameMax),
		CodingProjectName: clipRunes(strings.TrimSpace(in.CodingProjectName), projectNameMax),
		RepoPath:          clipRunes(strings.TrimSpace(in.RepoPath), projectPathMax),
		ProgressPct:       clampPct(in.ProgressPct),
		StartDate:         in.StartDate,
		TargetDate:        in.TargetDate,
		CompletedAt:       completedAt,
		Milestones:        milestones,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	// 一旦用户主动建了项目，同样标记示例已初始化（避免后续删光自建项目后冒出示例）
	_ = repo.EnsureSampleProjectsTx(ctx, userID, workspaceID, nil, now)

	if err := repo.CreateOfficeProjectTx(ctx, proj); err != nil {
		return nil, err
	}
	return u.GetProject(ctx, proj.ID, userID)
}

// UpdateProject 修改项目属性、阶段、健康度、排期与关联主体。
func (u *MailMessageUsecase) UpdateProject(ctx context.Context, id, userID string, in UpdateOfficeProjectInput) (*OfficeProject, error) {
	repo, err := u.requireProjects()
	if err != nil {
		return nil, err
	}
	p, err := u.GetProject(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	now := u.now()

	if in.Name != nil {
		name := clipRunes(strings.TrimSpace(*in.Name), projectNameMax)
		if name == "" {
			return nil, ErrOfficeProjectNameRequired
		}
		p.Name = name
	}
	if in.Code != nil {
		p.Code = strings.ToUpper(clipRunes(strings.TrimSpace(*in.Code), projectCodeMax))
	}
	if in.Category != nil {
		cat, err := normalizeProjectCategory(*in.Category, ProjectCategoryProductRD)
		if err != nil {
			return nil, err
		}
		p.Category = cat
	}
	if in.Stage != nil {
		st, err := normalizeProjectStage(*in.Stage, p.Stage)
		if err != nil {
			return nil, err
		}
		if st == ProjectStageCompleted && p.Stage != ProjectStageCompleted {
			p.CompletedAt = &now
		} else if st != ProjectStageCompleted {
			p.CompletedAt = nil
		}
		p.Stage = st
	}
	if in.Health != nil {
		h, err := normalizeProjectHealth(*in.Health, p.Health)
		if err != nil {
			return nil, err
		}
		p.Health = h
	}
	if in.Priority != nil {
		pr, err := normalizeProjectPriority(*in.Priority, p.Priority)
		if err != nil {
			return nil, err
		}
		p.Priority = pr
	}
	if in.Goal != nil {
		p.Goal = clipRunes(strings.TrimSpace(*in.Goal), projectGoalMax)
	}
	if in.RiskNote != nil {
		p.RiskNote = clipRunes(strings.TrimSpace(*in.RiskNote), projectRiskNoteMax)
	}
	if in.CompanyID != nil {
		p.CompanyID = clipRunes(strings.TrimSpace(*in.CompanyID), projectRefMax)
	}
	if in.CompanyName != nil {
		p.CompanyName = clipRunes(strings.TrimSpace(*in.CompanyName), projectNameMax)
	}
	if in.OwnerKind != nil {
		ok, err := normalizeProjectOwnerKind(*in.OwnerKind, ProjectOwnerMe)
		if err != nil {
			return nil, err
		}
		p.OwnerKind = ok
	}
	if in.OwnerID != nil {
		p.OwnerID = clipRunes(strings.TrimSpace(*in.OwnerID), projectRefMax)
	}
	if in.OwnerName != nil {
		p.OwnerName = clipRunes(strings.TrimSpace(*in.OwnerName), officeTaskNameMax)
	}
	if in.CodingProjectName != nil {
		p.CodingProjectName = clipRunes(strings.TrimSpace(*in.CodingProjectName), projectNameMax)
	}
	if in.RepoPath != nil {
		p.RepoPath = clipRunes(strings.TrimSpace(*in.RepoPath), projectPathMax)
	}
	if in.ProgressPct != nil {
		p.ProgressPct = clampPct(*in.ProgressPct)
	}
	switch {
	case in.ClearStartDate:
		p.StartDate = nil
	case in.StartDate != nil:
		p.StartDate = in.StartDate
	}
	switch {
	case in.ClearTargetDate:
		p.TargetDate = nil
	case in.TargetDate != nil:
		p.TargetDate = in.TargetDate
	}
	if err := validateProjectDates(p.StartDate, p.TargetDate); err != nil {
		return nil, err
	}

	p.UpdatedAt = now
	if err := repo.UpdateOfficeProject(ctx, p); err != nil {
		return nil, err
	}
	return u.GetProject(ctx, p.ID, userID)
}

// SetProjectStage 快捷流转阶段/健康度（如一键转进行中、标记延期+原因、顺延排期、验收结项）。
func (u *MailMessageUsecase) SetProjectStage(ctx context.Context, id, userID string, in SetOfficeProjectStageInput) (*OfficeProject, error) {
	var upd UpdateOfficeProjectInput
	if strings.TrimSpace(in.Stage) != "" {
		st := in.Stage
		upd.Stage = &st
	}
	upd.Health = in.Health
	upd.RiskNote = in.RiskNote
	upd.TargetDate = in.TargetDate
	return u.UpdateProject(ctx, id, userID, upd)
}

// DeleteProject 删除项目（里程碑级联删除，关联任务的 project_id 清空保留任务）。
func (u *MailMessageUsecase) DeleteProject(ctx context.Context, id, userID string) error {
	repo, err := u.requireProjects()
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrOfficeProjectNotFound
	}
	return repo.DeleteOfficeProject(ctx, id, userID)
}

// AddProjectMilestone 为项目新增一个里程碑节点。
func (u *MailMessageUsecase) AddProjectMilestone(ctx context.Context, projectID, userID, title string, targetDate *time.Time) (*OfficeProjectMilestone, error) {
	repo, err := u.requireProjects()
	if err != nil {
		return nil, err
	}
	p, err := u.GetProject(ctx, projectID, userID)
	if err != nil {
		return nil, err
	}
	if len(p.Milestones) >= projectMilestonesCap {
		return nil, ErrOfficeMilestonesFull
	}
	t := clipRunes(strings.TrimSpace(title), projectMilestoneMax)
	if t == "" {
		return nil, ErrOfficeMilestoneTitleRequired
	}
	maxOrder := 0
	for _, m := range p.Milestones {
		if m.SortOrder > maxOrder {
			maxOrder = m.SortOrder
		}
	}
	m := &OfficeProjectMilestone{
		ID:         "pms_" + uuid.NewString(),
		ProjectID:  p.ID,
		UserID:     userID,
		Title:      t,
		TargetDate: targetDate,
		Done:       false,
		SortOrder:  maxOrder + 1,
		CreatedAt:  u.now(),
	}
	if err := repo.AddOfficeProjectMilestone(ctx, m); err != nil {
		return nil, err
	}
	return m, nil
}

// UpdateProjectMilestone 修改里程碑标题、目标日或勾选完成状态。
func (u *MailMessageUsecase) UpdateProjectMilestone(ctx context.Context, id, userID string, in UpdateProjectMilestoneInput) (*OfficeProjectMilestone, error) {
	repo, err := u.requireProjects()
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrOfficeMilestoneNotFound
	}
	m, err := repo.GetOfficeProjectMilestone(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	now := u.now()
	if in.Title != nil {
		t := clipRunes(strings.TrimSpace(*in.Title), projectMilestoneMax)
		if t == "" {
			return nil, ErrOfficeMilestoneTitleRequired
		}
		m.Title = t
	}
	if in.Done != nil {
		m.Done = *in.Done
		if m.Done {
			m.DoneAt = &now
		} else {
			m.DoneAt = nil
		}
	}
	switch {
	case in.ClearTargetDate:
		m.TargetDate = nil
	case in.TargetDate != nil:
		m.TargetDate = in.TargetDate
	}
	if err := repo.UpdateOfficeProjectMilestone(ctx, m); err != nil {
		return nil, err
	}
	return m, nil
}

// DeleteProjectMilestone 删除里程碑。
func (u *MailMessageUsecase) DeleteProjectMilestone(ctx context.Context, id, userID string) error {
	repo, err := u.requireProjects()
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrOfficeMilestoneNotFound
	}
	return repo.DeleteOfficeProjectMilestone(ctx, id, userID)
}
