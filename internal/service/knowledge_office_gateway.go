package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	bizknowledge "aranea-agents/internal/biz/knowledge"
	"aranea-agents/internal/workspace"
	"aranea-agents/pkg/auth"
	"aranea-agents/pkg/loggateway"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// OfficeGatewayPrefix 是 ONLYOFFICE 与 Collabora Online 容器回源拉取文件与保存回调的机器路由前缀。
	// 该前缀下所有接口必须校验 HMAC-SHA256 签名的短期 officeSessionClaims 令牌（及 ONLYOFFICE JWT）。
	OfficeGatewayPrefix = "/v1/knowledge/office-gateway/"

	defaultOnlyOfficePublicURL   = "http://127.0.0.1:9324"
	defaultOnlyOfficeInternalURL = "http://127.0.0.1:9324"
	defaultCollaboraPublicURL    = "http://127.0.0.1:9325"
	defaultCollaboraInternalURL  = "http://127.0.0.1:9325"
	defaultOfficeCallbackBaseURL = "http://host.docker.internal:9320"

	officeSessionTokenTTL = 12 * time.Hour
	wopiLockTTL           = 30 * time.Minute
)

var errOfficeSecretMissing = errors.New("office jwt secret is not configured")

// officeRuntimeConfig 汇总运行期环境变量解析后的 Office 双引擎（ONLYOFFICE + Collabora Online）连接参数。
type officeRuntimeConfig struct {
	Provider             string // "auto" | "onlyoffice" | "collabora" | "builtin"
	OnlyOfficePublicURL  string
	OnlyOfficeInternal   string
	CollaboraPublicURL   string
	CollaboraInternal    string
	CallbackBaseURL      string
	JWTSecret            string
	JWTSecretUnavailable bool
}

func loadOfficeRuntimeConfig() officeRuntimeConfig {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("ARANEA_OFFICE_PROVIDER")))
	switch provider {
	case "onlyoffice", "collabora", "builtin", "auto":
	default:
		provider = "auto"
	}

	ooPub := trimTrailingSlash(envOrDefault("ARANEA_ONLYOFFICE_PUBLIC_URL", defaultOnlyOfficePublicURL))
	ooInt := trimTrailingSlash(envOrDefault("ARANEA_ONLYOFFICE_INTERNAL_URL", ooPub))
	if os.Getenv("ARANEA_ONLYOFFICE_INTERNAL_URL") == "" && os.Getenv("ARANEA_ONLYOFFICE_PUBLIC_URL") == "" {
		ooInt = defaultOnlyOfficeInternalURL
	}

	coPub := trimTrailingSlash(envOrDefault("ARANEA_COLLABORA_PUBLIC_URL", defaultCollaboraPublicURL))
	coInt := trimTrailingSlash(envOrDefault("ARANEA_COLLABORA_INTERNAL_URL", coPub))
	if os.Getenv("ARANEA_COLLABORA_INTERNAL_URL") == "" && os.Getenv("ARANEA_COLLABORA_PUBLIC_URL") == "" {
		coInt = defaultCollaboraInternalURL
	}

	cbBase := trimTrailingSlash(envOrDefault("ARANEA_OFFICE_CALLBACK_BASE_URL", defaultOfficeCallbackBaseURL))
	secret, err := resolveOfficeJWTSecret()
	return officeRuntimeConfig{
		Provider:             provider,
		OnlyOfficePublicURL:  ooPub,
		OnlyOfficeInternal:   ooInt,
		CollaboraPublicURL:   coPub,
		CollaboraInternal:    coInt,
		CallbackBaseURL:      cbBase,
		JWTSecret:            secret,
		JWTSecretUnavailable: err != nil,
	}
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func trimTrailingSlash(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), "/")
}

func resolveOfficeJWTSecret() (string, error) {
	if s := strings.TrimSpace(os.Getenv("ARANEA_OFFICE_JWT_SECRET")); s != "" {
		return s, nil
	}
	if base := strings.TrimSpace(os.Getenv("KRATOS_AUTH_SECRET")); base != "" {
		mac := hmac.New(sha256.New, []byte(base))
		_, _ = mac.Write([]byte("aranea-office-jwt-v1"))
		return hex.EncodeToString(mac.Sum(nil))[:32], nil
	}
	if auth.DevOrTestEnv() || strings.HasSuffix(strings.ToLower(os.Args[0]), ".test") || strings.HasSuffix(strings.ToLower(os.Args[0]), ".test.exe") {
		return "aranea-dev-test-office-jwt-secret-v1", nil
	}
	return "", errOfficeSecretMissing
}

// officeSessionClaims 绑定单文档访问范围与调用者租户/身份快照，供机器回源接口零信任验签。
type officeSessionClaims struct {
	DocID             string   `json:"doc_id"`
	CollectionID      string   `json:"col_id"`
	WorkspaceID       string   `json:"ws_id"`
	UserID            int64    `json:"uid"`
	UserName          string   `json:"uname"`
	Access            string   `json:"access,omitempty"`
	Roles             []string `json:"roles,omitempty"`
	Clearance         int      `json:"clearance,omitempty"`
	CanWrite          bool     `json:"write"`
	PostMessageOrigin string   `json:"pm_origin,omitempty"`
	jwt.RegisteredClaims
}

