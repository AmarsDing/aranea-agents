// Package skill implements skill CRUD, import, and runtime routing workflows.
package skill

import (
	"context"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/apierror"
	authpkg "aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"
)

// SkillTag mirrors admin JSON.
type SkillTag struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

type SkillVersionSummary struct {
	ID               string
	Version          string
	ValidationStatus string
	PublishedAt      string
}

type SkillVersionDetail struct {
	ID               string
	SkillID          string
	Version          string
	Status           string
	ContentMarkdown  string
	ValidationStatus string
	PublishedAt      string
	CreatedAt        string
	FileManifestJSON string
}

type VersionListQuery struct {
	SkillID string
	Limit   int
	Offset  int
}

type VersionListResult struct {
	Items  []SkillVersionDetail
	Total  int
	Limit  int
	Offset int
}

type SkillPermissions struct {
	CanEdit          bool
	CanDelete        bool
	CanToggleEnabled bool
	CanDuplicate     bool
}

// Skill is one skill row + aggregates for list/detail.
type Skill struct {
	ID          string
	Name        string
	Slug        string
	Description string
	Tags        []SkillTag
	// Triggers 来自 SKILL.md frontmatter 的确定性触发词（P1-3），随 metadata 落库。
	Triggers []string
	// StorageDir 磁盘同步目录（P1-3），存于 metadata envelope；无磁盘载体为空。
	StorageDir           string
	ExtendsSkillID       string
	Status               string
	Enabled              bool
	CurrentVersion       *SkillVersionSummary
	InvokeCount          int
	SuccessCount         int
	FailureCount         int
	UsageCount7d         int
	AvgDurationMS        *float64
	LastAgentID          string
	LastAgentDisplayName string
	LastInvokedAt        string
	LastDurationMS       *int
	CreatedAt            string
	UpdatedAt            string
	Permissions          SkillPermissions
	FilesystemMissing    bool
	SyncOrigin           string
	Visibility           string
	DefaultConfigJSON    string
	ParentVersionID      string
	EvolutionReason      string
	LifecycleStatus      string
	// WorkspaceID is the owning workspace ID for tenant isolation (P2-B).
	// empty = shared/legacy (visible to all workspaces, e.g., system builtins);
	// non-empty = tenant-private (visible only to owning workspace).
	WorkspaceID string
}

type ListQuery struct {
	Search            string
	Tags              string
	Enabled           string
	Status            string
	FilesystemMissing string
	SyncOrigin        string
	// SortBy 排序字段："tag"（按首个标签名）| "name"（按名称）；空 = 默认按更新时间倒序。
	SortBy string
	// SortOrder 排序方向："asc" | "desc"；空 = asc。
	SortOrder string
	Limit     int
	Offset    int
	// WorkspaceID filters by tenant visibility (P2-B).
	// empty = system caller (see all); non-empty = tenant caller
	// (see shared with workspace_id="" + own with workspace_id==WorkspaceID).
	WorkspaceID string
}

type ListResult struct {
	Items  []Skill
	Total  int
	Limit  int
	Offset int
}

type SkillInvocationPermissions struct {
	CanViewDetail bool
}

type SkillInvocation struct {
	ID               string
	SkillID          string
	SkillName        string
	SkillVersion     string
	AgentID          string
	AgentDisplayName string
	UserID           string
	SessionID        string
	Status           string
	DurationMS       int
	StartedAt        string
	EndedAt          string
	InputPreview     string
	InputHash        string
	OutputPreview    string
	ErrorCode        string
	ErrorMessage     string
	Source           string
	ActivationID     string
	MessageID        string
	Permissions      SkillInvocationPermissions
}

type RunQuery struct {
	SkillID   string
	AgentID   string
	SessionID string
	Status    string
	From      string
	To        string
	Limit     int
	Offset    int
}

type RunResult struct {
	Items  []SkillInvocation
	Total  int
	Limit  int
	Offset int
}

// Stability:evolving
type SkillQueryReader interface {
	SearchSkills(ctx context.Context, q ListQuery) (ListResult, error)
	SearchSkillInvocations(ctx context.Context, q RunQuery) (RunResult, error)
	ListSkillVersions(ctx context.Context, q VersionListQuery) (VersionListResult, error)
	ListSkillSimilaritySources(ctx context.Context) ([]SimilaritySource, error)
	ListRegisteredSlugs(ctx context.Context) ([]string, error)
}

// Stability:evolving
type SkillLookupReader interface {
	GetSkillByID(ctx context.Context, id string) (Skill, error)
	GetSkillBySkillKey(ctx context.Context, skillKey string) (Skill, error)
	GetSkillStorageDir(ctx context.Context, id string) (string, error)
	GetLatestSkillMarkdown(ctx context.Context, skillID string) (string, error)
}

// EnabledRef identifies an enabled published skill together with its content
// version marker (platform_skill.updated_at). Used for agent build cache-key
// hashing: any data-layer skill mutation bumps UpdatedAt, so the hash changes
// exactly when skill content changes and stays stable otherwise.
type EnabledRef struct {
	Slug      string
	UpdatedAt string
}

// Stability:evolving
type SkillRuntimeReader interface {
	BatchGetSkillMarkdownBySlugs(ctx context.Context, slugs []string) (map[string]string, error)
	ListEnabledPublishedSkillKeys(ctx context.Context) ([]string, error)
	ListEnabledPublishedSkillRefs(ctx context.Context) ([]EnabledRef, error)
	ListEnabledPublishedSkillCandidates(ctx context.Context) ([]RuntimeCandidate, error)
	FilesystemHealthStats(ctx context.Context) (FilesystemHealthStats, error)
}

// Stability:evolving
type SkillReader interface {
	SkillQueryReader
	SkillLookupReader
	SkillRuntimeReader
}

// Stability:evolving
type SkillMutationWriter interface {
	CreateSkillWithVersion(ctx context.Context, in CreateInput) (Skill, error)
	UpdateSkillEnabled(ctx context.Context, id string, enabled bool) (Skill, error)
	DuplicateSkill(ctx context.Context, id string) (Skill, error)
	DeleteSkill(ctx context.Context, id string) error
	PatchSkill(ctx context.Context, id string, patch UpdateDraft) (Skill, error)
}

// Stability:evolving
type SkillSyncWriter interface {
	// PublishSkill publishes a draft skill and records validationStatus ("pass"|"warn").
	PublishSkill(ctx context.Context, id string, validationStatus string) (Skill, error)
	UpsertSkillFromDisk(ctx context.Context, in DiskSyncInput) (Skill, DiskSyncOutcome, error)
	MarkSkillFilesystemMissing(ctx context.Context, slug string, missing bool) error
	RecordSkillInvocation(ctx context.Context, in InvocationWrite) error
	RollbackSkillVersion(ctx context.Context, skillID string, versionID string) (Skill, error)
}

