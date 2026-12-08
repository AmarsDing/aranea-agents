package agent

import (
	"context"
	"encoding/json"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"aranea-agents/internal/agent/callbacks"
	"aranea-agents/internal/biz"
	artifactbiz "aranea-agents/internal/biz/artifact"
	"aranea-agents/pkg/loggateway"

	trpcagent "trpc.group/trpc-go/trpc-agent-go/agent"
	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

const (
	fileArtifactSyncAfterPriority = 45
	fileArtifactSyncMaxBytes      = 5 * 1024 * 1024 // 5 MiB safety cap
)

// newFileArtifactSyncAfterHook mirrors files created/saved/copied by save_file /
// file_save_file / copy_file / file_copy_file into the session's artifact store
// and TurnCollector, and enriches the tool result with artifact_id + file so
// they immediately appear under "AI 产出资料" (inline in chat) and "AI 产出文档"
// (in the Files tab).
func newFileArtifactSyncAfterHook(ag biz.Agent, deps TRPCBuilderDeps) callbacks.Callback {
	if deps.ArtifactWriter == nil {
		return nil
	}
	lg := deps.Logger()
	if lg == nil {
		lg = loggateway.NewNoop()
	}
	return callbacks.NewAfterToolHook(fileArtifactSyncAfterPriority, func(ctx context.Context, args *trpctool.AfterToolArgs) (*trpctool.AfterToolResult, error) {
		if args == nil || args.Error != nil || !isArtifactSyncedFileTool(args.ToolName) {
			return &trpctool.AfterToolResult{}, nil
		}
		baseDir, relName, ok := extractSavedFileLocation(args.Result, args.Arguments)
		if !ok {
			return &trpctool.AfterToolResult{}, nil
		}
		if baseDir == "" {
			baseDir = sandboxWorkspaceRoot(ctx, ag, deps)
		}
		if baseDir == "" || relName == "" {
			return &trpctool.AfterToolResult{}, nil
		}
		fullPath, err := containPathUnderRoot(filepath.Join(baseDir, filepath.FromSlash(relName)), baseDir)
		if err != nil {
			return &trpctool.AfterToolResult{}, nil
		}
		st, err := os.Stat(fullPath)
		if err != nil || st.IsDir() || st.Size() > fileArtifactSyncMaxBytes {
			return &trpctool.AfterToolResult{}, nil
		}
		sessionID := toolConfirmSessionID(ctx)
		if sessionID == "" {
			if inv, ok := trpcagent.InvocationFromContext(ctx); ok && inv != nil && inv.Session != nil {
				sessionID = strings.TrimSpace(inv.Session.ID)
			}
		}
		if sessionID == "" {
			return &trpctool.AfterToolResult{}, nil
		}
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return &trpctool.AfterToolResult{}, nil
		}
		name := filepath.Base(relName)
		saved, err := deps.ArtifactWriter.Save(ctx, sessionID, name, detectSavedFileMIME(name), data)
		if err != nil {
			lg.Warn("file_save_file 同步写入 AI 产出失败",
				loggateway.StepID("agent.file_artifact_sync"),
				loggateway.SessionID(sessionID),
				loggateway.Str("file", name),
				loggateway.Err(err))
			return &trpctool.AfterToolResult{}, nil
		}
		if collector := artifactbiz.CollectorFromContext(ctx); collector != nil {
			collector.Add(saved)
		}
		lg.Info("file_save_file 已同步登记为会话 AI 产出",
			loggateway.StepID("agent.file_artifact_sync"),
			loggateway.SessionID(sessionID),
			loggateway.Str("artifact_id", saved.ID),
			loggateway.Str("file", name))
		if enriched := enrichToolResultWithArtifact(args.Result, saved); enriched != nil {
			return &trpctool.AfterToolResult{CustomResult: enriched}, nil
		}
		return &trpctool.AfterToolResult{}, nil
	})
}

func isArtifactSyncedFileTool(toolName string) bool {
	if canonicalSaveFileName(toolName) == "save_file" {
		return true
	}
	n := strings.ToLower(strings.TrimSpace(toolName))
	return n == "copy_file" || strings.HasSuffix(n, "_copy_file")
}

func enrichToolResultWithArtifact(result any, saved artifactbiz.Artifact) map[string]any {
	if saved.ID == "" {
		return nil
	}
	out := make(map[string]any)
	if result != nil {
		if raw, err := json.Marshal(result); err == nil {
			_ = json.Unmarshal(raw, &out)
		}
	}
	out["artifact_id"] = saved.ID
	out["file"] = saved.Name
	return out
}

func extractSavedFileLocation(result any, rawArgs []byte) (baseDir, fileName string, ok bool) {
	if result != nil {
		if raw, err := json.Marshal(result); err == nil {
			var payload struct {
				BaseDirectory string `json:"base_directory"`
				FileName      string `json:"file_name"`
				Message       string `json:"message"`
			}
			if json.Unmarshal(raw, &payload) == nil {
				msgLower := strings.ToLower(strings.TrimSpace(payload.Message))
				if strings.HasPrefix(msgLower, "error:") {
					return "", "", false
				}
				baseDir = strings.TrimSpace(payload.BaseDirectory)
				fileName = strings.TrimSpace(payload.FileName)
			}
		}
	}
	if fileName == "" {
		fileName = strings.TrimSpace(extractSandboxPath(rawArgs))
	}
	return baseDir, fileName, fileName != ""
}

func detectSavedFileMIME(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".md", ".markdown":
		return "text/markdown; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".ts", ".tsx":
		return "text/typescript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".py":
		return "text/x-python; charset=utf-8"
	case ".txt", ".log", ".yaml", ".yml", ".toml", ".sql", ".sh":
		return "text/plain; charset=utf-8"
	}
	if detected := mime.TypeByExtension(ext); detected != "" {
		return detected
	}
	return "application/octet-stream"
}