func signOfficeSessionToken(claims officeSessionClaims, secret string, now time.Time) (string, int64, error) {
	if strings.TrimSpace(secret) == "" {
		return "", 0, errOfficeSecretMissing
	}
	exp := now.UTC().Add(officeSessionTokenTTL)
	claims.RegisteredClaims = jwt.RegisteredClaims{
		Issuer:    "aranea-office-gateway",
		Subject:   claims.DocID,
		IssuedAt:  jwt.NewNumericDate(now.UTC()),
		NotBefore: jwt.NewNumericDate(now.UTC().Add(-30 * time.Second)),
		ExpiresAt: jwt.NewNumericDate(exp),
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		return "", 0, err
	}
	return tok, exp.UnixMilli(), nil
}

func parseOfficeSessionToken(tokenStr, expectedDocID, secret string) (*officeSessionClaims, error) {
	tokenStr = strings.TrimSpace(tokenStr)
	if tokenStr == "" || strings.TrimSpace(secret) == "" {
		return nil, auth.ErrUnauthorized
	}
	tok, err := jwt.ParseWithClaims(tokenStr, &officeSessionClaims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, auth.ErrUnauthorized
		}
		return []byte(secret), nil
	})
	if err != nil || !tok.Valid {
		return nil, auth.ErrUnauthorized
	}
	claims, ok := tok.Claims.(*officeSessionClaims)
	if !ok || claims == nil {
		return nil, auth.ErrUnauthorized
	}
	if expectedDocID != "" && claims.DocID != expectedDocID {
		return nil, auth.ErrForbidden
	}
	return claims, nil
}

func contextFromOfficeClaims(base context.Context, c *officeSessionClaims) context.Context {
	wsID := strings.TrimSpace(c.WorkspaceID)
	if wsID == "" {
		wsID = workspace.DefaultWorkspaceID
	}
	ctx := workspace.WithContext(base, wsID)
	principal := &auth.Auth{
		UserID:      c.UserID,
		Access:      c.Access,
		WorkspaceID: wsID,
		Roles:       c.Roles,
		Clearance:   c.Clearance,
	}
	return auth.NewContext(ctx, principal)
}

func extractGatewayAccessToken(r *http.Request) string {
	if q := strings.TrimSpace(r.URL.Query().Get("access_token")); q != "" {
		return q
	}
	hdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(hdr) > 7 && strings.EqualFold(hdr[:7], "Bearer ") {
		return strings.TrimSpace(hdr[7:])
	}
	return ""
}

// signOnlyOfficeConfigJWT 按 ONLYOFFICE Document Server 规范对完整 editor config 签发 HS256 JWT。
func signOnlyOfficeConfigJWT(cfgMap map[string]any, secret string, now time.Time) (string, error) {
	claims := jwt.MapClaims{}
	for k, v := range cfgMap {
		claims[k] = v
	}
	claims["iat"] = now.UTC().Unix()
	claims["exp"] = now.UTC().Add(officeSessionTokenTTL).Unix()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

func verifyOnlyOfficeBearerOrBodyJWT(r *http.Request, bodyToken, secret string) error {
	rawTok := strings.TrimSpace(bodyToken)
	if hdr := strings.TrimSpace(r.Header.Get("Authorization")); len(hdr) > 7 && strings.EqualFold(hdr[:7], "Bearer ") {
		rawTok = strings.TrimSpace(hdr[7:])
	}
	if rawTok == "" {
		// access_token 查询串已完成 HMAC 强校验；若容器侧额外携带 ONLYOFFICE JWT，则必须验签通过。
		return nil
	}
	tok, err := jwt.Parse(rawTok, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, auth.ErrUnauthorized
		}
		return []byte(secret), nil
	})
	if err != nil || !tok.Valid {
		return auth.ErrUnauthorized
	}
	return nil
}

// ---------- 健康探测与 Collabora WOPI Discovery 缓存 ----------

type officeProbeEntry struct {
	healthy   bool
	checkedAt time.Time
}

var (
	officeProbeMu    sync.Mutex
	officeProbeCache = map[string]officeProbeEntry{}
	officeHTTPClient = &http.Client{Timeout: 3 * time.Second}
	officeFetchCli   = &http.Client{Timeout: 45 * time.Second}
)

const officeProbeTTL = 5 * time.Second

func probeOnlyOfficeHealthy(ctx context.Context, internalBase string) bool {
	if strings.TrimSpace(internalBase) == "" {
		return false
	}
	target := trimTrailingSlash(internalBase) + "/healthcheck"
	return cachedProbe(ctx, "oo:"+target, func(pCtx context.Context) bool {
		req, err := http.NewRequestWithContext(pCtx, http.MethodGet, target, nil)
		if err != nil {
			return false
		}
		resp, err := officeHTTPClient.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return false
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
		return strings.TrimSpace(strings.ToLower(string(body))) == "true"
	})
}

func probeCollaboraHealthy(ctx context.Context, internalBase string) bool {
	if strings.TrimSpace(internalBase) == "" {
		return false
	}
	target := trimTrailingSlash(internalBase) + "/hosting/discovery"
	return cachedProbe(ctx, "co:"+target, func(pCtx context.Context) bool {
		req, err := http.NewRequestWithContext(pCtx, http.MethodGet, target, nil)
		if err != nil {
			return false
		}
		resp, err := officeHTTPClient.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	})
}

func cachedProbe(ctx context.Context, key string, fn func(context.Context) bool) bool {
	now := time.Now()
	officeProbeMu.Lock()
	if ent, ok := officeProbeCache[key]; ok && now.Sub(ent.checkedAt) < officeProbeTTL {
		officeProbeMu.Unlock()
		return ent.healthy
	}
	officeProbeMu.Unlock()

	pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ok := fn(pCtx)

	officeProbeMu.Lock()
	officeProbeCache[key] = officeProbeEntry{healthy: ok, checkedAt: time.Now()}
	officeProbeMu.Unlock()
	return ok
}

