package knowledge

import (
	"bufio"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// IndexTier 表示文档的索引档位（B1 三档索引）。
//   - alpha（甲档「知识」）：词法 + 向量 + 摘要 + 实体关系全做。
//   - beta（乙档「参考」）：只做词法索引（如代码仓库 README/AGENTS.md）。
//   - gamma（丙档「原料」）：只登记路径与大小，不切块；按需由 Agent 工具直接读取。
type IndexTier string

const (
	IndexTierAlpha IndexTier = "alpha"
	IndexTierBeta  IndexTier = "beta"
	IndexTierGamma IndexTier = "gamma"
)

// NormalizeIndexTier 规范化档位字符串；空值默认甲档以兼容存量。
func NormalizeIndexTier(s string) IndexTier {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(IndexTierAlpha):
		return IndexTierAlpha
	case string(IndexTierBeta):
		return IndexTierBeta
	case string(IndexTierGamma):
		return IndexTierGamma
	default:
		return IndexTierAlpha
	}
}

// TierWeight 返回检索排序中的来源档位权重乘子（C7）。
func TierWeight(tier IndexTier) float32 {
	switch NormalizeIndexTier(string(tier)) {
	case IndexTierAlpha:
		return 1.15
	case IndexTierBeta:
		return 1.0
	case IndexTierGamma:
		return 0.75
	default:
		return 1.0
	}
}

// TierRule 定义目录前缀到索引档位的映射规则（B1）。
type TierRule struct {
	Prefix string    `json:"prefix"` // 相对路径前缀（正斜杠），如 "docs/" 或 "aranea-agents/"
	Tier   IndexTier `json:"tier"`   // alpha / beta / gamma
}

// IngestConfig 库级收录与分档配置，序列化为 JSON 存在 knowledge_collections.ingest_config（A2 + B1）。
type IngestConfig struct {
	// IncludeDirs 仅收录这些相对目录前缀下的文件（为空表示整个库根目录）。
	IncludeDirs []string `json:"include_dirs,omitempty"`
	// ExcludeDirs 额外排除的目录名或相对路径前缀。
	ExcludeDirs []string `json:"exclude_dirs,omitempty"`
	// ExcludePatterns 额外排除的文件 glob 模式（如 "*.tmp"、"backup/*"）。
	ExcludePatterns []string `json:"exclude_patterns,omitempty"`
	// RespectGitignore 是否读取库根及子目录 .gitignore（默认 true）。
	RespectGitignore *bool `json:"respect_gitignore,omitempty"`
	// EnableDataExts 是否收录数据类扩展名（.json/.yaml/.yml/.xml/.csv/.tsv），默认 false（A2）。
	EnableDataExts bool `json:"enable_data_exts,omitempty"`
	// EnableImages 是否收录图片扩展名（.png/.jpg/.jpeg/.webp），按 D6 拍板默认 true。
	EnableImages *bool `json:"enable_images,omitempty"`
	// DefaultTier 未命中 TierRules 时的默认索引档位（空默认 alpha）。
	DefaultTier IndexTier `json:"default_tier,omitempty"`
	// TierRules 按目录前缀划分索引档位（最长前缀优先）。
	TierRules []TierRule `json:"tier_rules,omitempty"`
	// MaxChunksPerDoc 单篇分块上限，<=0 使用默认 2000（A6）。
	MaxChunksPerDoc int `json:"max_chunks_per_doc,omitempty"`
}

// DefaultMaxChunksPerDoc A6 单篇分块上限默认值。
const DefaultMaxChunksPerDoc = 2000

// IngestPolicy 运行时解析后的收录策略（由 IngestConfig 构建）。
type IngestPolicy struct {
	IncludeDirs      []string
	ExcludeDirNames  map[string]struct{}
	ExcludePrefixes  []string
	ExcludePatterns  []string
	RespectGitignore bool
	EnableDataExts   bool
	EnableImages     bool
	DefaultTier      IndexTier
	TierRules        []TierRule
	MaxChunksPerDoc  int
	ExtraLogDirs     []string // 自收录防护：进程运行日志目录绝对路径
}

// builtinExcludeDirNames A2 内置默认排除的目录名（出现在任意层级都跳过）。
var builtinExcludeDirNames = []string{
	"temp", "node_modules", "bin", "dist", "build",
	"logs", "volumes", "coverage", "graphify-out",
	"__pycache__", ".pytest_cache", ".venv", "venv",
	"vendor", "target", ".git", ".hg", ".svn",
}

// builtinExcludeFilePatterns A2 内置默认排除的文件模式。
var builtinExcludeFilePatterns = []string{
	"*.log",
	"package-lock.json",
	"pnpm-lock.yaml",
	"yarn.lock",
	"go.sum",
	"Cargo.lock",
	"poetry.lock",
	"*.min.js",
	"*.min.css",
	"*.map",
}

// DefaultIngestPolicy 返回默认三层收录策略（A2 + D6 图片默认开启）。
func DefaultIngestPolicy() IngestPolicy {
	return BuildIngestPolicy(IngestConfig{})
}

