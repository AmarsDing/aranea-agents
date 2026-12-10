package office

// 邮箱联系人同步与导入：
//  1. CardDAV（RFC 6352）：复用已保存的邮箱账号 + 授权码（password_enc），按服务商预设（QQ / 腾讯企业邮 /
//     阿里企业邮 / 阿里邮箱 / 网易 163·126·yeah·企业邮）或标准 /.well-known/carddav 自动发现通讯录并拉取 vCard；
//  2. IMAP「已发送（\Sent）」与本地往来提取兜底：针对未开放外部 CardDAV 的邮局，连接 IMAP 读取服务器「已发送」
//     最近邮件的收件人 / 抄送（过滤本人与 noreply 通知号），自动沉淀真实联系人为通讯录记录；
//  3. vCard（.vcf 2.1/3.0/4.0，含 Quoted-Printable / Base64 中文编码）与主流网页邮箱导出 CSV 一键导入。

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"aranea-agents/pkg/apierror"
	"aranea-agents/pkg/loggateway"
)

// MailContactSyncResult 邮箱联系人同步统计。
type MailContactSyncResult struct {
	ImportedCount int
	CardDAVCount  int
	ImapSentCount int
	Warnings      []string
}

// ParsedContact 从 vCard / CSV / 邮件头抽出的标准化联系人。
type ParsedContact struct {
	Name      string
	Address   string
	Company   string
	GroupName string
	Note      string
}

