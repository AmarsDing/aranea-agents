package service

import (
	"strings"

	bizknowledge "aranea-agents/internal/biz/knowledge"
)

// collectionRootUnavailable reports whether a local-folder library's root path
// is set but unreachable from this process (e.g. the backend runs in a
// container that does not mount the host folder). The check goes through the
// same host→container path mapping (ARANEA_VAULT_PATH_MAPS) as vault sync, so a
// mounted library is not reported unavailable just because its stored path is
// a Windows host path. Empty root (team / legacy libraries) is never
// "unavailable".
func collectionRootUnavailable(rootPath string) bool {
	if strings.TrimSpace(rootPath) == "" {
		return false
	}
	_, reachable, _ := bizknowledge.DiagnoseVaultRoot(rootPath)
	return !reachable
}