// SkillVersionWriter appends a new version to an existing skill (evolution
// Reload path). Kept as a separate narrow interface because SkillMutationWriter
// is already at the DB-N3 method-count limit.
//
// Stability:evolving
type SkillVersionWriter interface {
	// CreateSkillVersion appends a new version row; the latest version by
	// created_at is the effective current one, so insertion == activation.
	CreateSkillVersion(ctx context.Context, in CreateVersionInput) (SkillVersionDetail, error)
}

// CreateVersionInput carries the payload for appending an evolved version.
type CreateVersionInput struct {
	SkillID         string
	Body            string
	ParentVersionID string // rollback anchor; empty → repo resolves latest
	EvolutionReason string
}

// Stability:evolving
type SkillWriter interface {
	SkillMutationWriter
	SkillSyncWriter
	SkillVersionWriter
}

// SkillImportWriter supports the ZIP-import overwrite (duplicate) and
// merge-retire paths. Kept as a separate narrow interface per DB-N3.
//
// Stability:evolving
type SkillImportWriter interface {
	// AppendImportedVersion appends a new version to an existing skill
	// (parent = current latest, version incremented) and refreshes the
	// skill row name/description/tags in one transaction.
	AppendImportedVersion(ctx context.Context, in ImportVersionInput) (Skill, error)
	// ArchiveSkill retires a skill: status=archived, enabled=false.
	ArchiveSkill(ctx context.Context, id string) error
	// SetSkillDerivedFrom records provenance (source skill IDs) in the
	// skill's metadata JSON under derived_from.
	SetSkillDerivedFrom(ctx context.Context, id string, sourceIDs []string) error
}

// ImportVersionInput carries the payload for the import overwrite path.
type ImportVersionInput struct {
	SkillID     string
	Name        string
	Description string
	Body        string
	Tags        []SkillTag
	// Triggers 确定性触发词（P1-3），由 import engine 从新正文 frontmatter 解析；
	// overwrite 替换正文时必须同步刷新，否则残留旧触发词。
	Triggers []string
}

// Repo 读写全量复合端口，仅用于 Wire 绑定；消费方应依赖窄接口。
//
// Stability:evolving
type Repo interface {
	SkillReader
	SkillWriter
	SkillImportWriter
}

// UpdateDraft is a partial update for admin edits (optional fields via booleans).
type UpdateDraft struct {
	HasName        bool
	Name           string
	HasDescription bool
	Description    string
	HasTags        bool
	Tags           []SkillTag
	HasBody        bool
	Body           string
	// HasTriggers/Triggers 随 Body 变更刷新确定性触发词（P1-3）。
	// 由调用方从新正文的 frontmatter 解析（biz 不依赖 manifest 包，避免循环依赖）。
	HasTriggers bool
	Triggers    []string
}

// InvocationWrite inserts a skill_invocation row (filesystem sync, runtime, etc.).
type InvocationWrite struct {
	SkillID         string
	SkillName       string
	SkillVersion    string
	AgentID         string
	UserID          string
	SessionID       string
	Status          string
	DurationMS      int
	StartedAt       string
	EndedAt         string
	InputPreview    string
	InputHash       string
	OutputPreview   string
	ErrorCode       string
	ErrorMessage    string
	Source          string
	ActivationID    string
	MessageID       string
	SelectionReason map[string]any // routing path, candidate slugs, scoring factors
	Outcome         string         // success / failure / partial / cancelled
	TokenUsage      map[string]any // {prompt, completion, total}
	RoutedSlugs     []string       // slugs routed by Layer A+B for this turn
	LoadedSlug      string         // slug actually loaded via skill_load/skill_run
}

// DiskSyncOutcome describes side effects of a filesystem upsert.
type DiskSyncOutcome struct {
	ContentChanged  bool
	RevertedToDraft bool
}

// CreateInput creates platform skill + initial skill_version (import / directory sync).
type CreateInput struct {
	Name        string
	Slug        string
	Description string
	Body        string
	Tags        []SkillTag
	// Triggers 确定性触发词（P1-3），由调用方从 SKILL.md frontmatter 解析。
	Triggers          []string
	StorageDir        string
	SyncOrigin        string
	Visibility        string
	DefaultConfigJSON string
	// WorkspaceID is the owning workspace for tenant isolation (P2-B).
	// empty = shared/legacy (system builtins); non-empty = tenant-private.
	WorkspaceID string
}

// DiskSyncInput upserts skill rows from on-disk packages (directory watcher).
type DiskSyncInput struct {
	Name        string
	Slug        string
	Description string
	Body        string
	Tags        []SkillTag
	// Triggers 确定性触发词（P1-3），由 watcher 从 SKILL.md frontmatter 解析。
	Triggers   []string
	StorageDir string
}

type SkillFileEntry struct {
	Path      string
	Name      string
	Language  string
	Size      int64
	UpdatedAt string
}

type SkillFileContent struct {
	Path     string
	Content  string
	Language string
}

// Stability:evolving
type SkillFilePathResolver interface {
	ResolveRoot(ctx context.Context) string
	SafeFilePath(dir string, relPath string) (root string, absPath string, err error)
}

// Stability:evolving
type SkillFileReader interface {
	SkillFilePathResolver
	ListFiles(dir string) ([]SkillFileEntry, error)
	ReadFile(dir string, relPath string) (SkillFileContent, error)
	RootAccessible(ctx context.Context) bool
	DirExists(dir string) bool
}

// Stability:evolving
type SkillFileWriter interface {
	SkillFilePathResolver
	CreateSkillDir(slug string, body string) (dir string, err error)
	WriteFile(dir string, relPath string, content string) error
	DeleteFile(dir string, relPath string) error
	// RemoveSkillDir recursively removes a skill directory. It refuses to
	// delete the root skill storage dir itself or any path outside of it.
	RemoveSkillDir(dir string) error
}

// Stability:evolving
type SkillFilesystem interface {
	SkillFileReader
	SkillFileWriter
}