func resetOfficeProbeCacheForTest() {
	officeProbeMu.Lock()
	officeProbeCache = map[string]officeProbeEntry{}
	officeProbeMu.Unlock()
}

// resolveActiveOfficeProvider 根据请求显式指定或运行期健康探测选择引擎：onlyoffice > collabora > builtin。
func resolveActiveOfficeProvider(ctx context.Context, cfg officeRuntimeConfig, requested string) string {
	if cfg.JWTSecretUnavailable {
		return "builtin"
	}
	mode := strings.ToLower(strings.TrimSpace(requested))
	if mode == "" || mode == "auto" {
		mode = cfg.Provider
	}
	switch mode {
	case "builtin":
		return "builtin"
	case "onlyoffice":
		if probeOnlyOfficeHealthy(ctx, cfg.OnlyOfficeInternal) {
			return "onlyoffice"
		}
		return "builtin"
	case "collabora":
		if probeCollaboraHealthy(ctx, cfg.CollaboraInternal) {
			return "collabora"
		}
		return "builtin"
	default: // "auto"
		if probeOnlyOfficeHealthy(ctx, cfg.OnlyOfficeInternal) {
			return "onlyoffice"
		}
		if probeCollaboraHealthy(ctx, cfg.CollaboraInternal) {
			return "collabora"
		}
		return "builtin"
	}
}

// ---------- Collabora WOPI Discovery XML 解析 ----------

type wopiDiscoveryXML struct {
	XMLName xml.Name          `xml:"wopi-discovery"`
	Zones   []wopiNetZoneNode `xml:"net-zone"`
}

type wopiNetZoneNode struct {
	Name string        `xml:"name,attr"`
	Apps []wopiAppNode `xml:"app"`
}

type wopiAppNode struct {
	Name    string           `xml:"name,attr"`
	Actions []wopiActionNode `xml:"action"`
}

type wopiActionNode struct {
	Name   string `xml:"name,attr"`
	Ext    string `xml:"ext,attr"`
	URLSrc string `xml:"urlsrc,attr"`
}

func resolveCollaboraActionURL(ctx context.Context, internalBase, publicBase, ext string, canWrite bool) (string, error) {
	discURL := trimTrailingSlash(internalBase) + "/hosting/discovery"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := officeHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("collabora discovery status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	var doc wopiDiscoveryXML
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return "", err
	}
	wantExt := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ext)), ".")
	wantActions := []string{"view"}
	if canWrite {
		wantActions = []string{"edit", "view"}
	}
	var chosen string
	for _, wantAct := range wantActions {
		for _, z := range doc.Zones {
			for _, app := range z.Apps {
				for _, act := range app.Actions {
					if strings.EqualFold(act.Ext, wantExt) && strings.EqualFold(act.Name, wantAct) && strings.TrimSpace(act.URLSrc) != "" {
						chosen = strings.TrimSpace(act.URLSrc)
						break
					}
				}
				if chosen != "" {
					break
				}
			}
			if chosen != "" {
				break
			}
		}
		if chosen != "" {
			break
		}
	}
	if chosen == "" {
		// Collabora 新版兜底路径
		chosen = trimTrailingSlash(publicBase) + "/browser/dist/cool.html?"
	}
	return rewriteOriginToBase(chosen, publicBase)
}

func rewriteOriginToBase(rawURL, targetBase string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", err
	}
	base, err := url.Parse(strings.TrimSpace(targetBase))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("invalid base url %q", targetBase)
	}
	parsed.Scheme = base.Scheme
	parsed.Host = base.Host
	return parsed.String(), nil
}

// rewriteAndValidateOnlyOfficeDownloadURL 校验 ONLYOFFICE callback 回传的下载 URL 必须归属已配置的
// ONLYOFFICE public/internal 主机（阻断 SSRF），并统一改写为后端可达的 internalBase。
func rewriteAndValidateOnlyOfficeDownloadURL(downloadURL, publicBase, internalBase string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(downloadURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("invalid onlyoffice download url")
	}
	pubU, _ := url.Parse(publicBase)
	intU, _ := url.Parse(internalBase)

	hostMatch := false
	for _, allowed := range []*url.URL{pubU, intU} {
		if allowed != nil && allowed.Host != "" && strings.EqualFold(u.Host, allowed.Host) {
			hostMatch = true
			break
		}
	}
	// 容器内部自报 host 也可能是 localhost / 127.0.0.1（无端口或 :80）且路径位于 /cache/files/
	if !hostMatch {
		h := strings.ToLower(u.Hostname())
		if (h == "localhost" || h == "127.0.0.1" || h == "aranea-onlyoffice") && strings.HasPrefix(u.Path, "/cache/files/") {
			hostMatch = true
		}
	}
	if !hostMatch {
		return "", fmt.Errorf("untrusted onlyoffice download host %q", u.Host)
	}
	return rewriteOriginToBase(u.String(), internalBase)
}

// ---------- Office 文档类型映射 ----------

func officeExtAndType(fileName string) (ext string, ooDocType string, supported bool) {
	ext = strings.TrimPrefix(strings.ToLower(filepath.Ext(strings.TrimSpace(fileName))), ".")
	switch ext {
	case "docx", "doc", "odt", "rtf", "docm", "dotx":
		return ext, "word", true
	case "xlsx", "xls", "ods", "csv", "xlsm", "xltx":
		return ext, "cell", true
	case "pptx", "ppt", "odp", "pptm", "potx":
		return ext, "slide", true
	default:
		return ext, "", false
	}
}

