//go:build windows

package sysmem

import (
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modKernel32               = windows.NewLazySystemDLL("kernel32.dll")
	procGetProcessMemoryInfo  = modKernel32.NewProc("K32GetProcessMemoryInfo")
)

type processMemoryCountersEx struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
	privateUsage               uintptr
}

type processMemoryCountersEx2 struct {
	processMemoryCountersEx
	privateWorkingSetSize uintptr
	sharedCommitUsage     uint64
}

// SampleProcessTreeMemory measures private memory for the AzurSQL Go process and all descendant
// WebView2 processes without double-counting shared DLL pages.
func SampleProcessTreeMemory() MemoryUsage {
	rootPID := uint32(os.Getpid())
	parentOf := snapshotParentPIDs()
	tree := CollectProcessTree(rootPID, parentOf)

	var usage MemoryUsage
	for idx, pid := range tree {
		mem := readProcessMemoryBytes(pid)
		if idx == 0 {
			usage.AppBytes = mem
			usage.ProcessCount++
			continue
		}
		if mem > 0 {
			usage.WebViewBytes += mem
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

func snapshotParentPIDs() map[uint32]uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil
	}

	parentOf := make(map[uint32]uint32, 256)
	for {
		parentOf[pe.ProcessID] = pe.ParentProcessID
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return parentOf
}

func readProcessMemoryBytes(pid uint32) uint64 {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, pid)
	if err != nil {
		h, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			return 0
		}
	}
	defer windows.CloseHandle(h)

	var pmc2 processMemoryCountersEx2
	pmc2.cb = uint32(unsafe.Sizeof(pmc2))
	r1, _, _ := procGetProcessMemoryInfo.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&pmc2)),
		uintptr(pmc2.cb),
	)
	if r1 != 0 {
		if pmc2.privateWorkingSetSize > 0 {
			return uint64(pmc2.privateWorkingSetSize)
		}
		if pmc2.privateUsage > 0 {
			return uint64(pmc2.privateUsage)
		}
		return uint64(pmc2.workingSetSize)
	}

	var pmc processMemoryCountersEx
	pmc.cb = uint32(unsafe.Sizeof(pmc))
	r1, _, _ = procGetProcessMemoryInfo.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&pmc)),
		uintptr(pmc.cb),
	)
	if r1 == 0 {
		return 0
	}
	if pmc.privateUsage > 0 {
		return uint64(pmc.privateUsage)
	}
	return uint64(pmc.workingSetSize)
}
