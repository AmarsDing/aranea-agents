package service_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	mcpv1 "aranea-agents/api/kratos/mcp_server/v1"
	"aranea-agents/internal/biz"
	mcpmetadata "aranea-agents/internal/mcp/metadata"
	"aranea-agents/internal/service"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/loggateway"

	emptypb "google.golang.org/protobuf/types/known/emptypb"
	"time"
)

type realMCPMetaEdit struct{}

func (realMCPMetaEdit) Parse(raw string) map[string]any             { return mcpmetadata.Parse(raw) }
func (realMCPMetaEdit) Marshal(m map[string]any) (string, error)    { return mcpmetadata.Marshal(m) }
func (realMCPMetaEdit) ApplyHealth(m map[string]any, hs string, ok bool, errMsg string, at time.Time) (map[string]any, string) {
	return mcpmetadata.ApplyHealth(m, hs, ok, errMsg, at)
}
func (realMCPMetaEdit) ApplyReconnect(m map[string]any, at time.Time) map[string]any {
	return mcpmetadata.ApplyReconnect(m, at)
}
func (realMCPMetaEdit) MarkHealthAlert(m map[string]any, at time.Time) map[string]any {
	return mcpmetadata.MarkHealthAlert(m, at)
}
func (realMCPMetaEdit) ApplyToolDiscovery(m map[string]any, count int, names []string, at time.Time) map[string]any {
	return mcpmetadata.ApplyToolDiscovery(m, count, names, at)
}
func (realMCPMetaEdit) ApplyToolDiscoveryError(m map[string]any, errMsg string, at time.Time) map[string]any {
	return mcpmetadata.ApplyToolDiscoveryError(m, errMsg, at)
}

type fakeRedesignDiscoverer struct {
	names []string
}

func (d *fakeRedesignDiscoverer) DiscoverTools(_ context.Context, _, _ string) ([]string, error) {
	return d.names, nil
}

type captureProber struct {
	lastConfigJSON string
	result         biz.MCPTestResult
}

func (p *captureProber) Evaluate(_ context.Context, _ bool, cfgJSON string) biz.MCPTestResult {
	p.lastConfigJSON = cfgJSON
	if p.result.Status == "" {
		return biz.MCPTestResult{OK: true, Status: "ok", Message: "ok"}
	}
	return p.result
}

type fakeInspector struct {
	tools      []biz.MCPServerInspectTool
	resources  []biz.MCPServerInspectResource
	callResult string
	callIsErr  bool
}

func (f *fakeInspector) InspectServer(_ context.Context, _, _ string, _ map[string]string) ([]biz.MCPServerInspectTool, []biz.MCPServerInspectResource, error) {
	return f.tools, f.resources, nil
}

func (f *fakeInspector) CallTool(_ context.Context, _, _ string, _ map[string]string, _ string, _ map[string]any) (string, bool, error) {
	return f.callResult, f.callIsErr, nil
}

func TestUpdateMCPServer_CanClearDescription(t *testing.T) {
	repo := &fakeMCPRepo{
		servers: map[string]biz.MCPServer{
			"s1": {
				ID:          "s1",
				Key:         "ctx7",
				Name:        "Context7",
				Description: "old description",
				Enabled:     true,
				ConfigJSON:  `{"transport":"streamable","url":"https://mcp.context7.com/mcp"}`,
				WorkspaceID: "ws-1",
			},
		},
	}
	uc := biz.NewMCPServerUsecase(repo, nil, &captureProber{}, realMCPMetaEdit{}, nil)
	svc := service.NewMCPServerService(uc, nil, nil, loggateway.NewNoop(), nil)

	ctx := workspace.WithContext(context.Background(), "ws-1")
	out, err := svc.UpdateMCPServer(ctx, &mcpv1.UpdateMCPServerRequest{
		Id: "s1",
		McpServer: &mcpv1.MCPServer{
			Id:          "s1",
			Key:         "ctx7",
			Name:        "Context7",
			Description: "",
			Enabled:     true,
			ConfigJson:  `{"transport":"streamable","url":"https://mcp.context7.com/mcp"}`,
		},
	})
	if err != nil {
		t.Fatalf("UpdateMCPServer failed: %v", err)
	}
	if out.GetDescription() != "" {
		t.Fatalf("expected cleared description, got %q", out.GetDescription())
	}
}

