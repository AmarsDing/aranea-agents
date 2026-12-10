// Package acp 实现 ACP（Agent Client Protocol）客户端子集。
// 协议：JSON-RPC 2.0 over stdio NDJSON。仅实现本模块所需方法：
// initialize / session/new / session/load / session/prompt / session/cancel（出站），
// session/update / session/request_permission（入站）。
// 参考：agentclientprotocol.com（protocol version 1）。
package acp

import "encoding/json"

// ProtocolVersion 是当前协商的 ACP 协议版本。
const ProtocolVersion = 1

// ACP 方法名。
const (
	MethodInitialize        = "initialize"
	MethodSessionNew        = "session/new"
	MethodSessionLoad       = "session/load"
	MethodSessionPrompt     = "session/prompt"
	MethodSessionCancel     = "session/cancel"
	MethodSessionUpdate     = "session/update"
	MethodRequestPermission = "session/request_permission"
	// MethodSessionSetConfigOption 设会话配置项（模型、思考强度等；适配器在 session/new 里列出可选项）。
	MethodSessionSetConfigOption = "session/set_config_option"
	// MethodAraneaPing M4 活跃性监管私有探测方法：对端回任何合法 JSON-RPC
	// 响应（含 -32601 Method not found）即计为存活。
	MethodAraneaPing = "_aranea/ping"
)

// StopReason 是 session/prompt 的结束原因。
const (
	StopReasonEndTurn   = "end_turn"
	StopReasonCancelled = "cancelled"
)

// Permission outcome 取值。
const (
	PermissionOutcomeSelected  = "selected"
	PermissionOutcomeCancelled = "cancelled"
)

// ClientCapabilities 声明客户端能力（本实现全部关闭：文件/终端由 agent 本地执行）。
type ClientCapabilities struct {
	FS       FileSystemCapabilities `json:"fs"`
	Terminal bool                   `json:"terminal"`
}

// FileSystemCapabilities 对应 ACP fs 能力组。
type FileSystemCapabilities struct {
	ReadTextFile  bool `json:"readTextFile"`
	WriteTextFile bool `json:"writeTextFile"`
}

// ClientInfo 声明 ACP 客户端产品标识（豆包 CLI 等严格 ACP v1 实现要求非空 name）。
type ClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// InitializeParams 是 initialize 请求参数。
type InitializeParams struct {
	ProtocolVersion    int                `json:"protocolVersion"`
	ClientInfo         *ClientInfo        `json:"clientInfo,omitempty"`
	ClientCapabilities ClientCapabilities `json:"clientCapabilities"`
}

// InitializeResult 是 initialize 响应。
type InitializeResult struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentCapabilities AgentCapabilities `json:"agentCapabilities"`
}

// AgentCapabilities 只保留关心的字段。未知能力保持 false。
type AgentCapabilities struct {
	LoadSession      bool `json:"loadSession,omitempty"`
	ForkSession      bool `json:"forkSession,omitempty"`
	ModelSwitch      bool `json:"modelSwitch,omitempty"`
	NativeResume     bool `json:"nativeResume,omitempty"`
	ProviderRollback bool `json:"providerRollback,omitempty"`
	ActiveSteering   bool `json:"activeSteering,omitempty"`
	EmbeddedContext  bool `json:"-"` // 占位：暂不使用 promptCapabilities
}

// NewSessionParams 是 session/new 请求参数。
type NewSessionParams struct {
	CWD        string `json:"cwd"`
	MCPServers []any  `json:"mcpServers"`
}

// NewSessionResult 是 session/new 响应。
type NewSessionResult struct {
	SessionID     string                `json:"sessionId"`
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
}

// SessionConfigOption 是适配器列出的一个会话配置项（category：model / thought_level / mode …）。
type SessionConfigOption struct {
	ID           string              `json:"id"`
	Name         string              `json:"name,omitempty"`
	Category     string              `json:"category,omitempty"`
	Type         string              `json:"type,omitempty"`
	CurrentValue json.RawMessage     `json:"currentValue,omitempty"`
	Options      []ConfigOptionValue `json:"options,omitempty"`
}

// ConfigOptionValue 是可选值；分组时 Options 里是组内的值。
type ConfigOptionValue struct {
	Value   string              `json:"value,omitempty"`
	Name    string              `json:"name,omitempty"`
	Options []ConfigOptionValue `json:"options,omitempty"`
}

// Values 展开全部可选值（含分组里的）。
func (o SessionConfigOption) Values() []string {
	var out []string
	var walk func([]ConfigOptionValue)
	walk = func(vs []ConfigOptionValue) {
		for _, v := range vs {
			if v.Value != "" {
				out = append(out, v.Value)
			}
			walk(v.Options)
		}
	}
	walk(o.Options)
	return out
}

// SetConfigOptionParams 是 session/set_config_option 请求参数。
type SetConfigOptionParams struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Value     string `json:"value"`
}

// LoadSessionParams 是 session/load 请求参数。
type LoadSessionParams struct {
	SessionID  string `json:"sessionId"`
	CWD        string `json:"cwd"`
	MCPServers []any  `json:"mcpServers"`
}