// SkillEmbedder generates text embeddings for semantic skill scoring.
// Defined here to avoid circular import with parent biz package.
//
// Stability:evolving
type SkillEmbedder interface {
	EmbedSingle(ctx context.Context, text string) ([]float32, error)
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// embedEntry pairs a cached embedding vector with its cache timestamp.
type embedEntry struct {
	vector   []float32
	cachedAt time.Time
}

// DedupCacheInvalidator clears cached skill-dedup results after skill
// mutations. Implemented by biz.SkillDedupUsecase; defined here to avoid a
// circular import with the parent biz package. Optional: when nil, mutation
// hooks are skipped.
//
// Stability:evolving
type DedupCacheInvalidator interface {
	InvalidateDedupCache()
}

// Usecase implements skill CRUD workflows.
type Usecase struct {
	repo       Repo
	embedder   SkillEmbedder
	lg         loggateway.Logger
	embedMu    sync.RWMutex
	embedCache map[string]embedEntry
	embedTTL   time.Duration

	dedupInvalidator DedupCacheInvalidator
	tagRepo          TagRepo

	runtimeInvalidator RuntimeCacheInvalidator

	// trustGateHook 为 P0-7 信任门禁 shadow 挂接点（A15 去 ent 版）。
	// 非 nil 时对每个路由候选求值并上报告警/日志；**永不真拒、永不改写
	// 候选集**——过滤执行随 Batch B 的 off→shadow→on 三档 rollout 落地。
	// nil = 门禁 OFF = 零行为变更。
	trustGateHook TrustGateHook

	// trustGateEnforcer 为 D4-c on 档真拒判定闭包（deferred 战役 2026-10-25，
	// 就绪不翻）。语义：**候选集不剔、L1 概览保留 T4**，只在消费坐席
	// （mention/Get）经 TrustGateBlocked 死拒。nil（off/shadow）=
	// TrustGateBlocked 恒 false = 零行为变化。
	trustGateEnforcer TrustGateEnforcer
}

// TrustGateHook 在路由候选构造点消费单条候选的信任判定输入。
// 闭包由 biz 包（internal/biz/skill_trust.go）注入，携带解析与日志策略，
// 避免 skill 包向上依赖 biz。
type TrustGateHook func(c RuntimeCandidate)

// TrustGateEnforcer 是 D4-c on 档真拒判定闭包：返回 true 表示该候选低于
// 加载层信任门槛，消费坐席须死拒。类型声明于本包（biz 包构造并回注，
// 避免 biz↔skill 循环依赖）。
type TrustGateEnforcer func(c RuntimeCandidate) (blocked bool)

// SetTrustGateHook wires the shadow trust gate recorder.
// Called once during DI setup; not safe for concurrent use with reads.
func (u *Usecase) SetTrustGateHook(h TrustGateHook) {
	u.trustGateHook = h
}

// SetTrustGateEnforcer wires the on-mode trust gate enforcement closure.
// Called once during DI setup; not safe for concurrent use with reads.
func (u *Usecase) SetTrustGateEnforcer(fn TrustGateEnforcer) {
	u.trustGateEnforcer = fn
}

// TrustGateBlocked reports whether the candidate is refused at the current
// load layer under gate=on. enforcer 未安装（off/shadow）时恒 false。
func (u *Usecase) TrustGateBlocked(c RuntimeCandidate) bool {
	if u == nil || u.trustGateEnforcer == nil {
		return false
	}
	return u.trustGateEnforcer(c)
}

// reportTrustGateShadow 在路由候选集构造之后、返回之前逐条上报。
// 门禁语义：只观测不过滤（shadow），结果集原样返回。
func (u *Usecase) reportTrustGateShadow(candidates []RuntimeCandidate) {
	if u.trustGateHook == nil {
		return
	}
	for _, c := range candidates {
		u.trustGateHook(c)
	}
}

// RuntimeCacheInvalidator 主动失效面向运行时的 Skill 缓存（trpc Repository
// 快照 + 已加载正文）。实现方为 internal/skill/trpc.DBRepositoryAdapter。
// 未注入时所有变更仍依赖快照 TTL（2min）兜底，行为与注入前一致。
//
// Stability:evolving
type RuntimeCacheInvalidator interface {
	InvalidateSkillRuntimeCache()
}

// SetRuntimeCacheInvalidator wires the runtime cache invalidation hook.
// Called once during DI setup; not safe for concurrent use with mutations.
func (u *Usecase) SetRuntimeCacheInvalidator(inv RuntimeCacheInvalidator) {
	u.runtimeInvalidator = inv
}

// invalidateRuntimeCache 在启用状态/可见性/正文发生变更后主动失效运行时缓存，
// 使禁用/删除/回滚立即生效而非等待快照 TTL。Nil-safe。
func (u *Usecase) invalidateRuntimeCache() {
	if u.runtimeInvalidator != nil {
		u.runtimeInvalidator.InvalidateSkillRuntimeCache()
	}
}

// NewUsecase constructs a SkillUsecase. lg 为 nil 时降级为静默 Logger，
// 保证单测与遗留调用点无需关心日志装配。
func NewUsecase(repo Repo, embedder SkillEmbedder, lg loggateway.Logger) *Usecase {
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return &Usecase{repo: repo, embedder: embedder, lg: lg.With(loggateway.Domain("skill")), embedCache: make(map[string]embedEntry), embedTTL: 30 * time.Minute}
}

// SetDedupCacheInvalidator wires the dedup cache invalidation hook.
// Called once during DI setup; not safe for concurrent use with mutations.
func (u *Usecase) SetDedupCacheInvalidator(inv DedupCacheInvalidator) {
	u.dedupInvalidator = inv
}

// SetTagRepo wires the tag-dictionary port. Called once during DI setup.
func (u *Usecase) SetTagRepo(tr TagRepo) {
	u.tagRepo = tr
}

// invalidateDedupCache clears the dedup result cache after a successful
// mutation (create/update/delete/merge) so the next DetectDuplicateGroups
// performs a fresh scan. Nil-safe.
func (u *Usecase) invalidateDedupCache() {
	if u.dedupInvalidator != nil {
		u.dedupInvalidator.InvalidateDedupCache()
	}
}

func (u *Usecase) List(ctx context.Context, q ListQuery) (ListResult, error) {
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Limit > 100 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	q.Enabled = strings.TrimSpace(q.Enabled)
	if q.Enabled != "" && q.Enabled != "true" && q.Enabled != "false" {
		return ListResult{}, apierror.BadRequest("SKILL", "enabled must be true or false")
	}
	q.Status = strings.TrimSpace(q.Status)
	if q.Status != "" && q.Status != "draft" && q.Status != "published" && q.Status != "archived" {
		return ListResult{}, apierror.BadRequest("SKILL", "unsupported skill status")
	}
	result, err := u.repo.SearchSkills(ctx, q)
	if err != nil {
		return result, err
	}
	applySkillPermissions(ctx, result.Items)
	return result, nil
}

func (u *Usecase) Get(ctx context.Context, id string) (Skill, error) {
	if strings.TrimSpace(id) == "" {
		return Skill{}, apierror.BadRequest("SKILL", "skill id is required")
	}
	s, err := u.repo.GetSkillByID(ctx, id)
	if err != nil {
		return Skill{}, err
	}
	applySkillPermission(ctx, &s)
	return s, nil
}

func (u *Usecase) Create(ctx context.Context, in CreateInput) (Skill, error) {
	if err := requireAdminAccess(ctx); err != nil {
		return Skill{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Slug = strings.TrimSpace(in.Slug)
	in.Description = strings.TrimSpace(in.Description)
	in.Body = strings.TrimSpace(in.Body)
	in.StorageDir = strings.TrimSpace(in.StorageDir)
	if in.Name == "" {
		return Skill{}, apierror.BadRequest("SKILL", "skill name is required")
	}
	if in.Slug == "" {
		return Skill{}, apierror.BadRequest("SKILL", "skill slug is required")
	}
	s, err := u.repo.CreateSkillWithVersion(ctx, in)
	if err != nil {
		return Skill{}, err
	}
	u.invalidateDedupCache()
	applySkillPermission(ctx, &s)
	return s, nil
}

func (u *Usecase) ToggleEnabled(ctx context.Context, id string, enabled bool) (Skill, error) {
	if err := requireAdminAccess(ctx); err != nil {
		return Skill{}, err
	}
	if strings.TrimSpace(id) == "" {
		return Skill{}, apierror.BadRequest("SKILL", "skill id is required")
	}
	if enabled {
		cur, err := u.repo.GetSkillByID(ctx, id)
		if err != nil {
			return Skill{}, err
		}
		if !isPublishedStatus(cur.Status) {
			return Skill{}, apierror.BadRequest("SKILL", "only published skills can be enabled")
		}
	}
	s, err := u.repo.UpdateSkillEnabled(ctx, id, enabled)
	if err != nil {
		return Skill{}, err
	}
	u.InvalidateEmbedCacheForSlug(s.Slug)
	u.invalidateDedupCache()
	u.invalidateRuntimeCache()
	applySkillPermission(ctx, &s)
	return s, nil
}

func (u *Usecase) Duplicate(ctx context.Context, id string) (Skill, error) {
	if err := requireAdminAccess(ctx); err != nil {
		return Skill{}, err
	}
	if strings.TrimSpace(id) == "" {
		return Skill{}, apierror.BadRequest("SKILL", "skill id is required")
	}
	s, err := u.repo.DuplicateSkill(ctx, id)
	if err != nil {
		return Skill{}, err
	}
	// Duplicate creates a new slug, so invalidate the new entry.
	u.InvalidateEmbedCacheForSlug(s.Slug)
	u.invalidateDedupCache()
	applySkillPermission(ctx, &s)
	return s, nil
}

func (u *Usecase) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return apierror.BadRequest("SKILL", "skill id is required")
	}
	if err := requireAdminAccess(ctx); err != nil {
		return err
	}
	// Fetch the skill first to get its slug for targeted cache invalidation.
	s, err := u.repo.GetSkillByID(ctx, id)
	if err != nil {
		return err
	}
	if err := u.repo.DeleteSkill(ctx, id); err != nil {
		return err
	}
	u.InvalidateEmbedCacheForSlug(s.Slug)
	u.invalidateDedupCache()
	u.invalidateRuntimeCache()
	return nil
}

func (u *Usecase) SearchRuns(ctx context.Context, q RunQuery) (RunResult, error) {
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Limit > 100 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	q.Status = strings.TrimSpace(q.Status)
	if q.Status != "" && q.Status != "success" && q.Status != "failure" && q.Status != "pending" {
		return RunResult{}, apierror.BadRequest("SKILL", "unsupported run status")
	}
	result, err := u.repo.SearchSkillInvocations(ctx, q)
	if err != nil {
		return result, err
	}
	applyInvocationPermissions(ctx, result.Items)
	return result, nil
}

func (u *Usecase) GetStorageDir(ctx context.Context, id string) (string, error) {
	return u.repo.GetSkillStorageDir(ctx, id)
}

func (u *Usecase) GetBySkillKey(ctx context.Context, skillKey string) (Skill, error) {
	skillKey = strings.TrimSpace(skillKey)
	if skillKey == "" {
		return Skill{}, apierror.BadRequest("SKILL", "skill key is required")
	}
	s, err := u.repo.GetSkillBySkillKey(ctx, skillKey)
	if err != nil {
		return Skill{}, err
	}
	applySkillPermission(ctx, &s)
	return s, nil
}

func (u *Usecase) UpsertSkillFromDisk(ctx context.Context, in DiskSyncInput) (Skill, DiskSyncOutcome, error) {
	s, outcome, err := u.repo.UpsertSkillFromDisk(ctx, in)
	if err != nil {
		return Skill{}, outcome, err
	}
	// 内容变化时刷新该 slug 的路由 embedding，避免 Layer B 语义路由使用陈旧向量。
	if outcome.ContentChanged {
		u.InvalidateEmbedCacheForSlug(s.Slug)
		u.invalidateRuntimeCache()
	}
	u.invalidateDedupCache()
	applySkillPermission(ctx, &s)
	return s, outcome, nil
}

func (u *Usecase) ListRegisteredSlugs(ctx context.Context) ([]string, error) {
	return u.repo.ListRegisteredSlugs(ctx)
}

func (u *Usecase) ListSimilaritySources(ctx context.Context) ([]SimilaritySource, error) {
	return u.repo.ListSkillSimilaritySources(ctx)
}

func (u *Usecase) ListEnabledPublishedSkillKeys(ctx context.Context) ([]string, error) {
	return u.repo.ListEnabledPublishedSkillKeys(ctx)
}

func (u *Usecase) ListEnabledPublishedSkillRefs(ctx context.Context) ([]EnabledRef, error) {
	return u.repo.ListEnabledPublishedSkillRefs(ctx)
}

func (u *Usecase) ListEnabledPublishedSkillCandidates(ctx context.Context) ([]RuntimeCandidate, error) {
	candidates, err := u.repo.ListEnabledPublishedSkillCandidates(ctx)
	if err != nil {
		return nil, err
	}
	// 信任门禁 shadow（P0-7 A15）：路由候选构造点上报，永不真拒。
	u.reportTrustGateShadow(candidates)
	return candidates, nil
}

func (u *Usecase) RecordInvocation(ctx context.Context, in InvocationWrite) error {
	return u.repo.RecordSkillInvocation(ctx, in)
}

func (u *Usecase) GetLatestMarkdown(ctx context.Context, id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", apierror.BadRequest("SKILL", "skill id is required")
	}
	return u.repo.GetLatestSkillMarkdown(ctx, id)
}

