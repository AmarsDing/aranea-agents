// Package knowledge implements knowledge base collection/document/search workflows.
package knowledge

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

// Collection is a named vector store.
// V2：Collection 语义升级为 Vault——root_path 指向本地目录（文件系统即真相源），
// embedding_model 可选（空 = 无语义层，L0 词法 + L1 导航完整可用）。
// SP1-F：VaultBackend 区分存储后端——local=文件系统真相源 / team=PG 真相源（团队库）。
type Collection struct {
	ID             string
	Name           string
	Description    string
	EmbeddingModel string
	Dim            int
	Status         string
	DocumentCount  int
	ChunkCount     int
	Workspace      string
	// RootPath 是 vault 根目录（规范化绝对路径，唯一）；空表示历史 Collection（未迁移）或 team 库。
	RootPath string
	// SyncState 同步状态：active / paused / error / migrating / unreachable / disabled。
	SyncState  string
	// SyncError 最近一次同步失败或不可达的可读原因（A1）。
	SyncError  string
	LastSyncAt string
	// IngestConfig 库级收录与三档索引配置 JSON（A2/B1）。
	IngestConfig string
	// VaultBackend 存储后端维度（SP1-F）：VaultBackendLocal / VaultBackendTeam。
	// local：文件系统即真相源，RootPath 必填；team：PG 即真相源，RootPath 必须为空。
	VaultBackend string
	// Space 资料库所在空间（工作台 › 资料）：SpaceMine / SpaceCompany；空 = 未登记，见 EffectiveSpace。
	Space     string
	CreatedAt string
	UpdatedAt string
}

// 资料库空间（工作台 › 资料 P1）。
const (
	SpaceMine    = "mine"
	SpaceCompany = "company"
)

// EffectiveSpace 未登记空间的存量库按后端归：team（PG 团队库）→ 公司，其余 → 我的。
func EffectiveSpace(c Collection) string {
	if c.Space == SpaceMine || c.Space == SpaceCompany {
		return c.Space
	}
	if c.VaultBackend == VaultBackendTeam {
		return SpaceCompany
	}
	return SpaceMine
}

// ValidSpace 可写入的空间取值。
func ValidSpace(s string) bool { return s == SpaceMine || s == SpaceCompany }

// VaultBackend 存储后端取值（SP1-F，设计 S6）。
const (
	// VaultBackendLocal 本地库：文件系统即真相源，SyncEngine 监听 root_path。
	VaultBackendLocal = "local"
	// VaultBackendTeam 团队库：PG 即真相源（documents.content_text 承载本体），无 SyncEngine。
	VaultBackendTeam = "team"
)

const (
	DocVisibilityCollection = "collection"
	DocVisibilityPrivate    = "private"
	// DocVisibilityShared 是 G-08 第三档：属主 + 组织可见域 ∩ SharedWith ≠ ∅ 的
	// 调用方可见（专项 Agent 按本岗位/本部门命中；人类用户仅属主可见）。
	DocVisibilityShared = "shared"
)

// Document is one source document ingested into a collection.
type Document struct {
	ID           string
	CollectionID string
	Source       string
	MimeType     string
	SizeBytes    int64
	ChunkCount   int
	Status       string
	ErrorMessage string
	// ContentText 是提取/整理后的全文（organized=true 时为结构化 Markdown），供预览与血缘。
	ContentText string
	// Organized 标记内容是否经 LLM 整理为 Markdown。
	Organized bool
	// AssetURI 是原始文件留存路径（Phase 9 多模态血缘），文本类文档为空。
	AssetURI string
	// RelPath 是 vault 内相对路径（正斜杠）；空表示非 vault 文档。
	RelPath string
	// ContentHash 是正文 sha1（增量同步去重 + 移动识别）。
	ContentHash string
	// Summary 是 LLM 生成的摘要卡（US-17）。
	Summary string
	// SummaryHash 是被摘要内容的 hash（过期检测）。
	SummaryHash string
	// Tags 是 LLM 打标（摘要卡）。
	Tags []string
	// DocType 是自动分类（report/manual/note/faq…）。
	DocType string
	// ChunkStrategy/ChunkSize/ChunkOverlap 是入库时生效的分块参数（G-06 落库）：
	// reembed 据此保形重嵌；空/0 = 历史行（reembed 回落默认 char+512/64）。
	ChunkStrategy string
	ChunkSize     int
	ChunkOverlap  int
	// EmbedFailCount 是 embedding 连续失败计数（SP2 #9 熔断）；0 = 熔断关闭。
	EmbedFailCount int
	// EmbedLastTried 是最近一次 embed 尝试时间（退避判定依据）；零值 = 从未尝试。
	EmbedLastTried time.Time
	CreatedAt      string
	UpdatedAt      string
	// Visibility is collection (default, everyone with collection access), private
	// (owner only), or shared (owner + org-scope match, G-08).
	Visibility string
	// OwnerUserID is the authenticated user id that marked the document private.
	OwnerUserID string
	// SharedWith 是 visibility=shared 时的组织节点 ID 名单（部门/岗位）；
	// 其余档位恒为空（切档即清，不留隐藏状态）。
	SharedWith []string
	// Classification 是文档密级（D6 L-3，20261329）：0=未标，L1-L5 语义随
	// secops classification_labels。embedding 密级闸据此判定通道
	//（L3+ 拒绝 cloud embedding，验收 #7）；首个写入方为 office 附件 sink。
	Classification int
	// IndexTier 是文档所属索引档位（B1）：alpha / beta / gamma。
	IndexTier string
	// FileMtime 是本地文件同步快照记录的修改时间（B4：重启免重算哈希）。
	FileMtime time.Time
}

