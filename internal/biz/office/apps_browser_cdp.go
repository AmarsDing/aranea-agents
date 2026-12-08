package office

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// WebLaunchSpec 宿主机托管浏览器（Chrome/Edge）携带登录态启动参数。
type WebLaunchSpec struct {
	AppID          string
	URL            string
	AuthMode       string
	Username       string
	Secret         string // 已解密的明文密码 / Cookie / Header 值（仅留存内存，不落日志）
	PersistSession bool
	LoginURL       string
	UserSelector   string
	PassSelector   string
	SubmitSelector string
	HeaderName     string
	AutoSubmit     bool
}

// ParsedCookie 规范化后的单条 Cookie（兼容 Cookie Header 串与 EditThisCookie JSON 数组）。
type ParsedCookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain,omitempty"`
	Path     string  `json:"path,omitempty"`
	Secure   bool    `json:"secure,omitempty"`
	HTTPOnly bool    `json:"httpOnly,omitempty"`
	SameSite string  `json:"sameSite,omitempty"`
	Expires  float64 `json:"expires,omitempty"`
	URL      string  `json:"url,omitempty"`
}

// ParseCookiesForURL 解析用户粘贴的 Cookie 文本（支持 "k1=v1; k2=v2" 或浏览器导出的 JSON 数组）。
func ParseCookiesForURL(raw, targetURL string) ([]ParsedCookie, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, ErrAppInvalidCookies
	}
	u, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || u.Host == "" {
		return nil, ErrAppInvalidURL
	}
	originURL := u.Scheme + "://" + u.Host + "/"

	// 1. JSON 数组格式（EditThisCookie / Cookie-Editor / DevTools 导出）
	if strings.HasPrefix(s, "[") {
		var rawList []struct {
			Name           string  `json:"name"`
			Value          string  `json:"value"`
			Domain         string  `json:"domain"`
			Path           string  `json:"path"`
			Secure         bool    `json:"secure"`
			HTTPOnly       bool    `json:"httpOnly"`
			SameSite       string  `json:"sameSite"`
			Expires        float64 `json:"expires"`
			ExpirationDate float64 `json:"expirationDate"`
		}
		if err := json.Unmarshal([]byte(s), &rawList); err != nil {
			return nil, ErrAppInvalidCookies
		}
		out := make([]ParsedCookie, 0, len(rawList))
		for _, item := range rawList {
			name := strings.TrimSpace(item.Name)
			if name == "" {
				continue
			}
			exp := item.Expires
			if exp == 0 && item.ExpirationDate > 0 {
				exp = item.ExpirationDate
			}
			pc := ParsedCookie{
				Name:     name,
				Value:    item.Value,
				Domain:   strings.TrimSpace(item.Domain),
				Path:     strings.TrimSpace(item.Path),
				Secure:   item.Secure,
				HTTPOnly: item.HTTPOnly,
				SameSite: normalizeSameSite(item.SameSite),
				Expires:  exp,
			}
			if pc.Domain == "" {
				pc.URL = originURL
			}
			if pc.Path == "" {
				pc.Path = "/"
			}
			out = append(out, pc)
		}
		if len(out) == 0 {
			return nil, ErrAppInvalidCookies
		}
		return out, nil
	}

	// 2. 标准 HTTP Cookie 头格式："Cookie: SID=abc; token=xyz" 或多行 "k=v"
	if strings.HasPrefix(strings.ToLower(s), "cookie:") {
		s = strings.TrimSpace(s[len("cookie:"):])
	}
	s = strings.ReplaceAll(s, "\r\n", ";")
	s = strings.ReplaceAll(s, "\n", ";")
	parts := strings.Split(s, ";")
	out := make([]ParsedCookie, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		name := strings.TrimSpace(k)
		if name == "" {
			continue
		}
		out = append(out, ParsedCookie{
			Name:   name,
			Value:  strings.TrimSpace(v),
			URL:    originURL,
			Path:   "/",
			Secure: u.Scheme == "https",
		})
	}
	if len(out) == 0 {
		return nil, ErrAppInvalidCookies
	}
	return out, nil
}