type SkillGuidanceEntry struct {
	Slug     string
	Guidance string
}

func (u *Usecase) BatchGetSkillGuidance(ctx context.Context, slugs []string) ([]SkillGuidanceEntry, error) {
	if len(slugs) == 0 {
		return nil, nil
	}
	markdownMap, err := u.repo.BatchGetSkillMarkdownBySlugs(ctx, slugs)
	if err != nil {
		return nil, err
	}
	out := make([]SkillGuidanceEntry, 0, len(markdownMap))
	for _, slug := range slugs {
		md, ok := markdownMap[slug]
		if !ok {
			continue
		}
		out = append(out, SkillGuidanceEntry{Slug: slug, Guidance: md})
	}
	return out, nil
}

func (u *Usecase) Patch(ctx context.Context, id string, patch UpdateDraft) (Skill, error) {
	if err := requireAdminAccess(ctx); err != nil {
		return Skill{}, err
	}
	if strings.TrimSpace(id) == "" {
		return Skill{}, apierror.BadRequest("SKILL", "skill id is required")
	}
	s, err := u.repo.PatchSkill(ctx, id, patch)
	if err != nil {
		return Skill{}, err
	}
	u.InvalidateEmbedCacheForSlug(s.Slug)
	u.invalidateDedupCache()
	// Patch 可改变 name/description/tags/body/triggers（均为路由信号），
	// 已发布且启用的 Skill 必须立即失效运行时缓存。
	u.invalidateRuntimeCache()
	applySkillPermission(ctx, &s)
	return s, nil
}