// Chunk is one indexed text chunk with its embedding.
type Chunk struct {
	ID           string
	DocID        string
	CollectionID string
	Content      string
	Embedding    []float32
	MetadataJSON string
	ChunkIndex   int
	Score        float32
	// ParentChunkID 父子分块（G-06）：子块所属父块行 ID（<docID>-p-<pidx>）；
	// "" = 独立块。回填旁路凭此批量取父块正文。
	ParentChunkID string
	// IsParent 父块（语境行）标记，仅摄取写路径使用：父块行不入 embed/召回，
	// 检索返回集恒为子块（本字段读路径恒 false）。
	IsParent bool
	// ParentContent 语境回填结果（AdaptiveRouter 尾段按 ParentChunkID 批量取回）：
	// 纯运行时字段、不持久化；只影响「LLM/用户看到的文本」，引用锚点仍以子块为准。
	ParentContent string
	// 分路分数分解（G-12 命中调试）：Score 始终是最终排序键；分解字段仅在产生它
	// 的通路上有值——单通路检索=该侧原始分；RRF=融合分（此时 Score==RRFScore）；
	// 经过重排时 RerankScore=重排后分数（此时 Score==RerankScore）。
	DenseScore  float32
	SparseScore float32
	RRFScore    float32
	RerankScore float32
	// EntityScore（G-33 图卡第三腿）：卡片相似度分解——仅在图谱卡片候选上有值，
	// Go-only 不入 proto；检索前端/hit-test 通过 metadata_json 的 g33 标记读取
	// 卡类与来源 ref（side-channel 契约）。
	EntityScore float32
}

// DisplayContent 展示用正文：父子分块命中优先父块语境（ParentContent 非空），
// 否则子块原文——inject cue 与 knowledge_search 工具摘要的唯一取文案规则点。
// 引用锚点（[n]→子块 id）不受此影响。
func (ch Chunk) DisplayContent() string {
	if len(ch.ParentContent) > 0 {
		return ch.ParentContent
	}
	return ch.Content
}

// SearchQuery holds search parameters.
type SearchQuery struct {
	CollectionID     string
	Query            string
	TopK             int
	MinScore         float32
	FilterJSON       string
	UseRerank        *bool
	RerankCandidates int
	// PathPrefix 搜索范围过滤（G3-B7）：vault 相对目录前缀，仅命中文档
	// rel_path 位于 "<prefix>/" 下的 chunks；空 = 全库。首尾斜杠容忍。
	PathPrefix string
	// ExcludePathPrefixes 检索排除（词条优先写回）：rel_path 以任一前缀开头
	// 的文档不参与检索（字面前缀语义，非目录边界）。用于把写回日记流水
	// （inbox/writeback-*，仅 provenance）挡在 Agent 默认检索外。
	ExcludePathPrefixes []string
	// SkipAccessLog（G-19 hit-test）：命中调试等旁路调用不写热度日志——
	// 调试流量反复试探同一查询会污染 base-level 激活分与个性化信号。
	// 不影响排序保真：base-level 历史加成照常被应用。
	SkipAccessLog bool
	// Temporal（G-05-asof，ADR-KN-20261020-J）：双时态 as-of 查询窗口。
	// 零值 = current 快报（现状字节级不变）；任一轴启用 → 边扩展腿走
	// 时态读端口，且检索热度副作用（access_log/base-level 加成/Hebbian
	// 共激活）全部关闭——审计/回放不得成为当下兴趣证据。值拷贝传播。
	Temporal TemporalSpan
	// G-15 审计足迹：请求上下文透传（仅用于 access_log 记账，不影响检索
	// 语义）。Agent 路径由工具回调 ctx 透传 session/agent；UserID 缺省时由
	// 检索层从请求 ctx 的认证身份回填。
	SessionID string
	AgentID   string
	UserID    string
}

// Repo is the persistence interface for knowledge base operations.
// Stability:evolving
type CollectionRepo interface {
	CreateCollection(ctx context.Context, c Collection) (Collection, error)
	GetCollection(ctx context.Context, id string) (Collection, error)
	// GetCollectionByName 按 (workspace, name) 精确匹配。不存在返回 NotFound。
	// workspace 与 CreateCollection 盖章一致（system 共享库传 ""）。
	GetCollectionByName(ctx context.Context, workspace, name string) (Collection, error)
	ListCollections(ctx context.Context, workspace string, limit, offset int) ([]Collection, int, error)
	DeleteCollection(ctx context.Context, id string) error
	UpdateCollectionCounts(ctx context.Context, id string, docDelta, chunkDelta int) error
	// UpdateCollectionSyncState 回写 vault 同步状态与最近一次同步完成时间（P1-3 轮询）。
	UpdateCollectionSyncState(ctx context.Context, id, state string, lastSyncAt time.Time) error
	// EnableCollectionSemantic 空语义层单向启用（B2）：守卫式 UPDATE，仅当集合
	// embedding_model 仍为空时绑定 model/dim；返回 bool=是否生效（false=并发已绑定/不存在）。
	EnableCollectionSemantic(ctx context.Context, id, model string, dim int) (bool, error)
}

