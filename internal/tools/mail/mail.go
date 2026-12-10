// Package mail 实现 agent 侧邮件四动词（E 阶段 W1d，需求文档 §1.3「agent
// 触达」）：
//
//   - mail_list    — 读本会话属主的邮件列表（只读，低风险，种子默认开）。
//   - mail_read    — 读单封邮件正文（只读，低风险）。
//   - mail_search  — 本人邮件关键词检索（只读，低风险）。
//   - mail_to_task — 邮件转个人任务（中风险，种子默认关按 agent 授予；幂等——
//     task_ref 非空返回既有引用，任务含正文与回链）。
//
// 身份解析在 service 层适配口完成：工具只带 GateSessionID 注入的 sessionID，
// user/workspace 由适配器查会话落位（agent 不可自报身份）。
//
// 装配：tools 表种子 mail=enabled=true（只读三动词默认开）、mail_task=
// enabled=false（转任务按 agent 授予）；Service 为 nil 时工具集被裁剪
// （诚实降级，不伪造空表）。
package mail

import (
	"context"
	"encoding/json"
	"strings"

	"aranea-agents/internal/biz/decision"
	"aranea-agents/pkg/apierror"

	trpctool "trpc.group/trpc-go/trpc-agent-go/tool"
)

// MessageView 是邮件的工具结果投影（仅展示字段；body 仅 read 动词返回）。
type MessageView struct {
	ID             string `json:"id"`
	AccountID      string `json:"account_id,omitempty"`
	Subject        string `json:"subject"`
	Sender         string `json:"sender"`
	Snippet        string `json:"snippet"`
	ReceivedAt     string `json:"received_at,omitempty"` // RFC3339
	HasAttachments bool   `json:"has_attachments"`
	TaskRef        string `json:"task_ref,omitempty"`
}

// MessageDetailView 单封邮件详情（read 动词）。
type MessageDetailView struct {
	MessageView
	Body string `json:"body"`
}

// Service 是邮件工具的服务端窄口（由 service 层 officeMailTool 适配器满足：
// session→user 解析 + office.MailMessageUsecase 调用）。
// Stability:evolving
type Service interface {
	// ListMyMessages 返回会话属主的邮件分页（accountID 空=全账号聚合），
	// 按收件时间倒序。
	ListMyMessages(ctx context.Context, sessionID, accountID string, page, pageSize int) ([]MessageView, int64, error)
	// ReadMyMessage 读单封邮件全文（属主隔离在服务端）。
	ReadMyMessage(ctx context.Context, sessionID, messageID string) (*MessageDetailView, error)
	// SearchMyMessages 本人邮件关键词检索（subject/sender/body），按收件时间
	// 倒序限量。
	SearchMyMessages(ctx context.Context, sessionID, query string, limit int) ([]MessageView, error)
	// ToTask 邮件转个人任务（幂等：task_ref 非空返回既有引用）。
	ToTask(ctx context.Context, sessionID, messageID, titleOverride string) (string, error)
}

// ContactView 邮件往来联系人（供发信前按姓名/前缀查真实邮箱地址）。
type ContactView struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
	Count   int    `json:"count"`
}

// AccountView 当前用户已配置的发信/收信邮箱账号摘要（不含任何凭据）。
type AccountView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	CanSend bool   `json:"can_send"`
}

// SendMailInput 发信入参（支持直接附带当前会话上传的图片/文件产物）。
type SendMailInput struct {
	AccountID          string   `json:"account_id"`
	To                 string   `json:"to"`
	Cc                 string   `json:"cc"`
	Subject            string   `json:"subject"`
	Body               string   `json:"body"`
	ArtifactIDs        []string `json:"artifact_ids"`
	AttachSessionFiles bool     `json:"attach_session_files"`
}

// SendMailReceipt 发信真实回执（明确标识是否已通过 SMTP 发出、发件箱、收件人、附件及本地已发送消息 ID）。
type SendMailReceipt struct {
	Status          string   `json:"status"`
	Sent            bool     `json:"sent"`
	SentMessageID   string   `json:"sent_message_id"`
	AccountID       string   `json:"account_id"`
	From            string   `json:"from"`
	To              string   `json:"to"`
	Cc              string   `json:"cc,omitempty"`
	Subject         string   `json:"subject"`
	AttachedFiles   []string `json:"attached_files,omitempty"`
	AttachmentCount int      `json:"attachment_count"`
	SentAt          string   `json:"sent_at"`
}

// SendService 可选扩展窄口：支持查联系人/发件账号与真实 SMTP 发信（含会话附件）。
type SendService interface {
	LookupContacts(ctx context.Context, sessionID, query string, limit int) ([]ContactView, []AccountView, error)
	SendMyMail(ctx context.Context, sessionID string, in SendMailInput) (*SendMailReceipt, error)
}

