package office

import (
	"context"
	"net/mail"
	"sort"
	"strings"
	"testing"
	"time"
)

// ---------- fake 仓储补齐（第二轮新口） ----------

func (f *mailFakeRepos) ListThread(_ context.Context, userID, accountID, subjectKey string, limit int) ([]*MailMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*MailMessage
	for _, m := range f.messages {
		if m.UserID == userID && m.AccountID == accountID && m.TrashedAt == nil && !mailFolderIs(m, MailFolderDrafts) && threadKey(m.Subject) == subjectKey {
			out = append(out, cloneMessage(m))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ReceivedAt.Before(*out[j].ReceivedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *mailFakeRepos) ListRecentAddressFields(_ context.Context, userID string, _ int) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, m := range f.messages {
		if m.UserID == userID && !m.Spam {
			for _, s := range []string{m.Sender, m.To, m.Cc, m.Bcc} {
				if s != "" {
					out = append(out, s)
				}
			}
		}
	}
	return out, nil
}

func (f *mailFakeRepos) MarkViewSeen(ctx context.Context, userID, view, accountID, label string) ([]string, error) {
	rows, _, _ := f.QueryMailMessages(ctx, userID, MailQuery{View: view, AccountID: accountID, Label: label})
	f.mu.Lock()
	defer f.mu.Unlock()
	var ids []string
	for _, r := range rows {
		if m := f.messages[r.ID]; m != nil && !m.Seen {
			m.Seen = true
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}

func (f *mailFakeRepos) PurgeTrashedBefore(_ context.Context, before time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	for id, m := range f.messages {
		if m.TrashedAt != nil && m.TrashedAt.Before(before) {
			delete(f.messages, id)
			n++
		}
	}
	return n, nil
}

func (f *mailFakeRepos) ClaimDueScheduledDrafts(_ context.Context, now time.Time, limit int) ([]*MailMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*MailMessage
	for _, m := range f.messages {
		if mailFolderIs(m, MailFolderDrafts) && m.SendAt != nil && !m.SendAt.After(now) && m.TrashedAt == nil {
			out = append(out, cloneMessage(m))
			m.SendAt = nil
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (f *mailFakeRepos) ListDueScheduledDrafts(_ context.Context, now time.Time, _ int) ([]*MailMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*MailMessage
	for _, m := range f.messages {
		if mailFolderIs(m, MailFolderDrafts) && m.SendAt != nil && !m.SendAt.After(now) {
			out = append(out, cloneMessage(m))
		}
	}
	return out, nil
}

func (f *mailFakeRepos) ClearDraftSendAt(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m := f.messages[id]; m != nil {
		m.SendAt = nil
	}
	return nil
}

func (f *mailFakeRepos) ListBlockedSenders(_ context.Context, userID string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.blocked[userID]...), nil
}

func (f *mailFakeRepos) BlockSender(_ context.Context, userID, address string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.blocked == nil {
		f.blocked = map[string][]string{}
	}
	f.blocked[userID] = append(f.blocked[userID], address)
	var ids []string
	for _, m := range f.messages {
		if m.UserID == userID && !m.Spam && senderAddr(m.Sender) == address {
			m.Spam = true
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}

func (f *mailFakeRepos) UnblockSender(_ context.Context, userID, address string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keep []string
	for _, a := range f.blocked[userID] {
		if a != address {
			keep = append(keep, a)
		}
	}
	f.blocked[userID] = keep
	return nil
}

func (f *fakeEventRepo) ListRecurringReminders(_ context.Context, afterID string, limit int) ([]*Event, error) {
	var out []*Event
	for _, ev := range f.byID {
		if ev.ID > afterID && ev.RRule != "" && ev.ReminderMinutes > 0 && ev.Kind != KindLog && ev.Status != StatusDone && ev.Status != StatusCancelled {
			out = append(out, ev)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeEventRepo) SearchEvents(_ context.Context, userID, keyword string, _ int) ([]*Event, error) {
	var out []*Event
	for _, ev := range f.byID {
		if ev.UserID == userID && strings.Contains(ev.Title+ev.Note+ev.Location, keyword) {
			out = append(out, ev)
		}
	}
	return out, nil
}

// ---------- 用例 ----------

func TestThreadKeyAndContacts(t *testing.T) {
	for in, want := range map[string]string{
		"Re: 回复：周报":       "周报",
		"FW: Fwd: Budget": "budget",
		"  转发: 项目 A  ":    "项目 a",
		"普通主题":            "普通主题",
	} {
		if got := threadKey(in); got != want {
			t.Errorf("threadKey(%q)=%q want %q", in, got, want)
		}
	}
	repo := newMailFakeRepos()
	now := time.Now()
	for i, m := range []struct{ subj, from, to string }{
		{"周报", "李卓 <li@x.cn>", "me@x.cn"},
		{"Re: 周报", "me@x.cn", "李卓 <li@x.cn>, wm@x.cn"},
		{"回复：周报", "li@x.cn", "me@x.cn"},
		{"别的", "hr@x.cn", "me@x.cn"},
	} {
		at := now.Add(time.Duration(i) * time.Minute)
		repo.messages[m.subj+m.from] = &MailMessage{ID: m.subj + m.from, UserID: "u", Subject: m.subj, Sender: m.from, To: m.to, ReceivedAt: &at}
	}
	uc := NewMailMessageUsecase(repo, repo, repo, nil, nil)
	th, err := uc.Thread(context.Background(), "u", "周报李卓 <li@x.cn>")
	if err != nil || len(th) != 3 {
		t.Fatalf("thread: n=%d err=%v", len(th), err)
	}
	hits, _ := uc.SuggestContacts(context.Background(), "u", "li", 5)
	if len(hits) != 1 || hits[0].Address != "li@x.cn" || hits[0].Name != "李卓" || hits[0].Count != 3 {
		t.Fatalf("contacts: %+v", hits)
	}
	if all, _ := uc.SuggestContacts(context.Background(), "u", "", 2); len(all) != 2 || all[0].Address != "me@x.cn" {
		t.Fatalf("top contacts: %+v", all)
	}
}

func TestMailLabelsAndBlock(t *testing.T) {
	repo := newMailFakeRepos()
	uc := NewMailMessageUsecase(repo, repo, repo, nil, nil)
	ctx := context.Background()
	if _, err := uc.Mark(ctx, "u", []string{"x"}, MailMark{AddLabel: "a,b"}); err != ErrMailLabelInvalid {
		t.Fatalf("comma label: %v", err)
	}
	if _, err := uc.Block(ctx, "u", "not an address"); err != ErrMailAddressInvalid {
		t.Fatalf("bad address: %v", err)
	}
	repo.messages["m1"] = &MailMessage{ID: "m1", UserID: "u", Sender: "Ad <Ad@Spam.cn>", Folder: MailFolderInbox}
	repo.messages["m2"] = &MailMessage{ID: "m2", UserID: "u", Sender: "Other <not-ad@Spam.cn>", Folder: MailFolderInbox}
	ids, err := uc.Block(ctx, "u", "AD@spam.cn")
	if err != nil || len(ids) != 1 || !repo.messages["m1"].Spam || repo.messages["m2"].Spam {
		t.Fatalf("block: ids=%v err=%v m2.Spam=%v", ids, err, repo.messages["m2"].Spam)
	}
	if list, _ := uc.ListBlocked(ctx, "u"); len(list) != 1 || list[0] != "ad@spam.cn" {
		t.Fatalf("blocked list: %v", list)
	}
	if senderAddr("Ad <Ad@Spam.cn>") != "ad@spam.cn" || senderAddr("bare@x.cn") != "bare@x.cn" {
		t.Fatal("senderAddr")
	}
}

// TestMailServerWriteBack 删除 / 恢复 / 举报回写服务器：按 Message-ID 在源文件夹里找到、挪过去；
// 挪回收件箱后再同步不会多出一封（按 Message-ID 去重）。
func TestMailServerWriteBack(t *testing.T) {
	srv := startMockIMAPServer(t)
	repo := newMailFakeRepos()
	ctx := context.Background()
	acc := newMailTestAccount(t, ctx, repo, srv, "u-1")
	syncer := NewMailSyncUsecase(repo, repo, mailFakeCrypto{}, nil, nil, nil)
	msgs := NewMailMessageUsecase(repo, repo, repo, nil, nil)
	if _, _, err := syncer.Sync(ctx, acc.ID, "u-1"); err != nil {
		t.Fatalf("sync: %v", err)
	}
	inbox, _, _ := msgs.Query(ctx, "u-1", MailQuery{View: MailViewInbox})
	first := inbox[0]
	yes, no := true, false

	// 删除 → 服务器收件箱少一封、废件箱多一封
	if _, err := msgs.Mark(ctx, "u-1", []string{first.ID}, MailMark{Trashed: &yes}); err != nil {
		t.Fatal(err)
	}
	syncer.PushMoves(ctx, "u-1", []string{first.ID}, MailMark{Trashed: &yes})
	if srv.Mailbox().Live() != 2 || srv.Trash().Live() != 1 {
		t.Fatalf("after trash: inbox=%d trash=%d", srv.Mailbox().Live(), srv.Trash().Live())
	}
	// 恢复 → 回收件箱（新 UID）；再同步不重复
	if _, err := msgs.Mark(ctx, "u-1", []string{first.ID}, MailMark{Trashed: &no}); err != nil {
		t.Fatal(err)
	}
	syncer.PushMoves(ctx, "u-1", []string{first.ID}, MailMark{Trashed: &no})
	if srv.Mailbox().Live() != 3 || srv.Trash().Live() != 0 {
		t.Fatalf("after restore: inbox=%d trash=%d", srv.Mailbox().Live(), srv.Trash().Live())
	}
	if _, _, err := syncer.Sync(ctx, acc.ID, "u-1"); err != nil {
		t.Fatalf("resync: %v", err)
	}
	if inbox, _, _ = msgs.Query(ctx, "u-1", MailQuery{View: MailViewInbox}); len(inbox) != 3 {
		t.Fatalf("dedupe by message-id failed: inbox=%d", len(inbox))
	}
	// 举报 → 服务器垃圾箱
	if _, err := msgs.Mark(ctx, "u-1", []string{first.ID}, MailMark{Spam: &yes}); err != nil {
		t.Fatal(err)
	}
	junkBefore := srv.Junk().Live()
	syncer.PushMoves(ctx, "u-1", []string{first.ID}, MailMark{Spam: &yes})
	if srv.Junk().Live() != junkBefore+1 || srv.Mailbox().Live() != 2 {
		t.Fatalf("after spam: junk=%d inbox=%d", srv.Junk().Live(), srv.Mailbox().Live())
	}
}

// TestMailScheduledSendAndTrashPurge 定时草稿到点发出（发不出去退回普通草稿）；已删除放满 30 天清掉。
func TestMailScheduledSendAndTrashPurge(t *testing.T) {
	repo := newMailFakeRepos()
	ctx := context.Background()
	syncer := NewMailSyncUsecase(repo, repo, mailFakeCrypto{}, nil, nil, nil)
	past := time.Now().Add(-time.Minute)
	// 账户不存在 → 发送失败 → 退回普通草稿
	repo.messages["d1"] = &MailMessage{ID: "d1", UserID: "u", AccountID: "nope", Folder: MailFolderDrafts, To: "a@b.cn", SendAt: &past}
	syncer.SendDueDrafts(ctx)
	if repo.messages["d1"].SendAt != nil {
		t.Fatal("failed scheduled draft should fall back to a normal draft")
	}
	old := time.Now().Add(-31 * 24 * time.Hour)
	recent := time.Now().Add(-time.Hour)
	repo.messages["t1"] = &MailMessage{ID: "t1", UserID: "u", TrashedAt: &old}
	repo.messages["t2"] = &MailMessage{ID: "t2", UserID: "u", TrashedAt: &recent}
	syncer.PurgeOldTrash(ctx)
	if _, ok := repo.messages["t1"]; ok {
		t.Fatal("old trash not purged")
	}
	if _, ok := repo.messages["t2"]; !ok {
		t.Fatal("recent trash purged")
	}
}

func TestBuildOutgoingMailHTML(t *testing.T) {
	from := &mail.Address{Address: "me@x.cn"}
	raw := string(buildOutgoingMail(from, []*mail.Address{{Address: "a@x.cn"}}, nil, "s", "plain", "<p><b>bold</b></p>", "<id@x>", "", "", nil, time.Now()))
	if !strings.Contains(raw, "multipart/alternative") || !strings.Contains(raw, "text/html") || !strings.Contains(raw, "text/plain") {
		t.Fatalf("html mail missing parts:\n%s", raw)
	}
	m := ParseMailRaw([]byte(raw))
	if !strings.Contains(m.HTML, "bold") || strings.TrimSpace(m.Body) != "plain" {
		t.Fatalf("round trip: body=%q html=%q", m.Body, m.HTML)
	}
}

func TestBuildEmlPreservesHeadersHTMLAndFilenames(t *testing.T) {
	now := time.Now()
	msg := &MailMessage{
		ID: "omm_1", Subject: "合同确认", Sender: "a@x.cn", To: "b@x.cn", Cc: "c@x.cn",
		Body: "纯文本", BodyHTML: "<p>HTML正文</p>", MessageIDHdr: "<mid@x.cn>", ReferencesHdr: "<ref@x.cn>",
		ReceivedAt: &now, CreatedAt: now,
	}
	raw := string(buildEml(msg, []*MailAttachment{{Filename: `报价"单.pdf`, ContentType: "application/pdf", Content: []byte("pdf")}}))
	for _, want := range []string{"To: b@x.cn", "Cc: c@x.cn", "Message-ID: <mid@x.cn>", "References: <ref@x.cn>", "multipart/mixed", "multipart/alternative", "text/html"} {
		if !strings.Contains(raw, want) {
			t.Fatalf("buildEml missing %q:\n%s", want, raw)
		}
	}
	if strings.Contains(raw, `filename="报价"单.pdf"`) {
		t.Fatalf("buildEml did not sanitize/encode attachment filename:\n%s", raw)
	}
}

type fakeContactRepo struct {
	saved   map[string]*MailContact
	members []*MailContact
}

func newFakeContactRepo() *fakeContactRepo {
	return &fakeContactRepo{saved: map[string]*MailContact{}}
}

func (f *fakeContactRepo) ListSavedContacts(_ context.Context, userID, groupName string) ([]*MailContact, error) {
	var out []*MailContact
	for _, c := range f.saved {
		if c.UserID == userID && (groupName == "" || c.GroupName == groupName) {
			cp := *c
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeContactRepo) UpsertMailContact(_ context.Context, c *MailContact) (*MailContact, error) {
	for id, cur := range f.saved {
		if cur.UserID == c.UserID && (id == c.ID || strings.EqualFold(cur.Address, c.Address)) {
			cp := *c
			cp.ID = cur.ID
			f.saved[cur.ID] = &cp
			return &cp, nil
		}
	}
	cp := *c
	f.saved[cp.ID] = &cp
	return &cp, nil
}

func (f *fakeContactRepo) DeleteMailContact(_ context.Context, id, userID string) error {
	cur, ok := f.saved[id]
	if !ok || cur.UserID != userID {
		return ErrMailContactNotFound
	}
	delete(f.saved, id)
	return nil
}

func (f *fakeContactRepo) ListWorkspaceMemberContacts(_ context.Context, _ string) ([]*MailContact, error) {
	return f.members, nil
}

func TestMailContactsMultiSourceAndCRUD(t *testing.T) {
	repo := newMailFakeRepos()
	crepo := newFakeContactRepo()
	crepo.members = []*MailContact{
		{Name: "陈工", Address: "chen@team.cn", Company: "研发部"},
	}
	ctx := context.Background()
	now := time.Now()
	// 含引号内逗号与一个畸形地址的历史邮件头：正常联系人不应被连带丢弃
	repo.messages["m1"] = &MailMessage{
		ID: "m1", UserID: "u1", Folder: MailFolderInbox,
		Sender: `"Li, Zhuo" <li@partner.cn>`,
		To:     `broken_addr_without_domain, 王敏 <wm@partner.cn>`,
		ReceivedAt: &now, CreatedAt: now,
	}
	uc := NewMailMessageUsecase(repo, repo, repo, nil, nil).WithContacts(crepo)

	// 保存一个星标通讯录联系人
	saved, err := uc.UpsertContact(ctx, &MailContact{
		UserID: "u1", WorkspaceID: "ws1", Name: "赵总", Address: "Zhao@VIP.cn",
		Company: "星瀚科技", GroupName: "核心客户", Starred: true,
	})
	if err != nil {
		t.Fatalf("upsert contact: %v", err)
	}
	if saved.Address != "zhao@vip.cn" || !saved.Starred {
		t.Fatalf("unexpected saved contact: %+v", saved)
	}

	hits, err := uc.SuggestContactsInWorkspace(ctx, "u1", "ws1", "", 20)
	if err != nil {
		t.Fatalf("suggest: %v", err)
	}
	if len(hits) != 4 {
		t.Fatalf("expected 4 merged contacts (saved + workspace + 2 valid header addrs), got %d: %+v", len(hits), hits)
	}
	if hits[0].Address != "zhao@vip.cn" || hits[0].Source != MailContactSourceSaved {
		t.Fatalf("starred saved contact should rank first, got %+v", hits[0])
	}
	if hits[1].Address != "chen@team.cn" || hits[1].Source != MailContactSourceWorkspace {
		t.Fatalf("workspace member should rank second, got %+v", hits[1])
	}

	// 按部门搜索团队成员
	deptHits, err := uc.SuggestContactsInWorkspace(ctx, "u1", "ws1", "研发部", 10)
	if err != nil || len(deptHits) != 1 || deptHits[0].Address != "chen@team.cn" {
		t.Fatalf("search by dept failed: %+v err=%v", deptHits, err)
	}

	// 删除通讯录联系人
	if err := uc.DeleteContact(ctx, saved.ID, "u1"); err != nil {
		t.Fatalf("delete contact: %v", err)
	}
	onlySaved, err := uc.ListContacts(ctx, "u1", "ws1", "", "", false)
	if err != nil || len(onlySaved) != 0 {
		t.Fatalf("expected 0 saved contacts after delete, got %+v", onlySaved)
	}
}

func TestMailSendBccDeliveredButOmittedFromMIMEHeaders(t *testing.T) {
	ctx, repo, syncer, smtp, acc, _ := newSendFixture(t)

	sentID, err := syncer.Send(ctx, "u-1", &MailOutgoing{
		AccountID: acc.ID,
		To:        "alice@x.cn",
		Cc:        "bob@x.cn",
		Bcc:       "老板 <boss@x.cn>, alice@x.cn", // alice 重复，RCPT 应自动去重
		Subject:   "季度汇报",
		Body:      "请查收",
	})
	if err != nil {
		t.Fatalf("send with bcc: %v", err)
	}
	if len(smtp.rcpts) != 3 || smtp.rcpts[2] != "boss@x.cn" {
		t.Fatalf("expected 3 deduplicated envelope rcpts including bcc, got %v", smtp.rcpts)
	}
	gotRaw := string(smtp.data)
	if strings.Contains(strings.ToLower(gotRaw), "bcc:") || strings.Contains(gotRaw, "boss@x.cn") {
		t.Fatalf("RFC5322 violation: Bcc leaked into MIME payload:\n%s", gotRaw)
	}
	if repo.messages[sentID].Bcc != "老板 <boss@x.cn>, alice@x.cn" {
		t.Fatalf("sender local sent record should retain Bcc, got %q", repo.messages[sentID].Bcc)
	}
}

func TestComposeMailAssist_ModesAndDLP(t *testing.T) {
	ctx := context.Background()
	res := ComposeMailAssist(ctx, MailComposeAssistInput{
		Mode:        "draft",
		Instruction: "通知客户周五下午三点评审第三期合同",
	}, nil, nil)
	if res.Subject == "" || !strings.Contains(res.Body, "周五下午三点") {
		t.Fatalf("fallback draft assist unexpected: %+v", res)
	}

	// L3 机密原信必须跳过外部云端模型
	calledCloud := false
	fakeAI := mailAICompleterFunc(func(_ context.Context, _, _ string) (string, error) {
		calledCloud = true
		return "cloud output", nil
	})
	secretOrig := &MailMessage{ID: "m_sec", Subject: "并购条款", Classification: 3, Body: "机密金额"}
	dlpRes := ComposeMailAssist(ctx, MailComposeAssistInput{
		Mode: "formal", Body: "我方同意第 2 条。", ReplyToID: "m_sec",
	}, secretOrig, fakeAI)
	if calledCloud || dlpRes.Source != "template" {
		t.Fatalf("L3 confidential mail must not call cloud AI: called=%v source=%s", calledCloud, dlpRes.Source)
	}
}

type mailAICompleterFunc func(ctx context.Context, sys, usr string) (string, error)

func (fn mailAICompleterFunc) CompleteMailPrompt(ctx context.Context, sys, usr string) (string, error) {
	return fn(ctx, sys, usr)
}
