//go:build windows

package office

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")
	modGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procPrivateExtractIconsW     = modUser32.NewProc("PrivateExtractIconsW")
	procGetIconInfo              = modUser32.NewProc("GetIconInfo")
	procDestroyIcon              = modUser32.NewProc("DestroyIcon")
	procGetDC                    = modUser32.NewProc("GetDC")
	procReleaseDC                = modUser32.NewProc("ReleaseDC")
	procAllowSetForegroundWindow = modUser32.NewProc("AllowSetForegroundWindow")

	procShellExecuteW  = modShell32.NewProc("ShellExecuteW")
	procSHGetFileInfoW = modShell32.NewProc("SHGetFileInfoW")

	procGetObjectW   = modGdi32.NewProc("GetObjectW")
	procGetDIBits    = modGdi32.NewProc("GetDIBits")
	procDeleteObject = modGdi32.NewProc("DeleteObject")

	procExpandEnvironmentStringsW = modKernel32.NewProc("ExpandEnvironmentStringsW")
)

const (
	winSWShowNormal  = 1
	winASFWAny       = 0xFFFFFFFF
	winSHGFIIcon     = 0x000000100
	winSHGFILarge    = 0x000000000
	winDIBRGBColors  = 0
	winBIRGB         = 0
)

type winIconInfo struct {
	FIcon    uint32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

type winBitmap struct {
	BmType       int32
	BmWidth      int32
	BmHeight     int32
	BmWidthBytes int32
	BmPlanes     uint16
	BmBitsPixel  uint16
	BmBits       uintptr
}

type winBitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type winSHFileInfoW struct {
	HIcon         uintptr
	IIcon         int32
	DwAttributes  uint32
	SzDisplayName [260]uint16
	SzTypeName    [80]uint16
}

func expandWindowsEnv(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || !strings.Contains(s, "%") {
		return s
	}
	src, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return s
	}
	buf := make([]uint16, 1024)
	n, _, _ := procExpandEnvironmentStringsW.Call(
		uintptr(unsafe.Pointer(src)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if n == 0 || int(n) > len(buf) {
		return s
	}
	return windows.UTF16ToString(buf[:n])
}

// resolveLNKFallback 当纯 Go MS-SHLLINK 解析未拿到 LocalBasePath（如 MSI / IDList-only 快捷方式）
// 时，通过 Windows WScript.Shell COM 解析。
func resolveLNKFallback(ctx context.Context, filename string, data []byte, localPath string) (*ParsedShortcut, error) {
	path := localPath
	if path == "" {
		tmp, err := os.CreateTemp("", "aranea-shortcut-*.lnk")
		if err != nil {
			return nil, ErrAppShortcutParse
		}
		path = tmp.Name()
		_, werr := tmp.Write(data)
		_ = tmp.Close()
		defer os.Remove(path)
		if werr != nil {
			return nil, ErrAppShortcutParse
		}
	}

	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	script := `
$ErrorActionPreference = 'Stop'
$ws = New-Object -ComObject WScript.Shell
$sc = $ws.CreateShortcut($env:ARANEA_LNK_PATH)
[PSCustomObject]@{
  TargetPath = [string]$sc.TargetPath
  Arguments = [string]$sc.Arguments
  WorkingDirectory = [string]$sc.WorkingDirectory
  IconLocation = [string]$sc.IconLocation
  Description = [string]$sc.Description
} | ConvertTo-Json -Compress
`
	cmd := exec.CommandContext(cctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "ARANEA_LNK_PATH="+path)
	out, err := cmd.Output()
	if err != nil {
		return nil, ErrAppShortcutParse
	}
	var payload struct {
		TargetPath       string `json:"TargetPath"`
		Arguments        string `json:"Arguments"`
		WorkingDirectory string `json:"WorkingDirectory"`
		IconLocation     string `json:"IconLocation"`
		Description      string `json:"Description"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &payload); err != nil {
		return nil, ErrAppShortcutParse
	}
	name := ShortcutDisplayName(filename)
	if name == "" {
		name = strings.TrimSpace(payload.Description)
	}
	return &ParsedShortcut{
		Name:         name,
		TargetPath:   expandWindowsEnv(payload.TargetPath),
		LaunchArgs:   strings.TrimSpace(payload.Arguments),
		WorkingDir:   expandWindowsEnv(payload.WorkingDirectory),
		IconLocation: expandWindowsEnv(payload.IconLocation),
	}, nil
}

// resolveDesktopExeByName 当浏览器拖入 .exe（未提供完整路径）时，依次在桌面/开始菜单快捷方式、
// Windows App Paths 注册表与 PATH 中定位真实安装路径。
func resolveDesktopExeByName(filename string) (*ParsedShortcut, error) {
	base := filepath.Base(strings.TrimSpace(filename))
	if base == "" {
		return nil, ErrAppShortcutParse
	}
	lowerBase := strings.ToLower(base)
	stem := strings.ToLower(ShortcutDisplayName(base))

	// 1. 扫描桌面与开始菜单 .lnk，优先匹配指向同一可执行文件或同名快捷方式
	for _, sc := range scanLocalShortcutEntries() {
		if sc.TargetPath != "" && strings.EqualFold(filepath.Base(sc.TargetPath), base) {
			return &ParsedShortcut{
				Name:         sc.Name,
				TargetPath:   sc.TargetPath,
				LaunchArgs:   sc.LaunchArgs,
				WorkingDir:   sc.WorkingDir,
				IconLocation: sc.IconLocation,
			}, nil
		}
		if strings.EqualFold(sc.Name, stem) && sc.TargetPath != "" {
			return &ParsedShortcut{
				Name:         sc.Name,
				TargetPath:   sc.TargetPath,
				LaunchArgs:   sc.LaunchArgs,
				WorkingDir:   sc.WorkingDir,
				IconLocation: sc.IconLocation,
			}, nil
		}
	}

	// 2. 查询 Windows Registry App Paths（HKCU + HKLM）
	subKey := `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\` + base
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		if k, err := registry.OpenKey(root, subKey, registry.QUERY_VALUE); err == nil {
			val, _, gerr := k.GetStringValue("")
			_ = k.Close()
			if gerr == nil && strings.TrimSpace(val) != "" {
				resolved := expandWindowsEnv(strings.Trim(strings.TrimSpace(val), `"`))
				if resolved != "" {
					return &ParsedShortcut{
						Name:       ShortcutDisplayName(base),
						TargetPath: resolved,
					}, nil
				}
			}
		}
	}

	// 3. PATH 兜底（如 notepad.exe / calc.exe / wt.exe）
	if strings.HasSuffix(lowerBase, ".exe") || strings.HasSuffix(lowerBase, ".cmd") || strings.HasSuffix(lowerBase, ".bat") {
		if p, err := exec.LookPath(base); err == nil && p != "" {
			return &ParsedShortcut{
				Name:       ShortcutDisplayName(base),
				TargetPath: p,
			}, nil
		}
	}
	return nil, ErrAppShortcutParse
}