// SyncContacts 同步一个或全部已接入邮箱的联系人到个人通讯录（CardDAV 云端通讯录 + IMAP 已发送往来提取）。
func (u *MailSyncUsecase) SyncContacts(ctx context.Context, userID, workspaceID, accountID string) (*MailContactSyncResult, error) {
	contactRepo, ok := any(u.messages).(MailContactRepo)
	if !ok || contactRepo == nil {
		return nil, apierror.Unavailable(DomainOffice, "contacts repository not configured")
	}

	var targets []*MailAccount
	if strings.TrimSpace(accountID) != "" {
		acc, err := u.accounts.GetMailAccount(ctx, strings.TrimSpace(accountID), userID)
		if err != nil {
			return nil, err
		}
		targets = []*MailAccount{acc}
	} else {
		list, err := u.accounts.ListMailAccounts(ctx, userID)
		if err != nil {
			return nil, err
		}
		targets = list
	}

	res := &MailContactSyncResult{}
	if len(targets) == 0 {
		return res, nil
	}

	// 读取已有已存联系人，避免自动同步覆盖用户手动标星或已有自定义字段
	existingStar := map[string]bool{}
	if saved, err := contactRepo.ListSavedContacts(ctx, userID, ""); err == nil {
		for _, c := range saved {
			existingStar[strings.ToLower(strings.TrimSpace(c.Address))] = c.Starred
		}
	}

	ownAddrs := map[string]bool{}
	for _, acc := range targets {
		if e := strings.ToLower(strings.TrimSpace(acc.Email)); e != "" {
			ownAddrs[e] = true
		}
		if strings.Contains(acc.Username, "@") {
			ownAddrs[strings.ToLower(strings.TrimSpace(acc.Username))] = true
		}
	}

	mergedCardDAV := map[string]ParsedContact{}
	mergedSent := map[string]ParsedContact{}

	for _, acc := range targets {
		accLabel := strings.TrimSpace(acc.Name)
		if accLabel == "" {
			accLabel = strings.TrimSpace(acc.Email)
		}
		password, err := u.crypto.DecryptSecret(ctx, acc.PasswordEnc)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: 凭据解密失败", accLabel))
			continue
		}

		// 通道 1：标准 CardDAV 云端通讯录同步
		davContacts, davErr := u.fetchAccountCardDAV(ctx, acc, password)
		if davErr != nil {
			u.lg.Info("mail carddav sync skipped or unsupported",
				loggateway.Str("account_id", acc.ID), loggateway.Err(davErr))
		}
		for _, c := range davContacts {
			key := strings.ToLower(strings.TrimSpace(c.Address))
			if key == "" || ownAddrs[key] || isAutomatedAddress(key) {
				continue
			}
			if c.GroupName == "" {
				c.GroupName = accLabel
			}
			mergedCardDAV[key] = mergeParsedContact(mergedCardDAV[key], c)
		}

		// 通道 2：IMAP 服务器「已发送（\Sent）」真实收件人提取（补齐未开放 CardDAV 的邮局联系人）
		sentContacts := u.harvestImapSentContacts(ctx, acc, password, ownAddrs)
		for _, c := range sentContacts {
			key := strings.ToLower(strings.TrimSpace(c.Address))
			if key == "" || ownAddrs[key] || isAutomatedAddress(key) {
				continue
			}
			if _, inDAV := mergedCardDAV[key]; inDAV {
				continue
			}
			mergedSent[key] = mergeParsedContact(mergedSent[key], c)
		}
	}

	// 同时从本地已同步邮件（尤其是本地已发送与高频正常往来）兜底提取
	if fields, err := u.messages.ListRecentAddressFields(ctx, userID, 500); err == nil {
		blocked := u.blockedSet(ctx, userID)
		for _, f := range fields {
			for _, a := range parseMailAddrsTolerant(f) {
				key := strings.ToLower(strings.TrimSpace(a.Address))
				if key == "" || ownAddrs[key] || blocked[key] || isAutomatedAddress(key) {
					continue
				}
				if _, inDAV := mergedCardDAV[key]; inDAV {
					continue
				}
				// 本地邮件头仅采纳带有明确显示姓名或已在 Sent 中出现的联系人，避免把纯陌生群发地址塞满通讯录
				if strings.TrimSpace(a.Name) == "" {
					if _, inSent := mergedSent[key]; !inSent {
						continue
					}
				}
				mergedSent[key] = mergeParsedContact(mergedSent[key], ParsedContact{
					Name:    strings.TrimSpace(a.Name),
					Address: key,
				})
			}
		}
	}

	now := u.now()
	upsertOne := func(c ParsedContact) bool {
		key := strings.ToLower(strings.TrimSpace(c.Address))
		if key == "" {
			return false
		}
		ws := workspaceID
		if ws == "" && len(targets) > 0 {
			ws = targets[0].WorkspaceID
		}
		_, err := contactRepo.UpsertMailContact(ctx, &MailContact{
			ID:          "omc_" + uuid.NewString(),
			WorkspaceID: ws,
			UserID:      userID,
			Name:        truncateRunes(strings.TrimSpace(c.Name), 80),
			Address:     key,
			Company:     truncateRunes(strings.TrimSpace(c.Company), 120),
			GroupName:   truncateRunes(strings.TrimSpace(c.GroupName), 40),
			Note:        truncateRunes(strings.TrimSpace(c.Note), 240),
			Starred:     existingStar[key],
			CreatedAt:   now,
			UpdatedAt:   now,
		})
		return err == nil
	}

	for _, c := range mergedCardDAV {
		if upsertOne(c) {
			res.CardDAVCount++
			res.ImportedCount++
		}
	}
	for _, c := range mergedSent {
		if upsertOne(c) {
			res.ImapSentCount++
			res.ImportedCount++
		}
	}

	u.recordAuditCtx(ctx, "sync.mail_contacts", accountID,
		fmt.Sprintf("imported=%d carddav=%d imap_sent=%d", res.ImportedCount, res.CardDAVCount, res.ImapSentCount))
	return res, nil
}

