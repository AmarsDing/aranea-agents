package service

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	agentv1 "aranea-agents/api/kratos/agent/v1"
	v1 "aranea-agents/api/kratos/team/v1"
	"aranea-agents/internal/biz"
	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"

	"google.golang.org/protobuf/proto"
)

func TestAuditFix_TruncateObservatoryPayload_ValidUTF8(t *testing.T) {
	// Construct a string > 4096 bytes where multi-byte Chinese characters cross byte 4096.
	prefix := strings.Repeat("a", observatoryPayloadMaxBytes-1)
	raw := prefix + "你好世界测试内容"
	out := truncateObservatoryPayload(raw)
	if !utf8.ValidString(out) {
		t.Fatalf("truncateObservatoryPayload produced invalid UTF-8: len=%d", len(out))
	}
	if !strings.HasSuffix(out, "…[truncated]") {
		t.Fatalf("expected truncated suffix, got %q", out[len(out)-20:])
	}
}

func TestAuditFix_CompileTeamGraph_DraftPreviewAllowed(t *testing.T) {
	svc := newIDORTeamService()
	raw := `{"version":2,"mode":"sequential","members":[{"agent_id":"a1","role":"worker","name":"W1","enabled":true,"sort_order":10}]}`
	resp, err := svc.CompileTeamGraph(wsCtx("ws-b"), &v1.CompileTeamGraphRequest{
		TeamId:         "draft-preview",
		DefinitionJson: raw,
	})
	if err != nil {
		t.Fatalf("expected draft-preview with inline definition_json to succeed, got %v", err)
	}
	if resp == nil || resp.GetMode() != "sequential" {
		t.Fatalf("unexpected compile response: %+v", resp)
	}
}