func buildOnlyOfficeDocumentKey(docID string, modTime time.Time, sizeBytes int64, contentHash string) string {
	raw := fmt.Sprintf("%s|%d|%d|%s", docID, modTime.UTC().UnixNano(), sizeBytes, contentHash)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

// ---------- WOPI 内存锁管理器（Collabora Online 编辑态 LOCK/UNLOCK/REFRESH_LOCK） ----------

type wopiLockRecord struct {
	lockID    string
	expiresAt time.Time
}

var (
	wopiLocksMu sync.Mutex
	wopiLocks   = map[string]wopiLockRecord{}
)

func getActiveWOPILockLocked(docID string, now time.Time) (string, bool) {
	rec, ok := wopiLocks[docID]
	if !ok {
		return "", false
	}
	if now.After(rec.expiresAt) {
		delete(wopiLocks, docID)
		return "", false
	}
	return rec.lockID, true
}

// ---------- 1. 用户态接口：Office 引擎探测与会话签发 ----------

// ServeOfficeConfig GET /v1/knowledge/office-config
// 返回当前 ONLYOFFICE / Collabora Online 双引擎配置与实时健康状态。
func (s *KnowledgeService) ServeOfficeConfig(w http.ResponseWriter, r *http.Request) {
	cfg := loadOfficeRuntimeConfig()
	ooHealthy := probeOnlyOfficeHealthy(r.Context(), cfg.OnlyOfficeInternal)
	coHealthy := probeCollaboraHealthy(r.Context(), cfg.CollaboraInternal)
	active := resolveActiveOfficeProvider(r.Context(), cfg, "")
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{
		"configured_mode": cfg.Provider,
		"active_provider": active,
		"onlyoffice": map[string]any{
			"public_url": cfg.OnlyOfficePublicURL,
			"healthy":    ooHealthy,
		},
		"collabora": map[string]any{
			"public_url": cfg.CollaboraPublicURL,
			"healthy":    coHealthy,
		},
	})
}

type officeSessionRequest struct {
	Provider string `json:"provider"`
	Mode     string `json:"mode"`
	Lang     string `json:"lang"`
	Origin   string `json:"origin"`
}

