package knowledge

import (
	"path/filepath"
	"strings"
)

// M0 摄取编译层：vault 文件夹同步的可摄取扩展名白名单。
// 设计要点（knowledge-self-governing-graph.implementation.md M0）：
//   - 本文件在 biz 层，只做扩展名判定，不依赖 infra 抽取器（保持分层：biz 不 import internal/knowledge）。
//   - 两类：文本直读（零成本）与需抽取（office/图片，由 applier 编译为 Markdown）。

// docTextExts 文档类文本直读集合（A2 默认收录，不再包含 .log）。
var docTextExts = map[string]struct{}{
	".md": {}, ".markdown": {}, ".txt": {}, ".text": {},
	".html": {}, ".htm": {},
}

// dataTextExts 数据类文本直读集合（A2 改为按库开启，默认不收）。
var dataTextExts = map[string]struct{}{
	".json": {}, ".csv": {}, ".tsv": {}, ".yaml": {}, ".yml": {}, ".xml": {},
}

// extractDocExts 需抽取文档集合（office / PDF，A2 默认收录）。
var extractDocExts = map[string]struct{}{
	".pdf": {}, ".doc": {}, ".docx": {}, ".xlsx": {}, ".pptx": {},
}

// imageExts 图片抽取集合（D6 默认开启，可按库关闭）。
var imageExts = map[string]struct{}{
	".png": {}, ".jpg": {}, ".jpeg": {}, ".webp": {},
}

// extOf 取文件名的规范化扩展名（含点号、小写）。无扩展名返回空串。
func extOf(name string) string {
	return strings.ToLower(filepath.Ext(name))
}

// IsImageExt 报告文件名是否为图片扩展名。
func IsImageExt(name string) bool {
	_, ok := imageExts[extOf(name)]
	return ok
}

// IsIngestibleWithPolicy 按库级策略判定文件扩展名是否允许收录（A2）。
func IsIngestibleWithPolicy(name string, policy IngestPolicy) bool {
	ext := extOf(name)
	if ext == "" {
		return false
	}
	if _, ok := docTextExts[ext]; ok {
		return true
	}
	if _, ok := extractDocExts[ext]; ok {
		return true
	}
	if policy.EnableDataExts {
		if _, ok := dataTextExts[ext]; ok {
			return true
		}
	}
	if policy.EnableImages {
		if _, ok := imageExts[ext]; ok {
			return true
		}
	}
	return false
}

// IsIngestibleExt 报告文件名是否可被默认策略摄取（兼容旧调用方）。
func IsIngestibleExt(name string) bool {
	return IsIngestibleWithPolicy(name, DefaultIngestPolicy())
}

// NeedsExtraction 报告该文件是否需经抽取器编译（true）还是文本直读（false）。
// 仅对 IsIngestibleExt 为 true 的名字有意义；不可摄取名字按直读处理（调用方先过白名单）。
func NeedsExtraction(name string) bool {
	ext := extOf(name)
	if _, ok := extractDocExts[ext]; ok {
		return true
	}
	_, ok := imageExts[ext]
	return ok
}
