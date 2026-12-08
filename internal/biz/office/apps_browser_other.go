//go:build !windows

package office

import "os/exec"

func findHostBrowser() string {
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge"} {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			return p
		}
	}
	return ""
}

func startBrowserDetached(browserPath string, args []string) error {
	cmd := exec.Command(browserPath, args...)
	return cmd.Start()
}