// ParseIngestConfig 解析库级 JSON 配置；空字符串返回零值默认配置。
func ParseIngestConfig(raw string) IngestConfig {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return IngestConfig{}
	}
	var cfg IngestConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return IngestConfig{}
	}
	return cfg
}

// MarshalIngestConfig 序列化库级配置。
func MarshalIngestConfig(cfg IngestConfig) string {
	b, err := json.Marshal(cfg)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// BuildIngestPolicy 把 IngestConfig 编译成高效可判定的 IngestPolicy。
func BuildIngestPolicy(cfg IngestConfig) IngestPolicy {
	excludeNames := make(map[string]struct{}, len(builtinExcludeDirNames)+len(cfg.ExcludeDirs))
	for _, n := range builtinExcludeDirNames {
		excludeNames[strings.ToLower(n)] = struct{}{}
	}
	var excludePrefixes []string
	for _, d := range cfg.ExcludeDirs {
		d = normalizeRelRule(d)
		if d == "" {
			continue
		}
		if strings.Contains(d, "/") {
			excludePrefixes = append(excludePrefixes, d)
		} else {
			excludeNames[strings.ToLower(d)] = struct{}{}
		}
	}
	var includeDirs []string
	for _, d := range cfg.IncludeDirs {
		if norm := normalizeRelRule(d); norm != "" {
			includeDirs = append(includeDirs, norm)
		}
	}
	patterns := make([]string, 0, len(builtinExcludeFilePatterns)+len(cfg.ExcludePatterns))
	patterns = append(patterns, builtinExcludeFilePatterns...)
	for _, p := range cfg.ExcludePatterns {
		p = strings.TrimSpace(p)
		if p != "" {
			patterns = append(patterns, filepath.ToSlash(p))
		}
	}
	respectGitignore := true
	if cfg.RespectGitignore != nil {
		respectGitignore = *cfg.RespectGitignore
	}
	enableImages := true // 按 D6 拍板：图片默认开启
	if cfg.EnableImages != nil {
		enableImages = *cfg.EnableImages
	}
	maxChunks := cfg.MaxChunksPerDoc
	if maxChunks <= 0 {
		maxChunks = DefaultMaxChunksPerDoc
	}
	var extraLogDirs []string
	for _, envKey := range []string{"ARANEA_LOG_DIR", "LOG_DIR"} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			if abs, err := filepath.Abs(v); err == nil {
				extraLogDirs = append(extraLogDirs, filepath.Clean(abs))
			}
		}
	}
	rules := make([]TierRule, 0, len(cfg.TierRules))
	for _, r := range cfg.TierRules {
		p := normalizeRelRule(r.Prefix)
		if p == "" {
			continue
		}
		rules = append(rules, TierRule{
			Prefix: p,
			Tier:   NormalizeIndexTier(string(r.Tier)),
		})
	}
	return IngestPolicy{
		IncludeDirs:      includeDirs,
		ExcludeDirNames:  excludeNames,
		ExcludePrefixes:  excludePrefixes,
		ExcludePatterns:  patterns,
		RespectGitignore: respectGitignore,
		EnableDataExts:   cfg.EnableDataExts,
		EnableImages:     enableImages,
		DefaultTier:      NormalizeIndexTier(string(cfg.DefaultTier)),
		TierRules:        rules,
		MaxChunksPerDoc:  maxChunks,
		ExtraLogDirs:     extraLogDirs,
	}
}

func normalizeRelRule(p string) string {
	p = strings.TrimSpace(p)
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = strings.Trim(p, "/")
	return p
}

// ShouldSkipDir 判断目录 relDir（正斜杠相对路径）是否应整棵跳过。
// absPath 可选，用于自收录防护（A6）。
func (p IngestPolicy) ShouldSkipDir(relDir, name, absPath string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	if _, ok := p.ExcludeDirNames[strings.ToLower(name)]; ok {
		return true
	}
	normRel := normalizeRelRule(relDir)
	for _, pref := range p.ExcludePrefixes {
		if normRel == pref || strings.HasPrefix(normRel, pref+"/") {
			return true
		}
	}
	// A6 自收录防护：如果目录是进程日志目录或其子目录，强制跳过。
	if absPath != "" && len(p.ExtraLogDirs) > 0 {
		cleanAbs := filepath.Clean(absPath)
		for _, logDir := range p.ExtraLogDirs {
			if strings.EqualFold(cleanAbs, logDir) ||
				strings.HasPrefix(strings.ToLower(cleanAbs), strings.ToLower(logDir)+string(filepath.Separator)) {
				return true
			}
		}
	}
	// 若配置了 IncludeDirs，只进入「在 IncludeDirs 内」或「是某个 IncludeDir 的祖先」的目录。
	if len(p.IncludeDirs) > 0 && normRel != "" {
		allowed := false
		for _, inc := range p.IncludeDirs {
			if normRel == inc || strings.HasPrefix(normRel, inc+"/") || strings.HasPrefix(inc, normRel+"/") {
				allowed = true
				break
			}
		}
		if !allowed {
			return true
		}
	}
	return false
}

