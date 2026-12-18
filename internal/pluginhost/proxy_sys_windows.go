//go:build windows

package pluginhost

import (
	"net/http"
	"net/url"
	"sync"
	"syscall"
	"unsafe"

	"azursql/internal/applog"
)

var (
	winhttpDLL                       = syscall.NewLazyDLL("winhttp.dll")
	procWinHttpGetIEProxyConfig      = winhttpDLL.NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	procWinHttpOpen                  = winhttpDLL.NewProc("WinHttpOpen")
	procWinHttpGetProxyForUrl        = winhttpDLL.NewProc("WinHttpGetProxyForUrl")
	procWinHttpCloseHandle           = winhttpDLL.NewProc("WinHttpCloseHandle")
	kernel32DLL                      = syscall.NewLazyDLL("kernel32.dll")
	procGlobalFree                   = kernel32DLL.NewProc("GlobalFree")
	logWinHTTPProxyOnce              sync.Once
	logWinHTTPPacWarnOnce            sync.Once
)

const (
	winhttpAccessTypeNoProxy        = 1
	winhttpAutoproxyAutoDetect      = 0x00000001
	winhttpAutoproxyConfigURL       = 0x00000002
	winhttpAutoDetectTypeDHCP       = 0x00000001
	winhttpAutoDetectTypeDNSA       = 0x00000002
)

type winhttpCurrentUserIEProxyConfig struct {
	fAutoDetect       int32
	lpszAutoConfigUrl *uint16
	lpszProxy         *uint16
	lpszProxyBypass   *uint16
}

type winhttpAutoProxyOptions struct {
	dwFlags                uint32
	dwAutoDetectFlags      uint32
	lpszAutoConfigUrl      *uint16
	lpvReserved            uintptr
	dwReserved             uint32
	fAutoLogonIfChallenged int32
}

type winhttpProxyInfo struct {
	dwAccessType    uint32
	lpszProxy       *uint16
	lpszProxyBypass *uint16
}

func globalFreeUTF16(ptr *uint16) {
	if ptr != nil {
		_, _, _ = procGlobalFree.Call(uintptr(unsafe.Pointer(ptr)))
	}
}

func utf16PtrToString(ptr *uint16) string {
	if ptr == nil {
		return ""
	}
	// Bounded scan so malformed pointers cannot loop forever.
	const maxLen = 16384
	slice := unsafe.Slice(ptr, maxLen)
	for i, v := range slice {
		if v == 0 {
			return syscall.UTF16ToString(slice[:i])
		}
	}
	return syscall.UTF16ToString(slice)
}

func systemProxyFunc(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	if u, err := http.ProxyFromEnvironment(req); u != nil || err != nil {
		return u, err
	}

	var ieCfg winhttpCurrentUserIEProxyConfig
	r1, _, err := procWinHttpGetIEProxyConfig.Call(uintptr(unsafe.Pointer(&ieCfg)))
	if r1 == 0 {
		logWinHTTPPacWarnOnce.Do(func() {
			applog.Warn("MINIWEB", "WinHttpGetIEProxyConfigForCurrentUser failed: %v", err)
		})
		return nil, nil
	}
	defer globalFreeUTF16(ieCfg.lpszAutoConfigUrl)
	defer globalFreeUTF16(ieCfg.lpszProxy)
	defer globalFreeUTF16(ieCfg.lpszProxyBypass)

	autoConfigURL := utf16PtrToString(ieCfg.lpszAutoConfigUrl)
	staticProxy := utf16PtrToString(ieCfg.lpszProxy)
	staticBypass := utf16PtrToString(ieCfg.lpszProxyBypass)

	// Prefer PAC / WPAD auto-proxy when configured in Windows Internet Options.
	if ieCfg.fAutoDetect != 0 || autoConfigURL != "" {
		if u, resolved := resolveWinHTTPAutoProxy(req.URL, ieCfg.fAutoDetect != 0, ieCfg.lpszAutoConfigUrl); resolved {
			return u, nil
		}
	}

	if staticProxy != "" && !shouldBypassProxy(req.URL, staticBypass) {
		if parsed := parseWindowsProxyString(staticProxy, req.URL.Scheme); parsed != "" {
			u, parseErr := url.Parse(parsed)
			if parseErr == nil {
				logWinHTTPProxyOnce.Do(func() {
					applog.Info("MINIWEB", "Using Windows static system proxy: %s", u.Host)
				})
				return u, nil
			}
		}
	}
	return nil, nil
}

func resolveWinHTTPAutoProxy(target *url.URL, autoDetect bool, pacURLPtr *uint16) (*url.URL, bool) {
	ua, _ := syscall.UTF16PtrFromString("AzurSQL/1.0")
	session, _, _ := procWinHttpOpen.Call(
		uintptr(unsafe.Pointer(ua)),
		winhttpAccessTypeNoProxy,
		0,
		0,
		0,
	)
	if session == 0 {
		return nil, false
	}
	defer procWinHttpCloseHandle.Call(session)

	targetPtr, err := syscall.UTF16PtrFromString(target.String())
	if err != nil {
		return nil, false
	}

	var opts winhttpAutoProxyOptions
	opts.fAutoLogonIfChallenged = 1
	if autoDetect {
		opts.dwFlags |= winhttpAutoproxyAutoDetect
		opts.dwAutoDetectFlags = winhttpAutoDetectTypeDHCP | winhttpAutoDetectTypeDNSA
	}
	if pacURLPtr != nil {
		opts.dwFlags |= winhttpAutoproxyConfigURL
		opts.lpszAutoConfigUrl = pacURLPtr
	}

	var info winhttpProxyInfo
	r1, _, callErr := procWinHttpGetProxyForUrl.Call(
		session,
		uintptr(unsafe.Pointer(targetPtr)),
		uintptr(unsafe.Pointer(&opts)),
		uintptr(unsafe.Pointer(&info)),
	)
	if r1 == 0 {
		logWinHTTPPacWarnOnce.Do(func() {
			applog.Warn("MINIWEB", "WinHttpGetProxyForUrl did not return a proxy (%v); falling back to static/direct", callErr)
		})
		return nil, false
	}
	defer globalFreeUTF16(info.lpszProxy)
	defer globalFreeUTF16(info.lpszProxyBypass)

	proxyStr := utf16PtrToString(info.lpszProxy)
	bypassStr := utf16PtrToString(info.lpszProxyBypass)
	if proxyStr == "" || shouldBypassProxy(target, bypassStr) {
		return nil, true
	}
	if parsed := parseWindowsProxyString(proxyStr, target.Scheme); parsed != "" {
		if u, parseErr := url.Parse(parsed); parseErr == nil {
			logWinHTTPProxyOnce.Do(func() {
				applog.Info("MINIWEB", "Resolved Windows PAC/WPAD proxy: %s", u.Host)
			})
			return u, true
		}
	}
	return nil, false
}
