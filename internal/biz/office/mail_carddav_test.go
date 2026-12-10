package office

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
)

type mailFakeReposWithContacts struct {
	*mailFakeRepos
	cmu      sync.Mutex
	contacts map[string]*MailContact
}

func newMailFakeReposWithContacts() *mailFakeReposWithContacts {
	return &mailFakeReposWithContacts{
		mailFakeRepos: newMailFakeRepos(),
		contacts:      map[string]*MailContact{},
	}
}

func (f *mailFakeReposWithContacts) ListSavedContacts(_ context.Context, userID, query string) ([]*MailContact, error) {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	q := strings.ToLower(strings.TrimSpace(query))
	var out []*MailContact
	for _, c := range f.contacts {
		if c.UserID != userID {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(c.Address), q) && !strings.Contains(strings.ToLower(c.Name), q) {
			continue
		}
		cp := *c
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Address < out[j].Address })
	return out, nil
}

func (f *mailFakeReposWithContacts) UpsertMailContact(_ context.Context, c *MailContact) (*MailContact, error) {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	key := c.UserID + "|" + strings.ToLower(strings.TrimSpace(c.Address))
	cp := *c
	if cur, ok := f.contacts[key]; ok {
		cp.ID = cur.ID
		if cp.Name == "" {
			cp.Name = cur.Name
		}
		if cp.Company == "" {
			cp.Company = cur.Company
		}
		if cp.GroupName == "" {
			cp.GroupName = cur.GroupName
		}
		if cp.Note == "" {
			cp.Note = cur.Note
		}
	}
	f.contacts[key] = &cp
	res := cp
	return &res, nil
}

func (f *mailFakeReposWithContacts) DeleteMailContact(_ context.Context, id, userID string) error {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	for k, c := range f.contacts {
		if c.ID == id && c.UserID == userID {
			delete(f.contacts, k)
			return nil
		}
	}
	return ErrMailContactNotFound
}

func (f *mailFakeReposWithContacts) ListWorkspaceMemberContacts(_ context.Context, _ string) ([]*MailContact, error) {
	return nil, nil
}

func TestParseVCards_MultiVersionAndEncodings(t *testing.T) {
	raw := strings.Join([]string{
		"BEGIN:VCARD",
		"VERSION:3.0",
		"FN:李明总",
		"ORG:云帆集团;采购事业部",
		"TITLE:总监",
		"CATEGORIES:核心客户,华东",
		"item1.EMAIL;TYPE=INTERNET;TYPE=WORK:liming@yunfan.cn",
		"NOTE:年度框架合同对接人",
		"END:VCARD",
		"BEGIN:VCARD",
		"VERSION:2.1",
		"FN;CHARSET=UTF-8;ENCODING=QUOTED-PRINTABLE:=E5=BC=A0=E9=9B=85=E7=90=B3",
		"EMAIL;PREF;INTERNET:mailto:yalin.zhang@",
		" example.org",
		"END:VCARD",
	}, "\r\n")

	got := ParseVCards(raw)
	if len(got) != 2 {
		t.Fatalf("ParseVCards len=%d, want 2: %+v", len(got), got)
	}
	if got[0].Name != "李明总" || got[0].Address != "liming@yunfan.cn" {
		t.Fatalf("card[0] unexpected: %+v", got[0])
	}
	if got[0].Company != "云帆集团 · 采购事业部 · 总监" || got[0].GroupName != "核心客户" {
		t.Fatalf("card[0] company/group unexpected: %+v", got[0])
	}
	if got[1].Name != "张雅琳" || got[1].Address != "yalin.zhang@example.org" {
		t.Fatalf("card[1] QP/folded unexpected: %+v", got[1])
	}
}

func TestParseContactsCSV_ChineseAndEnglishHeaders(t *testing.T) {
	cnCSV := "\uFEFF姓名,电子邮箱,公司,部门,分组,备注\n陈工,chen@vendor.cn,宏达精密,研发部,供应商,样品跟进\n"
	gotCN := ParseContactsCSV(cnCSV)
	if len(gotCN) != 1 || gotCN[0].Name != "陈工" || gotCN[0].Address != "chen@vendor.cn" || gotCN[0].Company != "宏达精密 · 研发部" || gotCN[0].GroupName != "供应商" {
		t.Fatalf("ParseContactsCSV CN unexpected: %+v", gotCN)
	}

	enCSV := "First Name,Last Name,E-mail Address,Company,Job Title,Categories\nSarah,Connor,sarah@cyberdyne.io,Cyberdyne,Lead,Partners\n"
	gotEN := ParseContactsCSV(enCSV)
	if len(gotEN) != 1 || gotEN[0].Name != "Sarah Connor" || gotEN[0].Address != "sarah@cyberdyne.io" || gotEN[0].Company != "Cyberdyne · Lead" {
		t.Fatalf("ParseContactsCSV EN unexpected: %+v", gotEN)
	}
}

