package knowledge

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// VaultPathMapping 表示一条「宿主机路径前缀 ↔ 进程内路径前缀」映射（A1）。
// 容器部署下，数据库里存的是宿主机路径（如 E:\teamwork\docs），
// 进程内通过本映射解析为容器内挂载点（如 /vaults/teamwork-docs）。
type VaultPathMapping struct {
	HostPrefix      string
	ContainerPrefix string
}

var (
	vaultPathMapMu       sync.RWMutex
	vaultPathMapOverride []VaultPathMapping // 测试或显式注册覆盖
	vaultPathMapHasOver  bool
)

// SetVaultPathMappings 显式设置路径映射（测试或启动配置注入）。传 nil 恢复读取环境变量。
func SetVaultPathMappings(mappings []VaultPathMapping) {
	vaultPathMapMu.Lock()
	defer vaultPathMapMu.Unlock()
	if mappings == nil {
		vaultPathMapOverride = nil
		vaultPathMapHasOver = false
		return
	}
	cp := make([]VaultPathMapping, len(mappings))
	copy(cp, mappings)
	vaultPathMapOverride = cp
	vaultPathMapHasOver = true
}

// ParseVaultPathMappings 解析环境变量 ARANEA_VAULT_PATH_MAPS。
// 格式：host1=container1;host2=container2（支持分号或逗号分隔）。
func ParseVaultPathMappings(raw string) []VaultPathMapping {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	sep := ";"
	if !strings.Contains(raw, ";") && strings.Contains(raw, ",") {
		sep = ","
	}
	parts := strings.Split(raw, sep)
	out := make([]VaultPathMapping, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		idx := strings.Index(p, "=")
		if idx <= 0 || idx == len(p)-1 {
			continue
		}
		host := normalizeMapPrefix(p[:idx])
		cont := strings.TrimSpace(p[idx+1:])
		if host == "" || cont == "" {
			continue
		}
		out = append(out, VaultPathMapping{
			HostPrefix:      host,
			ContainerPrefix: cont,
		})
	}
	return out
}

func currentVaultPathMappings() []VaultPathMapping {
	vaultPathMapMu.RLock()
	if vaultPathMapHasOver {
		cp := make([]VaultPathMapping, len(vaultPathMapOverride))
		copy(cp, vaultPathMapOverride)
		vaultPathMapMu.RUnlock()
		return cp
	}
	vaultPathMapMu.RUnlock()
	return ParseVaultPathMappings(os.Getenv("ARANEA_VAULT_PATH_MAPS"))
}

func normalizeMapPrefix(p string) string {
	p = strings.TrimSpace(p)
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimRight(p, "/")
	return p
}

// ResolveVaultRoot 把配置/数据库中的 root_path 映射为当前进程可访问的路径（A1）。
// 规则：
//  1. 按前缀最长优先匹配 ARANEA_VAULT_PATH_MAPS（Windows 盘符前缀不区分大小写）。
//  2. 若无匹配，原样返回 rootPath。
func ResolveVaultRoot(rootPath string) (string, bool) {
	trimmed := strings.TrimSpace(rootPath)
	if trimmed == "" {
		return "", false
	}
	mappings := currentVaultPathMappings()
	if len(mappings) == 0 {
		return trimmed, false
	}
	normInput := normalizeMapPrefix(trimmed)
	normInputLower := strings.ToLower(normInput)

	bestIdx := -1
	bestLen := -1
	for i, m := range mappings {
		hp := normalizeMapPrefix(m.HostPrefix)
		if hp == "" {
			continue
		}
		hpLower := strings.ToLower(hp)
		if normInputLower == hpLower || strings.HasPrefix(normInputLower, hpLower+"/") {
			if len(hp) > bestLen {
				bestLen = len(hp)
				bestIdx = i
			}
		}
	}
	if bestIdx < 0 {
		return trimmed, false
	}
	m := mappings[bestIdx]
	rel := strings.TrimPrefix(normInput[bestLen:], "/")
	base := strings.TrimRight(strings.ReplaceAll(m.ContainerPrefix, "\\", "/"), "/")
	if rel == "" {
		return filepath.FromSlash(base), true
	}
	return filepath.FromSlash(base + "/" + rel), true
}

// DiagnoseVaultRoot 检查解析后的库目录在当前进程是否可达，不可达时返回可读原因与建议。
func DiagnoseVaultRoot(rootPath string) (effectivePath string, reachable bool, reason string) {
	effectivePath, mapped := ResolveVaultRoot(rootPath)
	if effectivePath == "" {
		return "", false, "未配置本地库根目录"
	}
	info, err := os.Stat(effectivePath)
	if err == nil {
		if !info.IsDir() {
			return effectivePath, false, fmt.Sprintf("路径 %q 不是目录", effectivePath)
		}
		return effectivePath, true, ""
	}
	if os.IsNotExist(err) {
		if mapped {
			return effectivePath, false, fmt.Sprintf("当前部署方式下无法访问已映射目录 %q（原路径 %q）：请检查容器卷挂载", effectivePath, rootPath)
		}
		return effectivePath, false, fmt.Sprintf("当前部署方式下无法访问宿主机目录 %q：请在 docker-compose 中挂载该目录并配置 ARANEA_VAULT_PATH_MAPS", rootPath)
	}
	return effectivePath, false, fmt.Sprintf("无法访问目录 %q：%v", effectivePath, err)
}
