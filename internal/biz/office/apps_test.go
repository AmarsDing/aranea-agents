package office

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"
)

func makeSamplePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.NRGBA{R: 0x75, G: 0xE4, B: 0xFF, A: 0xFF})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// buildSyntheticLNK 构造最小合法 MS-SHLLINK 二进制数据，验证纯 Go .lnk 解析器。
func buildSyntheticLNK(localBase, workingDir, args, iconLoc string) []byte {
	var buf bytes.Buffer

	// 76-byte ShellLinkHeader
	header := make([]byte, 76)
	binary.LittleEndian.PutUint32(header[0:4], 0x4C)
	copy(header[4:20], lnkCLSID[:])
	flags := uint32(lnkFlagHasLinkInfo | lnkFlagIsUnicode)
	if workingDir != "" {
		flags |= lnkFlagHasWorkingDir
	}
	if args != "" {
		flags |= lnkFlagHasArguments
	}
	if iconLoc != "" {
		flags |= lnkFlagHasIconLocation
	}
	binary.LittleEndian.PutUint32(header[20:24], flags)
	buf.Write(header)

	// LinkInfo: HeaderSize=0x1C (28), Flags=1 (VolumeIDAndLocalBasePath)
	// VolumeID stub (16 bytes) + LocalBasePath ASCII + CommonPathSuffix (1 byte NUL)
	localBytes := append([]byte(localBase), 0)
	volStub := make([]byte, 16)
	binary.LittleEndian.PutUint32(volStub[0:4], 16)
	volOff := uint32(28)
	localOff := volOff + uint32(len(volStub))
	commonOff := localOff + uint32(len(localBytes))
	totalLinkInfo := commonOff + 1

	liHeader := make([]byte, 28)
	binary.LittleEndian.PutUint32(liHeader[0:4], totalLinkInfo)
	binary.LittleEndian.PutUint32(liHeader[4:8], 28)
	binary.LittleEndian.PutUint32(liHeader[8:12], 0x01)
	binary.LittleEndian.PutUint32(liHeader[12:16], volOff)
	binary.LittleEndian.PutUint32(liHeader[16:20], localOff)
	binary.LittleEndian.PutUint32(liHeader[24:28], commonOff)
	buf.Write(liHeader)
	buf.Write(volStub)
	buf.Write(localBytes)
	buf.WriteByte(0)

	writeUTF16Counted := func(s string) {
		u16 := utf16.Encode([]rune(s))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(len(u16)))
		for _, c := range u16 {
			_ = binary.Write(&buf, binary.LittleEndian, c)
		}
	}
	if workingDir != "" {
		writeUTF16Counted(workingDir)
	}
	if args != "" {
		writeUTF16Counted(args)
	}
	if iconLoc != "" {
		writeUTF16Counted(iconLoc)
	}

	// Terminal block
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	return buf.Bytes()
}

func TestFetchWebIcon_HTMLAndFallback(t *testing.T) {
	pngBytes := makeSamplePNG(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><html><head>
				<title>  Aranea   Portal &amp; Hub </title>
				<link rel="icon" href="/small.ico" sizes="16x16">
				<link rel="apple-touch-icon" href="/icons/logo.png" sizes="128x128">
			</head><body>ok</body></html>`))
		case "/icons/logo.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/svg-page":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>SVG App</title><link rel="icon" type="image/svg+xml" href="/logo.svg"></head></html>`))
		case "/logo.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script><circle r="5"/></svg>`))
		case "/favicon.ico":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/plain":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>Plain</title></head></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. HTML link 优选高分 PNG + 标题清洗
	res, err := FetchWebIcon(context.Background(), srv.Client(), srv.URL+"/app")
	if err != nil {
		t.Fatalf("FetchWebIcon: %v", err)
	}
	if res.PageTitle != "Aranea Portal & Hub" {
		t.Fatalf("PageTitle = %q, want %q", res.PageTitle, "Aranea Portal & Hub")
	}
	if !strings.HasPrefix(res.IconData, "data:image/png;base64,") {
		t.Fatalf("expected png data URI, got %q", res.IconData)
	}

	// 2. SVG 图标清洗 <script>
	svgRes, err := FetchWebIcon(context.Background(), srv.Client(), srv.URL+"/svg-page")
	if err != nil {
		t.Fatalf("FetchWebIcon svg: %v", err)
	}
	if !strings.HasPrefix(svgRes.IconData, "data:image/svg+xml;base64,") {
		t.Fatalf("expected svg data URI, got %q", svgRes.IconData)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(svgRes.IconData, "data:image/svg+xml;base64,"))
	if err != nil || strings.Contains(string(decoded), "<script") {
		t.Fatalf("svg script tag must be stripped, got %q (err=%v)", string(decoded), err)
	}

	// 3. 无 link 标签时回退到 /favicon.ico
	plainRes, err := FetchWebIcon(context.Background(), srv.Client(), srv.URL+"/plain")
	if err != nil || !strings.HasPrefix(plainRes.IconData, "data:image/png;base64,") {
		t.Fatalf("fallback favicon failed: res=%+v err=%v", plainRes, err)
	}

	// 4. 非法 URL 拒绝
	if _, err := FetchWebIcon(context.Background(), srv.Client(), "javascript:alert(1)"); !errors.Is(err, ErrAppInvalidURL) {
		t.Fatalf("bad url must return ErrAppInvalidURL, got %v", err)
	}
}

