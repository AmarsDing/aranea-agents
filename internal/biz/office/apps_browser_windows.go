//go:build windows

package office

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// findHostBrowser 在 Windows 宿主机定位 Chrome 或 Microsoft Edge 可执行文件。
func findHostBrowser() string {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
	}
	for _, p := range candidates {
		if p != "" {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	for _, name := range []string{"chrome.exe", "msedge.exe"} {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			return p
		}
	}
	return ""
}

// startBrowserDetached 独立进程拉起可见浏览器窗口并允许置前。
func startBrowserDetached(browserPath string, args []string) error {
	_, _, _ = procAllowSetForegroundWindow.Call(uintptr(winASFWAny))
	cmd := exec.Command(browserPath, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x00000200, // CREATE_NEW_PROCESS_GROUP
	}
	return cmd.Start()
}