// ImportContactsFile 导入网页邮箱导出的 .vcf（vCard）或 .csv 通讯录文本。
func (u *MailMessageUsecase) ImportContactsFile(ctx context.Context, userID, workspaceID, filename, content, defaultGroup string) (int, error) {
	if u.contacts == nil {
		return 0, apierror.Unavailable(DomainOffice, "contacts repository not configured")
	}
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return 0, apierror.BadRequest(DomainOffice, "contacts file is empty")
	}
	if len(content) > 8<<20 {
		return 0, apierror.BadRequest(DomainOffice, "contacts file exceeds 8MB limit")
	}

	var parsed []ParsedContact
	lowerName := strings.ToLower(strings.TrimSpace(filename))
	if strings.HasSuffix(lowerName, ".vcf") || strings.Contains(strings.ToUpper(trimmed), "BEGIN:VCARD") {
		parsed = ParseVCards(content)
	} else {
		parsed = ParseContactsCSV(content)
	}

	existingStar := map[string]bool{}
	if saved, err := u.contacts.ListSavedContacts(ctx, userID, ""); err == nil {
		for _, c := range saved {
			existingStar[strings.ToLower(strings.TrimSpace(c.Address))] = c.Starred
		}
	}

	now := u.now()
	imported := 0
	seen := map[string]bool{}
	for _, c := range parsed {
		addr, err := mail.ParseAddress(strings.TrimSpace(c.Address))
		if err != nil || addr.Address == "" {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(addr.Address))
		if seen[key] {
			continue
		}
		seen[key] = true
		grp := strings.TrimSpace(c.GroupName)
		if grp == "" {
			grp = strings.TrimSpace(defaultGroup)
		}
		name := strings.TrimSpace(c.Name)
		if name == "" && addr.Name != "" {
			name = strings.TrimSpace(addr.Name)
		}
		_, err = u.contacts.UpsertMailContact(ctx, &MailContact{
			ID:          "omc_" + uuid.NewString(),
			WorkspaceID: workspaceID,
			UserID:      userID,
			Name:        truncateRunes(name, 80),
			Address:     key,
			Company:     truncateRunes(strings.TrimSpace(c.Company), 120),
			GroupName:   truncateRunes(grp, 40),
			Note:        truncateRunes(strings.TrimSpace(c.Note), 240),
			Starred:     existingStar[key],
			CreatedAt:   now,
			UpdatedAt:   now,
		})
		if err == nil {
			imported++
		}
	}
	return imported, nil
}

// ---------- IMAP「已发送」联系人提取 ----------

func (u *MailSyncUsecase) harvestImapSentContacts(ctx context.Context, acc *MailAccount, password string, ownAddrs map[string]bool) []ParsedContact {
	cli, _, err := u.mailConnect(ctx, acc, password)
	if err != nil {
		return nil
	}
	defer cli.Close()

	boxes, err := cli.ListMailboxes()
	if err != nil {
		return nil
	}
	sentName, ok := findMailbox(boxes, `\Sent`, sentMailboxNames)
	if !ok {
		return nil
	}
	if _, err := cli.Select(sentName); err != nil {
		return nil
	}
	uids, err := cli.SearchUIDs("ALL")
	if err != nil || len(uids) == 0 {
		return nil
	}
	sort.Ints(uids)
	// 只取最近 60 封已发送邮件，速度极快且最能代表真实活跃联系人
	if len(uids) > 60 {
		uids = uids[len(uids)-60:]
	}
	byAddr := map[string]ParsedContact{}
	for i := len(uids) - 1; i >= 0; i-- {
		raw, _, fetchErr := cli.FetchUID(uids[i])
		if fetchErr != nil || len(raw) == 0 {
			continue
		}
		m := ParseMailRaw(raw)
		for _, field := range []string{m.To, m.Cc} {
			for _, a := range parseMailAddrsTolerant(field) {
				key := strings.ToLower(strings.TrimSpace(a.Address))
				if key == "" || ownAddrs[key] || isAutomatedAddress(key) {
					continue
				}
				byAddr[key] = mergeParsedContact(byAddr[key], ParsedContact{
					Name:    strings.TrimSpace(a.Name),
					Address: key,
				})
			}
		}
	}
	out := make([]ParsedContact, 0, len(byAddr))
	for _, c := range byAddr {
		out = append(out, c)
	}
	return out
}

func isAutomatedAddress(addr string) bool {
	low := strings.ToLower(strings.TrimSpace(addr))
	return containsAny(low, "noreply", "no-reply", "do-not-reply", "donotreply", "mailer-daemon", "postmaster@", "bounce@", "notification@", "notifications@")
}

