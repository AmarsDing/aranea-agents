package knowledge

import (
	"strings"
	"testing"
)

func TestCompileFactCheck_ChecksValuesNotHeadings(t *testing.T) {
	src := strings.Join([]string{
		"# 发布计划 v2.3.1",
		"## 背景说明",
		"后端端口 8810，前端端口 9402。",
		"定稿日期 2026-11-08，覆盖率 85%。",
		"再次确认端口 8810。",
		"共 43 个服务。", // 两位数不核对
	}, "\n")
	page := "## 关键事实\n后端端口：8810\n版本：v2.3.1\n定稿日期：2026-11-08"
	res := compileFactCheck(src, page)
	if res.TotalChecks != 5 {
		t.Fatalf("want 5 checked values (v2.3.1, 8810, 9402, 2026-11-08, 85%%), got %d: %+v", res.TotalChecks, res)
	}
	if res.PassedChecks != 3 {
		t.Fatalf("want 3 kept, got %d (missing %v)", res.PassedChecks, res.MissingFacts)
	}
	for _, m := range res.MissingFacts {
		if m == "背景说明" || m == "43" {
			t.Fatalf("headings and two-digit numbers must not be checked: %v", res.MissingFacts)
		}
	}
	if strings.Join(res.MissingFacts, ",") != "9402,85%" {
		t.Fatalf("missing order should follow priority then appearance, got %v", res.MissingFacts)
	}
}

func TestCompileFactCheck_NoValuesPasses(t *testing.T) {
	if res := compileFactCheck("# 说明\n只有文字。", "摘要"); res.PassRate != 1 || res.TotalChecks != 0 {
		t.Fatalf("source without values should pass trivially: %+v", res)
	}
}