// ServeDocumentOfficeSession GET|POST /v1/knowledge/documents/{id}/office-session
// 为当前登录用户签发 ONLYOFFICE 或 Collabora Online (WOPI) 编辑器初始化配置；若外部服务未启动则平滑回退 builtin。
func (s *KnowledgeService) ServeDocumentOfficeSession(w http.ResponseWriter, r *http.Request, docID string) {
	ctx := r.Context()
	doc, col, err := s.requireDocumentRead(ctx, docID)
	if err != nil {
		writeKnowledgeJSONError(w, err)
		return
	}

	reqOpt := officeSessionRequest{
		Provider: r.URL.Query().Get("provider"),
		Mode:     r.URL.Query().Get("mode"),
		Lang:     r.URL.Query().Get("lang"),
		Origin:   r.URL.Query().Get("origin"),
	}
	if r.Method == http.MethodPost && r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&reqOpt)
	}

	fileName := strings.TrimSpace(doc.RelPath)
	if fileName != "" {
		fileName = filepath.Base(strings.ReplaceAll(fileName, "\\", "/"))
	} else {
		fileName = filepath.Base(strings.ReplaceAll(strings.TrimSpace(doc.Source), "\\", "/"))
	}
	if fileName == "" || fileName == "." {
		fileName = doc.ID + ".docx"
	}

	ext, ooDocType, supported := officeExtAndType(fileName)
	canWrite := s.assertCollectionMutateAccess(ctx, col) == nil
	if strings.EqualFold(strings.TrimSpace(reqOpt.Mode), "view") {
		canWrite = false
	}
	if !supported {
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{
			"provider":  "builtin",
			"available": false,
			"can_edit":  canWrite,
		})
		return
	}

	cfg := loadOfficeRuntimeConfig()
	provider := resolveActiveOfficeProvider(ctx, cfg, reqOpt.Provider)
	if provider == "builtin" {
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{
			"provider":  "builtin",
			"available": false,
			"can_edit":  canWrite,
		})
		return
	}

	// 解析文件物理大小与修改时间，确保编辑保存后生成全新 ONLYOFFICE document.key / WOPI Version。
	absPath, modTime, sizeBytes, resolveErr := s.resolveDocumentDiskStat(ctx, doc)
	if resolveErr != nil || absPath == "" {
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{
			"provider":  "builtin",
			"available": false,
			"can_edit":  canWrite,
		})
		return
	}

	principal, _ := auth.FromContext(ctx)
	var uid int64 = 1
	userName := "User"
	var access string
	var roles []string
	var clearance int
	wsID := workspace.IDFromContext(ctx)
	if principal != nil {
		if principal.UserID > 0 {
			uid = principal.UserID
		}
		access = principal.Access
		roles = principal.Roles
		clearance = principal.Clearance
		if principal.WorkspaceID != "" {
			wsID = principal.WorkspaceID
		}
		if principal.HasAdminAccess() || principal.HasRole("superadmin") {
			userName = "Admin"
		} else {
			userName = fmt.Sprintf("User-%d", uid)
		}
	}

	pmOrigin := strings.TrimSpace(reqOpt.Origin)
	if pmOrigin == "" {
		pmOrigin = strings.TrimSpace(r.Header.Get("Origin"))
	}

	now := time.Now().UTC()
	accessToken, ttlMillis, tokErr := signOfficeSessionToken(officeSessionClaims{
		DocID:             doc.ID,
		CollectionID:      col.ID,
		WorkspaceID:       wsID,
		UserID:            uid,
		UserName:          userName,
		Access:            access,
		Roles:             roles,
		Clearance:         clearance,
		CanWrite:          canWrite,
		PostMessageOrigin: pmOrigin,
	}, cfg.JWTSecret, now)
	if tokErr != nil {
		writeKnowledgeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "office session signing unavailable"})
		return
	}

	lang := strings.TrimSpace(reqOpt.Lang)
	if lang == "" {
		lang = "zh-CN"
	}
	editorMode := "view"
	if canWrite {
		editorMode = "edit"
	}

	if provider == "onlyoffice" {
		fileURL := fmt.Sprintf("%s/v1/knowledge/office-gateway/onlyoffice/files/%s?access_token=%s",
			cfg.CallbackBaseURL, url.PathEscape(doc.ID), url.QueryEscape(accessToken))
		callbackURL := fmt.Sprintf("%s/v1/knowledge/office-gateway/onlyoffice/callback/%s?access_token=%s",
			cfg.CallbackBaseURL, url.PathEscape(doc.ID), url.QueryEscape(accessToken))
		docKey := buildOnlyOfficeDocumentKey(doc.ID, modTime, sizeBytes, doc.ContentHash)

		ooConfig := map[string]any{
			"type":         "desktop",
			"documentType": ooDocType,
			"width":        "100%",
			"height":       "100%",
			"document": map[string]any{
				"fileType": ext,
				"key":      docKey,
				"title":    fileName,
				"url":      fileURL,
				"permissions": map[string]any{
					"edit":                 canWrite,
					"download":             true,
					"print":                true,
					"copy":                 true,
					"review":               canWrite,
					"comment":              canWrite,
					"fillForms":            canWrite,
					"modifyFilter":         canWrite,
					"modifyContentControl": canWrite,
				},
			},
			"editorConfig": map[string]any{
				"mode":        editorMode,
				"lang":        lang,
				"callbackUrl": callbackURL,
				"user": map[string]any{
					"id":    strconv.FormatInt(uid, 10),
					"name":  userName,
					"image": "data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7",
				},
				"customization": map[string]any{
					"autosave":            true,
					"forcesave":           true,
					"compactHeader":       true,
					"compactToolbar":      false,
					"toolbarNoTabs":       false,
					"toolbarHideFileName": true,
					"hideRightMenu":       true,
					"uiTheme":             "theme-classic-light",
					"integrationMode":     "embed",
					"zoom":                100,
					"spellcheck":          false,
					"help":                false,
					"feedback":            false,
					"anonymous": map[string]any{
						"request": false,
						"label":   " ",
					},
					"logo": map[string]any{
						"visible": false,
					},
					"layout": map[string]any{
						"header": map[string]any{
							"user":  false,
							"users": false,
						},
					},
					"features": map[string]any{
						"spellcheck": map[string]any{
							"mode":   false,
							"change": false,
						},
					},
				},
			},
		}
		signedCfgJWT, signErr := signOnlyOfficeConfigJWT(ooConfig, cfg.JWTSecret, now)
		if signErr != nil {
			writeKnowledgeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to sign onlyoffice config"})
			return
		}
		ooConfig["token"] = signedCfgJWT

		writeKnowledgeJSON(w, http.StatusOK, map[string]any{
			"provider":   "onlyoffice",
			"available":  true,
			"can_edit":   canWrite,
			"public_url": cfg.OnlyOfficePublicURL,
			"script_url": cfg.OnlyOfficePublicURL + "/web-apps/apps/api/documents/api.js",
			"onlyoffice": map[string]any{
				"config": ooConfig,
			},
		})
		return
	}

	// provider == "collabora" (WOPI)
	actionBase, discErr := resolveCollaboraActionURL(ctx, cfg.CollaboraInternal, cfg.CollaboraPublicURL, ext, canWrite)
	if discErr != nil {
		s.lg.Warn("Collabora WOPI discovery 解析失败，降级内置引擎",
			loggateway.StepID("knowledge.office.collabora_discovery_fail"),
			loggateway.Str("doc_id", doc.ID),
			loggateway.Err(discErr),
		)
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{
			"provider":  "builtin",
			"available": false,
			"can_edit":  canWrite,
		})
		return
	}
	wopiSrc := fmt.Sprintf("%s/v1/knowledge/office-gateway/wopi/files/%s", cfg.CallbackBaseURL, url.PathEscape(doc.ID))
	sep := "?"
	if strings.HasSuffix(actionBase, "?") || strings.HasSuffix(actionBase, "&") {
		sep = ""
	} else if strings.Contains(actionBase, "?") {
		sep = "&"
	}
	iframeURL := fmt.Sprintf("%s%sWOPISrc=%s&lang=%s", actionBase, sep, url.QueryEscape(wopiSrc), url.QueryEscape(lang))
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{
		"provider":   "collabora",
		"available":  true,
		"can_edit":   canWrite,
		"public_url": cfg.CollaboraPublicURL,
		"collabora": map[string]any{
			"iframe_url":       iframeURL,
			"wopi_src":         wopiSrc,
			"access_token":     accessToken,
			"access_token_ttl": ttlMillis,
		},
	})
}