// DocumentSyncMeta 同步镜像元数据（Vault 同步 modified 事件回写，P1-3）。
type DocumentSyncMeta struct {
	ContentHash string
	Summary     string
	SummaryHash string
	Tags        []string
	DocType     string
}

// Stability:evolving
type DocumentRepo interface {
	CreateDocument(ctx context.Context, d Document) (Document, error)
	GetDocument(ctx context.Context, id string) (Document, error)
	// GetDocumentByRelPath 按 vault 相对路径寻址文档（Vault 同步用）。
	GetDocumentByRelPath(ctx context.Context, collectionID, relPath string) (Document, error)
	// GetDocumentByContentHash 按正文 hash 寻址（入库去重）。空 hash 实现应返回 NotFound。
	GetDocumentByContentHash(ctx context.Context, collectionID, contentHash string) (Document, error)
	// UpdateDocumentRelPath 文件移动/重命名时更新镜像路径（保留文档身份与索引）。
	UpdateDocumentRelPath(ctx context.Context, id, newRelPath string) error
	// UpdateDocumentSyncMeta 文件内容变更时回写同步元数据（hash/摘要卡字段）。
	UpdateDocumentSyncMeta(ctx context.Context, id string, meta DocumentSyncMeta) error
	UpdateDocumentStatus(ctx context.Context, id, status, errMsg string, chunkCount int) error
	// UpdateDocumentContent 回写文档正文与整理标记（Phase 9 图片异步提取完成后调用）。
	UpdateDocumentContent(ctx context.Context, id, contentText string, organized bool) error
	ListDocuments(ctx context.Context, collectionID string, limit, offset int) ([]Document, int, error)
	// ListDocumentsPendingReembed 列出待重嵌入文档（B1 + G-39 按 dim 口径）：
	// 有正文、非 indexing、且（无子块，或存在欠缺当前 dim 侧表向量的子块）。
	// 按 created_at ASC（先入队先处理）。dim 取调用方 embedder 当前输出维度
	// （runtime 换维即时生效，不读集合台账——台账只作账本不做判定）；
	// dim<=0（无语义层）跳过缺维判定。
	// Stability:evolving（G-39 引入 dim 参数，ADR-KN-20261021-G）
	ListDocumentsPendingReembed(ctx context.Context, collectionID string, dim int) ([]Document, error)
	DeleteDocument(ctx context.Context, id string) error
	// MoveDocument 文档连同 chunks 移至目标 Collection（US-14）。
	// Repo 实现必须在单事务内完成 documents/chunks 的 collection_id 更新与两侧计数校正。
	MoveDocument(ctx context.Context, id, targetCollectionID string) (Document, error)
}

// Stability:evolving
type ChunkRepo interface {
	InsertChunks(ctx context.Context, chunks []Chunk) error
	DeleteChunksByDocument(ctx context.Context, docID string) error
	SearchChunks(ctx context.Context, q SearchQuery, queryEmbedding []float32) ([]Chunk, error)
}

// ChunkDiffStats diff-commit tx 提交摘要（G-32 T4 接线，决策5⑬ 透出；供 T5
// WS knowledge_chunks_diff 帧与摄取链路观测）。Kept=配对保留行数（含
// compare-and-skip 未实写行）；FastPath=true 表示正文 hash 未变且 chunk
// 多重集恒等——chunks/档案/版本行全零写，仅 guard/计数/syncMeta 原序执行；
// 此时 VersionNo=当前 head 版本号（无账本行的历史形态为 0）。
// Exact=true 表示本值来自 IngestCommitter 十三步权威 diff-commit（生产 PG
// 通道）；退化顺序写路径（单元 fakes 无 IngestCommitter）返回伪全量汇总，
// Exact=false——T5 WS 帧哨兵：非 Exact 零发布（决策9「repo 不支持
// DiffStats 时零发布」），避免 fakes/降级路径广播虚构 diff。
//
// 双口径纪律（T5 终审 wf_f76a9b06-996 R-2）：Added/Deleted/Kept 为全行权威
// 口径（含 parent 语境行），驱动 fast-path 多重集判定、双条件版本行与账本
// chunkStats JSON；ChildAdded/ChildKept 为子块口径（不含 parent 行，与
// 文档/集合计数台账同轨），是 WS knowledge_chunks_diff 帧 chunk_count
// 的唯一取值源——两口径脱节会让帧值与台账自相矛盾（chunker 混合父行入
// chunks 切片时 Added 含父、台账只数子）。
type ChunkDiffStats struct {
	Added      int
	Deleted    int
	Kept       int
	ChildAdded int
	ChildKept  int
	VersionNo  int
	FastPath   bool
	Exact      bool
}