func mergeParsedContact(cur, next ParsedContact) ParsedContact {
	if cur.Address == "" {
		cur.Address = next.Address
	}
	if cur.Name == "" && next.Name != "" {
		cur.Name = next.Name
	}
	if cur.Company == "" && next.Company != "" {
		cur.Company = next.Company
	}
	if cur.GroupName == "" && next.GroupName != "" {
		cur.GroupName = next.GroupName
	}
	if cur.Note == "" && next.Note != "" {
		cur.Note = next.Note
	}
	return cur
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// ---------- CardDAV（RFC 6352）自动发现与拉取 ----------

func cardDAVEndpointsForAccount(acc *MailAccount) []string {
	email := strings.TrimSpace(acc.Email)
	if email == "" && strings.Contains(acc.Username, "@") {
		email = strings.TrimSpace(acc.Username)
	}
	prov := strings.ToLower(strings.TrimSpace(acc.Provider))
	hostLow := strings.ToLower(strings.TrimSpace(acc.Host))

	var out []string
	add := func(u string) {
		for _, cur := range out {
			if cur == u {
				return
			}
		}
		out = append(out, u)
	}

	switch {
	case prov == "qq" || strings.Contains(hostLow, "imap.qq.com"):
		add("https://dav.qq.com/.well-known/carddav")
		add("https://dav.qq.com")
	case prov == "exmail" || strings.Contains(hostLow, "exmail.qq.com"):
		add("https://dav.exmail.qq.com/.well-known/carddav")
		add("https://dav.qq.com/.well-known/carddav")
	case prov == "aliyun_qiye" || strings.Contains(hostLow, "qiye.aliyun.com") || strings.Contains(hostLow, "mxhichina.com"):
		add("https://caldav.mxhichina.com/.well-known/carddav")
		if email != "" {
			add("https://caldav.mxhichina.com/dav/" + url.PathEscape(email))
		}
		add("https://caldav.qiye.aliyun.com/.well-known/carddav")
	case prov == "aliyun" || strings.Contains(hostLow, "imap.aliyun.com"):
		add("https://caldav.aliyun.com/.well-known/carddav")
		add("https://caldav.mxhichina.com/.well-known/carddav")
	case prov == "163" || prov == "126" || prov == "yeah" || strings.Contains(hostLow, "163.com") || strings.Contains(hostLow, "126.com") || strings.Contains(hostLow, "yeah.net"):
		if strings.Contains(hostLow, "qiye.163.com") || prov == "netease_qiye" {
			add("https://caldav.qiye.163.com/.well-known/carddav")
			add("https://caldavhz.qiye.163.com/.well-known/carddav")
		} else {
			add("https://contacts.163.com/.well-known/carddav")
			add("https://contacts.163.com")
		}
	case prov == "netease_qiye":
		add("https://caldav.qiye.163.com/.well-known/carddav")
		add("https://caldavhz.qiye.163.com/.well-known/carddav")
	case prov == "gmail" || strings.Contains(hostLow, "gmail.com"):
		// Google CardDAV 需要 OAuth2，应用专用密码仅开放 IMAP/SMTP，此处跳过避免无效拨号
		return nil
	}

	if at := strings.LastIndex(email, "@"); at > 0 && at < len(email)-1 {
		domain := strings.ToLower(strings.TrimSpace(email[at+1:]))
		if isSafePublicDomain(domain) {
			add("https://" + domain + "/.well-known/carddav")
		}
	}
	return out
}

func isSafePublicDomain(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") || !strings.Contains(h, ".") {
		return false
	}
	if ip := net.ParseIP(h); ip != nil {
		return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified()
	}
	return true
}