func TestValidateMCPServer_MergesRedactedSecretsWhenServerIDProvided(t *testing.T) {
	prober := &captureProber{}
	repo := &fakeMCPRepo{
		servers: map[string]biz.MCPServer{
			"s1": {
				ID:          "s1",
				Key:         "gh",
				Name:        "GitHub",
				Enabled:     true,
				ConfigJSON:  `{"transport":"streamable","url":"https://example.com/mcp","auth":{"type":"api_key","api_key":"real-secret-key"}}`,
				WorkspaceID: "ws-1",
			},
		},
	}
	uc := biz.NewMCPServerUsecase(repo, nil, prober, realMCPMetaEdit{}, nil)
	svc := service.NewMCPServerService(uc, nil, nil, loggateway.NewNoop(), nil)

	ctx := workspace.WithContext(context.Background(), "ws-1")
	resp, err := svc.ValidateMCPServer(ctx, &mcpv1.ValidateMCPServerRequest{
		ServerId:   "s1",
		Enabled:    true,
		ConfigJson: `{"transport":"streamable","url":"https://example.com/mcp","auth":{"type":"api_key","api_key":"******"}}`,
	})
	if err != nil {
		t.Fatalf("ValidateMCPServer failed: %v", err)
	}
	if !resp.GetOk() {
		t.Fatalf("expected ok=true, got %+v", resp)
	}
	if !strings.Contains(prober.lastConfigJSON, "real-secret-key") {
		t.Fatalf("expected merged secret in probed config, got %s", prober.lastConfigJSON)
	}
}

func TestTestMCPServer_StdioDiscoveryReplacesUnstartedMessage(t *testing.T) {
	prober := &captureProber{
		result: biz.MCPTestResult{
			OK:      true,
			Status:  "ok",
			Message: "stdio 命令校验通过，未在测试中启动子进程",
		},
	}
	repo := &fakeMCPRepo{
		servers: map[string]biz.MCPServer{
			"s1": {
				ID:          "s1",
				Key:         "fs",
				Name:        "Filesystem",
				Enabled:     true,
				ConfigJSON:  `{"transport":"stdio","command":"npx","args":["-y","@mcp/fs"]}`,
				WorkspaceID: "ws-1",
			},
		},
	}
	uc := biz.NewMCPServerUsecase(repo, nil, prober, realMCPMetaEdit{}, nil)
	uc.SetToolDiscoverer(&fakeRedesignDiscoverer{names: []string{"read_file", "list_dir"}})
	svc := service.NewMCPServerService(uc, nil, nil, loggateway.NewNoop(), nil)

	ctx := workspace.WithContext(context.Background(), "ws-1")
	resp, err := svc.TestMCPServer(ctx, &mcpv1.TestMCPServerRequest{Id: "s1"})
	if err != nil {
		t.Fatalf("TestMCPServer failed: %v", err)
	}
	if strings.Contains(resp.GetMessage(), "未在测试中启动子进程") {
		t.Fatalf("contradictory stdio message still present: %q", resp.GetMessage())
	}
	if !strings.Contains(resp.GetMessage(), "发现 2 个工具") {
		t.Fatalf("expected discovered tool count in message, got %q", resp.GetMessage())
	}
}

func TestMCPServer_CRUDInvalidatesHubCache(t *testing.T) {
	called := 0
	service.SetMCPHubCacheInvalidator(func() { called++ })
	t.Cleanup(func() { service.SetMCPHubCacheInvalidator(nil) })

	repo := &fakeMCPRepo{servers: map[string]biz.MCPServer{}}
	uc := biz.NewMCPServerUsecase(repo, nil, &captureProber{}, realMCPMetaEdit{}, nil)
	svc := service.NewMCPServerService(uc, nil, nil, loggateway.NewNoop(), nil)

	ctx := workspace.WithContext(context.Background(), "ws-1")
	created, err := svc.CreateMCPServer(ctx, &mcpv1.CreateMCPServerRequest{
		Key:        "demo",
		Name:       "Demo",
		Enabled:    true,
		ConfigJson: `{"transport":"stdio","command":"npx"}`,
	})
	if err != nil {
		t.Fatalf("CreateMCPServer failed: %v", err)
	}
	repo.servers[created.GetId()] = biz.MCPServer{
		ID: created.GetId(), Key: "demo", Name: "Demo", Enabled: true, WorkspaceID: "ws-1",
		ConfigJSON: `{"transport":"stdio","command":"npx"}`,
	}
	if _, err := svc.DeleteMCPServer(ctx, &mcpv1.DeleteMCPServerRequest{Id: created.GetId()}); err != nil {
		t.Fatalf("DeleteMCPServer failed: %v", err)
	}
	if called != 2 {
		t.Fatalf("expected 2 hub cache invalidations, got %d", called)
	}
}

