package session

import (
	"strings"
	"testing"
)

func TestFirstSummaryLine(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "skips handoff card markdown heading and strips list marker",
			in:   "## 0. Handoff Card\n- Goal: 修复工作台对话页回收站与权属校验\n- Status: 进行中",
			want: "Goal: 修复工作台对话页回收站与权属校验",
		},
		{
			name: "skips multiple headings and rules",
			in:   "# Title\n---\n### Section\n> **核心进展**：完成第一批修复",
			want: "核心进展：完成第一批修复",
		},
		{
			name: "skips fenced code block",
			in:   "## Summary\n```json\n{\"a\":1}\n```\n* 实际结论一行",
			want: "实际结论一行",
		},
		{
			name: "falls back to heading when only headings exist",
			in:   "## 仅标题摘要",
			want: "仅标题摘要",
		},
		{
			name: "truncates over 160 runes",
			in:   strings.Repeat("测", 170),
			want: strings.Repeat("测", 160) + "…",
		},
		{
			name: "empty input",
			in:   "   \n\t ",
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := firstSummaryLine(tc.in); got != tc.want {
				t.Fatalf("firstSummaryLine() = %q, want %q", got, tc.want)
			}
		})
	}
}