// ContentBlock 是 ACP 内容块（只用 text）。
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// PromptParams 是 session/prompt 请求参数。
type PromptParams struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
}

// PromptResult 是 session/prompt 响应。
type PromptResult struct {
	StopReason string `json:"stopReason"`
}

// CancelNotificationParams 是 session/cancel 通知参数。
type CancelNotificationParams struct {
	SessionID string `json:"sessionId"`
}

// SessionNotification 是 session/update 通知参数。
type SessionNotification struct {
	SessionID string        `json:"sessionId"`
	Update    SessionUpdate `json:"update"`
	// Meta 厂商扩展透传（M4 设计 §F：codebuddy 等在通知根携带 _meta）。
	Meta json.RawMessage `json:"_meta,omitempty"`
}

// SessionUpdate 是流式更新载荷（兼容 ACP v1 的对象型 content 与数组型 tool_call content）。
type SessionUpdate struct {
	Kind       string          `json:"sessionUpdate"` // agent_message_chunk / agent_thought_chunk / tool_call / tool_call_update / plan / ...
	Content    *ContentBlock   `json:"-"`             // 解码后的文本内容（兼容单对象与 ToolCallContent 数组）
	RawContent json.RawMessage `json:"content,omitempty"`
	Title      string          `json:"title,omitempty"` // tool_call 标题
	ToolCallID string          `json:"toolCallId,omitempty"`
	ToolKind   string          `json:"kind,omitempty"`     // execute / read / edit / search / fetch / ...
	Status     string          `json:"status,omitempty"`   // pending / in_progress / completed / failed
	RawInput   json.RawMessage `json:"rawInput,omitempty"` // 工具调用原始入参 JSON
	// Meta 厂商扩展透传（M4 设计 §F：update 内 _meta 保留原文，供活跃性/
	// 降级诊断消费；不认识的 key 不得丢弃）。
	Meta json.RawMessage `json:"_meta,omitempty"`
}

type rawSessionUpdate SessionUpdate

// UnmarshalJSON 同时兼容 content 为单个 ContentBlock 对象（agent_message_chunk）
// 与 ToolCallContent 数组（ACP v1 的 tool_call / tool_call_update），避免数组型帧在反序列化阶段被静默丢弃。
func (u *SessionUpdate) UnmarshalJSON(data []byte) error {
	var raw rawSessionUpdate
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*u = SessionUpdate(raw)
	u.Content = decodeFlexibleContent(raw.RawContent)
	return nil
}

func decodeFlexibleContent(raw json.RawMessage) *ContentBlock {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	switch raw[0] {
	case '{':
		var cb ContentBlock
		if err := json.Unmarshal(raw, &cb); err == nil && (cb.Text != "" || cb.Type != "") {
			return &cb
		}
		var wrapped struct {
			Type    string        `json:"type"`
			Content *ContentBlock `json:"content"`
			Path    string        `json:"path"`
		}
		if err := json.Unmarshal(raw, &wrapped); err == nil {
			if wrapped.Content != nil && wrapped.Content.Text != "" {
				return wrapped.Content
			}
			if wrapped.Path != "" {
				return &ContentBlock{Type: wrapped.Type, Text: wrapped.Path}
			}
		}
	case '[':
		var items []struct {
			Type    string        `json:"type"`
			Text    string        `json:"text"`
			Path    string        `json:"path"`
			Content *ContentBlock `json:"content"`
		}
		if err := json.Unmarshal(raw, &items); err == nil {
			var parts []string
			for _, it := range items {
				switch {
				case it.Content != nil && it.Content.Text != "":
					parts = append(parts, it.Content.Text)
				case it.Text != "":
					parts = append(parts, it.Text)
				case it.Path != "":
					parts = append(parts, it.Path)
				}
			}
			if len(parts) > 0 {
				text := parts[0]
				for i := 1; i < len(parts); i++ {
					text += "\n" + parts[i]
				}
				return &ContentBlock{Type: "text", Text: text}
			}
		}
	}
	return nil
}

// ToolCallInfo 是 request_permission 中的工具调用信息。
type ToolCallInfo struct {
	ToolCallID string          `json:"toolCallId"`
	Title      string          `json:"title"`
	Kind       string          `json:"kind,omitempty"`
	RawInput   json.RawMessage `json:"rawInput,omitempty"`
}

// PermissionOption 是可选项（allow_once / allow_always / reject_once / reject_always）。
type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
}

// PermissionRequestParams 是 session/request_permission 请求参数。
type PermissionRequestParams struct {
	SessionID string             `json:"sessionId"`
	ToolCall  ToolCallInfo       `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

// PermissionOutcome 是审批结论。
type PermissionOutcome struct {
	Outcome  string `json:"outcome"`            // selected / cancelled
	OptionID string `json:"optionId,omitempty"` // outcome=selected 时的选项
}

// PermissionResult 是 session/request_permission 响应。
type PermissionResult struct {
	Outcome PermissionOutcome `json:"outcome"`
}
