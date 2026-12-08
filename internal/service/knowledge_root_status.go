package service

import (
	"os"
	"strings"
)

// collectionRootUnavailable reports whether a local-folder library's root path
// is set but unreachable from this process (B4: e.g. the backend runs in a
// container that does not mount the host folder). Empty root (team / legacy
// libraries) is never "unavailable".
func collectionRootUnavailable(rootPath string) bool {
	rootPath = strings.TrimSpace(rootPath)
	if rootPath == "" {
		return false
	}
	info, err := os.Stat(rootPath)
	return err != nil || !info.IsDir()
}