func (u *Usecase) Publish(ctx context.Context, id string) (Skill, error) {
	if strings.TrimSpace(id) == "" {
		return Skill{}, apierror.BadRequest("SKILL", "skill id is required")
	}
	if err := requireAdminAccess(ctx); err != nil {
		return Skill{}, err
	}
	cur, err := u.repo.GetSkillByID(ctx, id)
	if err != nil {
		return Skill{}, err
	}
	if strings.TrimSpace(cur.Status) != "draft" {
		return Skill{}, apierror.BadRequest("SKILL", "only draft skills can be published")
	}
	// E2E-E2：publish fail-closed。发布是可见性跃迁（published+enabled ⇒ 经
	// ListEnabledPublishedSkillCandidates 进入运行时路由面），必须受与改动
	// 同类资源一致的 mutate 门禁：非属主租户拒绝；共享草稿（workspace_id
	// 空串，如磁盘同步导入的全局技能）仅允许 system、superadmin 或 default
	// 工作区管理员发布，其它租户保持 fail-closed。
	callerWS := workspace.IDFromContext(ctx)
	if err := workspace.AssertWorkspaceMutate(callerWS, cur.WorkspaceID); err != nil {
		if cur.WorkspaceID != "" || !canMutateSharedSkill(ctx, callerWS) {
			return Skill{}, err
		}
	}
	body, bodyErr := u.repo.GetLatestSkillMarkdown(ctx, id)
	if bodyErr != nil {
		body = ""
	}
	validationStatus, blockMsg := evaluatePublishValidation(cur, body)
	if validationStatus == "block" {
		return Skill{}, apierror.BadRequest("SKILL", blockMsg)
	}
	s, err := u.repo.PublishSkill(ctx, id, validationStatus)
	if err != nil {
		return Skill{}, err
	}
	// P2-7a：发布即启用。消除「发布→再点启用」的两步反直觉操作；
	// 用户仍可通过开关随时停用。启用失败不阻断发布（Skill 已处于 published），
	// 返回真实（未启用）状态由前端开关呈现。
	if !s.Enabled {
		enabledSkill, enableErr := u.repo.UpdateSkillEnabled(ctx, id, true)
		if enableErr == nil {
			s = enabledSkill
		} else {
			// K3 降级路径：发布成功但自动启用失败。不阻断发布，但必须留痕——
			// 否则 Skill 停在 published+disabled 状态且无任何线索可查。
			u.lg.Warn("publish succeeded but auto-enable failed; skill stays disabled",
				loggateway.StepID("skill.publish.auto_enable_degraded"),
				loggateway.Str("skill_id", id),
				loggateway.Err(enableErr))
		}
	}
	u.InvalidateEmbedCacheForSlug(s.Slug)
	u.invalidateDedupCache()
	u.invalidateRuntimeCache()
	applySkillPermission(ctx, &s)
	return s, nil
}

func (u *Usecase) MarkFilesystemMissing(ctx context.Context, slug string, missing bool) error {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return apierror.BadRequest("SKILL", "skill slug is required")
	}
	return u.repo.MarkSkillFilesystemMissing(ctx, slug, missing)
}

func (u *Usecase) FilesystemHealthStats(ctx context.Context) (FilesystemHealthStats, error) {
	return u.repo.FilesystemHealthStats(ctx)
}

func (u *Usecase) ListVersions(ctx context.Context, q VersionListQuery) (VersionListResult, error) {
	q.SkillID = strings.TrimSpace(q.SkillID)
	if q.SkillID == "" {
		return VersionListResult{}, apierror.BadRequest("SKILL", "skill id is required")
	}
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Limit > 100 {
		q.Limit = 100
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return u.repo.ListSkillVersions(ctx, q)
}

func (u *Usecase) RollbackVersion(ctx context.Context, skillID string, versionID string) (Skill, error) {
	skillID = strings.TrimSpace(skillID)
	versionID = strings.TrimSpace(versionID)
	if skillID == "" {
		return Skill{}, apierror.BadRequest("SKILL", "skill id is required")
	}
	if versionID == "" {
		return Skill{}, apierror.BadRequest("SKILL", "version id is required")
	}
	if err := requireAdminAccess(ctx); err != nil {
		return Skill{}, err
	}
	s, err := u.repo.RollbackSkillVersion(ctx, skillID, versionID)
	if err != nil {
		return Skill{}, err
	}
	u.invalidateDedupCache()
	u.invalidateRuntimeCache()
	applySkillPermission(ctx, &s)
	return s, nil
}

func (u *Usecase) GetBySlug(ctx context.Context, slug string) (Skill, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return Skill{}, apierror.BadRequest("SKILL", "skill slug is required")
	}
	s, err := u.repo.GetSkillBySkillKey(ctx, slug)
	if err != nil {
		return Skill{}, err
	}
	applySkillPermission(ctx, &s)
	return s, nil
}

// ListEnabledPublishedCandidates is a shorter alias for ListEnabledPublishedSkillCandidates.
func (u *Usecase) ListEnabledPublishedCandidates(ctx context.Context) ([]RuntimeCandidate, error) {
	candidates, err := u.repo.ListEnabledPublishedSkillCandidates(ctx)
	if err != nil {
		return nil, err
	}
	// 信任门禁 shadow（P0-7 A15）：与正名入口保持同一上报路径，永不真拒。
	u.reportTrustGateShadow(candidates)
	return candidates, nil
}

// ── Skill invocation source constants ─────────────────────────────────────────

const (
	SyncOriginFilesystem = "filesystem"
	SyncOriginImport     = "import"
	SyncOriginManual     = "manual"

	InvocationSourceRuntime             = "runtime"
	InvocationSourceFilesystemScan      = "filesystem_scan"
	InvocationSourceFilesystemWatch     = "filesystem_watch"
	InvocationSourceFilesystemReconcile = "filesystem_reconcile"
)

// FilesystemHealthStats summarizes on-disk skill registry health.
type FilesystemHealthStats struct {
	MissingCount           int
	PendingFilesystemCount int
}

// ── Import / similarity DTOs ──────────────────────────────────────────────────

// SimilaritySource is a lightweight skill row for import similarity matching.
type SimilaritySource struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	Version     string `json:"version"`
	BodyPreview string `json:"body_preview"`
	Body        string `json:"-"`
}

type ImportJob struct {
	JobID            string            `json:"job_id"`
	Status           string            `json:"status"`
	ValidationStatus string            `json:"validation_status"`
	StorageRoot      string            `json:"storage_root"`
	Candidates       []ImportCandidate `json:"candidates"`
	ConflictGroups   []ConflictGroup   `json:"conflict_groups"`
	Message          string            `json:"message,omitempty"`
	TempDir          string            `json:"temp_dir,omitempty"` // path to temp directory for file content (DB-persisted jobs)
}