func (s *KnowledgeService) resolveDocumentDiskStat(ctx context.Context, doc bizknowledge.Document) (absPath string, modTime time.Time, sizeBytes int64, err error) {
	ref, err := s.uc.ResolveDocumentAsset(ctx, doc.ID)
	if err != nil {
		return "", time.Time{}, 0, err
	}
	abs := ref.AbsPath
	if abs == "" && s.assets != nil {
		abs = s.assets.Resolve(ref.AssetURI)
	}
	if abs == "" {
		return "", time.Time{}, 0, os.ErrNotExist
	}
	info, statErr := os.Stat(abs)
	if statErr != nil {
		return "", time.Time{}, 0, statErr
	}
	mt := ref.ModTime
	if mt.IsZero() || info.ModTime().After(mt) {
		mt = info.ModTime()
	}
	return abs, mt.UTC(), info.Size(), nil
}

// ---------- 2. ONLYOFFICE 机器网关接口（拉取原件 + 保存回调） ----------

// ServeOnlyOfficeFile GET|HEAD /v1/knowledge/office-gateway/onlyoffice/files/{id}
func (s *KnowledgeService) ServeOnlyOfficeFile(w http.ResponseWriter, r *http.Request, docID string) {
	cfg := loadOfficeRuntimeConfig()
	if cfg.JWTSecretUnavailable {
		http.Error(w, "office gateway unavailable", http.StatusServiceUnavailable)
		return
	}
	claims, err := parseOfficeSessionToken(r.URL.Query().Get("access_token"), docID, cfg.JWTSecret)
	if err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := verifyOnlyOfficeBearerOrBodyJWT(r, "", cfg.JWTSecret); err != nil {
		http.Error(w, "invalid onlyoffice jwt", http.StatusForbidden)
		return
	}

	ctx := contextFromOfficeClaims(r.Context(), claims)
	doc, _, err := s.requireDocumentRead(ctx, docID)
	if err != nil {
		writeAssetError(w, err)
		return
	}
	abs, modTime, _, err := s.resolveDocumentDiskStat(ctx, doc)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer f.Close()

	name := filepath.Base(abs)
	if doc.RelPath != "" {
		name = filepath.Base(strings.ReplaceAll(doc.RelPath, "\\", "/"))
	} else if doc.Source != "" {
		name = filepath.Base(strings.ReplaceAll(doc.Source, "\\", "/"))
	}
	mimeType := mime.TypeByExtension(filepath.Ext(name))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if cd := mime.FormatMediaType("attachment", map[string]string{"filename": name}); cd != "" {
		w.Header().Set("Content-Disposition", cd)
	}
	http.ServeContent(w, r, name, modTime, f)
}

type onlyOfficeCallbackPayload struct {
	Status        int      `json:"status"`
	URL           string   `json:"url"`
	Key           string   `json:"key"`
	Users         []string `json:"users"`
	ForceSaveType int      `json:"forcesavetype"`
	Token         string   `json:"token"`
}

// ServeOnlyOfficeCallback POST /v1/knowledge/office-gateway/onlyoffice/callback/{id}
// 处理 ONLYOFFICE Document Server 编辑状态与保存写回（status=2 关闭保存 / status=6 Ctrl+S 实时强制保存）。
func (s *KnowledgeService) ServeOnlyOfficeCallback(w http.ResponseWriter, r *http.Request, docID string) {
	cfg := loadOfficeRuntimeConfig()
	if cfg.JWTSecretUnavailable {
		writeKnowledgeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": 1, "message": "office gateway unavailable"})
		return
	}
	claims, err := parseOfficeSessionToken(r.URL.Query().Get("access_token"), docID, cfg.JWTSecret)
	if err != nil {
		writeKnowledgeJSON(w, http.StatusForbidden, map[string]any{"error": 1, "message": "invalid session token"})
		return
	}

	rawBody, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeKnowledgeJSON(w, http.StatusBadRequest, map[string]any{"error": 1, "message": "invalid callback body"})
		return
	}
	var payload onlyOfficeCallbackPayload
	if len(strings.TrimSpace(string(rawBody))) > 0 {
		if err := json.Unmarshal(rawBody, &payload); err != nil {
			writeKnowledgeJSON(w, http.StatusBadRequest, map[string]any{"error": 1, "message": "malformed json"})
			return
		}
	}
	if err := verifyOnlyOfficeBearerOrBodyJWT(r, payload.Token, cfg.JWTSecret); err != nil {
		writeKnowledgeJSON(w, http.StatusForbidden, map[string]any{"error": 1, "message": "invalid onlyoffice jwt"})
		return
	}

	// ONLYOFFICE 状态码：
	// 1 = 编辑中；2 = 关闭后已准备好保存；3 = 保存出错；4 = 无改动关闭；
	// 6 = 编辑中触发强制保存（Ctrl+S / 保存按钮）；7 = 强制保存出错。
	switch payload.Status {
	case 2, 6:
		if !claims.CanWrite {
			writeKnowledgeJSON(w, http.StatusForbidden, map[string]any{"error": 1, "message": "read-only session"})
			return
		}
		safeURL, urlErr := rewriteAndValidateOnlyOfficeDownloadURL(payload.URL, cfg.OnlyOfficePublicURL, cfg.OnlyOfficeInternal)
		if urlErr != nil {
			s.lg.Warn("拒绝非法 ONLYOFFICE 下载回调地址",
				loggateway.StepID("knowledge.office.onlyoffice_ssrf_block"),
				loggateway.Str("doc_id", docID),
				loggateway.Err(urlErr),
			)
			writeKnowledgeJSON(w, http.StatusForbidden, map[string]any{"error": 1, "message": "untrusted download url"})
			return
		}

		ctx := contextFromOfficeClaims(r.Context(), claims)
		doc, col, readErr := s.requireDocumentRead(ctx, docID)
		if readErr != nil {
			writeKnowledgeJSON(w, http.StatusNotFound, map[string]any{"error": 1, "message": "document not found"})
			return
		}
		if mutErr := s.assertCollectionMutateAccess(ctx, col); mutErr != nil {
			writeKnowledgeJSON(w, http.StatusForbidden, map[string]any{"error": 1, "message": "mutate forbidden"})
			return
		}

		dlReq, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, safeURL, nil)
		if reqErr != nil {
			writeKnowledgeJSON(w, http.StatusInternalServerError, map[string]any{"error": 1})
			return
		}
		dlResp, dlErr := officeFetchCli.Do(dlReq)
		if dlErr != nil {
			s.lg.Error("从 ONLYOFFICE 拉取已编辑文档失败",
				loggateway.StepID("knowledge.office.onlyoffice_download_fail"),
				loggateway.Str("doc_id", docID),
				loggateway.Err(dlErr),
			)
			writeKnowledgeJSON(w, http.StatusBadGateway, map[string]any{"error": 1})
			return
		}
		defer dlResp.Body.Close()
		if dlResp.StatusCode != http.StatusOK {
			writeKnowledgeJSON(w, http.StatusBadGateway, map[string]any{"error": 1})
			return
		}
		fileBytes, readBytesErr := io.ReadAll(io.LimitReader(dlResp.Body, maxIngestBytes+1))
		if readBytesErr != nil || len(fileBytes) == 0 || len(fileBytes) > maxIngestBytes {
			writeKnowledgeJSON(w, http.StatusBadRequest, map[string]any{"error": 1})
			return
		}
		if _, saveErr := s.persistUpdatedDocumentBinary(ctx, doc, col, fileBytes); saveErr != nil {
			s.lg.Error("ONLYOFFICE 文档写回知识库失败",
				loggateway.StepID("knowledge.office.onlyoffice_persist_fail"),
				loggateway.Str("doc_id", docID),
				loggateway.Err(saveErr),
			)
			writeKnowledgeJSON(w, http.StatusInternalServerError, map[string]any{"error": 1})
			return
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"error": 0})
	default:
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{"error": 0})
	}
}

