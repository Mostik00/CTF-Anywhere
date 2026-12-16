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

const workerOverhead = 512 // MiB per VM for emulation, display and writes

// FixedRAM includes both workers' overhead but excludes guest RAM. Practice
// reserves 1536 MiB for Linux, Docker, the portal, boards and both gateways.
// Conversion and play never overlap. Keep the legacy allowance unchanged.
func FixedRAM(practice bool) int {
	platform := 2048
	if practice {
		platform = 1536
	}
	return platform + 2*workerOverhead
}

func hostLimit(practice bool, memoryMiB, cpus int) Resources {
	if practice {
		cpus /= 2 // two equal slots, even when only one team has joined
	}
	ram := max(0, memoryMiB-FixedRAM(practice)) / 2
	return Resources{CPU: min(2, cpus), RAM: min(2048, ram/128*128)}
}

// HostLimit uses total Linux memory. It cannot predict free RAM under load.
func HostLimit(practice bool) Resources {
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		var kb int64
		if _, err := fmt.Sscanf(string(data), "MemTotal: %d kB", &kb); err == nil {
			return hostLimit(practice, int(kb/1024), runtime.NumCPU())
		}
	}
	if practice {
		return Resources{}
	}
	return Resources{CPU: min(2, runtime.NumCPU()), RAM: 2048}
}

// WorkerLimit also accounts for stricter container settings on cgroup v2.
func WorkerLimit() Resources {
	limit := HostLimit(os.Getenv("CTF_NETWORK") == "1")
	if data, err := os.ReadFile("/sys/fs/cgroup/memory.max"); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64); err == nil {
			limit.RAM = max(0, min(limit.RAM, int(n>>20)-workerOverhead))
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