// IngestCommitter persists a chunk diff-commit + indexed status + collection
// counts in one transaction. Optional: Usecase falls back to sequential
// writes when the document repo does not implement it (unit-test fakes).
// syncMeta, when non-nil, is written in the same transaction (vault hash/card).
// G-32 T4（决策5）：data 实现为十三步 diff-commit tx（配对保留→档案化孤儿→
// 代际命名新增→kept compare-and-skip→缺 dim 条件补齐→双条件版本行），
// 返回 ChunkDiffStats 供 T5 WS 帧透出。
// Stability:evolving
type IngestCommitter interface {
	CommitIndexedDocument(ctx context.Context, collectionID, docID string, chunks []Chunk, docDelta int, syncMeta *DocumentSyncMeta) (ChunkDiffStats, error)
}

// DocumentRetryClaimer 原子认领重跑摄取管线的资格（G-21 二轮复核 F5/F6）。
// 守卫式 UPDATE：error 文档恒可认领；indexing/pending 仅当 updated_at 早于
// staleBefore（进程重启/panic 停在半路的摄取尸体）。认领失败 = 已有并发
// 摄取在途持有，调用方不得重跑。可选能力：单测 fakes 不实现时 Usecase 退化
// 为读取判定（error 视为可认领）。
// Stability:evolving
type DocumentRetryClaimer interface {
	ClaimDocumentRetry(ctx context.Context, id string, staleBefore time.Time) (bool, error)
}

// Stability:evolving
type Repo interface {
	CollectionRepo
	DocumentRepo
	ChunkRepo
}

// SparseSearcher is the interface for BM25/full-text search over knowledge chunks.
// Stability:evolving
type SparseSearcher interface {
	SearchChunksBM25(ctx context.Context, q SearchQuery) ([]Chunk, error)
}

// KnowledgeEmbedder generates text embeddings using a remote API and exposes
// runtime configuration for the admin UI. The concrete HTTP implementation
// lives in the data layer; biz depends only on this interface.
// Stability:evolving
type KnowledgeEmbedder interface {
	// Embed returns a single embedding vector for the input text.
	Embed(ctx context.Context, text string) ([]float32, error)
	// EmbedWithTaskType returns a single embedding with a task type hint (e.g. "RETRIEVAL_QUERY").
	EmbedWithTaskType(ctx context.Context, text string, taskType string) ([]float32, error)
	// EmbedBatch returns embeddings for a slice of texts using provider batch APIs when available.
	EmbedBatch(ctx context.Context, texts []string) ([][]float32, error)
	// EmbedBatchWithTaskType returns embeddings with an optional task type hint.
	EmbedBatchWithTaskType(ctx context.Context, texts []string, taskType string) ([][]float32, error)
	// Config returns a redacted view of embedder settings.
	Config() (provider, baseURL, model string, dim int, configured bool, hasAPIKey bool)
	// Update applies runtime embedder settings from admin UI.
	Update(provider, baseURL, apiKey, model string, dim int)
}

// Domain errors for knowledge biz layer — the Service layer maps these to apierror.
var (
	ErrUnavailable  = apierror.Internal("KNOWLEDGE", "knowledge base requires PostgreSQL with pgvector; configure data.postgres.source")
	ErrNameRequired = apierror.BadRequest("KNOWLEDGE", "name is required")
	// ErrEmbeddingModelRequired is kept for compatibility. Create paths no longer
	// return it — an empty embedding_model is a lexical vault; EnableCollectionSemantic
	// is the upgrade to a semantic layer.
	ErrEmbeddingModelRequired = apierror.BadRequest("KNOWLEDGE", "embedding_model is required")
	ErrIDRequired             = apierror.BadRequest("KNOWLEDGE", "id is required")
	ErrCollectionIDRequired   = apierror.BadRequest("KNOWLEDGE", "collection_id is required")
	ErrSourceRequired         = apierror.BadRequest("KNOWLEDGE", "source is required")
	ErrQueryRequired          = apierror.BadRequest("KNOWLEDGE", "query is required")
	// ErrClassificationInvalid 密级越界（合法域 0..5；0=未标，L1-L5 语义随
	// secops classification_labels 标签体系，D6 L-3 embedding 闸读取）。
	ErrClassificationInvalid = apierror.BadRequest("KNOWLEDGE", "classification must be between 0 and 5")
	ErrDimensionMismatch     = apierror.BadRequest("KNOWLEDGE", "embedding dimension mismatch")
	ErrEmbeddingEmpty        = apierror.BadRequest("KNOWLEDGE", "embedding is empty")
	// ErrMoveDimensionMismatch 目标库与源库 dim 不一致，禁止跨库移动（向量维度不兼容）。
	ErrMoveDimensionMismatch = apierror.Conflict("KNOWLEDGE", "target collection embedding dimension differs; re-ingest the document instead of moving")
	// ErrCollectionSemanticConflict 语义层已被并发请求绑定（B2 守卫式 UPDATE 未生效）。
	ErrCollectionSemanticConflict = apierror.Conflict("KNOWLEDGE", "semantic layer already enabled")
)

// DefaultCollectionName 是 US-14「上传免预选」的兜底知识库名称（懒创建，按 name 复用）。
const DefaultCollectionName = "默认知识库"