func TestParseLNKAndURLShortcut(t *testing.T) {
	lnk := buildSyntheticLNK(`C:\Program Files\Demo\demo.exe`, `C:\Program Files\Demo`, `--profile=work`, `C:\Program Files\Demo\demo.exe,0`)
	sc, err := ParseLNK("Demo App.lnk", lnk)
	if err != nil {
		t.Fatalf("ParseLNK: %v", err)
	}
	if sc.Name != "Demo App" || sc.TargetPath != `C:\Program Files\Demo\demo.exe` || sc.WorkingDir != `C:\Program Files\Demo` || sc.LaunchArgs != `--profile=work` || sc.IconLocation != `C:\Program Files\Demo\demo.exe,0` {
		t.Fatalf("unexpected ParseLNK result: %+v", sc)
	}

	urlBytes := []byte("\xEF\xBB\xBF[InternetShortcut]\r\nURL=https://github.com/openai\r\nIconFile=C:\\icon.ico\r\n")
	usc, err := ParseURLShortcut("GitHub.url", urlBytes)
	if err != nil {
		t.Fatalf("ParseURLShortcut: %v", err)
	}
	if !usc.IsWeb || usc.Name != "GitHub" || usc.URL != "https://github.com/openai" {
		t.Fatalf("unexpected ParseURLShortcut result: %+v", usc)
	}
}

func TestAppsUsecase_DesktopImportAndLaunch(t *testing.T) {
	repo := &fakeAppRepo{}
	uc := NewAppsUsecase(repo)
	var launchedTarget, launchedArgs, launchedDir string
	uc.launchFn = func(targetPath, launchArgs, workingDir string) error {
		launchedTarget, launchedArgs, launchedDir = targetPath, launchArgs, workingDir
		return nil
	}
	sampleIcon := "data:image/png;base64," + base64.StdEncoding.EncodeToString(makeSamplePNG(t))
	uc.extractFn = func(_, _ string) string { return sampleIcon }

	ctx := context.Background()
	lnk := buildSyntheticLNK(`C:\Tools\Editor\editor.exe`, `C:\Tools\Editor`, `--new-window`, "")
	app, err := uc.ImportShortcut(ctx, "ws-1", "My Editor.lnk", lnk, "", "开发工具")
	if err != nil {
		t.Fatalf("ImportShortcut: %v", err)
	}
	if app.Kind != AppKindDesktop || app.Name != "My Editor" || app.TargetPath != `C:\Tools\Editor\editor.exe` || app.GroupName != "开发工具" || app.IconData != sampleIcon {
		t.Fatalf("unexpected imported desktop app: %+v", app)
	}

	// 启动本机应用
	name, err := uc.Launch(ctx, "ws-1", app.ID)
	if err != nil || name != "My Editor" {
		t.Fatalf("Launch: name=%q err=%v", name, err)
	}
	if launchedTarget != `C:\Tools\Editor\editor.exe` || launchedArgs != `--new-window` || launchedDir != `C:\Tools\Editor` {
		t.Fatalf("launch params mismatch: target=%q args=%q dir=%q", launchedTarget, launchedArgs, launchedDir)
	}

	// 跨 workspace 启动拒绝
	if _, err := uc.Launch(ctx, "ws-2", app.ID); !errors.Is(err, ErrAppNotFound) {
		t.Fatalf("cross-workspace launch must be NotFound, got %v", err)
	}

	// 非法 IconData 拒绝
	if _, err := uc.Upsert(ctx, &App{WorkspaceID: "ws-1", Name: "Bad", Kind: AppKindDesktop, TargetPath: `C:\a.exe`, IconData: "javascript:alert(1)"}); !errors.Is(err, ErrAppInvalidIconData) {
		t.Fatalf("bad icon_data must be rejected, got %v", err)
	}
	// Desktop 缺 target_path 拒绝
	if _, err := uc.Upsert(ctx, &App{WorkspaceID: "ws-1", Name: "Empty", Kind: AppKindDesktop}); !errors.Is(err, ErrAppTargetRequired) {
		t.Fatalf("missing target_path must be rejected, got %v", err)
	}
}