func TestListMCPServers_FiltersAndFullCatalogSummary(t *testing.T) {
	repo := &fakeMCPRepo{
		servers: map[string]biz.MCPServer{
			"s1": {
				ID: "s1", Key: "ctx7", Name: "Context7", Enabled: true, WorkspaceID: "ws-1",
				ConfigJSON:   `{"transport":"streamable_http","url":"https://mcp.context7.com/mcp"}`,
				MetadataJSON: `{"health_status":"ok","tool_count":4}`,
			},
			"s2": {
				ID: "s2", Key: "fs", Name: "FS", Enabled: true, WorkspaceID: "ws-1",
				ConfigJSON:   `{"transport":"stdio","command":"npx"}`,
				MetadataJSON: `{"health_status":"error","last_error_message":"boom","tool_count":2}`,
			},
			"s3": {
				ID: "s3", Key: "off", Name: "Off", Enabled: false, WorkspaceID: "ws-1",
				ConfigJSON:   `{"transport":"sse","url":"https://example.com/sse"}`,
				MetadataJSON: `{}`,
			},
		},
	}
	uc := biz.NewMCPServerUsecase(repo, nil, &captureProber{}, realMCPMetaEdit{}, nil)
	svc := service.NewMCPServerService(uc, nil, nil, loggateway.NewNoop(), nil)

	ctx := workspace.WithContext(context.Background(), "ws-1")
	resp, err := svc.ListMCPServers(ctx, &mcpv1.ListMCPServersRequest{
		Page:         1,
		PageSize:     10,
		Transport:    "streamable",
		HealthStatus: "ok",
	})
	if err != nil {
		t.Fatalf("ListMCPServers failed: %v", err)
	}
	if resp.GetTotal() != 1 || len(resp.GetItems()) != 1 || resp.GetItems()[0].GetKey() != "ctx7" {
		t.Fatalf("unexpected filtered items: total=%d items=%v", resp.GetTotal(), resp.GetItems())
	}
	sum := resp.GetSummary()
	if sum == nil || sum.GetTotalServerCount() != 3 || sum.GetEnabledServerCount() != 2 ||
		sum.GetHealthyServerCount() != 1 || sum.GetErrorServerCount() != 1 || sum.GetTotalToolCount() != 6 {
		t.Fatalf("unexpected full catalog summary: %+v", sum)
	}
}

func TestInspectCallAndRuntimes(t *testing.T) {
	repo := &fakeMCPRepo{
		servers: map[string]biz.MCPServer{
			"s1": {
				ID: "s1", Key: "ctx7", Name: "Context7", Enabled: true, WorkspaceID: "ws-1",
				ConfigJSON: `{"transport":"streamable","url":"https://mcp.context7.com/mcp"}`,
			},
		},
	}
	uc := biz.NewMCPServerUsecase(repo, nil, &captureProber{}, realMCPMetaEdit{}, nil)
	uc.SetToolInspector(&fakeInspector{
		tools: []biz.MCPServerInspectTool{
			{Name: "resolve-library-id", Description: "Resolve lib", InputSchemaJSON: `{"type":"object"}`},
		},
		resources:  []biz.MCPServerInspectResource{{Name: "docs", URI: "mcp://docs"}},
		callResult: `{"content":[{"type":"text","text":"react"}]}`,
	})
	svc := service.NewMCPServerService(uc, nil, nil, loggateway.NewNoop(), nil)
	ctx := workspace.WithContext(context.Background(), "ws-1")

	ins, err := svc.InspectMCPServerTools(ctx, &mcpv1.InspectMCPServerToolsRequest{Id: "s1"})
	if err != nil || !ins.GetOk() || len(ins.GetTools()) != 1 || len(ins.GetResources()) != 1 {
		t.Fatalf("unexpected inspect result: err=%v resp=%+v", err, ins)
	}
	var meta map[string]any
	_ = json.Unmarshal([]byte(repo.servers["s1"].MetadataJSON), &meta)
	if meta["tool_count"] != float64(1) {
		t.Fatalf("expected persisted tool_count=1, got %+v", meta)
	}

	call, err := svc.CallMCPServerTool(ctx, &mcpv1.CallMCPServerToolRequest{
		Id:            "s1",
		ToolName:      "resolve-library-id",
		ArgumentsJson: `{"libraryName":"react"}`,
	})
	if err != nil || !call.GetOk() || !strings.Contains(call.GetResultJson(), "react") {
		t.Fatalf("unexpected call result: err=%v resp=%+v", err, call)
	}

	rts, err := svc.CheckMCPRuntimes(ctx, &emptypb.Empty{})
	if err != nil || len(rts.GetRuntimes()) != 5 {
		t.Fatalf("unexpected runtimes response: err=%v count=%d", err, len(rts.GetRuntimes()))
	}
}