// Usecase is the Wire coordinator for knowledge domains (AS-COG-01).
// Fields are grouped into Vault / Graph / WriteBack / Curate clusters so the
// exported type stays within the 15-field budget; method names stay on Usecase
// for nil-safe call sites. New code should take a domain facade
// (Vault / Retrieve / Graph / WriteBack / Curate) instead of growing this type.
type Usecase struct {
	vaultFields
	graphFields
	writeBackFields
	curateFields
	temporalFields
	vaultGov    VaultGovernanceRepo
	compilation CompilationRepo
	// lg 为域日志器（SP1-H 起：回填等 best-effort 副作用的失败 Warn 出口）；
	// 构造默认 Noop，生产经 SetLogger 接线。
	lg loggateway.Logger
}

// NewUsecase constructs a KnowledgeUsecase from individual sub-interfaces.
func NewUsecase(collections CollectionRepo, documents DocumentRepo, chunks ChunkRepo) *Usecase {
	return &Usecase{
		vaultFields:     vaultFields{collections: collections, documents: documents, chunks: chunks},
		writeBackFields: writeBackFields{writeBackDeleteAutoInvalidateOff: writeBackDeleteAutoInvalidateDisabled()},
		lg:              loggateway.NewNoop(),
	}
}

// NewUsecaseFromRepo constructs a KnowledgeUsecase from the combined Repo interface.
func NewUsecaseFromRepo(repo Repo) *Usecase {
	uc := &Usecase{
		vaultFields:     vaultFields{collections: repo, documents: repo, chunks: repo},
		writeBackFields: writeBackFields{writeBackDeleteAutoInvalidateOff: writeBackDeleteAutoInvalidateDisabled()},
		lg:              loggateway.NewNoop(),
	}
	if gov, ok := repo.(VaultGovernanceRepo); ok {
		uc.vaultGov = gov
	}
	if comp, ok := repo.(CompilationRepo); ok {
		uc.compilation = comp
	}
	return uc
}

// SetLogger 接线域日志器（生产装配调用；nil 保持 Noop）。
func (u *Usecase) SetLogger(lg loggateway.Logger) {
	if lg != nil {
		u.lg = lg.With(loggateway.Domain("knowledge"))
	}
}

func (u *Usecase) requireRepo() error {
	if u == nil || u.collections == nil || u.documents == nil || u.chunks == nil {
		return ErrUnavailable
	}
	return nil
}

// IsUnavailable reports whether the knowledge backend (Postgres/pgvector) is not configured.
// When true, knowledge_search/knowledge_reflect tools should not be registered for agents.
func (u *Usecase) IsUnavailable() bool {
	return u == nil || u.collections == nil || u.documents == nil || u.chunks == nil
}

func newKnowledgeID() string {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		return "kn-fallback"
	}
	return hex.EncodeToString(buf)
}

// CreateCollection validates and persists a new collection.
// EmbeddingModel is optional (empty = lexical-only). Prefer CreateVault for
// local/team vault semantics; this entry stays for callers that already
// persist a Collection row without a filesystem root.
func (u *Usecase) CreateCollection(ctx context.Context, in Collection) (Collection, error) {
	if err := u.requireRepo(); err != nil {
		return Collection{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.EmbeddingModel = strings.TrimSpace(in.EmbeddingModel)
	if in.Name == "" {
		return Collection{}, ErrNameRequired
	}
	if in.EmbeddingModel != "" && in.Dim <= 0 {
		in.Dim = 1536
	}
	if in.ID == "" {
		in.ID = newKnowledgeID()
	}
	if in.Status == "" {
		in.Status = "active"
	}
	return u.collections.CreateCollection(ctx, in)
}

// GetCollection returns a single collection.
func (u *Usecase) GetCollection(ctx context.Context, id string) (Collection, error) {
	if err := u.requireRepo(); err != nil {
		return Collection{}, err
	}
	if strings.TrimSpace(id) == "" {
		return Collection{}, ErrIDRequired
	}
	return u.collections.GetCollection(ctx, id)
}

// EnableCollectionSemantic 空语义层单向启用（B2）：透传守卫式 UPDATE；
// 未生效（并发已绑定）→ ErrCollectionSemanticConflict。
func (u *Usecase) EnableCollectionSemantic(ctx context.Context, id, model string, dim int) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return ErrIDRequired
	}
	ok, err := u.collections.EnableCollectionSemantic(ctx, id, model, dim)
	if err != nil {
		return err
	}
	if !ok {
		return ErrCollectionSemanticConflict
	}
	return nil
}

// ListCollections returns all collections visible in the workspace.
func (u *Usecase) ListCollections(ctx context.Context, workspace string, limit, offset int) ([]Collection, int, error) {
	if err := u.requireRepo(); err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		limit = 20
	}
	return u.collections.ListCollections(ctx, workspace, limit, offset)
}

