package office

// 邮件第二轮补齐（2026-11-20，对照 126 / Gmail）：
//   - 删除 / 恢复 / 举报 / 不是垃圾邮件尽力回写到服务器（按 Message-ID 在源文件夹里找，UID MOVE）；
//     移回收件箱的信下次同步会以新 UID 出现，入库时按 Message-ID 去重（见仓储 InsertMessageWithAttachmentsTx）；
//   - 发出的信按账户设置 APPEND 一份到服务器「已发送」；
//   - 定时发送：到点的定时草稿由后台发出；「已删除」放满 30 天自动清掉；
//   - 会话（同一主题的往来）、收件人联想、全部标已读、拒收名单、标签。

import (
	"context"
	"fmt"
	"net/mail"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

// MailTrashRetention「已删除」里放多久自动清掉（同 Gmail）。
const MailTrashRetention = 30 * 24 * time.Hour

// ErrMailLabelInvalid 标签名不合法。
var ErrMailLabelInvalid = apierror.BadRequest(DomainOffice, "label must be 1-20 characters without commas")

// ErrMailSignatureTooLong 签名最长 2000 字。
var ErrMailSignatureTooLong = apierror.BadRequest(DomainOffice, "signature is too long (max 2000 characters)")

// ErrMailAddressInvalid 拒收名单里的地址不合法。
var ErrMailAddressInvalid = apierror.BadRequest(DomainOffice, "invalid email address")

// ---------- 服务器文件夹：已删除 / 已发送 ----------

var (
	trashMailboxNames = map[string]bool{
		"trash": true, "deleted": true, "deleted messages": true, "deleted items": true,
		"已删除": true, "已删除邮件": true, "废件箱": true,
	}
	sentMailboxNames = map[string]bool{
		"sent": true, "sent messages": true, "sent items": true, "sent mail": true,
		"已发送": true, "已发送邮件": true,
	}
)

// findMailbox 先认 RFC 6154 属性，再按名字（解码修改版 UTF-7、取最后一段）认。
func findMailbox(boxes []MailImapMailbox, attr string, names map[string]bool) (string, bool) {
	for _, mb := range boxes {
		for _, a := range strings.Fields(mb.Attrs) {
			if strings.EqualFold(a, attr) {
				return mb.Name, true
			}
		}
	}
	for _, mb := range boxes {
		if strings.Contains(strings.ToLower(mb.Attrs), `\noselect`) {
			continue
		}
		n := strings.ToLower(decodeIMAPUTF7(mb.Name))
		segs := strings.FieldsFunc(n, func(r rune) bool { return r == '/' || r == '.' })
		if names[n] || (len(segs) > 0 && names[segs[len(segs)-1]]) {
			return mb.Name, true
		}
	}
	return "", false
}

// imapConnFor 解密口令、建连登录。
func (u *MailSyncUsecase) imapConnFor(ctx context.Context, acc *MailAccount) (MailImapClient, error) {
	password, err := u.crypto.DecryptSecret(ctx, acc.PasswordEnc)
	if err != nil {
		return nil, err
	}
	cli, _, err := u.mailConnect(ctx, acc, password)
	return cli, err
}

// appendSentCopy 发出的信存一份到服务器「已发送」（尽力而为，失败只记日志）。
func (u *MailSyncUsecase) appendSentCopy(ctx context.Context, acc *MailAccount, password string, raw []byte) {
	cli, _, err := u.mailConnect(ctx, acc, password)
	if err != nil {
		u.lg.Warn("mail save sent: connect failed", loggateway.Str("account_id", acc.ID), loggateway.Err(err))
		return
	}
	defer cli.Close()
	boxes, err := cli.ListMailboxes()
	if err != nil {
		u.lg.Warn("mail save sent: list failed", loggateway.Str("account_id", acc.ID), loggateway.Err(err))
		return
	}
	name, ok := findMailbox(boxes, `\Sent`, sentMailboxNames)
	if !ok {
		u.lg.Warn("mail save sent: no sent folder", loggateway.Str("account_id", acc.ID))
		return
	}
	if err := cli.Append(name, `\Seen`, raw); err != nil {
		u.lg.Warn("mail save sent: append failed", loggateway.Str("account_id", acc.ID), loggateway.Err(err))
	}
}

// PushMoves 删除 / 恢复 / 举报 / 不是垃圾邮件回写到服务器（尽力而为：失败只记日志，本地照旧）。
// 只管有账户、有 Message-ID 的信；按 Message-ID 在源文件夹里找（UID 在信被别处挪过之后不可靠）。
func (u *MailSyncUsecase) PushMoves(ctx context.Context, userID string, ids []string, mark MailMark) {
	if mark.Trashed == nil && mark.Spam == nil {
		return
	}
	type move struct{ msgID, from, to string }
	byAccount := map[string][]move{}
	for _, id := range ids {
		m, err := u.messages.GetMailMessage(ctx, id, userID)
		if err != nil || m.AccountID == "" || m.MessageIDHdr == "" || m.Folder == MailFolderSent || m.Folder == MailFolderDrafts {
			continue
		}
		// 本地标记已经改过了，从动作推出服务器上从哪挪到哪（垃圾邮件在服务器垃圾箱里，其余在收件箱）
		home := "inbox"
		if m.Spam {
			home = "junk"
		}
		var mv move
		switch {
		case mark.Trashed != nil && *mark.Trashed:
			mv = move{m.MessageIDHdr, home, "trash"}
		case mark.Trashed != nil:
			mv = move{m.MessageIDHdr, "trash", home}
		case *mark.Spam:
			mv = move{m.MessageIDHdr, "inbox", "junk"}
		default:
			mv = move{m.MessageIDHdr, "junk", "inbox"}
		}
		byAccount[m.AccountID] = append(byAccount[m.AccountID], mv)
	}
	for accID, moves := range byAccount {
		acc, err := u.accounts.GetMailAccount(ctx, accID, userID)
		if err != nil {
			continue
		}
		cli, err := u.imapConnFor(ctx, acc)
		if err != nil {
			u.lg.Warn("mail move push: connect failed", loggateway.Str("account_id", accID), loggateway.Err(err))
			continue
		}
		boxes, err := cli.ListMailboxes()
		if err != nil {
			cli.Close()
			continue
		}
		names := map[string]string{"inbox": "INBOX"}
		if n, ok := findJunkMailbox(boxes); ok {
			names["junk"] = n
		}
		if n, ok := findMailbox(boxes, `\Trash`, trashMailboxNames); ok {
			names["trash"] = n
		}
		for _, mv := range moves {
			if err := moveByMessageID(cli, names[mv.from], names[mv.to], mv.msgID); err != nil {
				u.lg.Warn("mail move push failed", loggateway.Str("account_id", accID),
					loggateway.Str("from", mv.from), loggateway.Str("to", mv.to), loggateway.Err(err))
			}
		}
		cli.Close()
	}
}

// moveByMessageID 在 from 里按 Message-ID 找到信，UID MOVE 到 to。文件夹缺一个就算了。
func moveByMessageID(cli MailImapClient, from, to, msgID string) error {
	if from == "" || to == "" {
		return nil
	}
	if _, err := cli.Select(from); err != nil {
		return fmt.Errorf("select %s: %w", from, err)
	}
	uids, err := cli.SearchUIDs(`HEADER Message-ID ` + imapQuote(msgID))
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}
	for _, uid := range uids {
		if err := cli.UIDMove(uid, to); err != nil {
			return fmt.Errorf("move uid %d: %w", uid, err)
		}
	}
	return nil
}