// NewToolset 构造邮件工具集；svc 为 nil 返回 nil（未装配邮件模块时不暴露）。
// 若 svc 同时实现 SendService，则一并暴露 mail_contacts 与 mail_send。
func NewToolset(svc Service) []trpctool.CallableTool {
	if svc == nil {
		return nil
	}
	tools := []trpctool.CallableTool{
		&listTool{svc: svc},
		&readTool{svc: svc},
		&searchTool{svc: svc},
	}
	if sender, ok := svc.(SendService); ok {
		tools = append(tools, &contactsTool{svc: sender}, &sendTool{svc: sender})
	}
	return tools
}

// NewTaskToolset 构造转任务动词工具集（中风险，独立授权键 mail_task）；
// svc 为 nil 返回 nil。
func NewTaskToolset(svc Service) []trpctool.CallableTool {
	if svc == nil {
		return nil
	}
	return []trpctool.CallableTool{
		&toTaskTool{svc: svc},
	}
}

// ---------- mail_list ----------

type listTool struct{ svc Service }

func (t *listTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "mail_list",
		Description: "List the current user's office mailbox messages, newest first. " +
			"Optional account_id scopes to one mail account. Read-only.",
		InputSchema: &trpctool.Schema{
			Type:        "object",
			Description: "List mailbox messages",
			Properties: map[string]*trpctool.Schema{
				"account_id": {Type: "string", Description: "Optional mail account id filter"},
				"page":       {Type: "integer", Description: "Page number (default 1)"},
				"page_size":  {Type: "integer", Description: "Page size (default 20, max 50)"},
			},
		},
	}
}

func (t *listTool) Call(ctx context.Context, args []byte) (any, error) {
	var in struct {
		AccountID string `json:"account_id"`
		Page      int    `json:"page"`
		PageSize  int    `json:"page_size"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_list: invalid args: "+err.Error())
	}
	if in.Page <= 0 {
		in.Page = 1
	}
	if in.PageSize <= 0 {
		in.PageSize = 20
	}
	if in.PageSize > 50 {
		in.PageSize = 50
	}
	sessionID := decision.GateSessionIDFromContext(ctx)
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_list: session context unavailable")
	}
	items, total, err := t.svc.ListMyMessages(ctx, sessionID, strings.TrimSpace(in.AccountID), in.Page, in.PageSize)
	if err != nil {
		return nil, err
	}
	return map[string]any{"messages": items, "total": total}, nil
}

// ---------- mail_read ----------

type readTool struct{ svc Service }

func (t *readTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "mail_read",
		Description: "Read one mailbox message in full (subject, sender, body). " +
			"Only messages owned by the current user are accessible. Read-only.",
		InputSchema: &trpctool.Schema{
			Type:        "object",
			Description: "Read one message",
			Properties: map[string]*trpctool.Schema{
				"message_id": {Type: "string", Description: "Message id (from mail_list/mail_search)"},
			},
			Required: []string{"message_id"},
		},
	}
}

func (t *readTool) Call(ctx context.Context, args []byte) (any, error) {
	var in struct {
		MessageID string `json:"message_id"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_read: invalid args: "+err.Error())
	}
	if strings.TrimSpace(in.MessageID) == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_read: message_id is required")
	}
	sessionID := decision.GateSessionIDFromContext(ctx)
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_read: session context unavailable")
	}
	msg, err := t.svc.ReadMyMessage(ctx, sessionID, strings.TrimSpace(in.MessageID))
	if err != nil {
		return nil, err
	}
	return msg, nil
}

// ---------- mail_search ----------

type searchTool struct{ svc Service }

func (t *searchTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "mail_search",
		Description: "Search the current user's mailbox by keyword over subject, sender and body. " +
			"Newest first. Read-only.",
		InputSchema: &trpctool.Schema{
			Type:        "object",
			Description: "Search mailbox messages",
			Properties: map[string]*trpctool.Schema{
				"query": {Type: "string", Description: "Keyword to match in subject/sender/body"},
				"limit": {Type: "integer", Description: "Max results (default 10, max 50)"},
			},
			Required: []string{"query"},
		},
	}
}

func (t *searchTool) Call(ctx context.Context, args []byte) (any, error) {
	var in struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_search: invalid args: "+err.Error())
	}
	if strings.TrimSpace(in.Query) == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_search: query is required")
	}
	if in.Limit <= 0 {
		in.Limit = 10
	}
	if in.Limit > 50 {
		in.Limit = 50
	}
	sessionID := decision.GateSessionIDFromContext(ctx)
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_search: session context unavailable")
	}
	items, err := t.svc.SearchMyMessages(ctx, sessionID, strings.TrimSpace(in.Query), in.Limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"messages": items, "count": len(items)}, nil
}

// ---------- mail_to_task ----------

