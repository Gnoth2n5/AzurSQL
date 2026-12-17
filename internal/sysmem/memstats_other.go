//go:build !windows

package sysmem

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// SampleProcessTreeMemory measures RSS memory for the current process and any child processes via /proc.
func SampleProcessTreeMemory() MemoryUsage {
	rootPID := uint32(os.Getpid())
	parentOf, rssByPID := readProcTable()
	tree := CollectProcessTree(rootPID, parentOf)

	var usage MemoryUsage
	for idx, pid := range tree {
		rss := rssByPID[pid]
		if idx == 0 {
			usage.AppBytes = rss
			usage.ProcessCount++
			continue
		}
		if rss > 0 {
			usage.WebViewBytes += rss
		}
		usage.WebViewProcesses++
		usage.ProcessCount++
	}

	if usage.AppBytes == 0 {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		usage.AppBytes = ms.Sys
	}
	if usage.ProcessCount == 0 {
		usage.ProcessCount = 1
	}
	usage.TotalBytes = usage.AppBytes + usage.WebViewBytes
	return usage
}

func readProcTable() (map[uint32]uint32, map[uint32]uint64) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, nil
	}
	parentOf := make(map[uint32]uint32, len(entries))
	rssByPID := make(map[uint32]uint64, len(entries))

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid64, err := strconv.ParseUint(entry.Name(), 10, 32)
		if err != nil || pid64 == 0 {
			continue
		}
		pid := uint32(pid64)
		data, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "status"))
		if err != nil {
			continue
		}
		var ppid uint32
		var rssBytes uint64
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "PPid:") {
				val := strings.TrimSpace(strings.TrimPrefix(line, "PPid:"))
				if n, err := strconv.ParseUint(val, 10, 32); err == nil {
					ppid = uint32(n)
				}
			} else if strings.HasPrefix(line, "VmRSS:") {
				fields := strings.Fields(strings.TrimPrefix(line, "VmRSS:"))
				if len(fields) >= 1 {
					if kb, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
						rssBytes = kb * 1024
					}
				}
			}
		}
		parentOf[pid] = ppid
		rssByPID[pid] = rssBytes
	}
	return parentOf, rssByPID
}