func TestWindowsIconExtraction_Notepad(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only icon extraction test")
	}
	notepad := `C:\Windows\notepad.exe`
	if _, err := os.Stat(notepad); err != nil {
		t.Skip("notepad.exe not found")
	}
	iconData := extractDesktopIconPNG("", notepad)
	if !strings.HasPrefix(iconData, "data:image/png;base64,") {
		t.Fatalf("expected PNG data URI from notepad.exe, got %q", iconData)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(iconData, "data:image/png;base64,"))
	if err != nil {
		t.Fatalf("decode png base64: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 16 || cfg.Height < 16 {
		t.Fatalf("invalid extracted PNG: cfg=%+v err=%v", cfg, err)
	}
}

type fakeAppCrypto struct{}

func (fakeAppCrypto) EncryptSecret(_ context.Context, plain string) (string, error) {
	return "enc:" + base64.StdEncoding.EncodeToString([]byte(plain)), nil
}

func (fakeAppCrypto) DecryptSecret(_ context.Context, enc string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, "enc:"))
	return string(raw), err
}

func TestParseCookiesForURL(t *testing.T) {
	// 1. Cookie header 格式
	cks, err := ParseCookiesForURL("Cookie: SID=abc123; NTES_SESS=xyz=99=", "https://mail.126.com/")
	if err != nil || len(cks) != 2 {
		t.Fatalf("header cookies = (%+v, %v)", cks, err)
	}
	if cks[0].Name != "SID" || cks[0].Value != "abc123" || !cks[0].Secure || cks[0].URL != "https://mail.126.com/" {
		t.Fatalf("unexpected cookie[0]: %+v", cks[0])
	}
	if cks[1].Name != "NTES_SESS" || cks[1].Value != "xyz=99=" {
		t.Fatalf("unexpected cookie[1]: %+v", cks[1])
	}

	// 2. EditThisCookie JSON 数组格式
	jsonIn := `[{"name":"SESSION","value":"s1","domain":".example.com","path":"/","httpOnly":true,"secure":true,"sameSite":"lax","expirationDate":1800000000}]`
	jcks, err := ParseCookiesForURL(jsonIn, "https://app.example.com/home")
	if err != nil || len(jcks) != 1 {
		t.Fatalf("json cookies = (%+v, %v)", jcks, err)
	}
	if jcks[0].Domain != ".example.com" || !jcks[0].HTTPOnly || jcks[0].SameSite != "Lax" || jcks[0].Expires != 1800000000 {
		t.Fatalf("unexpected json cookie: %+v", jcks[0])
	}

	// 3. 非法格式拒绝
	if _, err := ParseCookiesForURL("not-a-cookie", "https://example.com"); !errors.Is(err, ErrAppInvalidCookies) {
		t.Fatalf("invalid cookie must fail, got %v", err)
	}
	if _, err := ParseCookiesForURL("[bad json", "https://example.com"); !errors.Is(err, ErrAppInvalidCookies) {
		t.Fatalf("invalid json cookie must fail, got %v", err)
	}
}