// ---------- 3. Collabora Online 标准 WOPI 机器网关接口 ----------

// ServeWOPICheckOrLock GET|POST /v1/knowledge/office-gateway/wopi/files/{id}
// GET 执行 WOPI CheckFileInfo；POST 处理 X-WOPI-Override: LOCK / GET_LOCK / REFRESH_LOCK / UNLOCK。
func (s *KnowledgeService) ServeWOPICheckOrLock(w http.ResponseWriter, r *http.Request, docID string) {
	cfg := loadOfficeRuntimeConfig()
	if cfg.JWTSecretUnavailable {
		http.Error(w, "wopi unavailable", http.StatusServiceUnavailable)
		return
	}
	claims, err := parseOfficeSessionToken(extractGatewayAccessToken(r), docID, cfg.JWTSecret)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	ctx := contextFromOfficeClaims(r.Context(), claims)
	doc, col, err := s.requireDocumentRead(ctx, docID)
	if err != nil {
		writeAssetError(w, err)
		return
	}

	if r.Method == http.MethodGet {
		abs, modTime, sizeBytes, statErr := s.resolveDocumentDiskStat(ctx, doc)
		if statErr != nil || abs == "" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		baseName := filepath.Base(abs)
		if doc.RelPath != "" {
			baseName = filepath.Base(strings.ReplaceAll(doc.RelPath, "\\", "/"))
		} else if doc.Source != "" {
			baseName = filepath.Base(strings.ReplaceAll(doc.Source, "\\", "/"))
		}
		canWrite := claims.CanWrite && s.assertCollectionMutateAccess(ctx, col) == nil
		ver := modTime.UTC().Format(time.RFC3339Nano)
		pmOrigin := claims.PostMessageOrigin
		if pmOrigin == "" {
			pmOrigin = "*"
		}
		ownerID := doc.OwnerUserID
		if strings.TrimSpace(ownerID) == "" {
			ownerID = "1"
		}
		writeKnowledgeJSON(w, http.StatusOK, map[string]any{
			"BaseFileName":            baseName,
			"OwnerId":                 ownerID,
			"Size":                    sizeBytes,
			"UserId":                  strconv.FormatInt(claims.UserID, 10),
			"UserFriendlyName":        claims.UserName,
			"Version":                 ver,
			"LastModifiedTime":        modTime.UTC().Format(time.RFC3339),
			"UserCanWrite":            canWrite,
			"UserCanNotWriteRelative": true,
			"SupportsUpdate":          true,
			"SupportsLocks":           true,
			"EnableOwnerTermination":  true,
			"PostMessageOrigin":       pmOrigin,
		})
		return
	}

	// POST: WOPI Lock operations
	if !claims.CanWrite || s.assertCollectionMutateAccess(ctx, col) != nil {
		http.Error(w, "read-only", http.StatusForbidden)
		return
	}
	override := strings.ToUpper(strings.TrimSpace(r.Header.Get("X-WOPI-Override")))
	reqLock := strings.TrimSpace(r.Header.Get("X-WOPI-Lock"))
	oldLock := strings.TrimSpace(r.Header.Get("X-WOPI-OldLock"))
	now := time.Now().UTC()

	wopiLocksMu.Lock()
	defer wopiLocksMu.Unlock()
	curLock, locked := getActiveWOPILockLocked(docID, now)

	switch override {
	case "GET_LOCK":
		w.Header().Set("X-WOPI-Lock", curLock)
		w.WriteHeader(http.StatusOK)
	case "LOCK":
		if reqLock == "" {
			http.Error(w, "missing X-WOPI-Lock", http.StatusBadRequest)
			return
		}
		if oldLock != "" {
			// UNLOCK_AND_RELOCK
			if !locked || curLock != oldLock {
				w.Header().Set("X-WOPI-Lock", curLock)
				w.WriteHeader(http.StatusConflict)
				return
			}
			wopiLocks[docID] = wopiLockRecord{lockID: reqLock, expiresAt: now.Add(wopiLockTTL)}
			w.Header().Set("X-WOPI-Lock", reqLock)
			w.WriteHeader(http.StatusOK)
			return
		}
		if locked && curLock != reqLock {
			w.Header().Set("X-WOPI-Lock", curLock)
			w.WriteHeader(http.StatusConflict)
			return
		}
		wopiLocks[docID] = wopiLockRecord{lockID: reqLock, expiresAt: now.Add(wopiLockTTL)}
		w.Header().Set("X-WOPI-Lock", reqLock)
		w.WriteHeader(http.StatusOK)
	case "REFRESH_LOCK":
		if reqLock == "" {
			http.Error(w, "missing X-WOPI-Lock", http.StatusBadRequest)
			return
		}
		if !locked || curLock != reqLock {
			w.Header().Set("X-WOPI-Lock", curLock)
			w.WriteHeader(http.StatusConflict)
			return
		}
		wopiLocks[docID] = wopiLockRecord{lockID: reqLock, expiresAt: now.Add(wopiLockTTL)}
		w.Header().Set("X-WOPI-Lock", reqLock)
		w.WriteHeader(http.StatusOK)
	case "UNLOCK":
		if reqLock == "" {
			http.Error(w, "missing X-WOPI-Lock", http.StatusBadRequest)
			return
		}
		if !locked || curLock != reqLock {
			w.Header().Set("X-WOPI-Lock", curLock)
			w.WriteHeader(http.StatusConflict)
			return
		}
		delete(wopiLocks, docID)
		w.Header().Set("X-WOPI-Lock", "")
		w.WriteHeader(http.StatusOK)
	default:
		http.Error(w, "unsupported wopi override", http.StatusNotImplemented)
	}
}

