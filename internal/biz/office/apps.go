package office

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"aranea-agents/pkg/apierror"
)

// AppAuthSecretInput 登录凭据更新指令（写后即弃：编辑留空保留既有密文）。
type AppAuthSecretInput struct {
	PlainSecret string
	ClearSecret bool
}

// AppsUsecase 应用启动器（K-5 + 网页图标抓取 + 操作系统快捷方式 + 托管浏览器携带登录态）。
type AppsUsecase struct {
	repo        AppRepo
	mu          sync.RWMutex
	crypto      MailSecretCrypto
	httpClient  *http.Client
	launchFn    func(targetPath, launchArgs, workingDir string) error
	webLaunchFn func(ctx context.Context, spec WebLaunchSpec) error
	extractFn   func(iconLocation, targetPath string) string
}

func NewAppsUsecase(repo AppRepo) *AppsUsecase {
	return &AppsUsecase{
		repo:        repo,
		launchFn:    launchDesktopApp,
		webLaunchFn: launchManagedWebApp,
		extractFn:   extractDesktopIconPNG,
	}
}

// SetCrypto 注入信封加解密设施（与 MailAccountUsecase 复用 *biz.CredentialCrypto）。
func (u *AppsUsecase) SetCrypto(c MailSecretCrypto) {
	u.mu.Lock()
	u.crypto = c
	u.mu.Unlock()
}

func (u *AppsUsecase) getCrypto() MailSecretCrypto {
	u.mu.RLock()
	c := u.crypto
	u.mu.RUnlock()
	return c
}

// ErrAppInvalidURL 网页应用只接受 http/https 绝对 URL（防 javascript: 等伪协议注入）。
var ErrAppInvalidURL = apierror.BadRequest(DomainOffice, "app url must be http(s)")

func normalizeAppKind(raw string) (string, error) {
	k := strings.ToLower(strings.TrimSpace(raw))
	if k == "" || k == AppKindWeb {
		return AppKindWeb, nil
	}
	if k == AppKindDesktop {
		return AppKindDesktop, nil
	}
	return "", ErrAppInvalidKind
}

func normalizeAppAuthMode(raw string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(raw))
	switch m {
	case "", AppAuthModeNone:
		return AppAuthModeNone, nil
	case AppAuthModeForm, AppAuthModeCookie, AppAuthModeHeader:
		return m, nil
	default:
		return "", ErrAppInvalidAuthMode
	}
}

