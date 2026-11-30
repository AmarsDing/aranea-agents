package agent

import (
	"testing"

	"aranea-agents/internal/biz"
)

func TestBuildCacheKey_ProjectRootAffectsKey(t *testing.T) {
	ag := biz.Agent{ID: "agent-project-root-test"}
	plain := BuildCacheKey(ag, TRPCBuilderDeps{}, "toolhash", "", "")
	shared := BuildCacheKey(ag, TRPCBuilderDeps{TRPCToolAssemblyDeps: TRPCToolAssemblyDeps{ProjectRoot: "/workspace/projects/a/s1"}}, "toolhash", "", "")
	other := BuildCacheKey(ag, TRPCBuilderDeps{TRPCToolAssemblyDeps: TRPCToolAssemblyDeps{ProjectRoot: "/workspace/projects/a/s2"}}, "toolhash", "", "")
	if plain == shared || shared == other || plain == other {
		t.Fatal("project workspace roots must not share agent cache entries")
	}
}
