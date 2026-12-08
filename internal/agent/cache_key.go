package agent

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"aranea-agents/internal/agent/planner"
	"aranea-agents/internal/biz"
	"aranea-agents/internal/workspace"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// buildKeyFP 是构建缓存 key 的指纹字段集。P0-2B 热替换把它随 entry 持久
// （faceMeta.fp），miss 时逐字段比对兄弟 entry：仅 MCPHash 可异，其余全等
// 才允许在线换面（保证唯一变量是 MCP 配置）。
type buildKeyFP struct {
	AgentID      string
	AgentUpdated string
	ConfigJSON   string
	DialogMode   string
	SettingsJSON string
	ToolHash     string
	SkillHash    string
	MCPHash      string
	CustomTools  []string
	ProjectRoot  string
	WorkspaceID  string
	HasAwaitHook bool
}

// computeBuildKeyFP 计算指纹字段集。
func computeBuildKeyFP(ag biz.Agent, deps TRPCBuilderDeps, toolHash, skillHash, mcpHash string) buildKeyFP {
	wsID := strings.TrimSpace(deps.WorkspaceID)
	if wsID == workspace.DefaultWorkspaceID {
		wsID = ""
	}
	fp := buildKeyFP{
		AgentID:      ag.ID,
		AgentUpdated: ag.UpdatedAt,
		ConfigJSON:   strings.TrimSpace(ag.ConfigJSON),
		DialogMode:   cacheKeyDialogMode(ag, deps.DialogMode),
		ToolHash:     toolHash,
		SkillHash:    skillHash,
		MCPHash:      mcpHash,
		CustomTools:  customToolNames(deps.CustomTools),
		ProjectRoot:  strings.TrimSpace(deps.ProjectRoot),
		WorkspaceID:  wsID,
		HasAwaitHook: deps.AwaitHook != nil,
	}
	if s := settingsFingerprintView(ag.Settings); s != nil {
		// P1-2 + P0-2A：resolver 托管字段与 no_rebuild 桶字段已清零
		// （settingsFingerprintView），其变更不改变指纹、不触发重建；
		// 仅 full_rebuild 桶（构建产物确凿消费的字段）进指纹。
		if b, err := json.Marshal(s); err == nil {
			fp.SettingsJSON = string(b)
		}
	}
	return fp
}

// key 将指纹规范化为缓存 key 字符串（agentID:sha256）。
func (fp buildKeyFP) key() string {
	raw, _ := json.Marshal(fp)
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%s:%x", fp.AgentID, sum)
}

// mcpOnlyDelta 报告 other 相对 fp 的差异是否仅体现在 MCPHash 字段
// （P0-2B 兄弟匹配门禁①）。CustomTools 为切片，需逐元素比对。
func (fp buildKeyFP) mcpOnlyDelta(other buildKeyFP) bool {
	if fp.AgentID != other.AgentID || fp.AgentUpdated != other.AgentUpdated ||
		fp.ConfigJSON != other.ConfigJSON || fp.DialogMode != other.DialogMode ||
		fp.SettingsJSON != other.SettingsJSON || fp.ToolHash != other.ToolHash ||
		fp.SkillHash != other.SkillHash || fp.ProjectRoot != other.ProjectRoot ||
		fp.WorkspaceID != other.WorkspaceID || fp.HasAwaitHook != other.HasAwaitHook {
		return false
	}
	if len(fp.CustomTools) != len(other.CustomTools) {
		return false
	}
	for i := range fp.CustomTools {
		if fp.CustomTools[i] != other.CustomTools[i] {
			return false
		}
	}
	return fp.MCPHash != other.MCPHash
}

// BuildCacheKey produces a sha256 fingerprint that uniquely identifies an agent build
// configuration. The key encodes agent ID + UpdatedAt (covers all DB-level changes)
// + the build-effective dialog mode (planner selection only, see cacheKeyDialogMode)
// but NOT Provider/Model, which are resolved per-request via RunOption
// (agent.WithModel) instead of being baked into the cache key. This allows
// different provider/model combinations to share the same cached agent,
// dramatically improving cache hit rates.
func BuildCacheKey(ag biz.Agent, deps TRPCBuilderDeps, toolHash, skillHash, mcpHash string) string {
	return computeBuildKeyFP(ag, deps, toolHash, skillHash, mcpHash).key()
}

// cacheKeyDialogMode reduces the dialog mode to its build-time effect on
// planner selection (planner.Select): with an explicit planner_kind the mode
// is irrelevant; otherwise only "plan" activates the builtin planner.
// Normalizing prevents cache-key flapping between build paths that pass
// per-request modes ("" / "default" / "chat") for the same agent — the team
// runner path passes the turn's dialog mode while the graph node resolver
// path passes "".
func cacheKeyDialogMode(ag biz.Agent, dialogMode string) string {
	if !planner.DialogModeSelects(plannerKind(ag)) {
		return ""
	}
	if strings.EqualFold(strings.TrimSpace(dialogMode), "plan") {
		return "plan"
	}
	return ""
}

// cacheKeyDiscriminated is implemented by tools whose behavior varies beyond
// their declaration name (e.g. a contract-installed set_deliverable validates
// writes while the contract-free variant accepts them). The discriminator is
// folded into the build cache key so behavior variants never share a cache
// entry. Satisfaction is implicit: tool packages implement the method without
// importing this package.
type cacheKeyDiscriminated interface {
	CacheKeyDiscriminator() string
}

// customToolNames returns the sorted declaration names of the given tools.
// CustomTools must participate in the cache key: an agent built with extra
// tools (e.g. deliverable tools in EnableStateDeliverable team graphs) must
// not share a cache entry with the same agent built without them, otherwise
// the toolset leaks across builds depending on build order. Sorting makes the
// key order-insensitive. Tools implementing cacheKeyDiscriminated append
// their discriminator to the name so behavior variants get distinct keys.
func customToolNames(tools []trpctool.Tool) []string {
	if len(tools) == 0 {
		return nil
	}
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		if t == nil || t.Declaration() == nil {
			continue
		}
		name := t.Declaration().Name
		if d, ok := t.(cacheKeyDiscriminated); ok {
			if disc := d.CacheKeyDiscriminator(); disc != "" {
				name += "|" + disc
			}
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