func validateApp(a *App) error {
	if strings.TrimSpace(a.Name) == "" {
		return ErrTitleRequired
	}
	a.Name = strings.TrimSpace(a.Name)

	kind, err := normalizeAppKind(a.Kind)
	if err != nil {
		return err
	}
	a.Kind = kind

	if err := validateIconDataURI(a.IconData); err != nil {
		return err
	}
	a.IconData = strings.TrimSpace(a.IconData)

	if a.Kind == AppKindDesktop {
		target := strings.TrimSpace(a.TargetPath)
		if target == "" || strings.ContainsAny(target, "\x00\r\n") {
			return ErrAppTargetRequired
		}
		a.TargetPath = target
		a.LaunchArgs = strings.TrimSpace(a.LaunchArgs)
		a.WorkingDir = strings.TrimSpace(a.WorkingDir)
		a.URL = ""
		a.AuthMode = AppAuthModeNone
		a.AuthUsername = ""
		a.AuthSecretEnc = ""
		a.PersistSession = false
		a.AuthLoginURL = ""
		a.AuthUserSelector = ""
		a.AuthPassSelector = ""
		a.AuthSubmitSelector = ""
		a.AuthHeaderName = ""
		return nil
	}

	u, err := url.Parse(strings.TrimSpace(a.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ErrAppInvalidURL
	}
	a.URL = u.String()
	a.TargetPath = ""
	a.LaunchArgs = ""
	a.WorkingDir = ""

	authMode, err := normalizeAppAuthMode(a.AuthMode)
	if err != nil {
		return err
	}
	a.AuthMode = authMode
	a.AuthUsername = strings.TrimSpace(a.AuthUsername)
	a.AuthUserSelector = strings.TrimSpace(a.AuthUserSelector)
	a.AuthPassSelector = strings.TrimSpace(a.AuthPassSelector)
	a.AuthSubmitSelector = strings.TrimSpace(a.AuthSubmitSelector)
	a.AuthHeaderName = strings.TrimSpace(a.AuthHeaderName)
	if strings.ContainsAny(a.AuthHeaderName, "\r\n:\x00") {
		return apierror.BadRequest(DomainOffice, "invalid auth header name")
	}
	if loginURL := strings.TrimSpace(a.AuthLoginURL); loginURL != "" {
		lu, lerr := url.Parse(loginURL)
		if lerr != nil || (lu.Scheme != "http" && lu.Scheme != "https") || lu.Host == "" {
			return ErrAppInvalidURL
		}
		a.AuthLoginURL = lu.String()
	} else {
		a.AuthLoginURL = ""
	}
	return nil
}

// Upsert 保存或更新应用（不改动加密凭据；需要写入/清空凭据时调用 UpsertWithAuth）。
func (u *AppsUsecase) Upsert(ctx context.Context, a *App) (*App, error) {
	return u.UpsertWithAuth(ctx, a, AppAuthSecretInput{})
}

// UpsertWithAuth 保存或更新应用，同时安全处理登录凭据的信封加密与保留语义。
func (u *AppsUsecase) UpsertWithAuth(ctx context.Context, a *App, secretIn AppAuthSecretInput) (*App, error) {
	if err := validateApp(a); err != nil {
		return nil, err
	}

	// 编辑已有应用时：默认保留已存加密凭据（避免前端编辑其他字段时把原密码清空）
	if a.ID != "" {
		if existing, err := u.repo.GetApp(ctx, a.ID, a.WorkspaceID); err == nil && existing != nil {
			if a.Kind == AppKindWeb && a.AuthSecretEnc == "" && !secretIn.ClearSecret {
				a.AuthSecretEnc = existing.AuthSecretEnc
			}
		}
	} else {
		a.ID = "app_" + uuid.NewString()
	}

	if a.Kind == AppKindWeb {
		if secretIn.ClearSecret {
			a.AuthSecretEnc = ""
		} else if plain := strings.TrimSpace(secretIn.PlainSecret); plain != "" {
			// Cookie 模式先在入库前校验格式，语法有误立刻在弹窗报错
			if a.AuthMode == AppAuthModeCookie {
				if _, err := ParseCookiesForURL(plain, a.URL); err != nil {
					return nil, err
				}
			}
			crypto := u.getCrypto()
			if crypto == nil {
				return nil, ErrAppCryptoUnavailable
			}
			enc, err := crypto.EncryptSecret(ctx, plain)
			if err != nil {
				return nil, err
			}
			a.AuthSecretEnc = enc
		}
		// 切回 none 且清空凭据或无凭据时保持干净
		if a.AuthMode == AppAuthModeNone && secretIn.ClearSecret {
			a.AuthSecretEnc = ""
		}
	}

	// 留空图标数据时，按类型尽最大努力自动补全（不阻塞保存）
	if a.IconData == "" {
		if a.Kind == AppKindWeb {
			fctx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
			if res, err := FetchWebIcon(fctx, u.httpClient, a.URL); err == nil && res.IconData != "" {
				a.IconData = res.IconData
			}
			cancel()
		} else if a.Kind == AppKindDesktop && u.extractFn != nil {
			a.IconData = u.extractFn("", a.TargetPath)
		}
	}

	if err := u.repo.UpsertApp(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

func (u *AppsUsecase) Delete(ctx context.Context, id, workspaceID string) error {
	if err := u.repo.DeleteApp(ctx, id, workspaceID); err != nil {
		return err
	}
	_ = clearAppProfileDir(id)
	return nil
}

func (u *AppsUsecase) List(ctx context.Context, workspaceID string) ([]*App, error) {
	return u.repo.ListApps(ctx, workspaceID)
}

// FetchWebIcon 供前端编辑弹窗/拖入网页链接时实时抓取 favicon 和网页标题。
func (u *AppsUsecase) FetchWebIcon(ctx context.Context, rawURL string) (*WebIconResult, error) {
	return FetchWebIcon(ctx, u.httpClient, rawURL)
}

// ImportShortcut 解析拖入或选中的操作系统快捷方式（.lnk / .url / .exe）并保存为应用卡片。
func (u *AppsUsecase) ImportShortcut(ctx context.Context, workspaceID, filename string, content []byte, localPath, groupName string) (*App, error) {
	filename = strings.TrimSpace(filename)
	localPath = expandWindowsEnv(strings.TrimSpace(localPath))
	if filename == "" && localPath != "" {
		filename = filepath.Base(localPath)
	}
	if filename == "" {
		return nil, ErrAppShortcutParse
	}

	// 若给了本机路径且没有附带内容，且是 .lnk/.url，从磁盘读取
	ext := strings.ToLower(filepath.Ext(filename))
	if ext == "" && localPath != "" {
		ext = strings.ToLower(filepath.Ext(localPath))
	}
	if len(content) == 0 && localPath != "" && (ext == ".lnk" || ext == ".url") {
		if raw, err := os.ReadFile(localPath); err == nil && len(raw) <= 2<<20 {
			content = raw
		}
	}

	var sc *ParsedShortcut
	var err error

	switch ext {
	case ".url":
		if len(content) == 0 {
			return nil, ErrAppShortcutParse
		}
		sc, err = ParseURLShortcut(filename, content)
		if err != nil {
			return nil, err
		}
	case ".lnk":
		if len(content) > 0 {
			sc, err = ParseLNK(filename, content)
		}
		if err != nil || sc == nil || strings.TrimSpace(sc.TargetPath) == "" {
			if fb, fberr := resolveLNKFallback(ctx, filename, content, localPath); fberr == nil && fb != nil && fb.TargetPath != "" {
				sc = fb
			}
		}
		// 如果连 COM 都拿不到 target，但本机路径本身存在（如 UWP/Store 快捷方式），直接以 .lnk 路径作为启动目标
		if (sc == nil || strings.TrimSpace(sc.TargetPath) == "") && localPath != "" {
			sc = &ParsedShortcut{
				Name:       ShortcutDisplayName(filename),
				TargetPath: localPath,
			}
		}
		if sc == nil || strings.TrimSpace(sc.TargetPath) == "" {
			return nil, ErrAppShortcutParse
		}
	default:
		// .exe / .bat / .cmd 或本机直接路径
		if localPath != "" {
			sc = &ParsedShortcut{
				Name:       ShortcutDisplayName(filename),
				TargetPath: localPath,
			}
		} else {
			sc, err = resolveDesktopExeByName(filename)
			if err != nil {
				return nil, ErrAppShortcutParse
			}
		}
	}

	// 规范化展示名称
	name := strings.TrimSpace(sc.Name)
	if name == "" {
		name = ShortcutDisplayName(filename)
	}
	if name == "" {
		name = ShortcutDisplayName(sc.TargetPath)
	}

	// .url 互联网快捷方式 → 落为网页应用并抓取 favicon
	if sc.IsWeb && sc.URL != "" {
		app := &App{
			WorkspaceID: workspaceID,
			Name:        name,
			URL:         sc.URL,
			Kind:        AppKindWeb,
			GroupName:   strings.TrimSpace(groupName),
		}
		if res, ferr := u.FetchWebIcon(ctx, sc.URL); ferr == nil {
			if res.IconData != "" {
				app.IconData = res.IconData
			}
			if app.Name == "" && res.PageTitle != "" {
				app.Name = res.PageTitle
			}
		}
		return u.Upsert(ctx, app)
	}

	target := expandWindowsEnv(sc.TargetPath)
	iconData := ""
	if u.extractFn != nil {
		iconData = u.extractFn(sc.IconLocation, target)
		if iconData == "" && localPath != "" {
			iconData = u.extractFn("", localPath)
		}
	}

	app := &App{
		WorkspaceID: workspaceID,
		Name:        name,
		Kind:        AppKindDesktop,
		TargetPath:  target,
		LaunchArgs:  strings.TrimSpace(sc.LaunchArgs),
		WorkingDir:  expandWindowsEnv(sc.WorkingDir),
		IconData:    iconData,
		GroupName:   strings.TrimSpace(groupName),
	}
	return u.Upsert(ctx, app)
}

// Launch 快速打开应用窗口：
//   - 本机桌面应用：通过 ShellExecuteW 拉起并置前窗口；
//   - 带登录凭据或独立持久会话的网页应用：解密凭据并拉起独立 Chrome/Edge 窗口，自动注入 Cookie/Header 或填表登录。
func (u *AppsUsecase) Launch(ctx context.Context, workspaceID, id string) (string, error) {
	app, err := u.repo.GetApp(ctx, id, workspaceID)
	if err != nil {
		return "", err
	}

	if app.Kind == AppKindWeb {
		if !app.UsesManagedBrowser() {
			return "", ErrAppTargetRequired
		}
		if u.webLaunchFn == nil {
			return "", ErrAppLaunchUnsupported
		}
		var plainSecret string
		if app.AuthSecretEnc != "" {
			crypto := u.getCrypto()
			if crypto == nil {
				return "", ErrAppCryptoUnavailable
			}
			plainSecret, err = crypto.DecryptSecret(ctx, app.AuthSecretEnc)
			if err != nil {
				return "", err
			}
		}
		spec := WebLaunchSpec{
			AppID:          app.ID,
			URL:            app.URL,
			AuthMode:       app.AuthMode,
			Username:       app.AuthUsername,
			Secret:         plainSecret,
			PersistSession: app.PersistSession,
			LoginURL:       app.AuthLoginURL,
			UserSelector:   app.AuthUserSelector,
			PassSelector:   app.AuthPassSelector,
			SubmitSelector: app.AuthSubmitSelector,
			HeaderName:     app.AuthHeaderName,
			AutoSubmit:     app.AuthAutoSubmit,
		}
		if err := u.webLaunchFn(ctx, spec); err != nil {
			return "", err
		}
		return app.Name, nil
	}

	if strings.TrimSpace(app.TargetPath) == "" {
		return "", ErrAppTargetRequired
	}
	if u.launchFn == nil {
		return "", ErrAppLaunchUnsupported
	}
	if err := u.launchFn(app.TargetPath, app.LaunchArgs, app.WorkingDir); err != nil {
		return "", err
	}
	return app.Name, nil
}

// ClearSession 清除网页应用在宿主机上的独立持久化浏览器 Profile（重新登录/切换账号用）。
func (u *AppsUsecase) ClearSession(ctx context.Context, workspaceID, id string) error {
	if _, err := u.repo.GetApp(ctx, id, workspaceID); err != nil {
		return err
	}
	return clearAppProfileDir(id)
}

// ListLocalShortcuts 扫描宿主机桌面与开始菜单中的应用快捷方式，供用户快速挑选添加。
func (u *AppsUsecase) ListLocalShortcuts(_ context.Context) ([]LocalShortcut, error) {
	return listLocalShortcuts()
}
