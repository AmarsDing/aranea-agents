package service

import (
	"context"
	"strings"
	"sync"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/biz/artifact"
	"aranea-agents/internal/biz/office"
	"aranea-agents/internal/tools/mail"
	"aranea-agents/pkg/apierror"
)

// ============================================================================
// officeMailTool —— mail_list / mail_read / mail_search / mail_to_task 工具
// 窄口（E 阶段 W1d；tools/mail.Service ← office 用例 + session 解析）。
//
// 身份只从会话解析（session→user/workspace/agent），工具入参不含身份字段，
// agent 不可自报身份。
// ============================================================================

type officeMailTool struct {
	messages *office.MailMessageUsecase
	sessions *biz.SessionUsecase
}

var (
	_ mail.Service     = (*officeMailTool)(nil)
	_ mail.TaskService = (*officeMailTool)(nil)
	_ mail.SendService = (*officeMailTool)(nil)
)

var officeMailExtra struct {
	mu        sync.RWMutex
	accounts  *office.MailAccountUsecase
	syncer    *office.MailSyncUsecase
	artifacts *artifact.Usecase
}

// BindOfficeMailSender 在组合根装配发信依赖（遵循 INV-ADMIN-1，无需改动 wire_gen.go）。
func BindOfficeMailSender(accounts *office.MailAccountUsecase, syncer *office.MailSyncUsecase) {
	officeMailExtra.mu.Lock()
	if accounts != nil {
		officeMailExtra.accounts = accounts
	}
	if syncer != nil {
		officeMailExtra.syncer = syncer
	}
	officeMailExtra.mu.Unlock()
}

// BindOfficeMailArtifacts 在组合根装配会话产物读口，使 mail_send 可附带用户在任务/会话中上传的图片与文件。
func BindOfficeMailArtifacts(arts *artifact.Usecase) {
	officeMailExtra.mu.Lock()
	if arts != nil {
		officeMailExtra.artifacts = arts
	}
	officeMailExtra.mu.Unlock()
}

// ProvideOfficeMailTool 装配邮件与个人任务工具窄口（wire 注入 ToolBridges.Mail）。
// 任一为 nil → nil（工具被裁剪，诚实降级）。
func ProvideOfficeMailTool(m *office.MailMessageUsecase, sessions *biz.SessionUsecase) mail.Service {
	if m == nil || sessions == nil {
		return nil
	}
	t := &officeMailTool{messages: m, sessions: sessions}
	codingOfficeTool.Store(t) // 精灵派编码活时解析会话属主、登记交办
	return t
}

func (a *officeMailTool) resolveOwner(ctx context.Context, sessionID string) (string, string, error) {
	sess, err := a.sessions.Get(ctx, sessionID)
	if err != nil {
		return "", "", apierror.NotFound(office.DomainOffice, "session not found")
	}
	if sess.UserID == "" {
		return "", "", apierror.Internal(office.DomainOffice, "session has no owner")
	}
	return sess.UserID, sess.WorkspaceID, nil
}

func (a *officeMailTool) resolveUser(ctx context.Context, sessionID string) (string, error) {
	userID, _, err := a.resolveOwner(ctx, sessionID)
	return userID, err
}