// ServeWOPIFileContents GET|POST /v1/knowledge/office-gateway/wopi/files/{id}/contents
// GET 执行 WOPI GetFile；POST 执行 WOPI PutFile 写回知识库原文件。
func (s *KnowledgeService) ServeWOPIFileContents(w http.ResponseWriter, r *http.Request, docID string) {
	cfg := loadOfficeRuntimeConfig()
	if cfg.JWTSecretUnavailable {
		http.Error(w, "wopi unavailable", http.StatusServiceUnavailable)
		return
	}
	claims, err := parseOfficeSessionToken(extractGatewayAccessToken(r), docID, cfg.JWTSecret)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	ctx := contextFromOfficeClaims(r.Context(), claims)
	doc, col, err := s.requireDocumentRead(ctx, docID)
	if err != nil {
		writeAssetError(w, err)
		return
	}

	if r.Method == http.MethodGet {
		abs, modTime, _, statErr := s.resolveDocumentDiskStat(ctx, doc)
		if statErr != nil || abs == "" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		f, openErr := os.Open(abs)
		if openErr != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-WOPI-ItemVersion", modTime.UTC().Format(time.RFC3339Nano))
		http.ServeContent(w, r, filepath.Base(abs), modTime, f)
		return
	}

	// POST: PutFile
	if !claims.CanWrite || s.assertCollectionMutateAccess(ctx, col) != nil {
		http.Error(w, "read-only", http.StatusForbidden)
		return
	}
	reqLock := strings.TrimSpace(r.Header.Get("X-WOPI-Lock"))
	wopiLocksMu.Lock()
	curLock, locked := getActiveWOPILockLocked(docID, time.Now().UTC())
	wopiLocksMu.Unlock()
	if locked && reqLock != "" && curLock != reqLock {
		w.Header().Set("X-WOPI-Lock", curLock)
		w.WriteHeader(http.StatusConflict)
		return
	}

	raw, readErr := io.ReadAll(io.LimitReader(r.Body, maxIngestBytes+1))
	if readErr != nil || len(raw) == 0 || len(raw) > maxIngestBytes {
		http.Error(w, "invalid file payload", http.StatusRequestEntityTooLarge)
		return
	}
	updatedAt, saveErr := s.persistUpdatedDocumentBinary(ctx, doc, col, raw)
	if saveErr != nil {
		s.lg.Error("Collabora WOPI PutFile 写回知识库失败",
			loggateway.StepID("knowledge.office.wopi_persist_fail"),
			loggateway.Str("doc_id", docID),
			loggateway.Err(saveErr),
		)
		writeAssetError(w, saveErr)
		return
	}
	w.Header().Set("X-WOPI-ItemVersion", updatedAt.UTC().Format(time.RFC3339Nano))
	writeKnowledgeJSON(w, http.StatusOK, map[string]any{
		"LastModifiedTime": updatedAt.UTC().Format(time.RFC3339),
	})
}