func normalizeSameSite(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "strict":
		return "Strict"
	case "lax":
		return "Lax"
	case "none", "no_restriction":
		return "None"
	default:
		return ""
	}
}

// FormAutofillConfig 自动填表脚本参数（序列化为 JSON 注入，无脚本拼接注入风险）。
type FormAutofillConfig struct {
	Username       string `json:"username"`
	Password       string `json:"password"`
	UserSelector   string `json:"userSelector"`
	PassSelector   string `json:"passSelector"`
	SubmitSelector string `json:"submitSelector"`
	AutoSubmit     bool   `json:"autoSubmit"`
}

// BuildFormAutofillScript 构造在页面或登录 iframe 内执行的表单自动填写脚本。
// 兼容原生表单、React/Vue 受控输入框以及默认展示二维码需切换到密码登录的站点；
// 遇到图形/短信验证码时不做绕过，保留可见浏览器窗口由用户完成。
func BuildFormAutofillScript(cfg FormAutofillConfig) string {
	cfgJSON, _ := json.Marshal(cfg)
	return fmt.Sprintf(`(function(cfg) {
  try {
    function isVisible(el) {
      if (!el) return false;
      var style = window.getComputedStyle(el);
      if (!style || style.display === 'none' || style.visibility === 'hidden' || parseFloat(style.opacity || '1') === 0) return false;
      var rect = el.getBoundingClientRect();
      return rect.width > 10 && rect.height > 10;
    }
    function setNativeValue(el, val) {
      if (!el) return;
      el.focus();
      var proto = Object.getPrototypeOf(el);
      var desc = Object.getOwnPropertyDescriptor(proto, 'value') || Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value');
      if (desc && desc.set) {
        desc.set.call(el, val);
      } else {
        el.value = val;
      }
      el.dispatchEvent(new Event('input', { bubbles: true, cancelable: true }));
      el.dispatchEvent(new Event('change', { bubbles: true, cancelable: true }));
    }
    function pickPasswordInput() {
      if (cfg.passSelector) {
        var c = document.querySelector(cfg.passSelector);
        if (c && isVisible(c)) return c;
      }
      var list = Array.prototype.slice.call(document.querySelectorAll('input[type="password"]'));
      for (var i = 0; i < list.length; i++) {
        if (isVisible(list[i]) && !list[i].disabled && !list[i].readOnly) return list[i];
      }
      return null;
    }
    function pickUsernameInput(passEl) {
      if (cfg.userSelector) {
        var c = document.querySelector(cfg.userSelector);
        if (c && isVisible(c)) return c;
      }
      var scope = (passEl && passEl.closest('form')) || document;
      var all = Array.prototype.slice.call(scope.querySelectorAll('input'));
      var candidates = [];
      for (var i = 0; i < all.length; i++) {
        var el = all[i];
        if (el === passEl || el.disabled || el.readOnly || !isVisible(el)) continue;
        var t = (el.type || 'text').toLowerCase();
        if (t !== 'text' && t !== 'email' && t !== 'tel' && t !== 'search') continue;
        var hint = ((el.name || '') + ' ' + (el.id || '') + ' ' + (el.placeholder || '') + ' ' + (el.autocomplete || '')).toLowerCase();
        if (/captcha|verify|code|sms|验证码|校验码/.test(hint)) continue;
        var score = 10;
        if (/username|email|mail|account|login|phone|mobile|user|账号|帐号|邮箱|手机|用户名/.test(hint)) score += 30;
        if (t === 'email') score += 20;
        candidates.push({ el: el, score: score, idx: i });
      }
      if (candidates.length === 0 && scope !== document) {
        return pickUsernameInput(null);
      }
      if (candidates.length === 0) return null;
      candidates.sort(function(a, b) { return b.score - a.score || a.idx - b.idx; });
      return candidates[0].el;
    }
    function pickSubmitButton(passEl) {
      if (cfg.submitSelector) {
        var c = document.querySelector(cfg.submitSelector);
        if (c && isVisible(c)) return c;
      }
      var scope = (passEl && passEl.closest('form')) || document;
      var direct = scope.querySelector('#dologin, button[type="submit"], input[type="submit"]');
      if (direct && isVisible(direct)) return direct;
      var btns = Array.prototype.slice.call(scope.querySelectorAll('button, a, input[type="button"], [role="button"]'));
      for (var i = 0; i < btns.length; i++) {
        var b = btns[i];
        if (!isVisible(b) || b.disabled) continue;
        var txt = (b.innerText || b.value || b.getAttribute('aria-label') || '').replace(/\s+/g, '');
        if (/^(登录|立即登录|安全登录|帐号登录|账号登录|SignIn|LogIn|Login|Submit)$/i.test(txt)) return b;
      }
      return null;
    }
    function trySwitchToPasswordTab() {
      var els = Array.prototype.slice.call(document.querySelectorAll('a, button, span, div, li'));
      for (var i = 0; i < els.length; i++) {
        var el = els[i];
        if (!isVisible(el) || el.children.length > 2) continue;
        var txt = (el.innerText || '').replace(/\s+/g, '');
        if (/^(密码登录|账号密码登录|帐号密码登录|邮箱账号登录|邮箱帐号登录|使用密码登录)$/.test(txt)) {
          el.click();
          return true;
        }
      }
      return false;
    }

    var passEl = pickPasswordInput();
    if (!passEl) {
      if (window.__araneaSwitchedPwdTab) return 'not_found';
      if (trySwitchToPasswordTab()) {
        window.__araneaSwitchedPwdTab = true;
        return 'switched_tab';
      }
      return 'not_found';
    }
    if (window.__araneaAutoFilled) return 'already_filled';

    var userEl = pickUsernameInput(passEl);
    if (cfg.username && userEl) {
      setNativeValue(userEl, cfg.username);
    }
    if (cfg.password) {
      setNativeValue(passEl, cfg.password);
    }
    window.__araneaAutoFilled = true;

    if (!cfg.autoSubmit) return 'filled';
    var btn = pickSubmitButton(passEl);
    if (btn) {
      setTimeout(function() { btn.click(); }, 150);
      return 'submitted';
    }
    passEl.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', keyCode: 13, bubbles: true }));
    return 'submitted';
  } catch (e) {
    return 'error:' + (e && e.message ? e.message : String(e));
  }
})(%s)`, string(cfgJSON))
}