func officeTaskToView(t *office.OfficeTask) mail.TaskView {
	v := mail.TaskView{
		ID:           t.ID,
		Title:        t.Title,
		Body:         t.Body,
		Source:       t.Source,
		Status:       t.Status,
		AssigneeKind: t.AssigneeKind,
		AssigneeName: t.AssigneeName,
		SessionID:    t.SessionID,
		CreatedAt:    t.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:    t.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if t.DueAt != nil {
		v.DueAt = t.DueAt.UTC().Format(time.RFC3339)
	}
	return v
}

func mailMessageToView(m *office.MailMessage) mail.MessageView {
	v := mail.MessageView{
		ID:             m.ID,
		AccountID:      m.AccountID,
		Subject:        m.Subject,
		Sender:         m.Sender,
		Snippet:        m.Snippet,
		HasAttachments: m.HasAttachments,
		TaskRef:        m.TaskRef,
	}
	if m.ReceivedAt != nil {
		v.ReceivedAt = m.ReceivedAt.UTC().Format(time.RFC3339)
	}
	return v
}

func (a *officeMailTool) ListMyMessages(ctx context.Context, sessionID, accountID string, page, pageSize int) ([]mail.MessageView, int64, error) {
	userID, err := a.resolveUser(ctx, sessionID)
	if err != nil {
		return nil, 0, err
	}
	items, total, err := a.messages.List(ctx, userID, accountID, "", page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	out := make([]mail.MessageView, 0, len(items))
	for _, m := range items {
		out = append(out, mailMessageToView(m))
	}
	return out, total, nil
}

func (a *officeMailTool) ReadMyMessage(ctx context.Context, sessionID, messageID string) (*mail.MessageDetailView, error) {
	userID, err := a.resolveUser(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	m, err := a.messages.Get(ctx, messageID, userID)
	if err != nil {
		return nil, err
	}
	return &mail.MessageDetailView{MessageView: mailMessageToView(m), Body: m.Body}, nil
}

func (a *officeMailTool) SearchMyMessages(ctx context.Context, sessionID, query string, limit int) ([]mail.MessageView, error) {
	userID, err := a.resolveUser(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	items, err := a.messages.Search(ctx, userID, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]mail.MessageView, 0, len(items))
	for _, m := range items {
		out = append(out, mailMessageToView(m))
	}
	return out, nil
}

func (a *officeMailTool) ToTask(ctx context.Context, sessionID, messageID, titleOverride string) (string, error) {
	userID, err := a.resolveUser(ctx, sessionID)
	if err != nil {
		return "", err
	}
	return a.messages.MailToTask(ctx, messageID, userID, titleOverride)
}

func (a *officeMailTool) ListMyTasks(ctx context.Context, sessionID, status, source string, limit int) ([]mail.TaskView, error) {
	userID, _, err := a.resolveOwner(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	items, err := a.messages.ListTasks(ctx, userID, status, source, limit)
	if err != nil {
		return nil, err
	}
	out := make([]mail.TaskView, 0, len(items))
	for _, item := range items {
		out = append(out, officeTaskToView(item))
	}
	return out, nil
}

func (a *officeMailTool) CreateMyTask(ctx context.Context, sessionID string, in mail.CreateTaskInput) (*mail.TaskView, error) {
	userID, workspaceID, err := a.resolveOwner(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	src := in.Source
	if src != "" && src != office.OfficeTaskSourceManual && src != office.OfficeTaskSourceNote {
		return nil, office.ErrOfficeTaskSourceInvalid
	}
	created, err := a.messages.CreateTask(ctx, userID, workspaceID, office.NewOfficeTaskInput{
		Title:  in.Title,
		Body:   in.Body,
		Source: src,
		DueAt:  in.DueAt,
	})
	if err != nil {
		return nil, err
	}
	view := officeTaskToView(created)
	return &view, nil
}

func (a *officeMailTool) UpdateMyTaskStatus(ctx context.Context, sessionID, taskID, status string) (*mail.TaskView, error) {
	userID, _, err := a.resolveOwner(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	updated, err := a.messages.SetTaskStatus(ctx, taskID, userID, status)
	if err != nil {
		return nil, err
	}
	view := officeTaskToView(updated)
	return &view, nil
}

func (a *officeMailTool) LookupContacts(ctx context.Context, sessionID, query string, limit int) ([]mail.ContactView, []mail.AccountView, error) {
	userID, err := a.resolveUser(ctx, sessionID)
	if err != nil {
		return nil, nil, err
	}
	hits, err := a.messages.SuggestContacts(ctx, userID, query, limit)
	if err != nil {
		return nil, nil, err
	}
	contacts := make([]mail.ContactView, 0, len(hits))
	for _, h := range hits {
		contacts = append(contacts, mail.ContactView{
			Name:    h.Name,
			Address: h.Address,
			Count:   h.Count,
		})
	}
	officeMailExtra.mu.RLock()
	accUC := officeMailExtra.accounts
	officeMailExtra.mu.RUnlock()

	var accounts []mail.AccountView
	if accUC != nil {
		rows, accErr := accUC.List(ctx, userID)
		if accErr == nil {
			qLower := strings.ToLower(strings.TrimSpace(query))
			for _, row := range rows {
				email := strings.TrimSpace(row.Email)
				if email == "" && strings.Contains(row.Username, "@") {
					email = strings.TrimSpace(row.Username)
				}
				accounts = append(accounts, mail.AccountView{
					ID:      row.ID,
					Name:    row.Name,
					Email:   email,
					CanSend: strings.TrimSpace(row.SMTPHost) != "" && row.SMTPPort > 0,
				})
				// 若用户按自己名字/邮箱前缀找人（例如发给自己另一个邮箱 dingsheng），一并补入候选联系人
				if email != "" && (qLower == "" || strings.Contains(strings.ToLower(email), qLower) || strings.Contains(strings.ToLower(row.Name), qLower)) {
					dup := false
					for _, c := range contacts {
						if strings.EqualFold(c.Address, email) {
							dup = true
							break
						}
					}
					if !dup {
						contacts = append(contacts, mail.ContactView{
							Name:    row.Name,
							Address: email,
							Count:   1,
						})
					}
				}
			}
		}
	}
	return contacts, accounts, nil
}

func (a *officeMailTool) SendMyMail(ctx context.Context, sessionID string, in mail.SendMailInput) (*mail.SendMailReceipt, error) {
	userID, err := a.resolveUser(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	to := strings.TrimSpace(in.To)
	if to == "" || !strings.Contains(to, "@") {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_send: 'to' must be a valid email address containing '@' (call mail_contacts first to resolve a name to an email address)")
	}
	subject := strings.TrimSpace(in.Subject)
	if subject == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_send: subject is required")
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return nil, apierror.BadRequest(apierror.DomainTool, "mail_send: body is required")
	}

	officeMailExtra.mu.RLock()
	accUC := officeMailExtra.accounts
	syncer := officeMailExtra.syncer
	artsUC := officeMailExtra.artifacts
	officeMailExtra.mu.RUnlock()

	if accUC == nil || syncer == nil {
		return nil, apierror.Unavailable(office.DomainOffice, "mail_send: mail sender service is not configured")
	}

	accountID := strings.TrimSpace(in.AccountID)
	var fromEmail string
	accounts, err := accUC.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(accounts) == 0 {
		return nil, apierror.BadRequest(office.DomainOffice, "no mail account configured for current user")
	}
	var chosen *office.MailAccount
	if accountID != "" {
		for _, acc := range accounts {
			if acc.ID == accountID {
				chosen = acc
				break
			}
		}
		if chosen == nil {
			return nil, office.ErrMailAccountNotFound
		}
	} else {
		for _, acc := range accounts {
			if strings.TrimSpace(acc.SMTPHost) != "" && acc.SMTPPort > 0 && acc.Status == "ok" {
				chosen = acc
				break
			}
		}
		if chosen == nil {
			for _, acc := range accounts {
				if strings.TrimSpace(acc.SMTPHost) != "" && acc.SMTPPort > 0 {
					chosen = acc
					break
				}
			}
		}
		if chosen == nil {
			return nil, apierror.BadRequest(office.DomainOffice, "no SMTP-enabled mail account available")
		}
		accountID = chosen.ID
	}
	fromEmail = strings.TrimSpace(chosen.Email)
	if fromEmail == "" && strings.Contains(chosen.Username, "@") {
		fromEmail = strings.TrimSpace(chosen.Username)
	}

	var attachments []office.MailOutgoingAttachment
	var attachedNames []string
	seenArt := map[string]bool{}

	if artsUC != nil {
		targetIDs := make([]string, 0, len(in.ArtifactIDs))
		for _, id := range in.ArtifactIDs {
			if clean := strings.TrimSpace(id); clean != "" && !seenArt[clean] {
				seenArt[clean] = true
				targetIDs = append(targetIDs, clean)
			}
		}
		if in.AttachSessionFiles {
			sessionArts, _, listErr := artsUC.List(ctx, sessionID, 20, 0, "", "")
			if listErr == nil {
				for _, art := range sessionArts {
					if art.ID != "" && !seenArt[art.ID] {
						seenArt[art.ID] = true
						targetIDs = append(targetIDs, art.ID)
					}
				}
			}
		}
		for _, artID := range targetIDs {
			meta, raw, loadErr := artsUC.Load(ctx, artID, 0)
			if loadErr != nil {
				return nil, apierror.BadRequest(apierror.DomainTool, "mail_send: failed to load attachment "+artID+": "+loadErr.Error())
			}
			if meta.SessionID != sessionID {
				return nil, apierror.Forbidden(apierror.DomainTool, "mail_send: artifact does not belong to current session")
			}
			name := strings.TrimSpace(meta.Name)
			if name == "" {
				name = artID
			}
			ct := strings.TrimSpace(meta.MimeType)
			if ct == "" {
				ct = "application/octet-stream"
			}
			attachments = append(attachments, office.MailOutgoingAttachment{
				Filename:    name,
				ContentType: ct,
				Content:     raw,
			})
			attachedNames = append(attachedNames, name)
		}
	}

	sentID, err := syncer.Send(ctx, userID, &office.MailOutgoing{
		AccountID:   accountID,
		To:          to,
		Cc:          strings.TrimSpace(in.Cc),
		Subject:     subject,
		Body:        body,
		Attachments: attachments,
	})
	if err != nil {
		return nil, err
	}
	return &mail.SendMailReceipt{
		Status:          "sent",
		Sent:            true,
		SentMessageID:   sentID,
		AccountID:       accountID,
		From:            fromEmail,
		To:              to,
		Cc:              strings.TrimSpace(in.Cc),
		Subject:         subject,
		AttachedFiles:   attachedNames,
		AttachmentCount: len(attachedNames),
		SentAt:          time.Now().UTC().Format(time.RFC3339),
	}, nil
}