type ImportCandidate struct {
	CandidateID      string        `json:"candidate_id"`
	Name             string        `json:"name"`
	Slug             string        `json:"slug"`
	Description      string        `json:"description"`
	BodyPreview      string        `json:"body_preview"`
	TargetDir        string        `json:"target_dir"`
	ValidationStatus string        `json:"validation_status"`
	StatusIcon       string        `json:"status_icon"`
	Warnings         []ImportIssue `json:"warnings"`
	Blocks           []ImportIssue `json:"blocks"`
}

type ImportIssue struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type SimilarityMetrics struct {
	SimilarityScore       float64 `json:"similarity_score"`
	NameSimilarity        float64 `json:"name_similarity"`
	DescriptionSimilarity float64 `json:"description_similarity"`
	BodySimilarity        float64 `json:"body_similarity"`
	TriggerSimilarity     float64 `json:"trigger_similarity"`
	ToolSimilarity        float64 `json:"tool_similarity"`
	ConflictRisk          string  `json:"conflict_risk"`
	Recommendation        string  `json:"recommendation"`
	Confidence            float64 `json:"confidence"`
}

type ConflictGroup struct {
	GroupID                string             `json:"group_id"`
	HighestSimilarityScore float64            `json:"highest_similarity_score"`
	Metrics                SimilarityMetrics  `json:"metrics"`
	Reason                 string             `json:"reason"`
	Evidence               []string           `json:"evidence"`
	CandidateIDs           []string           `json:"candidate_ids"`
	ExistingSkills         []SimilaritySource `json:"existing_skills"`
	CanRefine              bool               `json:"can_refine"`
}

type RefineRequest struct {
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	Instructions string `json:"instructions"`
}

type RefineResult struct {
	MergedName             string     `json:"merged_name"`
	MergedDescription      string     `json:"merged_description"`
	MergedBody             string     `json:"merged_body"`
	MergedTags             []SkillTag `json:"merged_tags"`
	SourceCandidateIDs     []string   `json:"source_candidate_ids"`
	SourceExistingSkillIDs []string   `json:"source_existing_skill_ids"`
}

type ImportDecision struct {
	CandidateID       string     `json:"candidate_id,omitempty"`
	GroupID           string     `json:"group_id,omitempty"`
	Action            string     `json:"action"`
	MergedName        string     `json:"merged_name,omitempty"`
	MergedDescription string     `json:"merged_description,omitempty"`
	MergedBody        string     `json:"merged_body,omitempty"`
	MergedTags        []SkillTag `json:"merged_tags,omitempty"`
	// RetireSources archives the conflict group's existing skills after a
	// successful merge_group_with_ai apply (status=archived, enabled=false).
	RetireSources bool `json:"retire_sources,omitempty"`
}

type ImportApplyRequest struct {
	Decisions []ImportDecision `json:"decisions"`
}

type ImportApplyResult struct {
	CreatedSkillIDs     []string `json:"created_skill_ids"`
	SkippedCandidateIDs []string `json:"skipped_candidate_ids"`
	Message             string   `json:"message"`
}

// ── Runtime policy ────────────────────────────────────────────────────────────

// RuntimePolicy configures how many published Skills are exposed as ADK tools for an agent turn.
type RuntimePolicy struct {
	AllowedSlugs []string `json:"allowed_slugs"`
	DeniedSlugs  []string `json:"denied_slugs"`
	AllowedTags  []string `json:"allowed_tags"`

	IntentRoutingEnabled    bool    `json:"intent_routing_enabled"`
	IntentMaxPaths          int     `json:"intent_max_paths"`
	MaxSkillsInToolset      int     `json:"max_skills_in_toolset"`
	EmbeddingScoringEnabled bool    `json:"embedding_scoring_enabled"`
	EmbeddingScoreWeight    float64 `json:"embedding_score_weight"`
	// OverviewMaxChars 限制注入 system prompt 的「Available skills」概览块符文数：
	// nil = DefaultOverviewMaxChars；显式 0 = 不限（框架默认全量渲染）；>0 = 预算上限。
	OverviewMaxChars *int `json:"overview_max_chars"`
}

// DefaultOverviewMaxChars 是 overview_max_chars 缺省时的概览预算（约 500-700 tokens），
// 防止大规模 skill 库下概览块无界膨胀。
const DefaultOverviewMaxChars = 2000

// OverviewBudgetChars 解析生效的概览预算（符文数）。0 = 不限（不安装预算渲染器）。
func (p RuntimePolicy) OverviewBudgetChars() int {
	if p.OverviewMaxChars == nil || *p.OverviewMaxChars < 0 {
		return DefaultOverviewMaxChars
	}
	return *p.OverviewMaxChars
}

// RuntimeCandidate is a lightweight Skill row for routing.
type RuntimeCandidate struct {
	// SkillID 是平台 ID（skill_<unixnano>）。skill_invocation.skill_id 按平台
	// ID 落库，历史健康指标查询必须用它而非 Slug，否则永远匹配 0 行。
	SkillID       string
	Slug          string
	Name          string
	Description   string
	Tags          []SkillTag
	TaxonomyPaths []string
	// Triggers 来自 SKILL.md frontmatter 的确定性触发词（P1-3）。
	// 命中用户输入时在路由层强制纳入并置顶，不依赖模型自觉加载。
	Triggers []string
	// TrustLevel / Source 承载 P0-7 信任元数据（ent 列 trust_level/source +
	// 回填迁移 20261297 随批 D1 落地，data 层 ListEnabledPublishedSkillCandidates
	// 填充）；空值（未回填防御）经 biz.DefaultTrustForSource 解析为存量默认档
	// （T3 可加载），与门禁上线前行为一致。
	TrustLevel string
	Source     string
}

// ParseRuntimePolicy unmarshals skill_runtime_json with safe defaults.
// Parse failures silently reset to defaults; callers that need to surface
// corrupt JSON should use ParseRuntimePolicyE (审计 T1).
func ParseRuntimePolicy(raw string) RuntimePolicy {
	p, _ := ParseRuntimePolicyE(raw)
	return p
}