func TestAuditFix_ArchiveAndRetryTeam_SharedTeamMutateDenied(t *testing.T) {
	svc := newIDORTeamService()
	tenantB := wsCtx("ws-b")

	if _, err := svc.ArchiveTeam(tenantB, &v1.ArchiveTeamRequest{TeamId: "team-shared"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("ArchiveTeam on shared team should fail closed with NotFound, got %v", err)
	}
	if _, err := svc.RetryTeam(tenantB, &v1.RetryTeamRequest{TeamId: "team-shared"}); !apierror.IsCode(err, apierror.CodeNotFound) {
		t.Fatalf("RetryTeam on shared team should fail closed with NotFound, got %v", err)
	}
}

func TestAuditFix_ListTeamRuns_OmittedTeamID_WorkspaceScoped(t *testing.T) {
	svc := newIDORTeamService()
	resp, err := svc.ListTeamRuns(wsCtx("ws-b"), &v1.ListTeamRunsRequest{Limit: 20})
	if err != nil {
		t.Fatalf("ListTeamRuns(ws-b): %v", err)
	}
	for _, r := range resp.GetItems() {
		if r.GetTeamId() == "team-private-a" {
			t.Fatalf("cross-workspace leak: ws-b received run %s of team-private-a", r.GetId())
		}
	}
}

func TestAuditFix_RealTeamOrchestrator_BroadcastsToAllWaiters(t *testing.T) {
	orch := NewRealTeamOrchestrator(loggateway.NewNoop())
	entry := &pendingTeamCompletion{stepID: "step-1"}
	orch.pending.Store("team-1", entry)

	ch1 := entry.subscribe()
	ch2 := entry.subscribe()

	orch.NotifyTeamCompletion("team-1", "run-99", true, "")

	ev1 := <-ch1
	ev2 := <-ch2
	if !ev1.Success || ev1.TeamRunID != "run-99" || ev1.StepID != "step-1" {
		t.Fatalf("waiter 1 got unexpected event: %+v", ev1)
	}
	if !ev2.Success || ev2.TeamRunID != "run-99" || ev2.StepID != "step-1" {
		t.Fatalf("waiter 2 got corrupted/zero event: %+v", ev2)
	}
}

func TestAuditFix_MaterializeTeamGraphDefinition_PreservesWorkspaceID(t *testing.T) {
	team := biz.Team{
		ID:          "team-ws-a",
		WorkspaceID: "ws-a",
		DisplayName: "Private Team",
	}
	def := biz.MaterializeTeamGraphDefinition(team, biz.GraphBuildConfig{EntryPoint: "n1", FinishPoint: "n1"}, nil, biz.DefinitionGraphSourcePreset)
	if def.WorkspaceID != "ws-a" {
		t.Fatalf("WorkspaceID = %q, want ws-a", def.WorkspaceID)
	}
}

func TestAuditFix_AgentPrivilegedSettingsGate(t *testing.T) {
	lowPrivCtx := auth.NewContext(context.Background(), &auth.Auth{
		UserID:      42,
		Access:      "user",
		WorkspaceID: "ws-a",
		Roles:       []string{"viewer"},
	})
	adminCtx := auth.NewContext(context.Background(), &auth.Auth{
		UserID:      1,
		Access:      "admin",
		WorkspaceID: "ws-a",
		Roles:       []string{"superadmin"},
	})

	cases := []struct {
		name string
		s    *biz.AgentRuntimeSettings
	}{
		{"ralph_verify_cmd", &biz.AgentRuntimeSettings{RalphLoopVerifyCommand: "rm -rf /"}},
		{"ralph_verify_dir", &biz.AgentRuntimeSettings{RalphLoopVerifyWorkDir: "/etc"}},
		{"local_executor", &biz.AgentRuntimeSettings{CodeExecutorType: "local"}},
		{"full_profile", &biz.AgentRuntimeSettings{ToolsProfile: "full"}},
		{"system_admin_profile", &biz.AgentRuntimeSettings{ToolsProfile: "system_admin"}},
		{"shell_exec_allow", &biz.AgentRuntimeSettings{ToolsAllowJSON: `["shell_exec"]`}},
		{"shell_alias_allow", &biz.AgentRuntimeSettings{ToolsAllowJSON: `["shell"]`}},
		{"exec_command_alias_allow", &biz.AgentRuntimeSettings{ToolsAllowJSON: `["exec_command"]`}},
		{"cli_admin_group", &biz.AgentRuntimeSettings{ToolsAllowJSON: `["group:cli_admin"]`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := assertAgentPrivilegedSettings(lowPrivCtx, tc.s); !apierror.IsCode(err, apierror.CodeForbidden) {
				t.Fatalf("low-priv user should be forbidden for %s, got %v", tc.name, err)
			}
			if err := assertAgentPrivilegedSettings(adminCtx, tc.s); err != nil {
				t.Fatalf("admin should be allowed for %s, got %v", tc.name, err)
			}
		})
	}

	// Legacy config_json payload when Settings == nil must not bypass tool.exec gate.
	legacyAgent := biz.Agent{
		ConfigJSON: `{"tools":{"profile":"full","allow":["shell"]}}`,
	}
	if err := assertAgentPrivilegedInput(lowPrivCtx, legacyAgent); !apierror.IsCode(err, apierror.CodeForbidden) {
		t.Fatalf("low-priv user legacy config_json should be forbidden, got %v", err)
	}
	if err := assertAgentPrivilegedInput(adminCtx, legacyAgent); err != nil {
		t.Fatalf("admin legacy config_json should be allowed, got %v", err)
	}
}

func TestAuditFix_FromProtoRuntime_DefaultsAndProvenanceFlag(t *testing.T) {
	s := fromProtoRuntime(&agentv1.AgentRuntimeSettings{
		EvolutionSelfEvolve: true,
	})
	if !s.IntentSkipEnabled || !s.ClarificationEnabled || !s.CompressionBufferAdaptive {
		t.Fatalf("API-uncovered default-ON flags zeroed: intentSkip=%v clarify=%v adaptive=%v",
			s.IntentSkipEnabled, s.ClarificationEnabled, s.CompressionBufferAdaptive)
	}
	if s.L4DecayIntervalHours != 0 {
		t.Fatalf("omitted L4DecayIntervalHours must remain 0 so Update inherits persisted cadence, got %d", s.L4DecayIntervalHours)
	}
	if !s.SelfEvolve {
		t.Fatal("EvolutionSelfEvolve was not mapped to SelfEvolve")
	}
	if s.L3InjectProvenanceSet {
		t.Fatal("L3InjectProvenanceSet should be false when proto optional field is omitted")
	}

	s2 := fromProtoRuntime(&agentv1.AgentRuntimeSettings{
		L3InjectProvenance: proto.Bool(false),
	})
	if !s2.L3InjectProvenanceSet || s2.L3InjectProvenance {
		t.Fatalf("explicit false should set L3InjectProvenanceSet=true and L3InjectProvenance=false: %+v", s2)
	}
}

func TestAuditFix_FromProtoAgent_OptionalBoolPreservesNil(t *testing.T) {
	omitted := fromProtoAgent(&agentv1.Agent{Id: "a1", DisplayName: "A1"})
	if omitted.IsDefault != nil || omitted.IsFavorite != nil {
		t.Fatalf("omitted optional bools must remain nil so PATCH does not clear flags: isDefault=%v isFavorite=%v",
			omitted.IsDefault, omitted.IsFavorite)
	}

	explicitFalse := fromProtoAgent(&agentv1.Agent{
		Id:         "a1",
		IsDefault:  proto.Bool(false),
		IsFavorite: proto.Bool(true),
	})
	if explicitFalse.IsDefault == nil || *explicitFalse.IsDefault != false {
		t.Fatalf("explicit false IsDefault not preserved: %v", explicitFalse.IsDefault)
	}
	if explicitFalse.IsFavorite == nil || *explicitFalse.IsFavorite != true {
		t.Fatalf("explicit true IsFavorite not preserved: %v", explicitFalse.IsFavorite)
	}

	pb := toProtoAgent(explicitFalse)
	if pb.IsDefault == nil || *pb.IsDefault != false || pb.IsFavorite == nil || *pb.IsFavorite != true {
		t.Fatalf("toProtoAgent lost optional bool values: isDefault=%v isFavorite=%v", pb.IsDefault, pb.IsFavorite)
	}
}

func TestAuditFix_FromProtoRuntime_L4DecayRoundTrip(t *testing.T) {
	in := &agentv1.AgentRuntimeSettings{
		L4DecayIntervalHours: 48,
		L4DecayOverridesJson: `{"identity":720}`,
	}
	bizVal := fromProtoRuntime(in)
	if bizVal.L4DecayIntervalHours != 48 || bizVal.L4DecayOverridesJSON != `{"identity":720}` {
		t.Fatalf("fromProtoRuntime lost L4 decay settings: hours=%d overrides=%q",
			bizVal.L4DecayIntervalHours, bizVal.L4DecayOverridesJSON)
	}
	out := toProtoRuntime(bizVal)
	if out.GetL4DecayIntervalHours() != 48 || out.GetL4DecayOverridesJson() != `{"identity":720}` {
		t.Fatalf("toProtoRuntime lost L4 decay settings: hours=%d overrides=%q",
			out.GetL4DecayIntervalHours(), out.GetL4DecayOverridesJson())
	}
}

func TestAuditFix_CloneCustomTeamGraphDefinition_PreservesCustomTopology(t *testing.T) {
	src := &biz.GraphDefinition{
		ID:          "graph-src",
		TeamID:      "team-src",
		WorkspaceID: "ws-shared",
		Name:        "Original",
		Description: "Custom pipeline",
		Nodes:       []biz.NodeDef{{ID: "n1", Type: "agent"}, {ID: "n2", Type: "agent"}},
		Edges:       []biz.EdgeDef{{From: "n1", To: "n2"}},
		EntryPoint:  "n1",
		FinishPoint: "n2",
		Metadata: map[string]any{
			biz.GraphMetadataLayoutKey:          map[string]any{"n1": map[string]any{"x": 10, "y": 20}},
			biz.GraphMetadataTeamOwnedKey:       true,
			biz.GraphMetadataTeamSourceKey:      biz.DefinitionGraphSourceCustom,
			biz.GraphMetadataTeamAutoCreatedKey: true,
			"_version_history":                  []any{"v1"},
		},
	}
	dupTeam := biz.Team{ID: "team-dup", DisplayName: "Original Copy", WorkspaceID: "ws-tenant"}
	cloned := biz.CloneCustomTeamGraphDefinition(dupTeam, src)
	if cloned == nil {
		t.Fatal("expected non-nil cloned graph")
	}
	if cloned.ID != "" || cloned.TeamID != "team-dup" || cloned.WorkspaceID != "ws-tenant" {
		t.Fatalf("unexpected cloned identity: id=%q team=%q ws=%q", cloned.ID, cloned.TeamID, cloned.WorkspaceID)
	}
	if len(cloned.Nodes) != 2 || len(cloned.Edges) != 1 {
		t.Fatalf("topology not preserved: nodes=%d edges=%d", len(cloned.Nodes), len(cloned.Edges))
	}
	if cloned.Metadata[biz.GraphMetadataTeamSourceKey] != biz.DefinitionGraphSourceCustom {
		t.Fatalf("expected custom source metadata, got %v", cloned.Metadata[biz.GraphMetadataTeamSourceKey])
	}
	if _, hasHistory := cloned.Metadata["_version_history"]; hasHistory {
		t.Fatal("_version_history must be stripped from cloned graph")
	}
	if _, hasLayout := cloned.Metadata[biz.GraphMetadataLayoutKey]; !hasLayout {
		t.Fatal("layout metadata must be preserved in cloned graph")
	}
}

func TestAuditFix_CanMutateSharedResource(t *testing.T) {
	superCtx := auth.NewContext(context.Background(), &auth.Auth{UserID: 1, Roles: []string{"superadmin"}})
	sysadminDefaultCtx := auth.NewContext(context.Background(), &auth.Auth{UserID: 2, Roles: []string{"sysadmin"}})
	tenantAdminCtx := auth.NewContext(context.Background(), &auth.Auth{UserID: 3, Access: "admin", Roles: []string{"sysadmin"}})
	userDefaultCtx := auth.NewContext(context.Background(), &auth.Auth{UserID: 4, Access: "user", Roles: []string{"user"}})

	if !canMutateSharedResource(superCtx, "ws-tenant") {
		t.Fatal("superadmin must be able to mutate shared resources")
	}
	if !canMutateSharedResource(sysadminDefaultCtx, "default") {
		t.Fatal("default-workspace sysadmin must be able to mutate shared resources")
	}
	if canMutateSharedResource(tenantAdminCtx, "ws-tenant") {
		t.Fatal("non-default tenant admin must NOT mutate shared resources")
	}
	if canMutateSharedResource(userDefaultCtx, "default") {
		t.Fatal("regular default-workspace user must NOT mutate shared resources")
	}
}