type toTaskTool struct{ svc Service }

func (t *toTaskTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "mail_to_task",
		Description: "Convert a mailbox message into a personal task (title defaults to the subject, " +
			"body carries the message text and a backlink). Idempotent: converting the same message " +
			"again returns the existing task reference.",
		InputSchema: &trpctool.Schema{
			Type:        "object",
			Description: "Convert message to task",
			Properties: map[string]*trpctool.Schema{
				"message_id":     {Type: "string", Description: "Message id (from mail_list/mail_search)"},
				"title_override": {Type: "string", Description: "Optional task title (default: mail subject)"},
			},
			Required: []string{"message_id"},
		},
	}
}

func (t *toTaskTool) Call(ctx context.Context, args []byte) (any, error) {
	var in struct {
		MessageID     string `json:"message_id"`
		TitleOverride string `json:"title_override"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_to_task: invalid args: "+err.Error())
	}
	if strings.TrimSpace(in.MessageID) == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_to_task: message_id is required")
	}
	sessionID := decision.GateSessionIDFromContext(ctx)
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_to_task: session context unavailable")
	}
	taskRef, err := t.svc.ToTask(ctx, sessionID, strings.TrimSpace(in.MessageID), strings.TrimSpace(in.TitleOverride))
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status":  "ok",
		"task_id": taskRef,
		"detail":  "task created (or reused when the message was already converted); the mail row carries task_ref",
	}, nil
}

// ---------- mail_contacts ----------

type contactsTool struct{ svc SendService }

func (t *contactsTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "mail_contacts",
		Description: "Look up email contacts by name or email prefix from the current user's mailbox history, " +
			"and list the user's configured mail accounts. Always call this before mail_send when the user only " +
			"gives a person's name (e.g. 'dingsheng') instead of a full email address.",
		InputSchema: &trpctool.Schema{
			Type:        "object",
			Description: "Search contacts and configured mail accounts",
			Properties: map[string]*trpctool.Schema{
				"query": {Type: "string", Description: "Optional contact name or email substring (empty lists top contacts)"},
				"limit": {Type: "integer", Description: "Max contacts to return (default 10, max 20)"},
			},
		},
	}
}

func (t *contactsTool) Call(ctx context.Context, args []byte) (any, error) {
	var in struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, apierror.BadRequest(apierror.DomainTool, "mail_contacts: invalid args: "+err.Error())
		}
	}
	if in.Limit <= 0 {
		in.Limit = 10
	}
	if in.Limit > 20 {
		in.Limit = 20
	}
	sessionID := decision.GateSessionIDFromContext(ctx)
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_contacts: session context unavailable")
	}
	contacts, accounts, err := t.svc.LookupContacts(ctx, sessionID, strings.TrimSpace(in.Query), in.Limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"contacts": contacts,
		"accounts": accounts,
	}, nil
}

// ---------- mail_send ----------

type sendTool struct{ svc SendService }

func (t *sendTool) Declaration() *trpctool.Declaration {
	return &trpctool.Declaration{
		Name: "mail_send",
		Description: "Send an email via SMTP using the current user's configured office mail account and return a " +
			"verifiable delivery receipt (sent_message_id, from, to, attached_files, sent_at). " +
			"Set attach_session_files=true to attach images/files uploaded in the current task/session. " +
			"Never claim an email was sent unless this tool succeeds and returns sent=true.",
		InputSchema: &trpctool.Schema{
			Type:        "object",
			Description: "Send an email with optional session attachments",
			Properties: map[string]*trpctool.Schema{
				"to":                   {Type: "string", Description: "Recipient email address(es), comma-separated (must contain '@'; call mail_contacts first if only a name is known)"},
				"cc":                   {Type: "string", Description: "Optional CC email address(es), comma-separated"},
				"subject":              {Type: "string", Description: "Email subject line (required)"},
				"body":                 {Type: "string", Description: "Plain-text email body (required)"},
				"account_id":           {Type: "string", Description: "Optional sender mail account id (defaults to user's primary SMTP-enabled account)"},
				"attach_session_files": {Type: "boolean", Description: "Set true to attach all files/images uploaded in this session"},
				"artifact_ids": {
					Type:        "array",
					Description: "Optional specific session artifact IDs to attach",
					Items:       &trpctool.Schema{Type: "string"},
				},
			},
			Required: []string{"to", "subject", "body"},
		},
	}
}

func (t *sendTool) Call(ctx context.Context, args []byte) (any, error) {
	var in SendMailInput
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_send: invalid args: "+err.Error())
	}
	sessionID := decision.GateSessionIDFromContext(ctx)
	if sessionID == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_send: session context unavailable")
	}
	receipt, err := t.svc.SendMyMail(ctx, sessionID, in)
	if err != nil {
		return nil, err
	}
	return receipt, nil
}
