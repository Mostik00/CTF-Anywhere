// Package guest defines the shared resource policy for the two VM slots.
package guest

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
)

type Resources struct {
	CPU int
	RAM int // MiB
}

func (r Resources) Fits(limit Resources) bool {
	return r.CPU >= 1 && r.CPU <= limit.CPU && r.RAM >= 256 && r.RAM <= limit.RAM && r.RAM%128 == 0
}

// HostLimit is a sizing guard, not a measurement of available RAM. Budget
// 2 GiB for Linux, the portal and workspaces, plus 512 MiB per VM worker
// for emulation, display and temporary writes.
func HostLimit() Resources {
	limit := Resources{CPU: min(2, runtime.NumCPU()), RAM: 2048}
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		var kb int64
		if _, err := fmt.Sscanf(string(data), "MemTotal: %d kB", &kb); err == nil {
			limit.RAM = max(0, min(limit.RAM, (int(kb/1024)-2048)/2-512)) / 128 * 128
		}
	}
	return limit
}

// WorkerLimit also accounts for stricter container settings on cgroup v2.
func WorkerLimit() Resources {
	limit := HostLimit()
	if data, err := os.ReadFile("/sys/fs/cgroup/memory.max"); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64); err == nil {
			limit.RAM = min(limit.RAM, int(n>>20)-512)
		}
	}
	if data, err := os.ReadFile("/sys/fs/cgroup/cpu.max"); err == nil {
		var quota, period int
		if _, err := fmt.Sscan(string(data), &quota, &period); err == nil && period > 0 {
			limit.CPU = min(limit.CPU, quota/period)
		}
	}
	return limit
}