func (u *MailSyncUsecase) fetchAccountCardDAV(ctx context.Context, acc *MailAccount, password string) ([]ParsedContact, error) {
	endpoints := cardDAVEndpointsForAccount(acc)
	if len(endpoints) == 0 {
		return nil, errors.New("no carddav endpoint for provider")
	}
	user := strings.TrimSpace(acc.Email)
	if user == "" {
		user = strings.TrimSpace(acc.Username)
	}
	client := &http.Client{
		Timeout: 12 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			// 严禁重定向降级到明文 HTTP 泄漏 Basic Auth 授权码
			if req.URL.Scheme != "https" {
				return errors.New("refusing non-https carddav redirect")
			}
			if !isSafePublicDomain(req.URL.Hostname()) {
				return errors.New("refusing private host redirect")
			}
			req.SetBasicAuth(user, password)
			return nil
		},
	}

	var lastErr error
	for _, ep := range endpoints {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		contacts, err := fetchCardDAVFromEndpoint(cctx, client, ep, user, password, false)
		cancel()
		if err == nil && len(contacts) > 0 {
			return contacts, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	return nil, lastErr
}

type davMultistatus struct {
	Responses []davResponse `xml:"response"`
}

type davResponse struct {
	Href      string        `xml:"href"`
	Propstats []davPropstat `xml:"propstat"`
}

type davPropstat struct {
	Status string  `xml:"status"`
	Prop   davProp `xml:"prop"`
}

type davProp struct {
	CurrentUserPrincipal *davHrefBox `xml:"current-user-principal"`
	AddressbookHomeSet   *davHrefBox `xml:"addressbook-home-set"`
	ResourceType         davRawXML   `xml:"resourcetype"`
	AddressData          string      `xml:"address-data"`
}

type davHrefBox struct {
	Href string `xml:"href"`
}

type davRawXML struct {
	Inner string `xml:",innerxml"`
}

const (
	propfindPrincipalXML = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:current-user-principal/><d:resourcetype/></d:prop></d:propfind>`
	propfindHomeSetXML   = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav"><d:prop><card:addressbook-home-set/></d:prop></d:propfind>`
	propfindChildrenXML  = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav"><d:prop><d:resourcetype/><d:displayname/></d:prop></d:propfind>`
	reportAddressbookXML = `<?xml version="1.0" encoding="utf-8"?><card:addressbook-query xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav"><d:prop><d:getetag/><card:address-data/></d:prop></card:addressbook-query>`
)

// fetchCardDAVFromEndpoint 执行 CardDAV 四步发现与 vCard 拉取（allowInsecureTest 仅限本地 httptest 单测置 true）。
func fetchCardDAVFromEndpoint(ctx context.Context, client *http.Client, startURL, user, password string, allowInsecureTest bool) ([]ParsedContact, error) {
	doDAV := func(method, targetURL, depth, xmlBody string) (*davMultistatus, *url.URL, []byte, error) {
		parsedURL, err := url.Parse(targetURL)
		if err != nil {
			return nil, nil, nil, err
		}
		if !allowInsecureTest && (parsedURL.Scheme != "https" || !isSafePublicDomain(parsedURL.Hostname())) {
			return nil, nil, nil, errors.New("unsafe carddav target")
		}
		var bodyReader io.Reader
		if xmlBody != "" {
			bodyReader = strings.NewReader(xmlBody)
		}
		req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
		if err != nil {
			return nil, nil, nil, err
		}
		req.SetBasicAuth(user, password)
		if xmlBody != "" {
			req.Header.Set("Content-Type", "application/xml; charset=utf-8")
		}
		if depth != "" {
			req.Header.Set("Depth", depth)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, nil, nil, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return nil, nil, nil, err
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, resp.Request.URL, raw, fmt.Errorf("carddav auth failed: %d", resp.StatusCode)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, resp.Request.URL, raw, fmt.Errorf("carddav status %d", resp.StatusCode)
		}
		var ms davMultistatus
		if len(raw) > 0 && method != http.MethodGet {
			if err := xml.Unmarshal(raw, &ms); err != nil {
				return nil, resp.Request.URL, raw, err
			}
		}
		return &ms, resp.Request.URL, raw, nil
	}

	resolveHref := func(base *url.URL, href string) string {
		href = strings.TrimSpace(href)
		if href == "" {
			return ""
		}
		ref, err := url.Parse(href)
		if err != nil {
			return ""
		}
		return base.ResolveReference(ref).String()
	}

	// Step 1: PROPFIND 发现 current-user-principal（或当前 URL 已直接是 addressbook）
	ms1, finalURL, _, err := doDAV("PROPFIND", startURL, "0", propfindPrincipalXML)
	if err != nil {
		return nil, err
	}
	var principalURL string
	var bookURLs []string
	for _, r := range ms1.Responses {
		for _, ps := range r.Propstats {
			if strings.Contains(strings.ToLower(ps.Prop.ResourceType.Inner), "addressbook") {
				if u := resolveHref(finalURL, r.Href); u != "" {
					bookURLs = append(bookURLs, u)
				}
			}
			if ps.Prop.CurrentUserPrincipal != nil && ps.Prop.CurrentUserPrincipal.Href != "" {
				principalURL = resolveHref(finalURL, ps.Prop.CurrentUserPrincipal.Href)
			}
		}
	}

	// Step 2: PROPFIND principal → addressbook-home-set
	homeURL := startURL
	if len(bookURLs) == 0 && principalURL != "" {
		if ms2, u2, _, err2 := doDAV("PROPFIND", principalURL, "0", propfindHomeSetXML); err2 == nil {
			for _, r := range ms2.Responses {
				for _, ps := range r.Propstats {
					if ps.Prop.AddressbookHomeSet != nil && ps.Prop.AddressbookHomeSet.Href != "" {
						homeURL = resolveHref(u2, ps.Prop.AddressbookHomeSet.Href)
					}
				}
			}
		}
	}

	// Step 3: PROPFIND Depth:1 列出 addressbook 集合
	if len(bookURLs) == 0 && homeURL != "" {
		if ms3, u3, _, err3 := doDAV("PROPFIND", homeURL, "1", propfindChildrenXML); err3 == nil {
			for _, r := range ms3.Responses {
				for _, ps := range r.Propstats {
					if strings.Contains(strings.ToLower(ps.Prop.ResourceType.Inner), "addressbook") {
						if bu := resolveHref(u3, r.Href); bu != "" {
							bookURLs = append(bookURLs, bu)
						}
					}
				}
			}
		}
	}
	if len(bookURLs) == 0 {
		return nil, errors.New("no carddav addressbook collection found")
	}

	// Step 4: REPORT addressbook-query 拉取 vCard（若仅返回 .vcf href 则退化为逐条 GET）
	var all []ParsedContact
	for _, bu := range bookURLs {
		ms4, u4, _, err4 := doDAV("REPORT", bu, "1", reportAddressbookXML)
		if err4 == nil && ms4 != nil {
			var vcfHrefs []string
			for _, r := range ms4.Responses {
				gotInline := false
				for _, ps := range r.Propstats {
					if strings.TrimSpace(ps.Prop.AddressData) != "" {
						all = append(all, ParseVCards(ps.Prop.AddressData)...)
						gotInline = true
					}
				}
				if !gotInline && strings.HasSuffix(strings.ToLower(strings.TrimSpace(r.Href)), ".vcf") {
					if vu := resolveHref(u4, r.Href); vu != "" {
						vcfHrefs = append(vcfHrefs, vu)
					}
				}
			}
			for i, vu := range vcfHrefs {
				if i >= 150 {
					break
				}
				if _, _, rawVCF, gErr := doDAV(http.MethodGet, vu, "", ""); gErr == nil && len(rawVCF) > 0 {
					all = append(all, ParseVCards(string(rawVCF))...)
				}
			}
		}
	}
	return all, nil
}

// ---------- vCard（2.1 / 3.0 / 4.0）与 CSV 通讯录解析 ----------

// ParseVCards 解析包含一个或多个 BEGIN:VCARD ... END:VCARD 的文本。
func ParseVCards(raw string) []ParsedContact {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	rawLines := strings.Split(normalized, "\n")

	// 展开 RFC 6350 折行（以空格或 Tab 开头的续行，以及 Quoted-Printable 软换行 =）
	var lines []string
	for _, l := range rawLines {
		if len(lines) > 0 && (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) {
			lines[len(lines)-1] += l[1:]
			continue
		}
		if len(lines) > 0 && strings.HasSuffix(lines[len(lines)-1], "=") &&
			strings.Contains(strings.ToUpper(lines[len(lines)-1]), "QUOTED-PRINTABLE") {
			lines[len(lines)-1] = strings.TrimSuffix(lines[len(lines)-1], "=") + l
			continue
		}
		lines = append(lines, l)
	}

	var out []ParsedContact
	inCard := false
	var fn, nName, org, title, group, note string
	var emails []string

	flushCard := func() {
		name := strings.TrimSpace(fn)
		if name == "" {
			name = strings.TrimSpace(nName)
		}
		company := strings.TrimSpace(org)
		if title != "" {
			if company != "" {
				company = company + " · " + strings.TrimSpace(title)
			} else {
				company = strings.TrimSpace(title)
			}
		}
		for _, em := range emails {
			em = strings.TrimSpace(em)
			if em != "" && strings.Contains(em, "@") {
				out = append(out, ParsedContact{
					Name:      name,
					Address:   em,
					Company:   company,
					GroupName: strings.TrimSpace(group),
					Note:      strings.TrimSpace(note),
				})
			}
		}
		fn, nName, org, title, group, note = "", "", "", "", "", ""
		emails = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if upper == "BEGIN:VCARD" {
			inCard = true
			fn, nName, org, title, group, note = "", "", "", "", "", ""
			emails = nil
			continue
		}
		if upper == "END:VCARD" {
			if inCard {
				flushCard()
			}
			inCard = false
			continue
		}
		if !inCard || trimmed == "" {
			continue
		}
		colon := strings.IndexByte(trimmed, ':')
		if colon <= 0 {
			continue
		}
		propPart := trimmed[:colon]
		valPart := trimmed[colon+1:]

		// 去掉 item1. 前缀（Apple / iCloud / 部分企业邮 vCard 常用 item1.EMAIL:...）
		if dot := strings.IndexByte(propPart, '.'); dot >= 0 && strings.HasPrefix(strings.ToLower(propPart), "item") {
			propPart = propPart[dot+1:]
		}
		segments := strings.Split(propPart, ";")
		propName := strings.ToUpper(strings.TrimSpace(segments[0]))
		paramsUpper := strings.ToUpper(strings.Join(segments[1:], ";"))

		val := decodeVCardValue(valPart, paramsUpper)
		switch propName {
		case "FN":
			if fn == "" {
				fn = unescapeVCardText(val)
			}
		case "N":
			if nName == "" {
				// N:姓;名;中间名;前缀;后缀
				parts := strings.Split(val, ";")
				fam := unescapeVCardText(sliceAt(parts, 0))
				giv := unescapeVCardText(sliceAt(parts, 1))
				nName = strings.TrimSpace(fam + giv)
				if fam != "" && giv != "" && isASCIIAlpha(fam) && isASCIIAlpha(giv) {
					nName = giv + " " + fam
				}
			}
		case "EMAIL":
			clean := strings.TrimPrefix(strings.TrimSpace(val), "mailto:")
			clean = strings.TrimPrefix(clean, "MAILTO:")
			if clean != "" {
				emails = append(emails, clean)
			}
		case "ORG":
			if org == "" {
				orgParts := strings.Split(val, ";")
				var nonEmpty []string
				for _, p := range orgParts {
					if s := strings.TrimSpace(unescapeVCardText(p)); s != "" {
						nonEmpty = append(nonEmpty, s)
					}
				}
				org = strings.Join(nonEmpty, " · ")
			}
		case "TITLE":
			if title == "" {
				title = unescapeVCardText(val)
			}
		case "CATEGORIES":
			if group == "" {
				first := strings.Split(val, ",")[0]
				group = unescapeVCardText(first)
			}
		case "NOTE":
			if note == "" {
				note = unescapeVCardText(val)
			}
		}
	}
	return out
}

func decodeVCardValue(val, paramsUpper string) string {
	switch {
	case strings.Contains(paramsUpper, "ENCODING=QUOTED-PRINTABLE"):
		b, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(val)))
		if err == nil {
			return string(b)
		}
	case strings.Contains(paramsUpper, "ENCODING=B") || strings.Contains(paramsUpper, "ENCODING=BASE64"):
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(val))
		if err == nil {
			return string(b)
		}
	}
	return val
}