// ============================================================================
// 轻量级 Chrome DevTools Protocol (CDP) 客户端（仅连接 127.0.0.1 回环端口）
// ============================================================================

type cdpConn struct {
	ws     *websocket.Conn
	nextID atomic.Int64
}

func dialCDP(ctx context.Context, wsURL string) (*cdpConn, error) {
	dialer := websocket.Dialer{HandshakeTimeout: 4 * time.Second}
	ws, _, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	return &cdpConn{ws: ws}, nil
}

func (c *cdpConn) Close() error {
	if c == nil || c.ws == nil {
		return nil
	}
	return c.ws.Close()
}

func (c *cdpConn) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	req := map[string]any{
		"id":     id,
		"method": method,
	}
	if params != nil {
		req["params"] = params
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(6 * time.Second)
	}
	_ = c.ws.SetWriteDeadline(deadline)
	if err := c.ws.WriteJSON(req); err != nil {
		return nil, err
	}
	for {
		_ = c.ws.SetReadDeadline(deadline)
		_, raw, err := c.ws.ReadMessage()
		if err != nil {
			return nil, err
		}
		var env struct {
			ID     int64           `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		if env.ID != id {
			continue // 忽略 CDP 事件推送
		}
		if env.Error != nil {
			return nil, fmt.Errorf("cdp %s: %s", method, env.Error.Message)
		}
		return env.Result, nil
	}
}

type cdpTargetInfo struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func listCDPTargets(ctx context.Context, port int) ([]cdpTargetInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/json/list", port), nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var targets []cdpTargetInfo
	if err := json.Unmarshal(body, &targets); err != nil {
		return nil, err
	}
	return targets, nil
}

func createCDPTab(ctx context.Context, port int, targetURL string) (*cdpTargetInfo, error) {
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/json/new?%s", port, url.QueryEscape(targetURL))
	// Chrome 111+ 要求 PUT /json/new，旧版支持 GET
	for _, method := range []string{http.MethodPut, http.MethodGet} {
		req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
		if err != nil {
			return nil, err
		}
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			var t cdpTargetInfo
			if json.Unmarshal(body, &t) == nil && t.WebSocketDebuggerURL != "" {
				return &t, nil
			}
		}
	}
	return nil, fmt.Errorf("failed to create cdp tab on port %d", port)
}

func readActiveCDPPort(profileDir string) int {
	if profileDir == "" {
		return 0
	}
	raw, err := os.ReadFile(filepath.Join(profileDir, "DevToolsActivePort"))
	if err != nil {
		return 0
	}
	firstLine, _, _ := strings.Cut(strings.TrimSpace(string(raw)), "\n")
	port, err := strconv.Atoi(strings.TrimSpace(firstLine))
	if err != nil || port <= 0 || port > 65535 {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	if _, err := listCDPTargets(ctx, port); err != nil {
		return 0
	}
	return port
}

func reserveLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("unexpected tcp addr")
	}
	return addr.Port, nil
}

var reSafeProfileID = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

func sanitizeProfileKey(appID string) string {
	clean := reSafeProfileID.ReplaceAllString(strings.TrimSpace(appID), "_")
	if clean == "" {
		return "default"
	}
	if len(clean) > 80 {
		clean = clean[:80]
	}
	return clean
}

// appProfileDir 返回应用专属的持久化浏览器 Profile 目录（位于用户缓存目录，不污染代码仓库）。
func appProfileDir(appID string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || strings.TrimSpace(base) == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "AraneaAgents", "app-profiles", sanitizeProfileKey(appID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// clearAppProfileDir 清除指定应用的持久化浏览器登录态目录。
func clearAppProfileDir(appID string) error {
	base, err := os.UserCacheDir()
	if err != nil || strings.TrimSpace(base) == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "AraneaAgents", "app-profiles", sanitizeProfileKey(appID))
	if err := os.RemoveAll(dir); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// launchManagedWebApp 使用宿主机已安装的 Chrome/Edge 拉起独立持久化会话窗口，
// 并按需经本机回环 CDP 注入 Cookie / 请求头或自动填写账号密码表单。
func launchManagedWebApp(ctx context.Context, spec WebLaunchSpec) error {
	browser := findHostBrowser()
	if browser == "" {
		return ErrAppBrowserNotFound
	}

	var profileDir string
	var err error
	if spec.PersistSession {
		profileDir, err = appProfileDir(spec.AppID)
	} else {
		profileDir, err = os.MkdirTemp("", "aranea-ephemeral-profile-*")
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAppLaunchFailed, err)
	}

	navURL := strings.TrimSpace(spec.URL)
	if spec.AuthMode == AppAuthModeForm && strings.TrimSpace(spec.LoginURL) != "" {
		navURL = strings.TrimSpace(spec.LoginURL)
	}

	// 检查同一应用 Profile 是否已有运行中的 Chrome/Edge 调试实例
	port := readActiveCDPPort(profileDir)
	var pageTarget *cdpTargetInfo

	if port > 0 {
		tctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		pageTarget, err = createCDPTab(tctx, port, "about:blank")
		cancel()
		if err != nil {
			port = 0
		}
	}

	if port == 0 {
		port, err = reserveLoopbackPort()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrAppLaunchFailed, err)
		}
		args := []string{
			"--user-data-dir=" + profileDir,
			fmt.Sprintf("--remote-debugging-port=%d", port),
			"--remote-debugging-address=127.0.0.1",
			"--no-first-run",
			"--no-default-browser-check",
			"--disable-default-apps",
			"--new-window",
			"about:blank",
		}
		if err := startBrowserDetached(browser, args); err != nil {
			return fmt.Errorf("%w: %v", ErrAppLaunchFailed, err)
		}
		// 等待浏览器 CDP 端口就绪（最长 8 秒）
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			tctx, cancel := context.WithTimeout(ctx, 1*time.Second)
			targets, lerr := listCDPTargets(tctx, port)
			cancel()
			if lerr == nil {
				for i := range targets {
					if targets[i].Type == "page" && targets[i].WebSocketDebuggerURL != "" {
						pageTarget = &targets[i]
						break
					}
				}
				if pageTarget != nil {
					break
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
	}

	if pageTarget == nil || pageTarget.WebSocketDebuggerURL == "" {
		// 即使 CDP 未连上，也尽量直接拉起目标页，避免完全打不开
		return startBrowserDetached(browser, []string{"--user-data-dir=" + profileDir, navURL})
	}

	connCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	conn, err := dialCDP(connCtx, pageTarget.WebSocketDebuggerURL)
	cancel()
	if err != nil {
		return fmt.Errorf("%w: cdp dial: %v", ErrAppLaunchFailed, err)
	}

	setupCtx, setupCancel := context.WithTimeout(ctx, 10*time.Second)
	defer setupCancel()
	_, _ = conn.Call(setupCtx, "Page.enable", nil)
	_, _ = conn.Call(setupCtx, "Network.enable", nil)
	_, _ = conn.Call(setupCtx, "Page.bringToFront", nil)

	// 1. Cookie 模式：导航前将 Cookie 写入该独立 Profile
	if spec.AuthMode == AppAuthModeCookie && strings.TrimSpace(spec.Secret) != "" {
		cookies, cerr := ParseCookiesForURL(spec.Secret, navURL)
		if cerr != nil {
			_ = conn.Close()
			return cerr
		}
		for _, ck := range cookies {
			params := map[string]any{
				"name":     ck.Name,
				"value":    ck.Value,
				"path":     ck.Path,
				"secure":   ck.Secure,
				"httpOnly": ck.HTTPOnly,
			}
			if ck.Domain != "" {
				params["domain"] = ck.Domain
			} else if ck.URL != "" {
				params["url"] = ck.URL
			}
			if ck.SameSite != "" {
				params["sameSite"] = ck.SameSite
			}
			if ck.Expires > 0 {
				params["expires"] = ck.Expires
			}
			_, _ = conn.Call(setupCtx, "Network.setCookie", params)
		}
	}

	// 2. Header 模式：通过 Network.setExtraHTTPHeaders 附加认证请求头，并在后台维持该会话直到标签页关闭
	keepAliveForHeader := false
	if spec.AuthMode == AppAuthModeHeader && strings.TrimSpace(spec.Secret) != "" {
		hdrName := strings.TrimSpace(spec.HeaderName)
		if hdrName == "" {
			hdrName = "Authorization"
		}
		_, _ = conn.Call(setupCtx, "Network.setExtraHTTPHeaders", map[string]any{
			"headers": map[string]string{hdrName: strings.TrimSpace(spec.Secret)},
		})
		keepAliveForHeader = true
	}

	// 3. 导航到目标页
	if _, err := conn.Call(setupCtx, "Page.navigate", map[string]any{"url": navURL}); err != nil {
		_ = conn.Close()
		return fmt.Errorf("%w: navigate: %v", ErrAppLaunchFailed, err)
	}

	// 4. 后台处理：Header 会话保活 或 Form 自动填表（不阻塞 HTTP 响应，让窗口秒开）
	if keepAliveForHeader {
		go holdCDPHeaderSession(conn)
		return nil
	}

	if spec.AuthMode == AppAuthModeForm && (strings.TrimSpace(spec.Username) != "" || strings.TrimSpace(spec.Secret) != "") {
		go runCDPFormAutofill(conn, port, spec)
		return nil
	}

	_ = conn.Close()
	return nil
}

func holdCDPHeaderSession(conn *cdpConn) {
	defer conn.Close()
	// 读取事件直到用户关闭标签页或达到 2 小时上限
	_ = conn.ws.SetReadDeadline(time.Now().Add(2 * time.Hour))
	for {
		if _, _, err := conn.ws.ReadMessage(); err != nil {
			return
		}
	}
}

func runCDPFormAutofill(pageConn *cdpConn, port int, spec WebLaunchSpec) {
	defer pageConn.Close()
	script := BuildFormAutofillScript(FormAutofillConfig{
		Username:       spec.Username,
		Password:       spec.Secret,
		UserSelector:   spec.UserSelector,
		PassSelector:   spec.PassSelector,
		SubmitSelector: spec.SubmitSelector,
		AutoSubmit:     spec.AutoSubmit,
	})

	// 最多轮询 14 秒等待页面及嵌套登录 iframe（如 126 邮箱 URS iframe）渲染完成
	deadline := time.Now().Add(14 * time.Second)
	time.Sleep(800 * time.Millisecond)

	for time.Now().Before(deadline) {
		stepCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)

		// A. 扫描主页面及其全部同源/跨源子 frame
		if done := evalFormInFrameTree(stepCtx, pageConn, script); done {
			cancel()
			return
		}

		// B. 扫描独立进程 iframe target（OOPIF，常见于第三方统一登录页）
		if targets, err := listCDPTargets(stepCtx, port); err == nil {
			for _, t := range targets {
				if t.Type != "iframe" || t.WebSocketDebuggerURL == "" {
					continue
				}
				ic, derr := dialCDP(stepCtx, t.WebSocketDebuggerURL)
				if derr != nil {
					continue
				}
				res := evalScriptOnTarget(stepCtx, ic, script)
				_ = ic.Close()
				if res == "submitted" || res == "filled" || res == "already_filled" {
					cancel()
					return
				}
			}
		}

		cancel()
		time.Sleep(650 * time.Millisecond)
	}
}

func evalFormInFrameTree(ctx context.Context, conn *cdpConn, script string) bool {
	// 先直接在主文档执行
	if res := evalScriptOnTarget(ctx, conn, script); res == "submitted" || res == "filled" || res == "already_filled" {
		return true
	}
	rawTree, err := conn.Call(ctx, "Page.getFrameTree", nil)
	if err != nil {
		return false
	}
	frameIDs := collectFrameIDs(rawTree)
	for _, fid := range frameIDs {
		rawWorld, err := conn.Call(ctx, "Page.createIsolatedWorld", map[string]any{
			"frameId":             fid,
			"worldName":           "aranea_autofill",
			"grantUniveralAccess": true,
		})
		if err != nil {
			continue
		}
		var world struct {
			ExecutionContextID int `json:"executionContextId"`
		}
		if json.Unmarshal(rawWorld, &world) != nil || world.ExecutionContextID == 0 {
			continue
		}
		rawEval, err := conn.Call(ctx, "Runtime.evaluate", map[string]any{
			"expression":    script,
			"contextId":     world.ExecutionContextID,
			"returnByValue": true,
		})
		if err != nil {
			continue
		}
		if val := extractEvalString(rawEval); val == "submitted" || val == "filled" || val == "already_filled" {
			return true
		}
	}
	return false
}

func evalScriptOnTarget(ctx context.Context, conn *cdpConn, script string) string {
	raw, err := conn.Call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    script,
		"returnByValue": true,
	})
	if err != nil {
		return ""
	}
	return extractEvalString(raw)
}

func extractEvalString(raw json.RawMessage) string {
	var out struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return ""
	}
	s, _ := out.Result.Value.(string)
	return s
}

func collectFrameIDs(rawTree json.RawMessage) []string {
	type frameNode struct {
		Frame struct {
			ID string `json:"id"`
		} `json:"frame"`
		ChildFrames []frameNode `json:"childFrames"`
	}
	var root struct {
		FrameTree frameNode `json:"frameTree"`
	}
	if json.Unmarshal(rawTree, &root) != nil {
		return nil
	}
	var ids []string
	var walk func(n frameNode, isRoot bool)
	walk = func(n frameNode, isRoot bool) {
		if !isRoot && n.Frame.ID != "" {
			ids = append(ids, n.Frame.ID)
		}
		for _, ch := range n.ChildFrames {
			walk(ch, false)
		}
	}
	walk(root.FrameTree, true)
	return ids
}