// DeleteCollection removes a collection and all its documents/chunks.
// SP1-G：删除成功后同步内存图（源边消失、外部入边转 dangling）并发 WS 增量。
// C 批修（评审 #19）：集合级联不逐文档经 DeleteDocumentMirror——删除前预扫
// 全量文档 ID，删除成功后逐文档 best-effort 反扫 sourcesync 绑定（镜像 A1 钩点
// 语义：document_id 置空串、own_lifecycle=false、保 content_hash；sourceItems 未
// 接线或预扫失败仅 Warn，不回滚删除）。
func (u *Usecase) DeleteCollection(ctx context.Context, id string) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return ErrIDRequired
	}
	var docIDs []string
	if u.sourceItems != nil {
		const page = 500
	scan:
		for offset := 0; ; offset += page {
			docs, _, lerr := u.documents.ListDocuments(ctx, id, page, offset)
			if lerr != nil {
				u.lg.Warn("集合删除前 sourcesync 反扫预取失败（悬空绑定留待源漂移兜底，静态源需人工重扫）",
					loggateway.StepID("knowledge.collection.delete"),
					loggateway.Str("collection_id", id),
					loggateway.Err(lerr),
				)
				docIDs = nil
				break scan
			}
			for _, d := range docs {
				docIDs = append(docIDs, d.ID)
			}
			if len(docs) < page {
				break
			}
		}
	}
	if err := u.collections.DeleteCollection(ctx, id); err != nil {
		return err
	}
	for _, docID := range docIDs {
		u.unbindSourceItemsBestEffort(ctx, docID)
	}
	u.removeLinkIndexCollection(ctx, id)
	return nil
}

// CreateDocument records a document and returns it (status=pending).
func (u *Usecase) CreateDocument(ctx context.Context, d Document) (Document, error) {
	if err := u.requireRepo(); err != nil {
		return Document{}, err
	}
	d.Source = strings.TrimSpace(d.Source)
	d.CollectionID = strings.TrimSpace(d.CollectionID)
	if d.CollectionID == "" {
		return Document{}, ErrCollectionIDRequired
	}
	if d.Source == "" {
		return Document{}, ErrSourceRequired
	}
	if d.Classification < 0 || d.Classification > 5 {
		return Document{}, ErrClassificationInvalid
	}
	if d.ID == "" {
		d.ID = newKnowledgeID()
	}
	if d.Status == "" {
		d.Status = "pending"
	}
	// Ownership comes from the authenticated caller, never from upload metadata.
	if uid := viewerUserID(ctx); uid != "" {
		d.OwnerUserID = uid
	}
	return u.documents.CreateDocument(ctx, d)
}

// GetDocument returns a single document by ID, including its extracted/organized content.
func (u *Usecase) GetDocument(ctx context.Context, id string) (Document, error) {
	if err := u.requireRepo(); err != nil {
		return Document{}, err
	}
	if strings.TrimSpace(id) == "" {
		return Document{}, ErrIDRequired
	}
	return u.documents.GetDocument(ctx, id)
}

// GetDocumentByContentHash returns an existing document with the same content hash in a collection.
func (u *Usecase) GetDocumentByContentHash(ctx context.Context, collectionID, contentHash string) (Document, error) {
	if err := u.requireRepo(); err != nil {
		return Document{}, err
	}
	if strings.TrimSpace(collectionID) == "" {
		return Document{}, ErrCollectionIDRequired
	}
	contentHash = strings.TrimSpace(contentHash)
	if contentHash == "" {
		return Document{}, apierror.NotFound(apierror.DomainKnowledge, "document hash not found")
	}
	return u.documents.GetDocumentByContentHash(ctx, collectionID, contentHash)
}

// ListDocuments returns documents for a collection.
func (u *Usecase) ListDocuments(ctx context.Context, collectionID string, limit, offset int) ([]Document, int, error) {
	if err := u.requireRepo(); err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		limit = 20
	}
	return u.documents.ListDocuments(ctx, collectionID, limit, offset)
}

// ListDocumentsPendingReembed 列出集合内待重嵌入文档（B1 + G-39 按 dim 口径：
// 缺口按调用方 embedder 当前 dim 判定，换模型后旧 dim 向量不作废、按新 dim
// 逐个补齐——UI 上传文档无 vault_sync 自愈循环，由本方法筛出喂给重嵌入管线）。
func (u *Usecase) ListDocumentsPendingReembed(ctx context.Context, collectionID string, dim int) ([]Document, error) {
	if err := u.requireRepo(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(collectionID) == "" {
		return nil, ErrCollectionIDRequired
	}
	return u.documents.ListDocumentsPendingReembed(ctx, collectionID, dim)
}

// DeleteDocument removes a document and its chunks. Repo implementations MUST
// keep `knowledge_collections.document_count / chunk_count` in sync atomically.
// DAT-02 / KB-04: prior repo implementations only deleted the document row
// (relying on FK cascade for chunks) but never decremented the collection tally.
// SP1-D：删除成功后同步内存图（出边清除、入边转 dangling）并发 WS 增量。
func (u *Usecase) DeleteDocument(ctx context.Context, id string) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return ErrIDRequired
	}
	rollback, err := u.prepareLocalDocumentDelete(ctx, id)
	if err != nil {
		return err
	}
	if err := u.DeleteDocumentMirror(ctx, id); err != nil {
		if rollback != nil {
			if restoreErr := rollback(); restoreErr != nil {
				return apierror.Internal("KNOWLEDGE", "delete failed and file restore failed").WithCause(errors.Join(err, restoreErr))
			}
		}
		return err
	}
	return nil
}