// extractDesktopIconPNG 从 Windows 图标位置（iconLocation，形如 "C:\...\app.exe,0"）
// 或可执行文件路径中提取高清 PNG（优先 64x64 → 48x48 → 32x32），返回 data:image/png;base64,...。
func extractDesktopIconPNG(iconLocation, targetPath string) string {
	type iconSource struct {
		path  string
		index int
	}
	var sources []iconSource

	if loc := strings.TrimSpace(iconLocation); loc != "" {
		p, idx := parseIconLocation(loc)
		p = expandWindowsEnv(p)
		if p != "" {
			sources = append(sources, iconSource{path: p, index: idx})
		}
	}
	if tp := expandWindowsEnv(targetPath); tp != "" {
		sources = append(sources, iconSource{path: tp, index: 0})
	}

	for _, src := range sources {
		if src.path == "" {
			continue
		}
		if _, err := os.Stat(src.path); err != nil {
			continue
		}
		// 如果直接指向 PNG/WebP/SVG 图片文件，直接读取
		ext := strings.ToLower(filepath.Ext(src.path))
		if ext == ".png" || ext == ".webp" || ext == ".svg" || ext == ".jpg" || ext == ".jpeg" {
			if raw, err := os.ReadFile(src.path); err == nil && len(raw) <= maxFaviconRawBytes {
				if mime := detectImageMIME(raw, ""); mime != "" {
					return encodeImageDataURI(raw, mime)
				}
			}
		}
		// 通过 Win32 PrivateExtractIconsW 提取 64x64 / 48x48 / 32x32
		for _, size := range []uint32{64, 48, 32} {
			if hIcon := privateExtractIcon(src.path, src.index, size); hIcon != 0 {
				dataURI := hIconToPNGDataURI(hIcon)
				_, _, _ = procDestroyIcon.Call(hIcon)
				if dataURI != "" {
					return dataURI
				}
			}
		}
		// 回退 SHGetFileInfoW（系统关联图标，如目录/文档/特殊快捷方式）
		if hIcon := shGetLargeIcon(src.path); hIcon != 0 {
			dataURI := hIconToPNGDataURI(hIcon)
			_, _, _ = procDestroyIcon.Call(hIcon)
			if dataURI != "" {
				return dataURI
			}
		}
	}
	return ""
}

