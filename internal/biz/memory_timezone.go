package biz

import (
	"os"
	"strings"
	"sync"
	"time"
	// The zone has to load on hosts without a tz database: the Windows host
	// binary and slim container images.
	_ "time/tzdata"
)

// DefaultMemoryTimezone is the zone memory dates use when none is
// configured. It matches the workspace deployment baseline (containers run
// with TZ=Asia/Shanghai).
const DefaultMemoryTimezone = "Asia/Shanghai"

var (
	memoryLocOnce sync.Once
	memoryLoc     *time.Location
)

// MemoryLocation is the zone for every user-facing memory date: the
// "Conversation date" given to fact extraction, "记于 …" on recalled facts,
// and evidence stamps with their spelled-out relative dates ("昨天[=…]").
// time.Local is the host's zone, which need not be the user's: on the
// Windows host it was US Eastern, so every conversation before 13:00
// Beijing time was dated the previous day. ARANEA_MEMORY_TZ wins, then TZ,
// then DefaultMemoryTimezone.
func MemoryLocation() *time.Location {
	memoryLocOnce.Do(func() {
		memoryLoc = resolveMemoryLocation(os.Getenv("ARANEA_MEMORY_TZ"), os.Getenv("TZ"))
	})
	return memoryLoc
}

func resolveMemoryLocation(names ...string) *time.Location {
	for _, name := range append(names, DefaultMemoryTimezone) {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
	}
	return time.Local
}