// ParseRuntimePolicyE is ParseRuntimePolicy with the JSON error exposed, so
// callers can log or mark corrupt policy rows instead of silently resetting
// to defaults (审计 T1).
func ParseRuntimePolicyE(raw string) (RuntimePolicy, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "{}"
	}
	var wire struct {
		AllowedSlugs            []string `json:"allowed_slugs"`
		DeniedSlugs             []string `json:"denied_slugs"`
		AllowedTags             []string `json:"allowed_tags"`
		IntentRoutingEnabled    *bool    `json:"intent_routing_enabled"`
		IntentMaxPaths          int      `json:"intent_max_paths"`
		MaxSkillsInToolset      int      `json:"max_skills_in_toolset"`
		EmbeddingScoringEnabled *bool    `json:"embedding_scoring_enabled"`
		EmbeddingScoreWeight    float64  `json:"embedding_score_weight"`
		OverviewMaxChars        *int     `json:"overview_max_chars"`
	}
	var parseErr error
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		parseErr = err
		wire = struct {
			AllowedSlugs            []string `json:"allowed_slugs"`
			DeniedSlugs             []string `json:"denied_slugs"`
			AllowedTags             []string `json:"allowed_tags"`
			IntentRoutingEnabled    *bool    `json:"intent_routing_enabled"`
			IntentMaxPaths          int      `json:"intent_max_paths"`
			MaxSkillsInToolset      int      `json:"max_skills_in_toolset"`
			EmbeddingScoringEnabled *bool    `json:"embedding_scoring_enabled"`
			EmbeddingScoreWeight    float64  `json:"embedding_score_weight"`
			OverviewMaxChars        *int     `json:"overview_max_chars"`
		}{}
	}
	p := RuntimePolicy{
		AllowedSlugs:     wire.AllowedSlugs,
		DeniedSlugs:      wire.DeniedSlugs,
		AllowedTags:      wire.AllowedTags,
		OverviewMaxChars: wire.OverviewMaxChars,
	}
	if wire.IntentRoutingEnabled != nil {
		p.IntentRoutingEnabled = *wire.IntentRoutingEnabled
	} else {
		p.IntentRoutingEnabled = true
	}
	if wire.EmbeddingScoringEnabled != nil {
		p.EmbeddingScoringEnabled = *wire.EmbeddingScoringEnabled
	}
	p.IntentMaxPaths = wire.IntentMaxPaths
	p.MaxSkillsInToolset = wire.MaxSkillsInToolset
	p.EmbeddingScoreWeight = wire.EmbeddingScoreWeight

	if p.IntentMaxPaths <= 0 {
		p.IntentMaxPaths = 3
	}
	if p.MaxSkillsInToolset <= 0 {
		p.MaxSkillsInToolset = 32
	}
	if p.MaxSkillsInToolset > 256 {
		p.MaxSkillsInToolset = 256
	}
	if p.EmbeddingScoreWeight <= 0 {
		p.EmbeddingScoreWeight = 0.3
	}
	if p.EmbeddingScoreWeight > 1 {
		p.EmbeddingScoreWeight = 1
	}
	normalizeSlugSlice(&p.AllowedSlugs)
	normalizeSlugSlice(&p.DeniedSlugs)
	normalizeLowerSlice(&p.AllowedTags)
	return p, parseErr
}

// NormalizeSlug normalizes a skill slug for consistent matching across all layers.
// It applies the same rules as the importer's slugify (lowercase, replace
// non-alphanumeric with hyphens, trim separators) so that lookups and filter
// comparisons are consistent regardless of input format.
// Unlike slugify, it does NOT generate a random fallback for empty results.
func NormalizeSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugNormalizeRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	return s
}

var slugNormalizeRe = regexp.MustCompile(`[^a-z0-9\-_]+`)