func unescapeVCardText(s string) string {
	return strings.NewReplacer(`\n`, " ", `\N`, " ", `\,`, ",", `\;`, ";", `\\`, `\`).Replace(strings.TrimSpace(s))
}

func sliceAt(s []string, idx int) string {
	if idx < len(s) {
		return s[idx]
	}
	return ""
}

func isASCIIAlpha(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

// ParseContactsCSV 解析主流邮箱（163/126、QQ、阿里企业邮、Outlook、Gmail）导出的 CSV 通讯录。
func ParseContactsCSV(content string) []ParsedContact {
	clean := strings.TrimPrefix(content, "\uFEFF") // 去除 UTF-8 BOM
	r := csv.NewReader(bytes.NewBufferString(clean))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	rows, err := r.ReadAll()
	if err != nil || len(rows) < 2 {
		return nil
	}

	header := rows[0]
	idxName, idxFirst, idxLast, idxEmail, idxCompany, idxDept, idxGroup, idxNote := -1, -1, -1, -1, -1, -1, -1, -1
	for i, rawCol := range header {
		col := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(rawCol, "\uFEFF")))
		switch col {
		case "姓名", "显示名称", "名称", "name", "display name", "full name", "nickname":
			if idxName < 0 {
				idxName = i
			}
		case "名", "first name", "given name":
			idxFirst = i
		case "姓", "last name", "family name":
			idxLast = i
		case "电子邮件", "电子邮箱", "邮箱", "邮箱地址", "邮件地址", "电子邮件地址", "email", "e-mail", "e-mail address", "email address", "e-mail 1 - value":
			if idxEmail < 0 {
				idxEmail = i
			}
		case "公司", "单位", "company", "organization", "organization 1 - name":
			if idxCompany < 0 {
				idxCompany = i
			}
		case "部门", "职务", "department", "job title", "title":
			if idxDept < 0 {
				idxDept = i
			}
		case "分组", "组别", "联系组", "类别", "group", "categories", "group membership":
			if idxGroup < 0 {
				idxGroup = i
			}
		case "备注", "附注", "说明", "notes", "note":
			if idxNote < 0 {
				idxNote = i
			}
		}
	}

	var out []ParsedContact
	for _, row := range rows[1:] {
		email := ""
		if idxEmail >= 0 && idxEmail < len(row) {
			email = strings.TrimSpace(row[idxEmail])
		}
		if email == "" {
			// 若表头命名特殊未命中，自动兜底找该行第一个含 @ 的有效邮箱列
			for _, cell := range row {
				c := strings.TrimSpace(cell)
				if strings.Contains(c, "@") && !strings.ContainsAny(c, " \t") {
					email = c
					break
				}
			}
		}
		if email == "" || !strings.Contains(email, "@") {
			continue
		}
		name := ""
		if idxName >= 0 && idxName < len(row) {
			name = strings.TrimSpace(row[idxName])
		}
		if name == "" && (idxLast >= 0 || idxFirst >= 0) {
			last, first := "", ""
			if idxLast >= 0 && idxLast < len(row) {
				last = strings.TrimSpace(row[idxLast])
			}
			if idxFirst >= 0 && idxFirst < len(row) {
				first = strings.TrimSpace(row[idxFirst])
			}
			if isASCIIAlpha(last) && isASCIIAlpha(first) && last != "" && first != "" {
				name = first + " " + last
			} else {
				name = last + first
			}
		}
		company := ""
		if idxCompany >= 0 && idxCompany < len(row) {
			company = strings.TrimSpace(row[idxCompany])
		}
		if idxDept >= 0 && idxDept < len(row) {
			if dept := strings.TrimSpace(row[idxDept]); dept != "" {
				if company != "" {
					company += " · " + dept
				} else {
					company = dept
				}
			}
		}
		group := ""
		if idxGroup >= 0 && idxGroup < len(row) {
			group = strings.TrimSpace(strings.TrimPrefix(row[idxGroup], "* myContacts ::: "))
		}
		note := ""
		if idxNote >= 0 && idxNote < len(row) {
			note = strings.TrimSpace(row[idxNote])
		}
		out = append(out, ParsedContact{
			Name:      name,
			Address:   email,
			Company:   company,
			GroupName: group,
			Note:      note,
		})
	}
	return out
}