func TestFetchCardDAVFromEndpoint_FourStepDiscoveryAndReport(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/carddav", func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "alice@company.cn" || pass != "app-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method != "PROPFIND" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:">
  <d:response>
    <d:href>/.well-known/carddav</d:href>
    <d:propstat>
      <d:status>HTTP/1.1 200 OK</d:status>
      <d:prop>
        <d:current-user-principal><d:href>/principals/alice/</d:href></d:current-user-principal>
      </d:prop>
    </d:propstat>
  </d:response>
</d:multistatus>`))
	})
	mux.HandleFunc("/principals/alice/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav">
  <d:response>
    <d:href>/principals/alice/</d:href>
    <d:propstat>
      <d:status>HTTP/1.1 200 OK</d:status>
      <d:prop>
        <card:addressbook-home-set><d:href>/dav/alice/</d:href></card:addressbook-home-set>
      </d:prop>
    </d:propstat>
  </d:response>
</d:multistatus>`))
	})
	mux.HandleFunc("/dav/alice/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav">
  <d:response>
    <d:href>/dav/alice/contacts/</d:href>
    <d:propstat>
      <d:status>HTTP/1.1 200 OK</d:status>
      <d:prop>
        <d:resourcetype><d:collection/><card:addressbook/></d:resourcetype>
      </d:prop>
    </d:propstat>
  </d:response>
</d:multistatus>`))
	})
	mux.HandleFunc("/dav/alice/contacts/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "REPORT" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:" xmlns:card="urn:ietf:params:xml:ns:carddav">
  <d:response>
    <d:href>/dav/alice/contacts/1.vcf</d:href>
    <d:propstat>
      <d:status>HTTP/1.1 200 OK</d:status>
      <d:prop>
        <card:address-data>BEGIN:VCARD
VERSION:3.0
FN:王总
ORG:启明创投
EMAIL:wang@qiming.vc
END:VCARD</card:address-data>
      </d:prop>
    </d:propstat>
  </d:response>
</d:multistatus>`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	got, err := fetchCardDAVFromEndpoint(context.Background(), srv.Client(), srv.URL+"/.well-known/carddav", "alice@company.cn", "app-secret", true)
	if err != nil {
		t.Fatalf("fetchCardDAVFromEndpoint error: %v", err)
	}
	if len(got) != 1 || got[0].Name != "王总" || got[0].Address != "wang@qiming.vc" || got[0].Company != "启明创投" {
		t.Fatalf("unexpected CardDAV contacts: %+v", got)
	}
}

func TestSyncContactsAndImportFile_PreservesStarredAndFiltersAutomated(t *testing.T) {
	ctx := context.Background()
	srv := startMockIMAPServer(t)
	repo := newMailFakeReposWithContacts()
	audit := &mailFakeAudit{}

	acc := newMailTestAccount(t, ctx, repo.mailFakeRepos, srv, "u-sync")
	// 预先存入一位标星联系人，以及一封本地往来邮件（含真实姓名联系人 + noreply 通知号）
	_, _ = repo.UpsertMailContact(ctx, &MailContact{
		ID:      "omc_star",
		UserID:  "u-sync",
		Name:    "周总监",
		Address: "zhou@partner.cn",
		Starred: true,
	})
	_, _ = repo.InsertMessageWithAttachmentsTx(ctx, &MailMessage{
		ID:          "om_local_1",
		WorkspaceID: "ws-test",
		UserID:      "u-sync",
		AccountID:   acc.ID,
		UID:         99,
		Sender:      "\"周总监\" <zhou@partner.cn>",
		To:          "\"林经理\" <lin@client.cn>, noreply@notify.example.com",
		Folder:      MailFolderSent,
	})

	syncer := NewMailSyncUsecase(repo, repo, mailFakeCrypto{}, nil, audit, nil)
	res, err := syncer.SyncContacts(ctx, "u-sync", "ws-test", acc.ID)
	if err != nil {
		t.Fatalf("SyncContacts error: %v", err)
	}
	if res.ImportedCount < 2 {
		t.Fatalf("expected >=2 contacts synced from mail headers, got %+v", res)
	}

	saved, _ := repo.ListSavedContacts(ctx, "u-sync", "")
	byAddr := map[string]*MailContact{}
	for _, c := range saved {
		byAddr[c.Address] = c
	}
	if byAddr["noreply@notify.example.com"] != nil {
		t.Fatalf("automated noreply address should have been filtered out")
	}
	if byAddr["zhou@partner.cn"] == nil || !byAddr["zhou@partner.cn"].Starred {
		t.Fatalf("existing starred status must be preserved after sync: %+v", byAddr["zhou@partner.cn"])
	}
	if byAddr["lin@client.cn"] == nil || byAddr["lin@client.cn"].Name != "林经理" {
		t.Fatalf("expected lin@client.cn synced with display name: %+v", byAddr["lin@client.cn"])
	}

	msgUC := NewMailMessageUsecase(repo, repo, repo, nil, nil)
	n, err := msgUC.ImportContactsFile(ctx, "u-sync", "ws-test", "contacts.vcf",
		"BEGIN:VCARD\nVERSION:3.0\nFN:许财务\nEMAIL:xu@finance.cn\nEND:VCARD\n", "财务组")
	if err != nil || n != 1 {
		t.Fatalf("ImportContactsFile got n=%d err=%v", n, err)
	}
}