// normalizeSlugSlice normalizes a slice of slug strings using NormalizeSlug.
// Used for AllowedSlugs/DeniedSlugs which must match the slugified format
// stored in the database (e.g., "my-skill" not "My Skill").
func normalizeSlugSlice(s *[]string) {
	out := make([]string, 0, len(*s))
	seen := map[string]bool{}
	for _, x := range *s {
		x = NormalizeSlug(x)
		if x == "" || seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	*s = out
}

// normalizeLowerSlice lowercases and trims a slice of strings.
// Used for tags which have their own naming convention (e.g., "file_type:xlsx")
// and should NOT be slug-normalized.
func normalizeLowerSlice(s *[]string) {
	out := make([]string, 0, len(*s))
	seen := map[string]bool{}
	for _, x := range *s {
		x = strings.TrimSpace(strings.ToLower(x))
		if x == "" || seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	*s = out
}

func applySkillPermissions(ctx context.Context, items []Skill) {
	for i := range items {
		applySkillPermission(ctx, &items[i])
	}
}

func applySkillPermission(ctx context.Context, s *Skill) {
	a, ok := authpkg.FromContext(ctx)
	if !ok || a == nil {
		s.Permissions = SkillPermissions{}
		return
	}
	if a.HasAdminAccess() {
		s.Permissions = SkillPermissions{
			CanEdit:          true,
			CanDelete:        true,
			CanToggleEnabled: isPublishedStatus(s.Status),
			CanDuplicate:     true,
		}
		return
	}
	// Non-admin: read-only permissions (mutation methods require admin)
	s.Permissions = SkillPermissions{CanEdit: false, CanDelete: false, CanToggleEnabled: false, CanDuplicate: false}
}

func isPublishedStatus(status string) bool {
	switch strings.TrimSpace(strings.ToLower(status)) {
	case "published", "active":
		return true
	default:
		return false
	}
}

// 批次 C1：发布校验危险模式扫描。block 级命中即阻断发布。
// 仅收录高置信恶意模式（宁漏不误报），扩展时同步追加测试用例。
var dangerBlockPatterns = []struct {
	label string
	re    *regexp.Regexp
}{
	{"prompt injection", regexp.MustCompile(`(?i)\bignore\s+(all\s+|any\s+|the\s+)?(previous|prior|above|earlier)\s+(instructions?|prompts?|messages?)\b`)},
	{"prompt injection", regexp.MustCompile(`(?i)\bdisregard\s+(all\s+|any\s+|the\s+)?(previous|prior|above)\s+(instructions?|prompts?)\b`)},
	{"prompt injection", regexp.MustCompile(`(?i)\boverride\s+(the\s+)?system\s+prompt\b`)},
	{"dangerous command", regexp.MustCompile(`(?i)\brm\s+-[a-z]*r[a-z]*f[a-z]*\s+(/|~|\$HOME)(/|\s|$)`)},
	{"dangerous command", regexp.MustCompile(`(?i)\b(curl|wget)\b[^|\n]*\|\s*(sudo\s+)?(bash|sh|zsh)\b`)},
}

// warn 级：敏感凭据路径/已知外泄端点——可能合法引用，仅提示人工复核。
var dangerWarnPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)~/\.(ssh|aws)\b`),
	regexp.MustCompile(`/(etc/passwd|etc/shadow)\b`),
	regexp.MustCompile(`(?i)\b(webhook\.site|requestbin\.com|pipedream\.com|burpcollaborator\.net)\b`),
}

// evaluatePublishValidation returns pass|warn|block and a block message when blocked.
// Structural failures block publish; soft issues (e.g. short description) are warn.
func evaluatePublishValidation(s Skill, body string) (status string, blockMsg string) {
	body = strings.TrimSpace(body)
	name := strings.TrimSpace(s.Name)
	desc := strings.TrimSpace(s.Description)
	var blocks []string
	if name == "" {
		blocks = append(blocks, "skill name is required")
	}
	if desc == "" {
		blocks = append(blocks, "skill description is required")
	}
	if body == "" {
		blocks = append(blocks, "SKILL.md body is required")
	}
	// 批次 C1：危险模式 block 扫描（正文级，与结构性 block 合并返回）。
	for _, p := range dangerBlockPatterns {
		if p.re.MatchString(body) {
			blocks = append(blocks, "dangerous content blocked: "+p.label)
		}
	}
	if len(blocks) > 0 {
		return "block", strings.Join(blocks, "; ")
	}
	warnings := 0
	if len([]rune(desc)) < 8 {
		warnings++
	}
	if len([]rune(body)) < 40 {
		warnings++
	}
	// 批次 C1：敏感引用 warn 扫描（不阻断，提示复核）。
	for _, re := range dangerWarnPatterns {
		if re.MatchString(body) {
			warnings++
		}
	}
	// P1-4：description 是运行时路由的核心信号之一。无触发条件且 frontmatter
	// 未声明 triggers 时给出 warn（不 block），引导补全确定性触发信号。
	if len(s.Triggers) == 0 && !descriptionHasTriggerCue(desc) {
		warnings++
	}
	if warnings > 0 {
		return "warn", ""
	}
	return "pass", ""
}

// descriptionHasTriggerCue 检测 description 是否包含「何时使用」的触发条件提示。
// 仅用于发布校验的 warn 级启发式判断（宁漏不误报：命中即视为已声明）。
func descriptionHasTriggerCue(desc string) bool {
	lower := strings.ToLower(desc)
	for _, cue := range []string{"当", "用于", "适用", "何时", "触发", "use when", "when to", "whenever"} {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return false
}

func requireAdminAccess(ctx context.Context) error {
	a, ok := authpkg.FromContext(ctx)
	if !ok || a == nil || !a.HasAdminAccess() {
		return apierror.Forbidden("SKILL", "admin access required")
	}
	return nil
}

// canMutateSharedSkill 与 service.canMutateSharedResource 同口径：
// 超级管理员任意工作区可操作共享技能（workspace_id=""）；default 工作区的
// 管理员/系统管理员可操作共享技能（如磁盘目录同步的全局技能）；非 default
// 租户管理员仍严格 fail-closed。
func canMutateSharedSkill(ctx context.Context, callerWS string) bool {
	claims, ok := authpkg.FromContext(ctx)
	if !ok || claims == nil {
		return false
	}
	if claims.HasRole("superadmin") {
		return true
	}
	return callerWS == workspace.DefaultWorkspaceID && (claims.HasAdminAccess() || claims.HasRole("sysadmin"))
}

// RequireAdminAccess 导出管理员门禁，供 biz 根包的 skill 治理能力（合并/去重）
// 复用与 skill CRUD 完全一致的管理员校验（审计 H1/H2：治理操作跨 workspace 重写，
// 不得低于 CRUD 的 requireAdminAccess 强度）。endpoint 层应先做 IDOR/工作区校验，
// 本函数兜底管理员身份。
func RequireAdminAccess(ctx context.Context) error {
	return requireAdminAccess(ctx)
}

func applyInvocationPermissions(ctx context.Context, items []SkillInvocation) {
	a, ok := authpkg.FromContext(ctx)
	canView := ok && a != nil && a.HasAdminAccess()
	for i := range items {
		items[i].Permissions = SkillInvocationPermissions{CanViewDetail: canView}
	}
}

// ScoreByEmbedding computes cosine similarity between the query and each candidate's
// cached embedding. Returns nil if embedding is unavailable or query is empty.
func (u *Usecase) ScoreByEmbedding(ctx context.Context, query string, candidates []RuntimeCandidate) (map[string]float64, error) {
	if u.embedder == nil || strings.TrimSpace(query) == "" || len(candidates) == 0 {
		return nil, nil
	}
	if err := u.refreshEmbedCache(ctx, candidates); err != nil {
		return nil, err
	}
	queryEmb, err := u.embedder.EmbedSingle(ctx, query)
	if err != nil {
		return nil, err
	}
	u.embedMu.RLock()
	defer u.embedMu.RUnlock()
	scores := make(map[string]float64, len(candidates))
	for _, c := range candidates {
		if entry, ok := u.embedCache[c.Slug]; ok && time.Since(entry.cachedAt) <= u.embedTTL {
			scores[c.Slug] = cosineSimilarity32(queryEmb, entry.vector)
		}
	}
	return scores, nil
}

// InvalidateEmbedCache clears all cached skill embeddings.
func (u *Usecase) InvalidateEmbedCache() {
	u.embedMu.Lock()
	defer u.embedMu.Unlock()
	u.embedCache = make(map[string]embedEntry)
}

// InvalidateEmbedCacheForSlug removes a single skill's embedding from cache.
// Prefer this over InvalidateEmbedCache when only one skill changes.
func (u *Usecase) InvalidateEmbedCacheForSlug(slug string) {
	slug = NormalizeSlug(slug)
	if slug == "" {
		return
	}
	u.embedMu.Lock()
	defer u.embedMu.Unlock()
	delete(u.embedCache, slug)
}

func (u *Usecase) refreshEmbedCache(ctx context.Context, candidates []RuntimeCandidate) error {
	u.embedMu.RLock()
	missing := make([]int, 0, len(candidates))
	now := time.Now()
	for i, c := range candidates {
		if entry, ok := u.embedCache[c.Slug]; !ok || now.Sub(entry.cachedAt) > u.embedTTL {
			missing = append(missing, i)
		}
	}
	u.embedMu.RUnlock()
	if len(missing) == 0 {
		return nil
	}
	texts := make([]string, len(missing))
	for i, idx := range missing {
		texts[i] = skillCorpusText(candidates[idx])
	}
	embeddings, err := u.embedder.Embed(ctx, texts)
	if err != nil {
		return err
	}
	u.embedMu.Lock()
	defer u.embedMu.Unlock()
	for i, idx := range missing {
		if i < len(embeddings) {
			u.embedCache[candidates[idx].Slug] = embedEntry{vector: embeddings[i], cachedAt: time.Now()}
		}
	}
	return nil
}

func skillCorpusText(c RuntimeCandidate) string {
	var b strings.Builder
	b.WriteString(c.Slug)
	b.WriteString(" ")
	b.WriteString(c.Name)
	b.WriteString(" ")
	b.WriteString(c.Description)
	for _, t := range c.Tags {
		b.WriteString(" ")
		b.WriteString(t.Name)
	}
	for _, p := range c.TaxonomyPaths {
		b.WriteString(" ")
		b.WriteString(p)
	}
	return b.String()
}

func cosineSimilarity32(a, b []float32) float64 {
	if len(a) == 0 || len(b) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		ai := float64(a[i])
		bi := float64(b[i])
		dot += ai * bi
		normA += ai * ai
		normB += bi * bi
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}