// AllowRelPath 判断相对路径 relPath（文件，正斜杠）是否满足三层收录规则（不含 .gitignore）。
// 同时供 A2 实时扫描与 A3 存量试算/清理复用，保证口径唯一。
func (p IngestPolicy) AllowRelPath(relPath string) bool {
	rel := normalizeRelRule(relPath)
	if rel == "" {
		return false
	}
	parts := strings.Split(rel, "/")
	name := parts[len(parts)-1]
	if strings.HasPrefix(name, ".") {
		return false
	}
	// 检查任意祖先目录
	for i := 0; i < len(parts)-1; i++ {
		seg := parts[i]
		if strings.HasPrefix(seg, ".") {
			return false
		}
		if _, ok := p.ExcludeDirNames[strings.ToLower(seg)]; ok {
			return false
		}
	}
	for _, pref := range p.ExcludePrefixes {
		if rel == pref || strings.HasPrefix(rel, pref+"/") {
			return false
		}
	}
	if len(p.IncludeDirs) > 0 {
		inScope := false
		for _, inc := range p.IncludeDirs {
			if rel == inc || strings.HasPrefix(rel, inc+"/") {
				inScope = true
				break
			}
		}
		if !inScope {
			return false
		}
	}
	if !IsIngestibleWithPolicy(name, p) {
		return false
	}
	for _, pat := range p.ExcludePatterns {
		if matchSimpleGlob(pat, rel, name) {
			return false
		}
	}
	return true
}

// TierForRelPath 根据目录前缀规则判定文件所属索引档位（B1）。
// 最长前缀优先；无规则匹配时，代码仓库根目录常见说明文档（README/AGENTS.md）按 D3 默认乙档，
// 其余走 DefaultTier。
func (p IngestPolicy) TierForRelPath(relPath string) IndexTier {
	rel := normalizeRelRule(relPath)
	bestLen := -1
	bestTier := p.DefaultTier
	for _, r := range p.TierRules {
		if rel == r.Prefix || strings.HasPrefix(rel, r.Prefix+"/") {
			if len(r.Prefix) > bestLen {
				bestLen = len(r.Prefix)
				bestTier = r.Tier
			}
		}
	}
	if bestLen >= 0 {
		return bestTier
	}
	return NormalizeIndexTier(string(p.DefaultTier))
}

func matchSimpleGlob(pat, relPath, baseName string) bool {
	pat = strings.TrimSpace(pat)
	if pat == "" {
		return false
	}
	if strings.Contains(pat, "/") {
		ok, _ := path.Match(strings.ToLower(pat), strings.ToLower(relPath))
		return ok
	}
	ok, _ := path.Match(strings.ToLower(pat), strings.ToLower(baseName))
	return ok
}

// gitignoreRule 表示单条 .gitignore 规则。
type gitignoreRule struct {
	baseDir string // .gitignore 所在目录相对于 vault root 的正斜杠路径，"" 表示根
	pattern string
	negate  bool
	dirOnly bool
}

// gitignoreMatcher 维护扫描期间收集的 .gitignore 规则。
type gitignoreMatcher struct {
	rules []gitignoreRule
}

func (m *gitignoreMatcher) loadDir(absDir, relDir string) {
	p := filepath.Join(absDir, ".gitignore")
	f, err := os.Open(p)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		negate := false
		if strings.HasPrefix(line, "!") {
			negate = true
			line = strings.TrimSpace(line[1:])
			if line == "" {
				continue
			}
		}
		dirOnly := strings.HasSuffix(line, "/")
		line = strings.TrimSuffix(line, "/")
		line = strings.TrimPrefix(line, "/")
		if line == "" {
			continue
		}
		m.rules = append(m.rules, gitignoreRule{
			baseDir: normalizeRelRule(relDir),
			pattern: filepath.ToSlash(line),
			negate:  negate,
			dirOnly: dirOnly,
		})
	}
}

func (m *gitignoreMatcher) ignored(relPath string, isDir bool) bool {
	if m == nil || len(m.rules) == 0 {
		return false
	}
	rel := normalizeRelRule(relPath)
	ignored := false
	for _, r := range m.rules {
		subRel := rel
		if r.baseDir != "" {
			if rel == r.baseDir {
				continue
			}
			if !strings.HasPrefix(rel, r.baseDir+"/") {
				continue
			}
			subRel = strings.TrimPrefix(rel, r.baseDir+"/")
		}
		if r.dirOnly && !isDir {
			// 目录规则也屏蔽其下文件
			if !strings.HasPrefix(subRel, r.pattern+"/") {
				continue
			}
			ignored = !r.negate
			continue
		}
		base := path.Base(subRel)
		matched := false
		if strings.Contains(r.pattern, "/") {
			matched, _ = path.Match(r.pattern, subRel)
		} else {
			matched, _ = path.Match(r.pattern, base)
		}
		if matched {
			ignored = !r.negate
		}
	}
	return ignored
}