// SendDueDrafts 发出到点的定时草稿。先原子抢占清掉 send_at 防并发/重入重复发信；
// 失败的保持普通草稿状态（不每分钟重试一次地骚扰服务器），记审计。
func (u *MailSyncUsecase) SendDueDrafts(ctx context.Context) {
	due, err := u.messages.ClaimDueScheduledDrafts(ctx, u.now(), 20)
	if err != nil {
		u.lg.Warn("mail scheduled send: claim failed", loggateway.Err(err))
		return
	}
	for _, d := range due {
		_, err := u.Send(ctx, d.UserID, &MailOutgoing{
			AccountID: d.AccountID, To: d.To, Cc: d.Cc, Bcc: d.Bcc, Subject: d.Subject, Body: d.Body, BodyHTML: d.BodyHTML,
			DraftID: d.ID, References: d.ReferencesHdr,
		})
		if err != nil {
			u.lg.Warn("mail scheduled send failed", loggateway.Str("draft_id", d.ID), loggateway.Err(err))
			u.recordAuditCtx(ctx, "send.mail_scheduled", d.AccountID, "ok=false draft="+d.ID+" err="+mailErrSummary(err))
		}
	}
}

// PurgeOldTrash 清掉在「已删除」里放满 30 天的信。
func (u *MailSyncUsecase) PurgeOldTrash(ctx context.Context) {
	if n, err := u.messages.PurgeTrashedBefore(ctx, u.now().Add(-MailTrashRetention)); err != nil {
		u.lg.Warn("mail trash purge failed", loggateway.Err(err))
	} else if n > 0 {
		u.lg.Info("mail trash purged", loggateway.Int64("deleted", n))
	}
}

