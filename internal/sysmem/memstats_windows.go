//go:build windows

package sysmem

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	processCommandLineInformation = 60
	statusInfoLengthMismatch      = 0xC0000004
	statusBufferTooSmall          = 0xC0000023
	statusBufferOverflow          = 0x80000005
)

var (
	modKernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procGetProcessMemoryInfo     = modKernel32.NewProc("K32GetProcessMemoryInfo")
	modNtdll                     = windows.NewLazySystemDLL("ntdll.dll")
	procNtQueryInformationProc   = modNtdll.NewProc("NtQueryInformationProcess")
)

type ntUnicodeString struct {
	Length        uint16
	MaximumLength uint16
	Buffer        *uint16
}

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
// WebView2 processes (including brokered/detached msedgewebview2.exe trees belonging to AzurSQL
// or storing their profile under matchDirs) without double-counting shared DLL pages.
func SampleProcessTreeMemory(matchDirs ...string) MemoryUsage {
	rootPID := uint32(os.Getpid())
	parentOf, webViewPIDs := snapshotProcesses()

	exeBaseName := ""
	if exePath, err := os.Executable(); err == nil && exePath != "" {
		exeBaseName = filepath.Base(exePath)
	} else if len(os.Args) > 0 && os.Args[0] != "" {
		exeBaseName = filepath.Base(os.Args[0])
	}

	directTree := CollectProcessTree(rootPID, parentOf)
	inDirect := make(map[uint32]bool, len(directTree))
	for _, pid := range directTree {
		inDirect[pid] = true
	}

	var extraRoots []uint32
	for _, wvPID := range webViewPIDs {
		if inDirect[wvPID] {
			continue
		}
		cmdLine := readProcessCommandLine(wvPID)
		if MatchesWebViewCommandLine(cmdLine, exeBaseName, matchDirs) {
			extraRoots = append(extraRoots, wvPID)
		}
	}

	tree := CollectProcessForest(rootPID, extraRoots, parentOf)

	var usage MemoryUsage
	for idx, pid := range tree {
		mem := readProcessMemoryBytes(pid)
		if idx == 0 {
			usage.AppBytes = mem
			continue
		}
		if mem > 0 {
			usage.WebViewBytes += mem
		}
		usage.WebViewProcesses++
	}

	if usage.AppBytes == 0 {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		usage.AppBytes = ms.Sys
	}
	usage.TotalBytes = usage.AppBytes + usage.WebViewBytes
	return usage
}

func snapshotProcesses() (map[uint32]uint32, []uint32) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, nil
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil, nil
	}

	parentOf := make(map[uint32]uint32, 256)
	var webViewPIDs []uint32
	for {
		parentOf[pe.ProcessID] = pe.ParentProcessID
		exeName := windows.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(exeName, "msedgewebview2.exe") {
			webViewPIDs = append(webViewPIDs, pe.ProcessID)
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return parentOf, webViewPIDs
}

func readProcessCommandLine(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)

	buf := make([]byte, 4096)
	var retLen uint32
	status, _, _ := procNtQueryInformationProc.Call(
		uintptr(h),
		processCommandLineInformation,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if (status == statusInfoLengthMismatch || status == statusBufferTooSmall || status == statusBufferOverflow) &&
		retLen > uint32(len(buf)) && retLen <= 256*1024 {
		buf = make([]byte, retLen+64)
		status, _, _ = procNtQueryInformationProc.Call(
			uintptr(h),
			processCommandLineInformation,
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			uintptr(unsafe.Pointer(&retLen)),
		)
	}
	if status != 0 || len(buf) < int(unsafe.Sizeof(ntUnicodeString{})) {
		return ""
	}

	us := (*ntUnicodeString)(unsafe.Pointer(&buf[0]))
	if us.Buffer == nil || us.Length < 2 {
		return ""
	}
	baseAddr := uintptr(unsafe.Pointer(&buf[0]))
	bufEnd := baseAddr + uintptr(len(buf))
	strStart := uintptr(unsafe.Pointer(us.Buffer))
	strEnd := strStart + uintptr(us.Length)
	if strStart < baseAddr || strEnd > bufEnd {
		return ""
	}
	units := int(us.Length / 2)
	return string(utf16.Decode(unsafe.Slice(us.Buffer, units)))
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
