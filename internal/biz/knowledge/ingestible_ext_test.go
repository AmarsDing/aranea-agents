package knowledge

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A2 + D6：IsIngestibleExt 判定默认可摄取扩展名（文档类 + Office + 图片；.log 排除，数据类按库开启）。
func TestIsIngestibleExt(t *testing.T) {
	ingestible := []string{
		// 文档类文本直读
		"a.md", "b.markdown", "c.txt", "d.text", "l.html", "m.htm",
		// 需抽取：Office
		"n.pdf", "o.doc", "p.docx", "q.xlsx", "r.pptx",
		// 需抽取：图片（D6 默认开启）
		"s.png", "t.jpg", "u.jpeg", "v.webp",
	}
	for _, name := range ingestible {
		assert.True(t, IsIngestibleExt(name), "%s 应可摄取", name)
	}

	notIngestibleDefault := []string{
		".hidden", "archive.zip", "binary.exe", "lib.dll", "data.db",
		"script.go", "style.css", "noext", "image.gif", "video.mp4",
		"e.log", "f.json", "g.csv", "h.tsv", "i.yaml", "j.yml", "k.xml",
	}
	for _, name := range notIngestibleDefault {
		assert.False(t, IsIngestibleExt(name), "%s 默认不应可摄取", name)
	}

	// 按库开启数据类扩展名后应可摄取（.log 仍强制拒绝）
	dataPolicy := BuildIngestPolicy(IngestConfig{EnableDataExts: true})
	for _, name := range []string{"f.json", "g.csv", "h.tsv", "i.yaml", "j.yml", "k.xml"} {
		assert.True(t, IsIngestibleWithPolicy(name, dataPolicy), "%s 开启数据类后应可摄取", name)
	}
	assert.False(t, IsIngestibleWithPolicy("e.log", dataPolicy), "e.log 始终不应可摄取")

	// 大小写不敏感
	assert.True(t, IsIngestibleExt("REPORT.PDF"), "大写扩展名应可摄取")
	assert.True(t, IsIngestibleExt("Note.MD"), "大小写混合应可摄取")
}

// M0：NeedsExtraction 区分「文本直读」与「需抽取编译」。
func TestNeedsExtraction(t *testing.T) {
	direct := []string{"a.md", "b.txt", "c.json", "d.html"}
	for _, name := range direct {
		assert.False(t, NeedsExtraction(name), "%s 应文本直读", name)
	}
	needExtract := []string{"a.pdf", "b.docx", "c.png", "d.jpg"}
	for _, name := range needExtract {
		assert.True(t, NeedsExtraction(name), "%s 应需抽取", name)
	}
}