func TestAppsUsecase_AuthEncryptPreserveAndLaunch(t *testing.T) {
	repo := &fakeAppRepo{}
	uc := NewAppsUsecase(repo)
	uc.SetCrypto(fakeAppCrypto{})
	var gotSpec WebLaunchSpec
	uc.webLaunchFn = func(_ context.Context, spec WebLaunchSpec) error {
		gotSpec = spec
		return nil
	}
	ctx := context.Background()

	// 1. 新建带账号密码登录的网页应用：密码加密落库
	created, err := uc.UpsertWithAuth(ctx, &App{
		WorkspaceID:    "ws-1",
		Name:           "网易邮箱",
		URL:            "https://mail.126.com",
		Kind:           AppKindWeb,
		AuthMode:       AppAuthModeForm,
		AuthUsername:   "alice@126.com",
		PersistSession: true,
		AuthAutoSubmit: true,
	}, AppAuthSecretInput{PlainSecret: "p@ss'\"word\n123"})
	if err != nil {
		t.Fatalf("UpsertWithAuth create: %v", err)
	}
	if !created.HasAuthSecret() || !strings.HasPrefix(created.AuthSecretEnc, "enc:") {
		t.Fatalf("secret must be encrypted, got %q", created.AuthSecretEnc)
	}

	// 2. 编辑名称但密码留空：原加密凭据必须保留
	updated, err := uc.UpsertWithAuth(ctx, &App{
		ID:             created.ID,
		WorkspaceID:    "ws-1",
		Name:           "网易邮箱6.0版",
		URL:            "https://mail.126.com",
		Kind:           AppKindWeb,
		AuthMode:       AppAuthModeForm,
		AuthUsername:   "alice@126.com",
		PersistSession: true,
		AuthAutoSubmit: true,
	}, AppAuthSecretInput{})
	if err != nil || updated.AuthSecretEnc != created.AuthSecretEnc {
		t.Fatalf("edit with empty secret must preserve cipher: (%+v, %v)", updated, err)
	}

	// 3. 启动网页应用：解密凭据传入托管浏览器启动器
	name, err := uc.Launch(ctx, "ws-1", created.ID)
	if err != nil || name != "网易邮箱6.0版" {
		t.Fatalf("Launch web app: name=%q err=%v", name, err)
	}
	if gotSpec.AuthMode != AppAuthModeForm || gotSpec.Username != "alice@126.com" || gotSpec.Secret != "p@ss'\"word\n123" || !gotSpec.PersistSession || !gotSpec.AutoSubmit {
		t.Fatalf("unexpected WebLaunchSpec: %+v", gotSpec)
	}

	// 4. 构造自动填表脚本必须安全转义特殊字符
	script := BuildFormAutofillScript(FormAutofillConfig{
		Username:   gotSpec.Username,
		Password:   gotSpec.Secret,
		AutoSubmit: true,
	})
	if !strings.Contains(script, `"alice@126.com"`) || !strings.Contains(script, `p@ss'\"word\n123`) {
		t.Fatalf("autofill script escaping mismatch: %s", script)
	}

	// 5. 显式清空凭据
	cleared, err := uc.UpsertWithAuth(ctx, &App{
		ID:             created.ID,
		WorkspaceID:    "ws-1",
		Name:           "网易邮箱6.0版",
		URL:            "https://mail.126.com",
		Kind:           AppKindWeb,
		AuthMode:       AppAuthModeNone,
		PersistSession: true,
	}, AppAuthSecretInput{ClearSecret: true})
	if err != nil || cleared.HasAuthSecret() {
		t.Fatalf("ClearSecret must wipe AuthSecretEnc: (%+v, %v)", cleared, err)
	}

	// 6. 非法 auth_mode / 非法 Cookie 均拒绝
	if _, err := uc.UpsertWithAuth(ctx, &App{
		WorkspaceID: "ws-1", Name: "BadMode", URL: "https://a.com", AuthMode: "oauth",
	}, AppAuthSecretInput{}); !errors.Is(err, ErrAppInvalidAuthMode) {
		t.Fatalf("bad auth mode must be rejected, got %v", err)
	}
	if _, err := uc.UpsertWithAuth(ctx, &App{
		WorkspaceID: "ws-1", Name: "BadCookie", URL: "https://a.com", AuthMode: AppAuthModeCookie,
	}, AppAuthSecretInput{PlainSecret: "invalid"}); !errors.Is(err, ErrAppInvalidCookies) {
		t.Fatalf("bad cookie must be rejected, got %v", err)
	}
}