// DeleteDocumentMirror removes only derived records after the sync layer has
// observed an external file deletion and retained the available mirror in trash.
// G-38 结转 A1：删档成功后 best-effort 反扫 sourcesync items 悬空绑定
// （sourceItems 未接线时零旁效应）。
func (u *Usecase) DeleteDocumentMirror(ctx context.Context, id string) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return ErrIDRequired
	}
	if err := u.documents.DeleteDocument(ctx, id); err != nil {
		return err
	}
	u.unbindSourceItemsBestEffort(ctx, id)
	u.removeLinkIndexDoc(ctx, id)
	return nil
}

// InsertChunks stores indexed chunks for a document.
func (u *Usecase) InsertChunks(ctx context.Context, chunks []Chunk) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	if len(chunks) == 0 {
		return nil
	}
	if err := u.chunks.InsertChunks(ctx, chunks); err != nil {
		if strings.Contains(err.Error(), "dimension mismatch") {
			return ErrDimensionMismatch
		}
		return apierror.Wrap(err, apierror.CodeInternal, apierror.DomainKnowledge)
	}
	return nil
}

// Search performs a vector similarity search.
func (u *Usecase) Search(ctx context.Context, q SearchQuery, queryEmbedding []float32) ([]Chunk, error) {
	if err := u.requireRepo(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(q.CollectionID) == "" {
		return nil, ErrCollectionIDRequired
	}
	if strings.TrimSpace(q.Query) == "" {
		return nil, ErrQueryRequired
	}
	if q.TopK <= 0 {
		q.TopK = 5
	}
	chunks, err := u.chunks.SearchChunks(ctx, q, queryEmbedding)
	if err != nil {
		if strings.Contains(err.Error(), "embedding is empty") {
			return nil, ErrEmbeddingEmpty
		}
		return nil, apierror.Wrap(err, apierror.CodeInternal, apierror.DomainKnowledge)
	}
	return chunks, nil
}

// UpdateDocumentStatus marks a document's indexing state after FSM validation.
// Empty current status is treated as pending. Same-state writes still persist
// errMsg/chunkCount. pending→indexed is rejected (must pass through indexing).
func (u *Usecase) UpdateDocumentStatus(ctx context.Context, id, status, errMsg string, chunkCount int) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return ErrIDRequired
	}
	doc, err := u.documents.GetDocument(ctx, id)
	if err != nil {
		return err
	}
	if expected, ok := DocumentContentVersionFromContext(ctx, id); ok && HashContent(doc.ContentText) != expected {
		return apierror.Conflict(apierror.DomainKnowledge, "document content changed while indexing")
	}
	from := NormalizeDocumentState(doc.Status)
	to := DocumentState(strings.TrimSpace(status))
	if to != DocumentStatePending && to != DocumentStateIndexing && to != DocumentStateIndexed && to != DocumentStateError && to != DocumentStatePendingVision && to != DocumentStateEmpty {
		return ErrInvalidDocumentStatus
	}
	if from != to {
		ev, ok := documentEventFor(from, to)
		if !ok {
			return apierror.BadRequest(apierror.DomainKnowledge, "illegal document status %s → %s", from, to)
		}
		if _, err := defaultDocumentStateMachine.Transition(from, ev); err != nil {
			return apierror.BadRequest(apierror.DomainKnowledge, "illegal document status %s → %s", from, to)
		}
	}
	return u.documents.UpdateDocumentStatus(ctx, id, string(to), errMsg, chunkCount)
}

// CommitIndexedDocument replaces chunks, marks the document indexed, and
// adjusts collection counts. Requires current status indexing. Production
// repos that implement IngestCommitter do this in one transaction: delete
// old chunks, insert new ones, CAS status=indexed, apply count deltas.
func (u *Usecase) CommitIndexedDocument(ctx context.Context, collectionID, docID string, chunks []Chunk, docDelta int) (ChunkDiffStats, error) {
	return u.commitIndexedDocument(ctx, collectionID, docID, chunks, docDelta, nil)
}

// ClaimDocumentForRetry 原子认领「重跑摄取管线」的资格（G-21 二轮复核 F5/F6）：
// check-then-spawn 的竞态使并发重试/尸体恢复双双起跑，败者回写 error 踩踏胜者
// 的 indexed 终态。认领成功前不得启动管线；认领失败 = 在途摄取持有该文档。
// 单测 fakes（未实现 DocumentRetryClaimer）退化为读取判定：error → 可认领。
func (u *Usecase) ClaimDocumentForRetry(ctx context.Context, id string, staleBefore time.Time) (bool, error) {
	if strings.TrimSpace(id) == "" {
		return false, ErrIDRequired
	}
	if rc, ok := u.documents.(DocumentRetryClaimer); ok {
		return rc.ClaimDocumentRetry(ctx, id, staleBefore)
	}
	doc, err := u.documents.GetDocument(ctx, id)
	if err != nil {
		return false, err
	}
	return NormalizeDocumentState(doc.Status) == DocumentStateError, nil
}