// blockedSet 拒收名单（小写地址）。读不到就当空的，不挡同步。
func (u *MailSyncUsecase) blockedSet(ctx context.Context, userID string) map[string]bool {
	list, err := u.messages.ListBlockedSenders(ctx, userID)
	if err != nil {
		u.lg.Warn("mail blocked list read failed", loggateway.Err(err))
		return nil
	}
	out := make(map[string]bool, len(list))
	for _, a := range list {
		out[a] = true
	}
	return out
}

// senderAddr 发件人原文里的地址（小写）；解析不了时取尖括号里的或整串。
func senderAddr(s string) string {
	if a, err := mail.ParseAddress(s); err == nil {
		return strings.ToLower(a.Address)
	}
	if i, j := strings.LastIndex(s, "<"), strings.LastIndex(s, ">"); i >= 0 && j > i {
		return strings.ToLower(strings.TrimSpace(s[i+1 : j]))
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// ---------- MailMessageUsecase：会话 / 联想 / 全部已读 / 拒收 / 标签 ----------

var subjectPrefix = regexp.MustCompile(`(?i)^\s*((re|fw|fwd|aw|回复|答复|转发)\s*[:：]\s*)+`)

// threadKey 会话键：主题去掉回复 / 转发前缀、去两端空白、小写。
func threadKey(subject string) string {
	return strings.ToLower(strings.TrimSpace(subjectPrefix.ReplaceAllString(subject, "")))
}

// Thread 同一会话的往来（同账户、主题去前缀后相同）。主题为空时只有它自己。
func (u *MailMessageUsecase) Thread(ctx context.Context, userID, id string) ([]*MailMessage, error) {
	m, err := u.messages.GetMailMessage(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	key := threadKey(m.Subject)
	if key == "" {
		m.Body, m.BodyHTML = "", ""
		return []*MailMessage{m}, nil
	}
	return u.messages.ListThread(ctx, userID, m.AccountID, key, 50)
}

// 联系人来源标识。
const (
	MailContactSourceSaved     = "saved"
	MailContactSourceWorkspace = "workspace"
	MailContactSourceFrequent  = "frequent"
	MailContactSourceAccount   = "account"
)

// MailContactHit 联想或通讯录结果。
type MailContactHit struct {
	ID        string
	Name      string
	Address   string
	Count     int
	Source    string
	Company   string
	GroupName string
	Note      string
	Starred   bool
}

func contactSourceRank(src string) int {
	switch src {
	case MailContactSourceSaved:
		return 0
	case MailContactSourceWorkspace:
		return 1
	case MailContactSourceFrequent:
		return 2
	default:
		return 3
	}
}

func matchesContactQuery(h *MailContactHit, q string) bool {
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(h.Address), q) ||
		strings.Contains(strings.ToLower(h.Name), q) ||
		strings.Contains(strings.ToLower(h.Company), q) ||
		strings.Contains(strings.ToLower(h.GroupName), q) ||
		strings.Contains(strings.ToLower(h.Note), q)
}

// SuggestContacts 兼容无 workspaceID 调用口（工具层 / 旧单测）。
func (u *MailMessageUsecase) SuggestContacts(ctx context.Context, userID, q string, limit int) ([]MailContactHit, error) {
	return u.SuggestContactsInWorkspace(ctx, userID, "", q, limit)
}

// SuggestContactsInWorkspace 多源联系人联想：
//  1. 个人通讯录（saved，星标优先）；
//  2. 同工作区团队成员（workspace，含部门）；
//  3. 最近 2000 封往来邮件头（frequent，宽容解析、自动过滤已拒收地址）；
//  4. 本人已接入邮箱账户（account）。
func (u *MailMessageUsecase) SuggestContactsInWorkspace(ctx context.Context, userID, workspaceID, q string, limit int) ([]MailContactHit, error) {
	if limit <= 0 {
		limit = 12
	}
	if limit > 100 {
		limit = 100
	}
	return u.collectContacts(ctx, userID, workspaceID, q, "", true, limit)
}

// ListContacts 通讯录列表：includeSuggested=false 仅返回已保存通讯录；true 合并同工作区成员与往来邮件联系人。
func (u *MailMessageUsecase) ListContacts(ctx context.Context, userID, workspaceID, q, groupName string, includeSuggested bool) ([]MailContactHit, error) {
	return u.collectContacts(ctx, userID, workspaceID, q, strings.TrimSpace(groupName), includeSuggested, 500)
}

func (u *MailMessageUsecase) collectContacts(ctx context.Context, userID, workspaceID, q, groupName string, includeSuggested bool, limit int) ([]MailContactHit, error) {
	q = strings.ToLower(strings.TrimSpace(q))
	byAddr := map[string]*MailContactHit{}

	// 1. 已保存通讯录
	if u.contacts != nil {
		saved, err := u.contacts.ListSavedContacts(ctx, userID, groupName)
		if err != nil {
			return nil, err
		}
		for _, c := range saved {
			key := strings.ToLower(strings.TrimSpace(c.Address))
			if key == "" {
				continue
			}
			byAddr[key] = &MailContactHit{
				ID:        c.ID,
				Name:      c.Name,
				Address:   c.Address,
				Source:    MailContactSourceSaved,
				Company:   c.Company,
				GroupName: c.GroupName,
				Note:      c.Note,
				Starred:   c.Starred,
			}
		}
	}

	if includeSuggested && groupName == "" {
		blocked := map[string]bool{}
		if list, err := u.messages.ListBlockedSenders(ctx, userID); err == nil {
			for _, b := range list {
				blocked[strings.ToLower(strings.TrimSpace(b))] = true
			}
		}

		// 2. 同工作区活跃成员（admins 表）
		if u.contacts != nil && workspaceID != "" {
			if members, err := u.contacts.ListWorkspaceMemberContacts(ctx, workspaceID); err == nil {
				for _, m := range members {
					key := strings.ToLower(strings.TrimSpace(m.Address))
					if key == "" || blocked[key] {
						continue
					}
					if cur := byAddr[key]; cur != nil {
						if cur.Name == "" && m.Name != "" {
							cur.Name = m.Name
						}
						if cur.Company == "" && m.Company != "" {
							cur.Company = m.Company
						}
						continue
					}
					byAddr[key] = &MailContactHit{
						Name:    m.Name,
						Address: m.Address,
						Source:  MailContactSourceWorkspace,
						Company: m.Company,
					}
				}
			}
		}

		// 3. 历史往来邮件地址（宽容解析）
		fields, err := u.messages.ListRecentAddressFields(ctx, userID, 2000)
		if err != nil {
			return nil, err
		}
		for _, f := range fields {
			for _, a := range parseMailAddrsTolerant(f) {
				key := strings.ToLower(strings.TrimSpace(a.Address))
				if key == "" || blocked[key] {
					continue
				}
				h := byAddr[key]
				if h == nil {
					h = &MailContactHit{
						Address: a.Address,
						Source:  MailContactSourceFrequent,
					}
					byAddr[key] = h
				}
				if h.Name == "" && a.Name != "" {
					h.Name = a.Name
				}
				h.Count++
			}
		}

		// 4. 本人已接入邮箱账户
		if u.accounts != nil {
			if accs, err := u.accounts.ListMailAccounts(ctx, userID); err == nil {
				for _, acc := range accs {
					addr := strings.TrimSpace(acc.Email)
					if addr == "" && strings.Contains(acc.Username, "@") {
						addr = strings.TrimSpace(acc.Username)
					}
					key := strings.ToLower(addr)
					if key == "" || blocked[key] {
						continue
					}
					if cur := byAddr[key]; cur != nil {
						if cur.Name == "" && acc.Name != "" {
							cur.Name = acc.Name
						}
						continue
					}
					byAddr[key] = &MailContactHit{
						Name:    acc.Name,
						Address: addr,
						Count:   1,
						Source:  MailContactSourceAccount,
					}
				}
			}
		}
	}

	out := make([]MailContactHit, 0, len(byAddr))
	for _, h := range byAddr {
		if matchesContactQuery(h, q) {
			out = append(out, *h)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Starred != out[j].Starred {
			return out[i].Starred
		}
		ri, rj := contactSourceRank(out[i].Source), contactSourceRank(out[j].Source)
		if ri != rj {
			return ri < rj
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return strings.ToLower(out[i].Address) < strings.ToLower(out[j].Address)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// UpsertContact 新增或更新通讯录联系人（邮箱地址校验并归一为小写）。
func (u *MailMessageUsecase) UpsertContact(ctx context.Context, in *MailContact) (*MailContactHit, error) {
	if u.contacts == nil {
		return nil, apierror.Unavailable(DomainOffice, "contacts repository not configured")
	}
	parsed, err := mail.ParseAddress(strings.TrimSpace(in.Address))
	if err != nil || parsed.Address == "" {
		return nil, ErrMailAddressInvalid
	}
	name := strings.TrimSpace(in.Name)
	if name == "" && parsed.Name != "" {
		name = strings.TrimSpace(parsed.Name)
	}
	if len([]rune(name)) > 80 {
		name = string([]rune(name)[:80])
	}
	now := u.now()
	rec := &MailContact{
		ID:          strings.TrimSpace(in.ID),
		WorkspaceID: in.WorkspaceID,
		UserID:      in.UserID,
		Name:        name,
		Address:     strings.ToLower(strings.TrimSpace(parsed.Address)),
		Company:     strings.TrimSpace(in.Company),
		GroupName:   strings.TrimSpace(in.GroupName),
		Note:        strings.TrimSpace(in.Note),
		Starred:     in.Starred,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if rec.ID == "" {
		rec.ID = "omc_" + uuid.NewString()
	}
	saved, err := u.contacts.UpsertMailContact(ctx, rec)
	if err != nil {
		return nil, err
	}
	return &MailContactHit{
		ID:        saved.ID,
		Name:      saved.Name,
		Address:   saved.Address,
		Source:    MailContactSourceSaved,
		Company:   saved.Company,
		GroupName: saved.GroupName,
		Note:      saved.Note,
		Starred:   saved.Starred,
	}, nil
}

// DeleteContact 删除通讯录中的联系人。
func (u *MailMessageUsecase) DeleteContact(ctx context.Context, id, userID string) error {
	if u.contacts == nil {
		return apierror.Unavailable(DomainOffice, "contacts repository not configured")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrMailContactNotFound
	}
	return u.contacts.DeleteMailContact(ctx, id, userID)
}

// MarkAllRead 视图（可限定账户和标签）里的未读全部标已读，返回改到的 id（调用方回写服务器）。
func (u *MailMessageUsecase) MarkAllRead(ctx context.Context, userID, view, accountID, label string) ([]string, error) {
	if view == "" {
		view = MailViewInbox
	}
	switch view {
	case MailViewInbox, MailViewUnread, MailViewAction, MailViewFlagged, MailViewTask, MailViewAttachments, MailViewArchived, MailViewSpam:
	default:
		return nil, ErrMailViewInvalid
	}
	if label != "" && !validLabel(label) {
		return nil, ErrMailLabelInvalid
	}
	return u.messages.MarkViewSeen(ctx, userID, view, accountID, label)
}

func (u *MailMessageUsecase) ListBlocked(ctx context.Context, userID string) ([]string, error) {
	return u.messages.ListBlockedSenders(ctx, userID)
}

// Block 拒收：名单里加上，并把这个发件人已有的收件箱邮件标成垃圾邮件，返回被标为垃圾邮件的 id 列表。
func (u *MailMessageUsecase) Block(ctx context.Context, userID, address string) ([]string, error) {
	a, err := mail.ParseAddress(strings.TrimSpace(address))
	if err != nil {
		return nil, ErrMailAddressInvalid
	}
	return u.messages.BlockSender(ctx, userID, strings.ToLower(a.Address))
}

func (u *MailMessageUsecase) Unblock(ctx context.Context, userID, address string) error {
	return u.messages.UnblockSender(ctx, userID, strings.ToLower(strings.TrimSpace(address)))
}

// validLabel 标签：1-20 字，不含逗号。
func validLabel(s string) bool {
	n := len([]rune(s))
	return n >= 1 && n <= 20 && !strings.Contains(s, ",") && strings.TrimSpace(s) == s
}
