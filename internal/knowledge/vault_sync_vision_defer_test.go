package knowledge

import (
	"context"
	"errors"
	"testing"

	bizknowledge "aranea-agents/internal/biz/knowledge"
)

func TestVisionDeferReason(t *testing.T) {
	cases := []struct {
		err  error
		ok   bool
		want string
	}{
		{errors.New("[KNOWLEDGE/UNAVAILABLE] no vision-capable LLM available for vision extract"), true, "未处理：缺视觉模型"},
		{errors.New(`vision extract "a.jpg": [PROVIDER/INTERNAL] POST "http://x/v1/chat/completions": 401 Unauthorized "Unauthorized"`), true, "未处理：视觉模型调用被拒（401/403），请检查模型密钥"},
		{errors.New(`vision extract "a.jpg": 403 Forbidden`), true, "未处理：视觉模型调用被拒（401/403），请检查模型密钥"},
		{errors.New(`vision extract "a.jpg": 500 Internal Server Error`), false, ""},
		{errors.New(`read document "a.pdf": failed to extract text`), false, ""},
		{nil, false, ""},
	}
	for _, c := range cases {
		got, ok := visionDeferReason(c.err)
		if ok != c.ok || got != c.want {
			t.Errorf("visionDeferReason(%v) = %q,%v want %q,%v", c.err, got, ok, c.want, c.ok)
		}
	}
}

func TestBuildChunksWithLimit_RejectsHugeBodyBeforeChunking(t *testing.T) {
	a := &VaultSyncApplier{}
	huge := make([]byte, 2*maxChunkBodyBytesPerChunk*10+1)
	for i := range huge {
		huge[i] = 'x' // 单行无换行：正是让分块器变慢的形态
	}
	_, _, err := a.buildChunksWithLimit(context.Background(), bizknowledge.Collection{ID: "c"}, "d", string(huge), false, 10)
	if !isChunkLimitExceededErr(err) {
		t.Fatalf("huge body must be rejected before chunking, got %v", err)
	}
}