// CommitIndexedDocumentMeta is CommitIndexedDocument plus vault sync meta
// (content hash / summary card) in the same commit.
func (u *Usecase) CommitIndexedDocumentMeta(ctx context.Context, collectionID, docID string, chunks []Chunk, docDelta int, meta DocumentSyncMeta) (ChunkDiffStats, error) {
	return u.commitIndexedDocument(ctx, collectionID, docID, chunks, docDelta, &meta)
}

func (u *Usecase) commitIndexedDocument(ctx context.Context, collectionID, docID string, chunks []Chunk, docDelta int, syncMeta *DocumentSyncMeta) (ChunkDiffStats, error) {
	if err := u.requireRepo(); err != nil {
		return ChunkDiffStats{}, err
	}
	if strings.TrimSpace(docID) == "" {
		return ChunkDiffStats{}, ErrIDRequired
	}
	if strings.TrimSpace(collectionID) == "" {
		return ChunkDiffStats{}, ErrCollectionIDRequired
	}
	doc, err := u.documents.GetDocument(ctx, docID)
	if err != nil {
		return ChunkDiffStats{}, err
	}
	if expected, ok := DocumentContentVersionFromContext(ctx, docID); ok && HashContent(doc.ContentText) != expected {
		return ChunkDiffStats{}, apierror.Conflict(apierror.DomainKnowledge, "document content changed while indexing")
	}
	from := NormalizeDocumentState(doc.Status)
	if _, err := defaultDocumentStateMachine.Transition(from, DocumentEventComplete); err != nil {
		return ChunkDiffStats{}, apierror.BadRequest(apierror.DomainKnowledge, "illegal document status %s → indexed", from)
	}
	if c, ok := u.documents.(IngestCommitter); ok {
		stats, err := c.CommitIndexedDocument(ctx, collectionID, docID, chunks, docDelta, syncMeta)
		if err == nil {
			stats.Exact = true // 权威 diff-commit 通道（T5 WS 帧发布哨兵）
		}
		return stats, err
	}
	if err := u.DeleteChunksByDocument(ctx, docID); err != nil {
		return ChunkDiffStats{}, err
	}
	if err := u.InsertChunks(ctx, chunks); err != nil {
		return ChunkDiffStats{}, err
	}
	if syncMeta != nil {
		if err := u.documents.UpdateDocumentSyncMeta(ctx, docID, *syncMeta); err != nil {
			return ChunkDiffStats{}, err
		}
	}
	// 计数口径 = 子块（G-06）：父块语境行不进 chunk_count，与 IngestCommitter
	// 快路径的口径一致（该路径在 data 层按 chunk_role='child' 计数）。
	childCount := 0
	for _, ch := range chunks {
		if !ch.IsParent {
			childCount++
		}
	}
	if err := u.documents.UpdateDocumentStatus(ctx, docID, string(DocumentStateIndexed), "", childCount); err != nil {
		return ChunkDiffStats{}, err
	}
	if err := u.collections.UpdateCollectionCounts(ctx, collectionID, docDelta, childCount-doc.ChunkCount); err != nil {
		return ChunkDiffStats{}, err
	}
	// 顺序写退化路径（单元 fakes）：全量重插语义，整体计为 Added。
	return ChunkDiffStats{Added: childCount, ChildAdded: childCount}, nil
}

// UpdateDocumentContent 回写文档正文与整理标记（Phase 9 图片异步提取完成后调用）。
func (u *Usecase) UpdateDocumentContent(ctx context.Context, id, contentText string, organized bool) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	return u.documents.UpdateDocumentContent(ctx, id, contentText, organized)
}

// UpdateCollectionCounts adjusts document/chunk tallies on a collection.
func (u *Usecase) UpdateCollectionCounts(ctx context.Context, id string, docDelta, chunkDelta int) error {
	if err := u.requireRepo(); err != nil {
		return err
	}
	return u.collections.UpdateCollectionCounts(ctx, id, docDelta, chunkDelta)
}

// EnsureDefaultCollection 返回「默认知识库」，不存在则懒创建（US-14 上传免预选兜底）。
// 默认收件箱是 team Vault（PG 即真相源，无 root_path / SyncEngine）。
// embeddingModel 可空：空 = 词法收件箱；有值则同时绑语义层。
// 按 name + workspace 精确匹配复用——不引入 is_default 标记列，避免多默认库歧义。
// ws 为调用方 workspace（system 调用传 "" 表示共享库）；创建时盖章到 Collection，
// 与 service 层 CreateCollection 的 C-01 租户盖章行为一致——否则懒创建的默认库
// workspace="" 会被 assertCollectionMutateAccess 视为共享只读，导致首次入库 404。

// 并发懒创建：他请求已插入同名库，(workspace, name) 唯一约束冲突后回读。

// MoveDocument 文档跨库移动（US-14 整理归档：默认库收件箱 → 分类库）。
// 校验目标库存在且与源库 dim 兼容后，委托 Repo 在单事务内完成 documents/chunks 随迁与计数校正。

// 同库 no-op

// ── Embed settings ────────────────────────────────────────────────────────────

// EmbedSetting is persisted platform default for the knowledge embedder.

// EmbedConfigured reports whether stored settings are sufficient for the provider.

// ApplyEmbedPatch merges an update onto current settings.