func parseIconLocation(raw string) (string, int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0
	}
	idx := 0
	if comma := strings.LastIndex(s, ","); comma > 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(s[comma+1:])); err == nil {
			idx = n
			s = strings.TrimSpace(s[:comma])
		}
	}
	s = strings.Trim(s, `"`)
	return s, idx
}

func privateExtractIcon(path string, index int, size uint32) uintptr {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	var hIcon uintptr
	var iconID uint32
	ret, _, _ := procPrivateExtractIconsW.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(int32(index)),
		uintptr(size),
		uintptr(size),
		uintptr(unsafe.Pointer(&hIcon)),
		uintptr(unsafe.Pointer(&iconID)),
		1,
		0,
	)
	if ret == 0 || ret == 0xFFFFFFFF || hIcon == 0 {
		return 0
	}
	return hIcon
}

func shGetLargeIcon(path string) uintptr {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	var info winSHFileInfoW
	ret, _, _ := procSHGetFileInfoW.Call(
		uintptr(unsafe.Pointer(p)),
		0,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
		winSHGFIIcon|winSHGFILarge,
	)
	if ret == 0 {
		return 0
	}
	return info.HIcon
}

func hIconToPNGDataURI(hIcon uintptr) string {
	var ii winIconInfo
	ok, _, _ := procGetIconInfo.Call(hIcon, uintptr(unsafe.Pointer(&ii)))
	if ok == 0 {
		return ""
	}
	if ii.HbmColor != 0 {
		defer procDeleteObject.Call(ii.HbmColor)
	}
	if ii.HbmMask != 0 {
		defer procDeleteObject.Call(ii.HbmMask)
	}
	if ii.HbmColor == 0 {
		return ""
	}

	var bm winBitmap
	if r, _, _ := procGetObjectW.Call(ii.HbmColor, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 {
		return ""
	}
	w, h := int(bm.BmWidth), int(bm.BmHeight)
	if w <= 0 || h <= 0 || w > 512 || h > 512 {
		return ""
	}

	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return ""
	}
	defer procReleaseDC.Call(0, hdc)

	colorPixels := make([]byte, w*h*4)
	bih := winBitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(winBitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(h), // top-down
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: winBIRGB,
	}
	lines, _, _ := procGetDIBits.Call(
		hdc,
		ii.HbmColor,
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(&colorPixels[0])),
		uintptr(unsafe.Pointer(&bih)),
		winDIBRGBColors,
	)
	if lines == 0 {
		return ""
	}

	// 检查是否带真实 Alpha 通道；若全 0 则用 HbmMask 合成透明度（兼容旧版图标）
	hasAlpha := false
	for i := 3; i < len(colorPixels); i += 4 {
		if colorPixels[i] != 0 {
			hasAlpha = true
			break
		}
	}

	var maskPixels []byte
	if !hasAlpha && ii.HbmMask != 0 {
		maskPixels = make([]byte, w*h*4)
		maskBih := bih
		mlines, _, _ := procGetDIBits.Call(
			hdc,
			ii.HbmMask,
			0,
			uintptr(h),
			uintptr(unsafe.Pointer(&maskPixels[0])),
			uintptr(unsafe.Pointer(&maskBih)),
			winDIBRGBColors,
		)
		if mlines == 0 {
			maskPixels = nil
		}
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		off := i * 4
		b := colorPixels[off+0]
		g := colorPixels[off+1]
		r := colorPixels[off+2]
		a := colorPixels[off+3]
		if !hasAlpha {
			if maskPixels != nil && maskPixels[off] != 0 {
				a = 0
			} else {
				a = 255
			}
		}
		img.Pix[off+0] = r
		img.Pix[off+1] = g
		img.Pix[off+2] = b
		img.Pix[off+3] = a
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return ""
	}
	if buf.Len() > maxFaviconRawBytes {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// launchDesktopApp 在 Windows 宿主机快速拉起桌面应用窗口（ShellExecuteW + AllowSetForegroundWindow）。
func launchDesktopApp(targetPath, launchArgs, workingDir string) error {
	target := expandWindowsEnv(strings.TrimSpace(targetPath))
	if target == "" {
		return ErrAppTargetRequired
	}
	dir := expandWindowsEnv(strings.TrimSpace(workingDir))
	if dir == "" {
		if st, err := os.Stat(target); err == nil && !st.IsDir() {
			dir = filepath.Dir(target)
		}
	}

	verbPtr, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return ErrAppLaunchFailed
	}
	filePtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return ErrAppLaunchFailed
	}
	var argsPtr *uint16
	if strings.TrimSpace(launchArgs) != "" {
		argsPtr, err = windows.UTF16PtrFromString(strings.TrimSpace(launchArgs))
		if err != nil {
			return ErrAppLaunchFailed
		}
	}
	var dirPtr *uint16
	if dir != "" {
		dirPtr, err = windows.UTF16PtrFromString(dir)
		if err != nil {
			return ErrAppLaunchFailed
		}
	}

	// 允许被拉起的应用窗口直接置前，避免只在任务栏闪烁
	_, _, _ = procAllowSetForegroundWindow.Call(uintptr(winASFWAny))

	ret, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(filePtr)),
		uintptr(unsafe.Pointer(argsPtr)),
		uintptr(unsafe.Pointer(dirPtr)),
		winSWShowNormal,
	)
	if ret <= 32 {
		return fmt.Errorf("%w (ShellExecuteW code %d)", ErrAppLaunchFailed, ret)
	}
	return nil
}

