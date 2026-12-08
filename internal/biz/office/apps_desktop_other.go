//go:build !windows

package office

import "context"

func expandWindowsEnv(raw string) string { return raw }

func resolveLNKFallback(_ context.Context, _ string, _ []byte, _ string) (*ParsedShortcut, error) {
	return nil, ErrAppShortcutParse
}

func resolveDesktopExeByName(_ string) (*ParsedShortcut, error) {
	return nil, ErrAppShortcutParse
}

func extractDesktopIconPNG(_, _ string) string {
	return ""
}

func launchDesktopApp(_, _, _ string) error {
	return ErrAppLaunchUnsupported
}

func listLocalShortcuts() ([]LocalShortcut, error) {
	return nil, nil
}
