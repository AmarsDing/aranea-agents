package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aranea-agents/internal/biz"
	"aranea-agents/internal/knowledge"
	"aranea-agents/internal/workspace"

	"github.com/golang-jwt/jwt/v5"
)

func buildMinimalDocxBytes(t *testing.T, text string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:body></w:document>`))
	if err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestKnowledgeService_OnlyOffice_SessionFileAndCallbackSave(t *testing.T) {
	resetOfficeProbeCacheForTest()
	t.Cleanup(resetOfficeProbeCacheForTest)

	editedBytes := buildMinimalDocxBytes(t, "ONLYOFFICE 编辑后保存的新正文")
	ooMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthcheck":
			_, _ = w.Write([]byte("true"))
		case "/cache/files/edited.docx":
			w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
			_, _ = w.Write(editedBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ooMock.Close()

	secret := "unit-test-onlyoffice-jwt-secret-32chars"
	t.Setenv("ARANEA_OFFICE_PROVIDER", "onlyoffice")
	t.Setenv("ARANEA_ONLYOFFICE_PUBLIC_URL", "http://127.0.0.1:9324")
	t.Setenv("ARANEA_ONLYOFFICE_INTERNAL_URL", ooMock.URL)
	t.Setenv("ARANEA_OFFICE_CALLBACK_BASE_URL", "http://host.docker.internal:9320")
	t.Setenv("ARANEA_OFFICE_JWT_SECRET", secret)

	vaultRoot := t.TempDir()
	svc, repo := newAssetService(t, t.TempDir())
	if _, err := repo.CreateCollection(context.Background(), biz.KnowledgeCollection{
		ID: "c-oo", Name: "本地资料库", RootPath: vaultRoot, VaultBackend: "local", Workspace: workspace.DefaultWorkspaceID,
	}); err != nil {
		t.Fatal(err)
	}
	origBytes := buildMinimalDocxBytes(t, "初始正文 V1")
	if err := os.WriteFile(filepath.Join(vaultRoot, "plan.docx"), origBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateDocument(context.Background(), biz.KnowledgeDocument{
		ID: "doc-oo", CollectionID: "c-oo", RelPath: "plan.docx", Source: "plan.docx",
		MimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Status: "indexed",
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 签发 ONLYOFFICE 会话
	sessReq := httptest.NewRequest(http.MethodPost, "/v1/knowledge/documents/doc-oo/office-session", bytes.NewBufferString(`{"lang":"zh-CN"}`))
	sessRec := httptest.NewRecorder()
	svc.ServeDocumentOfficeSession(sessRec, sessReq, "doc-oo")
	if sessRec.Code != http.StatusOK {
		t.Fatalf("office-session status = %d, body = %s", sessRec.Code, sessRec.Body.String())
	}

	var sessResp struct {
		Provider   string `json:"provider"`
		Available  bool   `json:"available"`
		CanEdit    bool   `json:"can_edit"`
		ScriptURL  string `json:"script_url"`
		OnlyOffice struct {
			Config map[string]any `json:"config"`
		} `json:"onlyoffice"`
	}
	if err := json.Unmarshal(sessRec.Body.Bytes(), &sessResp); err != nil {
		t.Fatal(err)
	}
	if sessResp.Provider != "onlyoffice" || !sessResp.Available || !sessResp.CanEdit {
		t.Fatalf("unexpected session resp: %+v", sessResp)
	}
	cfgToken, _ := sessResp.OnlyOffice.Config["token"].(string)
	if cfgToken == "" {
		t.Fatal("missing signed config token")
	}
	parsedTok, err := jwt.Parse(cfgToken, func(tok *jwt.Token) (any, error) {
		return []byte(secret), nil
	})
	if err != nil || !parsedTok.Valid {
		t.Fatalf("config token invalid: %v", err)
	}

	docMap := sessResp.OnlyOffice.Config["document"].(map[string]any)
	edMap := sessResp.OnlyOffice.Config["editorConfig"].(map[string]any)
	fileURL, _ := url.Parse(docMap["url"].(string))
	cbURL, _ := url.Parse(edMap["callbackUrl"].(string))
	accessToken := fileURL.Query().Get("access_token")
	if accessToken == "" {
		t.Fatal("missing access_token in document.url")
	}

	// 2. 模拟 ONLYOFFICE 容器回源拉取原文件
	fileReq := httptest.NewRequest(http.MethodGet, fileURL.RequestURI(), nil)
	fileRec := httptest.NewRecorder()
	svc.ServeOnlyOfficeFile(fileRec, fileReq, "doc-oo")
	if fileRec.Code != http.StatusOK {
		t.Fatalf("ServeOnlyOfficeFile status = %d", fileRec.Code)
	}
	if !bytes.Equal(fileRec.Body.Bytes(), origBytes) {
		t.Fatal("ServeOnlyOfficeFile bytes mismatch")
	}

	// 3. SSRF 防护：非 ONLYOFFICE 白名单主机必须被 403 拦截
	ssrfBody := `{"status":6,"url":"http://169.254.169.254/latest/meta-data"}`
	ssrfReq := httptest.NewRequest(http.MethodPost, cbURL.RequestURI(), bytes.NewBufferString(ssrfBody))
	ssrfRec := httptest.NewRecorder()
	svc.ServeOnlyOfficeCallback(ssrfRec, ssrfReq, "doc-oo")
	if ssrfRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for SSRF url, got %d", ssrfRec.Code)
	}

	// 4. 模拟 ONLYOFFICE Ctrl+S 强制保存回调（status=6），即使回传 public URL 也会自动改写到 internal URL 拉取
	cbClaims := jwt.MapClaims{
		"status": 6,
		"url":    "http://127.0.0.1:9324/cache/files/edited.docx",
		"iat":    time.Now().Unix(),
		"exp":    time.Now().Add(5 * time.Minute).Unix(),
	}
	cbJWT, err := jwt.NewWithClaims(jwt.SigningMethodHS256, cbClaims).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	cbPayload, _ := json.Marshal(map[string]any{
		"status": 6,
		"url":    "http://127.0.0.1:9324/cache/files/edited.docx",
	})
	cbReq := httptest.NewRequest(http.MethodPost, cbURL.RequestURI(), bytes.NewReader(cbPayload))
	cbReq.Header.Set("Authorization", "Bearer "+cbJWT)
	cbRec := httptest.NewRecorder()
	svc.ServeOnlyOfficeCallback(cbRec, cbReq, "doc-oo")
	if cbRec.Code != http.StatusOK {
		t.Fatalf("callback status = %d, body = %s", cbRec.Code, cbRec.Body.String())
	}
	var cbRes map[string]int
	if err := json.Unmarshal(cbRec.Body.Bytes(), &cbRes); err != nil || cbRes["error"] != 0 {
		t.Fatalf("unexpected callback response: %s", cbRec.Body.String())
	}

	// 验证磁盘已覆盖且旧版备份进 .aranea/trash
	diskAfter, err := os.ReadFile(filepath.Join(vaultRoot, "plan.docx"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(diskAfter, editedBytes) {
		t.Fatal("vault plan.docx was not updated with ONLYOFFICE edited bytes")
	}
	trashEntries, err := os.ReadDir(filepath.Join(vaultRoot, ".aranea", "trash"))
	if err != nil || len(trashEntries) == 0 {
		t.Fatalf("expected .aranea/trash backup, err=%v count=%d", err, len(trashEntries))
	}
}

func TestKnowledgeService_CollaboraWOPI_DiscoveryCheckLockAndPutFile(t *testing.T) {
	resetOfficeProbeCacheForTest()
	t.Cleanup(resetOfficeProbeCacheForTest)

	coMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hosting/discovery" {
			w.Header().Set("Content-Type", "text/xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<wopi-discovery>
  <net-zone name="external-http">
    <app name="application/vnd.openxmlformats-officedocument.wordprocessingml.document">
      <action default="true" ext="docx" name="edit" urlsrc="http://aranea-collabora:9980/browser/9f8e7d/cool.html?"/>
    </app>
  </net-zone>
</wopi-discovery>`))
			return
		}
		http.NotFound(w, r)
	}))
	defer coMock.Close()

	t.Setenv("ARANEA_OFFICE_PROVIDER", "collabora")
	t.Setenv("ARANEA_COLLABORA_PUBLIC_URL", "http://127.0.0.1:9325")
	t.Setenv("ARANEA_COLLABORA_INTERNAL_URL", coMock.URL)
	t.Setenv("ARANEA_OFFICE_CALLBACK_BASE_URL", "http://host.docker.internal:9320")
	t.Setenv("ARANEA_OFFICE_JWT_SECRET", "unit-test-collabora-wopi-secret-32")

	assetRoot := t.TempDir()
	svc, repo := newAssetService(t, assetRoot)
	if _, err := repo.CreateCollection(context.Background(), biz.KnowledgeCollection{
		ID: "c-co", Name: "团队托管库", VaultBackend: "team", Workspace: workspace.DefaultWorkspaceID,
	}); err != nil {
		t.Fatal(err)
	}
	origBytes := buildMinimalDocxBytes(t, "Collabora 初始稿")
	uri, err := knowledge.NewAssetStore(assetRoot).Save("doc-co", "spec.docx", origBytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateDocument(context.Background(), biz.KnowledgeDocument{
		ID: "doc-co", CollectionID: "c-co", RelPath: "spec.docx", Source: "spec.docx",
		AssetURI: uri, MimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Status: "indexed",
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 签发 Collabora WOPI 会话
	sessReq := httptest.NewRequest(http.MethodPost, "/v1/knowledge/documents/doc-co/office-session", bytes.NewBufferString(`{"provider":"collabora","origin":"http://127.0.0.1:9311"}`))
	sessRec := httptest.NewRecorder()
	svc.ServeDocumentOfficeSession(sessRec, sessReq, "doc-co")
	if sessRec.Code != http.StatusOK {
		t.Fatalf("collabora session status = %d", sessRec.Code)
	}
	var sessResp struct {
		Provider  string `json:"provider"`
		Available bool   `json:"available"`
		Collabora struct {
			IframeURL   string `json:"iframe_url"`
			AccessToken string `json:"access_token"`
		} `json:"collabora"`
	}
	if err := json.Unmarshal(sessRec.Body.Bytes(), &sessResp); err != nil {
		t.Fatal(err)
	}
	if sessResp.Provider != "collabora" || !sessResp.Available {
		t.Fatalf("expected collabora available, got %+v", sessResp)
	}
	if parsedIframe, err := url.Parse(sessResp.Collabora.IframeURL); err != nil || parsedIframe.Host != "127.0.0.1:9325" {
		t.Fatalf("expected iframe_url rewritten to public 127.0.0.1:9325, got %s", sessResp.Collabora.IframeURL)
	}
	tok := sessResp.Collabora.AccessToken

	// 2. WOPI CheckFileInfo
	chkReq := httptest.NewRequest(http.MethodGet, "/v1/knowledge/office-gateway/wopi/files/doc-co?access_token="+url.QueryEscape(tok), nil)
	chkRec := httptest.NewRecorder()
	svc.ServeWOPICheckOrLock(chkRec, chkReq, "doc-co")
	if chkRec.Code != http.StatusOK {
		t.Fatalf("WOPI CheckFileInfo status = %d", chkRec.Code)
	}
	var info map[string]any
	if err := json.Unmarshal(chkRec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info["BaseFileName"] != "spec.docx" || info["UserCanWrite"] != true || info["PostMessageOrigin"] != "http://127.0.0.1:9311" {
		t.Fatalf("unexpected WOPI CheckFileInfo: %+v", info)
	}

	// 3. WOPI GetFile
	getReq := httptest.NewRequest(http.MethodGet, "/v1/knowledge/office-gateway/wopi/files/doc-co/contents?access_token="+url.QueryEscape(tok), nil)
	getRec := httptest.NewRecorder()
	svc.ServeWOPIFileContents(getRec, getReq, "doc-co")
	if getRec.Code != http.StatusOK || !bytes.Equal(getRec.Body.Bytes(), origBytes) {
		t.Fatalf("WOPI GetFile failed: code=%d", getRec.Code)
	}

	// 4. WOPI LOCK + 锁冲突检测
	lockReq := httptest.NewRequest(http.MethodPost, "/v1/knowledge/office-gateway/wopi/files/doc-co?access_token="+url.QueryEscape(tok), nil)
	lockReq.Header.Set("X-WOPI-Override", "LOCK")
	lockReq.Header.Set("X-WOPI-Lock", "lock-alpha")
	lockRec := httptest.NewRecorder()
	svc.ServeWOPICheckOrLock(lockRec, lockReq, "doc-co")
	if lockRec.Code != http.StatusOK {
		t.Fatalf("WOPI LOCK status = %d", lockRec.Code)
	}

	conflictReq := httptest.NewRequest(http.MethodPost, "/v1/knowledge/office-gateway/wopi/files/doc-co?access_token="+url.QueryEscape(tok), nil)
	conflictReq.Header.Set("X-WOPI-Override", "LOCK")
	conflictReq.Header.Set("X-WOPI-Lock", "lock-beta")
	conflictRec := httptest.NewRecorder()
	svc.ServeWOPICheckOrLock(conflictRec, conflictReq, "doc-co")
	if conflictRec.Code != http.StatusConflict || conflictRec.Header().Get("X-WOPI-Lock") != "lock-alpha" {
		t.Fatalf("expected 409 lock conflict, got %d (hdr=%q)", conflictRec.Code, conflictRec.Header().Get("X-WOPI-Lock"))
	}

	// 5. WOPI PutFile 保存写回
	updatedBytes := buildMinimalDocxBytes(t, "Collabora WOPI 保存后的新稿")
	putReq := httptest.NewRequest(http.MethodPost, "/v1/knowledge/office-gateway/wopi/files/doc-co/contents?access_token="+url.QueryEscape(tok), bytes.NewReader(updatedBytes))
	putReq.Header.Set("X-WOPI-Override", "PUT")
	putReq.Header.Set("X-WOPI-Lock", "lock-alpha")
	putRec := httptest.NewRecorder()
	svc.ServeWOPIFileContents(putRec, putReq, "doc-co")
	if putRec.Code != http.StatusOK {
		t.Fatalf("WOPI PutFile status = %d, body = %s", putRec.Code, putRec.Body.String())
	}

	docAfter, err := repo.GetDocument(context.Background(), "doc-co")
	if err != nil {
		t.Fatal(err)
	}
	savedPath := knowledge.NewAssetStore(assetRoot).Resolve(docAfter.AssetURI)
	savedBytes, err := os.ReadFile(savedPath)
	if err != nil || !bytes.Equal(savedBytes, updatedBytes) {
		t.Fatalf("AssetStore bytes not updated after WOPI PutFile")
	}

	// 6. WOPI UNLOCK
	unlockReq := httptest.NewRequest(http.MethodPost, "/v1/knowledge/office-gateway/wopi/files/doc-co?access_token="+url.QueryEscape(tok), nil)
	unlockReq.Header.Set("X-WOPI-Override", "UNLOCK")
	unlockReq.Header.Set("X-WOPI-Lock", "lock-alpha")
	unlockRec := httptest.NewRecorder()
	svc.ServeWOPICheckOrLock(unlockRec, unlockReq, "doc-co")
	if unlockRec.Code != http.StatusOK {
		t.Fatalf("WOPI UNLOCK status = %d", unlockRec.Code)
	}
}

func TestKnowledgeService_OfficeSession_FallbackBuiltinWhenOffline(t *testing.T) {
	resetOfficeProbeCacheForTest()
	t.Cleanup(resetOfficeProbeCacheForTest)

	t.Setenv("ARANEA_OFFICE_PROVIDER", "auto")
	t.Setenv("ARANEA_ONLYOFFICE_INTERNAL_URL", "http://127.0.0.1:1")
	t.Setenv("ARANEA_COLLABORA_INTERNAL_URL", "http://127.0.0.1:2")
	t.Setenv("ARANEA_OFFICE_JWT_SECRET", "unit-test-offline-fallback-secret")

	vaultRoot := t.TempDir()
	svc, repo := newAssetService(t, t.TempDir())
	_, _ = repo.CreateCollection(context.Background(), biz.KnowledgeCollection{
		ID: "c-fb", Name: "本地库", RootPath: vaultRoot, Workspace: workspace.DefaultWorkspaceID,
	})
	_ = os.WriteFile(filepath.Join(vaultRoot, "a.docx"), buildMinimalDocxBytes(t, "offline"), 0o644)
	_, _ = repo.CreateDocument(context.Background(), biz.KnowledgeDocument{
		ID: "d-fb", CollectionID: "c-fb", RelPath: "a.docx", Source: "a.docx",
		MimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Status: "indexed",
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/knowledge/documents/d-fb/office-session", nil)
	rec := httptest.NewRecorder()
	svc.ServeDocumentOfficeSession(rec, req, "d-fb")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["provider"] != "builtin" || resp["available"] != false {
		t.Fatalf("expected builtin fallback, got %+v", resp)
	}
}