type scannedShortcut struct {
	LocalShortcut
	LaunchArgs   string
	WorkingDir   string
	IconLocation string
}

func scanLocalShortcutEntries() []scannedShortcut {
	type rootDef struct {
		dir    string
		source string
	}
	roots := []rootDef{
		{dir: expandWindowsEnv(`%USERPROFILE%\Desktop`), source: "desktop"},
		{dir: expandWindowsEnv(`%PUBLIC%\Desktop`), source: "desktop"},
		{dir: expandWindowsEnv(`%APPDATA%\Microsoft\Windows\Start Menu\Programs`), source: "start_menu"},
		{dir: expandWindowsEnv(`%PROGRAMDATA%\Microsoft\Windows\Start Menu\Programs`), source: "start_menu"},
	}

	seen := make(map[string]struct{})
	out := make([]scannedShortcut, 0, 64)

	for _, root := range roots {
		if root.dir == "" {
			continue
		}
		if _, err := os.Stat(root.dir); err != nil {
			continue
		}
		baseDepth := strings.Count(filepath.Clean(root.dir), string(os.PathSeparator))
		_ = filepath.WalkDir(root.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				depth := strings.Count(filepath.Clean(path), string(os.PathSeparator)) - baseDepth
				if depth > 3 {
					return filepath.SkipDir
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != ".lnk" && ext != ".url" {
				return nil
			}
			name := ShortcutDisplayName(d.Name())
			if name == "" || isNoiseShortcutName(name) {
				return nil
			}
			key := strings.ToLower(name)
			if _, dup := seen[key]; dup {
				return nil
			}

			var entry scannedShortcut
			entry.Name = name
			entry.ShortcutPath = path
			entry.Source = root.source

			if raw, rerr := os.ReadFile(path); rerr == nil && len(raw) <= 1<<20 {
				if ext == ".lnk" {
					if parsed, perr := ParseLNK(d.Name(), raw); perr == nil {
						entry.TargetPath = expandWindowsEnv(parsed.TargetPath)
						entry.LaunchArgs = parsed.LaunchArgs
						entry.WorkingDir = expandWindowsEnv(parsed.WorkingDir)
						entry.IconLocation = expandWindowsEnv(parsed.IconLocation)
					}
				} else if ext == ".url" {
					if parsed, perr := ParseURLShortcut(d.Name(), raw); perr == nil {
						entry.TargetPath = parsed.URL
					}
				}
			}
			seen[key] = struct{}{}
			out = append(out, entry)
			return nil
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source == "desktop"
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func isNoiseShortcutName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, kw := range []string{"uninstall", "卸载", "readme", "release notes", "website", "documentation", "manual", "help"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func listLocalShortcuts() ([]LocalShortcut, error) {
	entries := scanLocalShortcutEntries()
	out := make([]LocalShortcut, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.LocalShortcut)
	}
	return out, nil
}
