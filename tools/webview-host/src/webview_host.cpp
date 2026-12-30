#ifndef UNICODE
#define UNICODE
#endif
#ifndef _UNICODE
#define _UNICODE
#endif
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif

#include <windows.h>
#include <objbase.h>
#include <shlobj.h>
#include <shlwapi.h>

#include <algorithm>
#include <atomic>
#include <cctype>
#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <cwchar>
#include <deque>
#include <io.h>
#include <fcntl.h>
#include <map>
#include <memory>
#include <mutex>
#include <string>
#include <thread>
#include <vector>

#include "WebView2.h"

#ifndef DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
#define DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 ((HANDLE)-4)
#endif

namespace {

constexpr UINT WM_HOST_CMD     = WM_APP + 1;
constexpr UINT_PTR TIMER_WATCH = 1001;
constexpr const wchar_t* HOST_CLASS  = L"AzurMiniWebNativeHost";
constexpr const wchar_t* POPUP_CLASS = L"AzurMiniWebExtPopup";

// ===== UTF-8 / UTF-16 helpers =====
std::wstring Utf8ToWide(const std::string& s) {
    if (s.empty()) return {};
    int n = MultiByteToWideChar(CP_UTF8, 0, s.data(), static_cast<int>(s.size()), nullptr, 0);
    if (n <= 0) return {};
    std::wstring out(static_cast<size_t>(n), L'\0');
    MultiByteToWideChar(CP_UTF8, 0, s.data(), static_cast<int>(s.size()), out.data(), n);
    return out;
}

std::string WideToUtf8(const std::wstring& w) {
    if (w.empty()) return {};
    int n = WideCharToMultiByte(CP_UTF8, 0, w.data(), static_cast<int>(w.size()), nullptr, 0, nullptr, nullptr);
    if (n <= 0) return {};
    std::string out(static_cast<size_t>(n), '\0');
    WideCharToMultiByte(CP_UTF8, 0, w.data(), static_cast<int>(w.size()), out.data(), n, nullptr, nullptr);
    return out;
}

std::string ToLowerAscii(std::string s) {
    std::transform(s.begin(), s.end(), s.begin(), [](unsigned char c) {
        return static_cast<char>(std::tolower(c));
    });
    return s;
}

// ===== Minimal JSON Parser / Writer =====
struct JsonVal {
    enum Type { Null, Bool, Num, Str, Arr, Obj } type = Null;
    bool b = false;
    double n = 0;
    std::string s;
    std::vector<JsonVal> arr;
    std::map<std::string, JsonVal> obj;

    const JsonVal* get(const std::string& k) const {
        if (type != Obj) return nullptr;
        auto it = obj.find(k);
        return it == obj.end() ? nullptr : &it->second;
    }
    std::string asStr(const std::string& def = "") const { return type == Str ? s : def; }
    bool asBool(bool def = false) const { return type == Bool ? b : def; }
    double asNum(double def = 0) const { return type == Num ? n : def; }
    int asInt(int def = 0) const { return type == Num ? static_cast<int>(std::llround(n)) : def; }
};

class JsonParser {
public:
    explicit JsonParser(const std::string& src) : src_(src) {}
    bool parse(JsonVal& out) {
        skipWs();
        if (!parseVal(out)) return false;
        skipWs();
        return pos_ == src_.size();
    }

private:
    void skipWs() {
        while (pos_ < src_.size() && static_cast<unsigned char>(src_[pos_]) <= ' ') ++pos_;
    }
    static void appendUtf8(std::string& out, uint32_t cp) {
        if (cp <= 0x7F) {
            out.push_back(static_cast<char>(cp));
        } else if (cp <= 0x7FF) {
            out.push_back(static_cast<char>(0xC0 | (cp >> 6)));
            out.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
        } else if (cp <= 0xFFFF) {
            out.push_back(static_cast<char>(0xE0 | (cp >> 12)));
            out.push_back(static_cast<char>(0x80 | ((cp >> 6) & 0x3F)));
            out.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
        } else {
            out.push_back(static_cast<char>(0xF0 | (cp >> 18)));
            out.push_back(static_cast<char>(0x80 | ((cp >> 12) & 0x3F)));
            out.push_back(static_cast<char>(0x80 | ((cp >> 6) & 0x3F)));
            out.push_back(static_cast<char>(0x80 | (cp & 0x3F)));
        }
    }
    bool parseHex4(uint32_t& out) {
        if (pos_ + 4 > src_.size()) return false;
        uint32_t v = 0;
        for (int i = 0; i < 4; ++i) {
            char c = src_[pos_++];
            v <<= 4;
            if (c >= '0' && c <= '9') v |= static_cast<uint32_t>(c - '0');
            else if (c >= 'a' && c <= 'f') v |= static_cast<uint32_t>(c - 'a' + 10);
            else if (c >= 'A' && c <= 'F') v |= static_cast<uint32_t>(c - 'A' + 10);
            else return false;
        }
        out = v;
        return true;
    }
    bool parseStr(std::string& out) {
        if (pos_ >= src_.size() || src_[pos_] != '"') return false;
        ++pos_;
        out.clear();
        while (pos_ < src_.size()) {
            char c = src_[pos_++];
            if (c == '"') return true;
            if (c == '\\') {
                if (pos_ >= src_.size()) return false;
                char e = src_[pos_++];
                switch (e) {
                    case '"': out.push_back('"'); break;
                    case '\\': out.push_back('\\'); break;
                    case '/': out.push_back('/'); break;
                    case 'b': out.push_back('\b'); break;
                    case 'f': out.push_back('\f'); break;
                    case 'n': out.push_back('\n'); break;
                    case 'r': out.push_back('\r'); break;
                    case 't': out.push_back('\t'); break;
                    case 'u': {
                        uint32_t cp = 0;
                        if (!parseHex4(cp)) return false;
                        if (cp >= 0xD800 && cp <= 0xDBFF && pos_ + 2 <= src_.size() && src_[pos_] == '\\' && src_[pos_ + 1] == 'u') {
                            pos_ += 2;
                            uint32_t lo = 0;
                            if (!parseHex4(lo)) return false;
                            if (lo >= 0xDC00 && lo <= 0xDFFF) {
                                cp = 0x10000 + (((cp - 0xD800) << 10) | (lo - 0xDC00));
                            }
                        }
                        appendUtf8(out, cp);
                        break;
                    }
                    default: out.push_back(e); break;
                }
            } else {
                out.push_back(c);
            }
        }
        return false;
    }
    bool parseNum(double& out) {
        size_t start = pos_;
        if (pos_ < src_.size() && src_[pos_] == '-') ++pos_;
        while (pos_ < src_.size() && std::isdigit(static_cast<unsigned char>(src_[pos_]))) ++pos_;
        if (pos_ < src_.size() && src_[pos_] == '.') {
            ++pos_;
            while (pos_ < src_.size() && std::isdigit(static_cast<unsigned char>(src_[pos_]))) ++pos_;
        }
        if (pos_ < src_.size() && (src_[pos_] == 'e' || src_[pos_] == 'E')) {
            ++pos_;
            if (pos_ < src_.size() && (src_[pos_] == '+' || src_[pos_] == '-')) ++pos_;
            while (pos_ < src_.size() && std::isdigit(static_cast<unsigned char>(src_[pos_]))) ++pos_;
        }
        if (pos_ == start) return false;
        char* endPtr = nullptr;
        std::string sub = src_.substr(start, pos_ - start);
        out = std::strtod(sub.c_str(), &endPtr);
        return endPtr != sub.c_str();
    }
    bool parseVal(JsonVal& out) {
        skipWs();
        if (pos_ >= src_.size()) return false;
        char c = src_[pos_];
        if (c == '"') {
            out.type = JsonVal::Str;
            return parseStr(out.s);
        }
        if (c == '{') {
            ++pos_;
            out.type = JsonVal::Obj;
            skipWs();
            if (pos_ < src_.size() && src_[pos_] == '}') { ++pos_; return true; }
            while (pos_ < src_.size()) {
                skipWs();
                std::string k;
                if (!parseStr(k)) return false;
                skipWs();
                if (pos_ >= src_.size() || src_[pos_] != ':') return false;
                ++pos_;
                JsonVal v;
                if (!parseVal(v)) return false;
                out.obj[k] = std::move(v);
                skipWs();
                if (pos_ < src_.size() && src_[pos_] == ',') { ++pos_; continue; }
                if (pos_ < src_.size() && src_[pos_] == '}') { ++pos_; return true; }
                return false;
            }
            return false;
        }
        if (c == '[') {
            ++pos_;
            out.type = JsonVal::Arr;
            skipWs();
            if (pos_ < src_.size() && src_[pos_] == ']') { ++pos_; return true; }
            while (pos_ < src_.size()) {
                JsonVal v;
                if (!parseVal(v)) return false;
                out.arr.push_back(std::move(v));
                skipWs();
                if (pos_ < src_.size() && src_[pos_] == ',') { ++pos_; continue; }
                if (pos_ < src_.size() && src_[pos_] == ']') { ++pos_; return true; }
                return false;
            }
            return false;
        }
        if (src_.compare(pos_, 4, "true") == 0) { pos_ += 4; out.type = JsonVal::Bool; out.b = true; return true; }
        if (src_.compare(pos_, 5, "false") == 0) { pos_ += 5; out.type = JsonVal::Bool; out.b = false; return true; }
        if (src_.compare(pos_, 4, "null") == 0) { pos_ += 4; out.type = JsonVal::Null; return true; }
        out.type = JsonVal::Num;
        return parseNum(out.n);
    }

    const std::string& src_;
    size_t pos_ = 0;
};

std::string JsonEsc(const std::string& s) {
    std::string out;
    out.reserve(s.size() + 4);
    out.push_back('"');
    for (unsigned char c : s) {
        switch (c) {
            case '"': out += "\\\""; break;
            case '\\': out += "\\\\"; break;
            case '\b': out += "\\b"; break;
            case '\f': out += "\\f"; break;
            case '\n': out += "\\n"; break;
            case '\r': out += "\\r"; break;
            case '\t': out += "\\t"; break;
            default:
                if (c < 0x20) {
                    char buf[8];
                    std::snprintf(buf, sizeof(buf), "\\u%04x", c);
                    out += buf;
                } else {
                    out.push_back(static_cast<char>(c));
                }
                break;
        }
    }
    out.push_back('"');
    return out;
}

std::mutex g_outMu;
void EmitJsonLine(const std::string& json) {
    std::lock_guard<std::mutex> lk(g_outMu);
    std::fwrite(json.data(), 1, json.size(), stdout);
    std::fputc('\n', stdout);
    std::fflush(stdout);
}

void EmitError(const std::string& msg) {
    EmitJsonLine("{\"event\":\"error\",\"message\":" + JsonEsc(msg) + "}");
}

std::string FormatHr(HRESULT hr) {
    char buf[16];
    std::snprintf(buf, sizeof(buf), "0x%08lX", static_cast<unsigned long>(hr));
    return buf;
}

LPWSTR AllocCoTaskMemStr(const wchar_t* s) {
    if (!s) s = L"";
    size_t len = std::wcslen(s) + 1;
    size_t bytes = len * sizeof(wchar_t);
    auto* ptr = static_cast<LPWSTR>(CoTaskMemAlloc(bytes));
    if (ptr) {
        std::memcpy(ptr, s, bytes);
    }
    return ptr;
}

// ===== COM Callback Template =====
template <typename Sig>
struct ComCallbackTraits;

template <typename C, typename... Args>
struct ComCallbackTraits<HRESULT (STDMETHODCALLTYPE C::*)(Args...)> {
    template <typename Interface, typename Func>
    class Impl : public Interface {
    public:
        Impl(const IID& iid, Func f) : refCount_(1), iid_(iid), func_(std::move(f)) {}
        ~Impl() = default;

        ULONG STDMETHODCALLTYPE AddRef() override { return static_cast<ULONG>(++refCount_); }
        ULONG STDMETHODCALLTYPE Release() override {
            ULONG r = static_cast<ULONG>(--refCount_);
            if (r == 0) delete this;
            return r;
        }
        HRESULT STDMETHODCALLTYPE QueryInterface(REFIID riid, void** ppv) override {
            if (!ppv) return E_POINTER;
            if (riid == IID_IUnknown || riid == iid_) {
                *ppv = static_cast<Interface*>(this);
                AddRef();
                return S_OK;
            }
            *ppv = nullptr;
            return E_NOINTERFACE;
        }
        HRESULT STDMETHODCALLTYPE Invoke(Args... args) override { return func_(args...); }

    private:
        std::atomic<LONG> refCount_;
        IID iid_;
        Func func_;
    };
};

template <typename Interface, typename Func>
Interface* MakeCallback(const IID& iid, Func&& f) {
    using ImplT = typename ComCallbackTraits<decltype(&Interface::Invoke)>::template Impl<Interface, std::decay_t<Func>>;
    return new ImplT(iid, std::forward<Func>(f));
}

#define MAKE_CB(Iface, ...) MakeCallback<Iface>(IID_##Iface, __VA_ARGS__)

// Environment Options implementing ICoreWebView2EnvironmentOptions + ICoreWebView2EnvironmentOptions6
class WebViewEnvOptions : public ICoreWebView2EnvironmentOptions, public ICoreWebView2EnvironmentOptions6 {
public:
    WebViewEnvOptions() = default;
    ~WebViewEnvOptions() = default;

    ULONG STDMETHODCALLTYPE AddRef() override { return static_cast<ULONG>(++refCount_); }
    ULONG STDMETHODCALLTYPE Release() override {
        ULONG r = static_cast<ULONG>(--refCount_);
        if (r == 0) delete this;
        return r;
    }
    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID riid, void** ppv) override {
        if (!ppv) return E_POINTER;
        if (riid == IID_IUnknown || riid == IID_ICoreWebView2EnvironmentOptions) {
            *ppv = static_cast<ICoreWebView2EnvironmentOptions*>(this);
            AddRef();
            return S_OK;
        }
        if (riid == IID_ICoreWebView2EnvironmentOptions6) {
            *ppv = static_cast<ICoreWebView2EnvironmentOptions6*>(this);
            AddRef();
            return S_OK;
        }
        *ppv = nullptr;
        return E_NOINTERFACE;
    }

    // ICoreWebView2EnvironmentOptions
    HRESULT STDMETHODCALLTYPE get_AdditionalBrowserArguments(LPWSTR* value) override {
        if (!value) return E_POINTER;
        *value = AllocCoTaskMemStr(L"");
        return *value ? S_OK : E_OUTOFMEMORY;
    }
    HRESULT STDMETHODCALLTYPE put_AdditionalBrowserArguments(LPCWSTR) override { return S_OK; }
    HRESULT STDMETHODCALLTYPE get_Language(LPWSTR* value) override {
        if (!value) return E_POINTER;
        *value = AllocCoTaskMemStr(L"");
        return *value ? S_OK : E_OUTOFMEMORY;
    }
    HRESULT STDMETHODCALLTYPE put_Language(LPCWSTR) override { return S_OK; }
    HRESULT STDMETHODCALLTYPE get_TargetCompatibleBrowserVersion(LPWSTR* value) override {
        if (!value) return E_POINTER;
        *value = AllocCoTaskMemStr(L"86.0.616.0");
        return *value ? S_OK : E_OUTOFMEMORY;
    }
    HRESULT STDMETHODCALLTYPE put_TargetCompatibleBrowserVersion(LPCWSTR) override { return S_OK; }
    HRESULT STDMETHODCALLTYPE get_AllowSingleSignOnUsingOSPrimaryAccount(BOOL* allow) override {
        if (!allow) return E_POINTER;
        *allow = TRUE;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE put_AllowSingleSignOnUsingOSPrimaryAccount(BOOL) override { return S_OK; }

    // ICoreWebView2EnvironmentOptions6
    HRESULT STDMETHODCALLTYPE get_AreBrowserExtensionsEnabled(BOOL* value) override {
        if (!value) return E_POINTER;
        *value = TRUE;
        return S_OK;
    }
    HRESULT STDMETHODCALLTYPE put_AreBrowserExtensionsEnabled(BOOL) override { return S_OK; }

private:
    std::atomic<LONG> refCount_{1};
};

// ===== Blocked Ad Hosts (pushed from internal/pluginhost/adblock.go via init) =====
std::vector<std::string> g_adBlockHosts;

bool IsBlockedAdUrl(const std::string& uriLower) {
    if (uriLower.rfind("chrome-extension://", 0) == 0 || uriLower.rfind("file://", 0) == 0 ||
        uriLower.rfind("data:", 0) == 0 || uriLower.rfind("about:", 0) == 0) {
        return false;
    }
    size_t schemeEnd = uriLower.find("://");
    if (schemeEnd == std::string::npos) return false;
    size_t hostStart = schemeEnd + 3;
    size_t pathStart = uriLower.find('/', hostStart);
    std::string host = (pathStart == std::string::npos)
        ? uriLower.substr(hostStart)
        : uriLower.substr(hostStart, pathStart - hostStart);
    std::string path = (pathStart == std::string::npos) ? "" : uriLower.substr(pathStart);
    size_t colon = host.find(':');
    if (colon != std::string::npos) host = host.substr(0, colon);

    for (const std::string& suf : g_adBlockHosts) {
        size_t slen = suf.size();
        if (host == suf || (host.size() > slen && host[host.size() - slen - 1] == '.' &&
                            host.compare(host.size() - slen, slen, suf) == 0)) {
            return true;
        }
    }
    return path.find("/pagead/") != std::string::npos ||
           path.find("/adsense/") != std::string::npos ||
           path.find("popunder") != std::string::npos;
}

bool IsAuthPopupUrl(const std::string& uriLower) {
    static const char* kTokens[] = {
        "accounts.google.", "appleid.apple.com", "login.microsoftonline.",
        "oauth", "/auth", "/login", "/signin", "sso", "captcha", "challenge", "turnstile"
    };
    for (const char* tok : kTokens) {
        if (uriLower.find(tok) != std::string::npos) return true;
    }
    return false;
}

// ===== Global State =====
struct ExtSpec {
    std::string id;
    std::string name;
    std::string dir;
    bool enabled = true;
    std::string popupPath;
};

HINSTANCE g_hInst = nullptr;
HWND g_hwnd = nullptr;
HWND g_ownerHwnd = nullptr;
DWORD g_ownerPid = 0;
HWINEVENTHOOK g_winHook = nullptr;

HMODULE g_hWebViewMod = nullptr;
ICoreWebView2Environment* g_wvEnv = nullptr;
ICoreWebView2Controller*  g_wvCtrl = nullptr;
ICoreWebView2*            g_wv = nullptr;
std::wstring              g_docScriptId;

// Extension Popup Window (shares g_wvEnv)
HWND g_popupHwnd = nullptr;
ICoreWebView2Controller* g_popupCtrl = nullptr;
ICoreWebView2*           g_popupWv = nullptr;
bool g_popupCreating = false;
std::string g_pendingPopupUrl;
int g_popupX = 0, g_popupY = 0, g_popupW = 360, g_popupH = 480;

// Geometry & visibility
int g_relX = 0, g_relY = 0, g_relW = 0, g_relH = 0;
bool g_wantVisible = false;
bool g_wvReady = false;
std::string g_pendingUrl;

// Scroll restore
std::string g_restoreUrl;
int g_restoreY = 0;

// Options & Reader style
bool g_noImg = false;
bool g_noCSS = false;
bool g_adBlock = true;
bool g_readerCss = false;
std::string g_theme = "ide";
int g_fontSize = 14;
double g_contrast = 1.0;

// Extensions tracking
std::vector<ExtSpec> g_pendingExts;
std::map<std::string, std::string> g_folderToWvExtId; // folderId -> wv2 extension id

// Command queue
std::mutex g_cmdMu;
std::deque<std::string> g_cmdQueue;

// ===== WebView2 Loader =====
using PFN_CreateWebView2EnvWithOpts = HRESULT(STDAPICALLTYPE*)(PCWSTR, PCWSTR, ICoreWebView2EnvironmentOptions*, ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler*);
using PFN_CreateEnvInternal         = HRESULT(STDAPICALLTYPE*)(bool, int, PCWSTR, IUnknown*, ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler*);

bool TryLoadEmbeddedBrowserFromDir(const std::wstring& appDir, std::wstring& outDllPath) {
    WIN32_FIND_DATAW fd{};
    HANDLE hFind = FindFirstFileW((appDir + L"\\*").c_str(), &fd);
    if (hFind == INVALID_HANDLE_VALUE) return false;
    std::vector<std::wstring> versions;
    do {
        if ((fd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) && fd.cFileName[0] >= L'0' && fd.cFileName[0] <= L'9') {
            std::wstring candidate = appDir + L"\\" + fd.cFileName + L"\\EBWebView\\x64\\EmbeddedBrowserWebView.dll";
            if (GetFileAttributesW(candidate.c_str()) != INVALID_FILE_ATTRIBUTES) {
                versions.push_back(candidate);
            }
        }
    } while (FindNextFileW(hFind, &fd));
    FindClose(hFind);
    if (versions.empty()) return false;
    std::sort(versions.begin(), versions.end());
    outDllPath = versions.back();
    return true;
}

bool FindEdgeWebViewRuntimeDll(std::wstring& outDllPath) {
    HKEY roots[] = { HKEY_LOCAL_MACHINE, HKEY_CURRENT_USER };

    // Preferred: match Wails go-webview2 lookup via EdgeUpdate\ClientState\...\EBWebView
    const wchar_t* clientStateKey =
        L"SOFTWARE\\Microsoft\\EdgeUpdate\\ClientState\\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}";
    for (HKEY root : roots) {
        HKEY hk = nullptr;
        if (RegOpenKeyExW(root, clientStateKey, 0, KEY_READ | KEY_WOW64_32KEY, &hk) == ERROR_SUCCESS) {
            wchar_t ebDir[MAX_PATH]{};
            DWORD cb = sizeof(ebDir);
            DWORD type = 0;
            if (RegQueryValueExW(hk, L"EBWebView", nullptr, &type, reinterpret_cast<LPBYTE>(ebDir), &cb) == ERROR_SUCCESS &&
                (type == REG_SZ || type == REG_EXPAND_SZ) && ebDir[0]) {
                std::wstring dll = std::wstring(ebDir) + L"\\EBWebView\\x64\\EmbeddedBrowserWebView.dll";
                if (GetFileAttributesW(dll.c_str()) != INVALID_FILE_ATTRIBUTES) {
                    RegCloseKey(hk);
                    outDllPath = dll;
                    return true;
                }
            }
            RegCloseKey(hk);
        }
    }

    const wchar_t* regKeys[] = {
        L"SOFTWARE\\WOW6432Node\\Microsoft\\EdgeUpdate\\Clients\\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}",
        L"SOFTWARE\\Microsoft\\EdgeUpdate\\Clients\\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}",
    };
    wchar_t pf86[MAX_PATH]{}, pf64[MAX_PATH]{}, localApp[MAX_PATH]{};
    GetEnvironmentVariableW(L"ProgramFiles(x86)", pf86, MAX_PATH);
    GetEnvironmentVariableW(L"ProgramFiles", pf64, MAX_PATH);
    GetEnvironmentVariableW(L"LOCALAPPDATA", localApp, MAX_PATH);

    for (HKEY root : roots) {
        for (const wchar_t* sub : regKeys) {
            HKEY hk = nullptr;
            if (RegOpenKeyExW(root, sub, 0, KEY_READ, &hk) == ERROR_SUCCESS) {
                wchar_t pv[128]{};
                DWORD cb = sizeof(pv);
                if (RegQueryValueExW(hk, L"pv", nullptr, nullptr, reinterpret_cast<LPBYTE>(pv), &cb) == ERROR_SUCCESS && pv[0]) {
                    std::wstring bases[] = {
                        pf86[0] ? (std::wstring(pf86) + L"\\Microsoft\\EdgeWebView\\Application\\") : L"",
                        pf64[0] ? (std::wstring(pf64) + L"\\Microsoft\\EdgeWebView\\Application\\") : L"",
                        localApp[0] ? (std::wstring(localApp) + L"\\Microsoft\\EdgeWebView\\Application\\") : L"",
                    };
                    for (const auto& base : bases) {
                        if (base.empty()) continue;
                        std::wstring dll = base + pv + L"\\EBWebView\\x64\\EmbeddedBrowserWebView.dll";
                        if (GetFileAttributesW(dll.c_str()) != INVALID_FILE_ATTRIBUTES) {
                            RegCloseKey(hk);
                            outDllPath = dll;
                            return true;
                        }
                    }
                }
                RegCloseKey(hk);
            }
        }
    }
    if (pf86[0] && TryLoadEmbeddedBrowserFromDir(std::wstring(pf86) + L"\\Microsoft\\EdgeWebView\\Application", outDllPath)) return true;
    if (pf64[0] && TryLoadEmbeddedBrowserFromDir(std::wstring(pf64) + L"\\Microsoft\\EdgeWebView\\Application", outDllPath)) return true;
    if (localApp[0] && TryLoadEmbeddedBrowserFromDir(std::wstring(localApp) + L"\\Microsoft\\EdgeWebView\\Application", outDllPath)) return true;
    return false;
}

HRESULT CreateWebViewEnvironmentDirect(
    const std::wstring& userDataDir,
    ICoreWebView2EnvironmentOptions* opts,
    ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler* handler
) {
    if (!g_hWebViewMod) g_hWebViewMod = LoadLibraryW(L"WebView2Loader.dll");
    if (g_hWebViewMod) {
        auto pfn = reinterpret_cast<PFN_CreateWebView2EnvWithOpts>(
            reinterpret_cast<void*>(GetProcAddress(g_hWebViewMod, "CreateCoreWebView2EnvironmentWithOptions")));
        if (pfn) return pfn(nullptr, userDataDir.c_str(), opts, handler);
    }
    std::wstring dllPath;
    if (!FindEdgeWebViewRuntimeDll(dllPath)) return HRESULT_FROM_WIN32(ERROR_FILE_NOT_FOUND);
    g_hWebViewMod = LoadLibraryW(dllPath.c_str());
    if (!g_hWebViewMod) return HRESULT_FROM_WIN32(GetLastError());
    auto pfnInternal = reinterpret_cast<PFN_CreateEnvInternal>(
        reinterpret_cast<void*>(GetProcAddress(g_hWebViewMod, "CreateWebViewEnvironmentWithOptionsInternal")));
    if (!pfnInternal) return HRESULT_FROM_WIN32(ERROR_PROC_NOT_FOUND);
    return pfnInternal(true, 0, userDataDir.c_str(), static_cast<IUnknown*>(opts), handler);
}

// ===== Positioning & Visibility =====
void HidePopup() {
    if (g_popupHwnd && IsWindowVisible(g_popupHwnd)) ShowWindow(g_popupHwnd, SW_HIDE);
    if (g_popupCtrl) g_popupCtrl->put_IsVisible(FALSE);
}

void SyncBounds() {
    if (!g_hwnd) return;
    if (g_ownerHwnd) {
        if (!IsWindow(g_ownerHwnd)) {
            HidePopup();
            DestroyWindow(g_hwnd);
            PostQuitMessage(0);
            return;
        }
        if (IsIconic(g_ownerHwnd) || !IsWindowVisible(g_ownerHwnd)) {
            HidePopup();
            if (IsWindowVisible(g_hwnd)) ShowWindow(g_hwnd, SW_HIDE);
            if (g_wvCtrl) g_wvCtrl->put_IsVisible(FALSE);
            return;
        }
    }
    if (!g_wantVisible || g_relW <= 10 || g_relH <= 10) {
        HidePopup();
        if (IsWindowVisible(g_hwnd)) ShowWindow(g_hwnd, SW_HIDE);
        if (g_wvCtrl) g_wvCtrl->put_IsVisible(FALSE);
        return;
    }
    POINT pt{ g_relX, g_relY };
    if (g_ownerHwnd) ClientToScreen(g_ownerHwnd, &pt);
    SetWindowPos(g_hwnd, nullptr, pt.x, pt.y, g_relW, g_relH, SWP_NOZORDER | SWP_NOACTIVATE);
    if (!IsWindowVisible(g_hwnd)) ShowWindow(g_hwnd, SW_SHOWNOACTIVATE);
    if (g_wvCtrl) {
        g_wvCtrl->put_IsVisible(TRUE);
        RECT rc{ 0, 0, g_relW, g_relH };
        g_wvCtrl->put_Bounds(rc);
    }
}

void CALLBACK OnOwnerMoved(HWINEVENTHOOK, DWORD, HWND hwnd, LONG idObject, LONG, DWORD, DWORD) {
    if (hwnd == g_ownerHwnd && idObject == OBJID_WINDOW) {
        SyncBounds();
    }
}

// ===== Injected Reader Style, No-CSS DOM Stripper & Scroll Script =====
std::wstring BuildDocumentScript() {
    const char* bg = "#F0F2F5";
    const char* fg = "#1E293B";
    const char* lnk = "#11769C";
    const char* box = "#FFFFFF";
    if (g_theme == "light")      { bg = "#FCFCFC"; fg = "#202020"; lnk = "#0B57D0"; box = "#FFFFFF"; }
    else if (g_theme == "sepia") { bg = "#F6F0E0"; fg = "#3A2E21"; lnk = "#7C4D12"; box = "#FBF7EC"; }
    else if (g_theme == "dark")  { bg = "#1B2226"; fg = "#D4DCE2"; lnk = "#52B4D6"; box = "#232C31"; }
    else if (g_theme == "mono")  { bg = "#111214"; fg = "#C4C8CF"; lnk = "#93C5FD"; box = "#1A1D21"; }

    std::string css;
    if (g_adBlock) {
        css += "[id*=\"adsbox\"],[class*=\"adsbygoogle\"],ins.adsbygoogle,"
               "iframe[src*=\"ads\"],iframe[src*=\"doubleclick\"],[id^=\"ad_\"],"
               "[class*=\"popup-ad\"],.banner-ad,.ad-container"
               "{display:none!important;visibility:hidden!important;height:0!important;} ";
    }
    if (g_noImg) {
        css += "img,picture,video,audio,figure,svg.banner,svg.art,canvas{display:none!important;} "
               "*{background-image:none!important;} ";
    }
    if (g_noCSS) {
        css += "body *{background-color:transparent!important;background-image:none!important;box-shadow:none!important;} ";
    }
    if (g_contrast < 0.99) {
        char opBuf[32];
        std::snprintf(opBuf, sizeof(opBuf), "%.2f", std::max(0.25, std::min(1.0, g_contrast)));
        css += "html{opacity:" + std::string(opBuf) + "!important;} ";
    }

    bool applyTheme = g_readerCss || (!g_theme.empty() && g_theme != "ide");
    if (applyTheme) {
        css += "html,body{background:" + std::string(bg) + "!important;color:" + std::string(fg) + "!important;} "
               "body *{color:" + std::string(fg) + "!important;background-color:transparent!important;"
               "background-image:none!important;box-shadow:none!important;"
               "border-color:rgba(128,128,128,0.22)!important;max-width:100%!important;} "
               "a,a *{color:" + std::string(lnk) + "!important;text-decoration:none!important;} "
               "a:hover{text-decoration:underline!important;} ";
    }
    if (g_readerCss) {
        css += "html,body{font-family:'Segoe UI',Tahoma,Arial,sans-serif!important;"
               "font-size:" + std::to_string(std::max(11, std::min(28, g_fontSize))) + "px!important;"
               "line-height:1.72!important;margin:0 auto!important;padding:12px 18px!important;max-width:960px!important;} "
               "p{margin:0.7em 0!important;} "
               "pre,code,div.contentbox,#contentcontainer,.content{background:" + std::string(box) + "!important;"
               "padding:8px 12px!important;border-radius:3px!important;} "
               "header,footer,nav,aside,.footer,#footer,.share,.social,.cmt-ads{opacity:0.75;} ";
    }

    std::string js =
        "(function(){"
        "var CSS=" + JsonEsc(css) + ";"
        "var NO_CSS=" + std::string(g_noCSS ? "true" : "false") + ";"
        "var id='__azur_mw_style';"
        "function stripPageCSS(){"
        "  var links=document.querySelectorAll('link[rel~=\"stylesheet\" i]');"
        "  for(var i=0;i<links.length;i++){"
        "    var l=links[i];"
        "    var href=l.getAttribute('href')||'';"
        "    if(href.indexOf('chrome-extension://')===0) continue;"
        "    if(!l.disabled||l.getAttribute('data-azur-nocss')!=='1'){"
        "      l.disabled=true; l.setAttribute('data-azur-nocss','1');"
        "    }"
        "  }"
        "  var styles=document.querySelectorAll('style');"
        "  for(var j=0;j<styles.length;j++){"
        "    var s=styles[j];"
        "    if(s.id===id||s.getAttribute('data-azur-keep')==='1') continue;"
        "    if(!s.disabled||s.getAttribute('data-azur-nocss')!=='1'){"
        "      s.disabled=true; s.setAttribute('data-azur-nocss','1');"
        "    }"
        "  }"
        "  var inlines=document.querySelectorAll('[style]');"
        "  for(var k=0;k<inlines.length;k++){"
        "    var el=inlines[k];"
        "    if(el.getAttribute('data-azur-orig-style')===null){"
        "      el.setAttribute('data-azur-orig-style',el.getAttribute('style')||'');"
        "    }"
        "    el.removeAttribute('style');"
        "  }"
        "}"
        "function restorePageCSS(){"
        "  var dis=document.querySelectorAll('[data-azur-nocss=\"1\"]');"
        "  for(var i=0;i<dis.length;i++){"
        "    dis[i].disabled=false; dis[i].removeAttribute('data-azur-nocss');"
        "  }"
        "  var inl=document.querySelectorAll('[data-azur-orig-style]');"
        "  for(var j=0;j<inl.length;j++){"
        "    var orig=inl[j].getAttribute('data-azur-orig-style');"
        "    if(orig) inl[j].setAttribute('style',orig);"
        "    inl[j].removeAttribute('data-azur-orig-style');"
        "  }"
        "}"
        "function applyNoCSS(on){"
        "  window.__azur_nocss_on=!!on;"
        "  if(on){"
        "    stripPageCSS();"
        "    if(!window.__azur_nocss_obs && typeof MutationObserver!=='undefined' && document.documentElement){"
        "      var busy=false;"
        "      window.__azur_nocss_obs=new MutationObserver(function(){"
        "        if(!window.__azur_nocss_on||busy) return;"
        "        busy=true;"
        "        setTimeout(function(){ busy=false; if(window.__azur_nocss_on) stripPageCSS(); }, 60);"
        "      });"
        "      window.__azur_nocss_obs.observe(document.documentElement,{childList:true,subtree:true,attributes:true,attributeFilter:['style']});"
        "    }"
        "  }else{"
        "    if(window.__azur_nocss_obs){ window.__azur_nocss_obs.disconnect(); window.__azur_nocss_obs=null; }"
        "    restorePageCSS();"
        "  }"
        "}"
        "function apply(){"
        "  applyNoCSS(NO_CSS);"
        "  var el=document.getElementById(id);"
        "  if(!CSS){ if(el) el.remove(); return; }"
        "  if(!el){ el=document.createElement('style'); el.id=id; (document.head||document.documentElement).appendChild(el); }"
        "  el.textContent=CSS;"
        "}"
        "if(document.documentElement) apply();"
        "if(document.readyState==='loading') document.addEventListener('DOMContentLoaded', apply, {once:true});"
        "if(document.readyState!=='complete') window.addEventListener('load', apply, {once:true});"
        "if(!window.__azur_scroll_wired){"
        "  window.__azur_scroll_wired=true;"
        "  var st=null;"
        "  window.addEventListener('scroll', function(){"
        "    if(st) clearTimeout(st);"
        "    st=setTimeout(function(){"
        "      try{ window.chrome.webview.postMessage(JSON.stringify({type:'scroll',url:location.href,y:window.scrollY||0})); }catch(e){}"
        "    }, 350);"
        "  }, {passive:true});"
        "}"
        "})();";
    return Utf8ToWide(js);
}

void ApplyDocumentScript() {
    if (!g_wv) return;
    std::wstring js = BuildDocumentScript();
    if (!g_docScriptId.empty()) {
        g_wv->RemoveScriptToExecuteOnDocumentCreated(g_docScriptId.c_str());
        g_docScriptId.clear();
    }
    g_wv->AddScriptToExecuteOnDocumentCreated(js.c_str(),
        MAKE_CB(ICoreWebView2AddScriptToExecuteOnDocumentCreatedCompletedHandler,
            [](HRESULT hr, LPCWSTR id) -> HRESULT {
                if (SUCCEEDED(hr) && id) g_docScriptId = id;
                return S_OK;
            }));
    g_wv->ExecuteScript(js.c_str(), nullptr);
}

// ===== Extension Sync (Real Chromium MV3/MV2 via ICoreWebView2Profile7) =====
void EmitExtSyncList() {
    std::string out = "{\"event\":\"ext-sync\",\"items\":[";
    bool first = true;
    for (const auto& sp : g_pendingExts) {
        if (!first) out += ',';
        first = false;
        auto it = g_folderToWvExtId.find(sp.id);
        out += "{\"id\":" + JsonEsc(sp.id) +
               ",\"name\":" + JsonEsc(sp.name) +
               ",\"wv2Id\":" + JsonEsc(it == g_folderToWvExtId.end() ? "" : it->second) +
               ",\"enabled\":" + (sp.enabled ? "true" : "false") + "}";
    }
    out += "]}";
    EmitJsonLine(out);
}

void SyncExtensions(const std::vector<ExtSpec>& specs) {
    g_pendingExts = specs;
    if (!g_wv) return;
    ICoreWebView2_13* wv13 = nullptr;
    if (FAILED(g_wv->QueryInterface(IID_ICoreWebView2_13, reinterpret_cast<void**>(&wv13))) || !wv13) {
        EmitError("WebView2 runtime does not support ICoreWebView2_13 (extensions unavailable)");
        return;
    }
    ICoreWebView2Profile* prof = nullptr;
    if (FAILED(wv13->get_Profile(&prof)) || !prof) {
        wv13->Release();
        EmitError("WebView2 profile unavailable");
        return;
    }
    ICoreWebView2Profile7* prof7 = nullptr;
    HRESULT hr7 = prof->QueryInterface(IID_ICoreWebView2Profile7, reinterpret_cast<void**>(&prof7));
    prof->Release();
    wv13->Release();
    if (FAILED(hr7) || !prof7) {
        EmitError("WebView2 runtime does not support ICoreWebView2Profile7 (update Edge WebView2 Runtime)");
        return;
    }

    prof7->GetBrowserExtensions(
        MAKE_CB(ICoreWebView2ProfileGetBrowserExtensionsCompletedHandler,
            [prof7](HRESULT hr, ICoreWebView2BrowserExtensionList* list) -> HRESULT {
                std::map<std::string, ICoreWebView2BrowserExtension*> byNameLower;
                std::vector<ICoreWebView2BrowserExtension*> allExts;
                if (SUCCEEDED(hr) && list) {
                    UINT32 cnt = 0;
                    list->get_Count(&cnt);
                    for (UINT32 i = 0; i < cnt; ++i) {
                        ICoreWebView2BrowserExtension* ext = nullptr;
                        if (SUCCEEDED(list->GetValueAtIndex(i, &ext)) && ext) {
                            LPWSTR nm = nullptr, eid = nullptr;
                            ext->get_Name(&nm);
                            ext->get_Id(&eid);
                            std::string nameUtf8 = nm ? WideToUtf8(nm) : "";
                            std::string idUtf8 = eid ? WideToUtf8(eid) : "";
                            if (nm) CoTaskMemFree(nm);
                            if (eid) CoTaskMemFree(eid);
                            allExts.push_back(ext);
                            byNameLower[ToLowerAscii(nameUtf8)] = ext;
                            for (const auto& sp : g_pendingExts) {
                                if (!sp.name.empty() && ToLowerAscii(sp.name) == ToLowerAscii(nameUtf8)) {
                                    g_folderToWvExtId[sp.id] = idUtf8;
                                }
                            }
                        }
                    }
                }

                auto pendingCount = std::make_shared<std::atomic<int>>(0);
                auto finishOne = [pendingCount]() {
                    if (--(*pendingCount) == 0) {
                        EmitExtSyncList();
                    }
                };

                for (const auto& sp : g_pendingExts) {
                    auto it = byNameLower.find(ToLowerAscii(sp.name));
                    if (it != byNameLower.end()) {
                        ICoreWebView2BrowserExtension* ext = it->second;
                        BOOL curEn = FALSE;
                        ext->get_IsEnabled(&curEn);
                        if ((curEn != FALSE) != sp.enabled) {
                            ++(*pendingCount);
                            ext->Enable(sp.enabled ? TRUE : FALSE,
                                MAKE_CB(ICoreWebView2BrowserExtensionEnableCompletedHandler,
                                    [finishOne](HRESULT) -> HRESULT { finishOne(); return S_OK; }));
                        }
                    } else if (sp.enabled && !sp.dir.empty()) {
                        std::wstring dirW = Utf8ToWide(sp.dir);
                        ++(*pendingCount);
                        std::string folderId = sp.id;
                        std::string extName = sp.name;
                        prof7->AddBrowserExtension(dirW.c_str(),
                            MAKE_CB(ICoreWebView2ProfileAddBrowserExtensionCompletedHandler,
                                [folderId, extName, finishOne](HRESULT addHr, ICoreWebView2BrowserExtension* added) -> HRESULT {
                                    if (SUCCEEDED(addHr) && added) {
                                        LPWSTR eid = nullptr;
                                        if (SUCCEEDED(added->get_Id(&eid)) && eid) {
                                            g_folderToWvExtId[folderId] = WideToUtf8(eid);
                                            CoTaskMemFree(eid);
                                        }
                                    } else {
                                        EmitError("Failed to load extension '" + extName + "' (hr=" + std::to_string(static_cast<long>(addHr)) + ")");
                                    }
                                    finishOne();
                                    return S_OK;
                                }));
                    }
                }

                if (*pendingCount == 0) {
                    EmitExtSyncList();
                }
                for (auto* ext : allExts) ext->Release();
                prof7->Release();
                return S_OK;
            }));
}

// ===== Extension Popup Window =====
LRESULT CALLBACK PopupWndProc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    switch (msg) {
        case WM_SIZE:
            if (g_popupCtrl) {
                RECT rc{};
                GetClientRect(hwnd, &rc);
                g_popupCtrl->put_Bounds(rc);
            }
            return 0;
        case WM_ACTIVATE:
            if (LOWORD(wp) == WA_INACTIVE) {
                HidePopup();
            }
            return 0;
        case WM_CLOSE:
            HidePopup();
            return 0;
    }
    return DefWindowProcW(hwnd, msg, wp, lp);
}

void PositionAndShowPopup() {
    if (!g_popupHwnd) return;
    POINT pt{ g_popupX, g_popupY };
    if (g_ownerHwnd) ClientToScreen(g_ownerHwnd, &pt);
    // Keep popup inside current monitor work area
    HMONITOR mon = MonitorFromPoint(pt, MONITOR_DEFAULTTONEAREST);
    MONITORINFO mi{};
    mi.cbSize = sizeof(mi);
    if (GetMonitorInfoW(mon, &mi)) {
        if (pt.x + g_popupW > mi.rcWork.right - 8) pt.x = mi.rcWork.right - g_popupW - 8;
        if (pt.x < mi.rcWork.left + 8) pt.x = mi.rcWork.left + 8;
        if (pt.y + g_popupH > mi.rcWork.bottom - 8) pt.y = mi.rcWork.bottom - g_popupH - 8;
        if (pt.y < mi.rcWork.top + 8) pt.y = mi.rcWork.top + 8;
    }
    SetWindowPos(g_popupHwnd, HWND_TOP, pt.x, pt.y, g_popupW, g_popupH, SWP_SHOWWINDOW);
    SetForegroundWindow(g_popupHwnd);
    if (g_popupCtrl) {
        g_popupCtrl->put_IsVisible(TRUE);
        RECT rc{ 0, 0, g_popupW, g_popupH };
        g_popupCtrl->put_Bounds(rc);
    }
}

void OpenExtPopup(const std::string& folderId, const std::string& popupPath, int x, int y, int w, int h) {
    auto it = g_folderToWvExtId.find(folderId);
    if (it == g_folderToWvExtId.end() || it->second.empty()) {
        EmitError("Extension is not loaded yet in Native WebView2");
        return;
    }
    std::string rel = popupPath;
    while (!rel.empty() && rel[0] == '/') rel.erase(0, 1);
    std::string popupUrl = "chrome-extension://" + it->second + "/" + rel;
    g_popupX = x;
    g_popupY = y;
    g_popupW = std::max(280, std::min(560, w));
    g_popupH = std::max(260, std::min(680, h));
    g_pendingPopupUrl = popupUrl;

    if (!g_popupHwnd) {
        WNDCLASSEXW wc{};
        wc.cbSize = sizeof(wc);
        wc.lpfnWndProc = PopupWndProc;
        wc.hInstance = g_hInst;
        wc.hbrBackground = reinterpret_cast<HBRUSH>(COLOR_WINDOW + 1);
        wc.lpszClassName = POPUP_CLASS;
        RegisterClassExW(&wc);
        g_popupHwnd = CreateWindowExW(
            WS_EX_TOOLWINDOW, POPUP_CLASS, L"Extension",
            WS_POPUP | WS_BORDER | WS_CLIPCHILDREN,
            0, 0, g_popupW, g_popupH, g_ownerHwnd, nullptr, g_hInst, nullptr);
    }
    if (g_popupWv) {
        PositionAndShowPopup();
        g_popupWv->Navigate(Utf8ToWide(popupUrl).c_str());
        return;
    }
    if (g_popupCreating || !g_wvEnv) return;
    g_popupCreating = true;
    g_wvEnv->CreateCoreWebView2Controller(g_popupHwnd,
        MAKE_CB(ICoreWebView2CreateCoreWebView2ControllerCompletedHandler,
            [](HRESULT hr, ICoreWebView2Controller* ctrl) -> HRESULT {
                g_popupCreating = false;
                if (FAILED(hr) || !ctrl) {
                    EmitError("Failed to open extension popup WebView2");
                    return S_OK;
                }
                g_popupCtrl = ctrl;
                g_popupCtrl->AddRef();
                g_popupCtrl->get_CoreWebView2(&g_popupWv);
                if (g_popupWv) {
                    // Wrap chrome.tabs.query so extension popups find the main reading tab instead of themselves.
                    const wchar_t* tabShim =
                        L"(function(){"
                        L"if(!window.chrome||!chrome.tabs||!chrome.tabs.query)return;"
                        L"var orig=chrome.tabs.query.bind(chrome.tabs);"
                        L"chrome.tabs.query=function(q,cb){"
                        L"  return orig(q,function(tabs){"
                        L"    var nonExt=(tabs||[]).filter(function(t){return t&&t.url&&t.url.indexOf('chrome-extension://')!==0;});"
                        L"    if(nonExt.length>0){ if(cb)cb(nonExt); return; }"
                        L"    orig({},function(all){"
                        L"      var picked=(all||[]).filter(function(t){return t&&t.url&&t.url.indexOf('chrome-extension://')!==0;});"
                        L"      if(cb)cb(picked.length>0?picked:(tabs||[]));"
                        L"    });"
                        L"  });"
                        L"};"
                        L"})();";
                    g_popupWv->AddScriptToExecuteOnDocumentCreated(tabShim, nullptr);
                    EventRegistrationToken tok{};
                    g_popupCtrl->add_AcceleratorKeyPressed(
                        MAKE_CB(ICoreWebView2AcceleratorKeyPressedEventHandler,
                            [](ICoreWebView2Controller*, ICoreWebView2AcceleratorKeyPressedEventArgs* args) -> HRESULT {
                                UINT vk = 0;
                                args->get_VirtualKey(&vk);
                                if (vk == VK_ESCAPE) {
                                    args->put_Handled(TRUE);
                                    HidePopup();
                                }
                                return S_OK;
                            }), &tok);
                    PositionAndShowPopup();
                    if (!g_pendingPopupUrl.empty()) {
                        g_popupWv->Navigate(Utf8ToWide(g_pendingPopupUrl).c_str());
                    }
                }
                return S_OK;
            }));
}

// ===== Main WebView2 Event Wiring =====
void EmitNavState(const char* eventName, const std::wstring& fallbackUri = L"") {
    if (!g_wv) return;
    LPWSTR uri = nullptr, title = nullptr;
    g_wv->get_Source(&uri);
    g_wv->get_DocumentTitle(&title);
    BOOL canBack = FALSE, canFwd = FALSE;
    g_wv->get_CanGoBack(&canBack);
    g_wv->get_CanGoForward(&canFwd);
    std::string u = uri ? WideToUtf8(uri) : WideToUtf8(fallbackUri);
    std::string t = title ? WideToUtf8(title) : "";
    if (uri) CoTaskMemFree(uri);
    if (title) CoTaskMemFree(title);
    EmitJsonLine("{\"event\":" + JsonEsc(eventName) +
                 ",\"url\":" + JsonEsc(u) +
                 ",\"title\":" + JsonEsc(t) +
                 ",\"canGoBack\":" + (canBack ? "true" : "false") +
                 ",\"canGoForward\":" + (canFwd ? "true" : "false") + "}");
}

void WireWebViewEvents() {
    if (!g_wv || !g_wvCtrl) return;

    ICoreWebView2Settings* settings = nullptr;
    if (SUCCEEDED(g_wv->get_Settings(&settings)) && settings) {
        settings->put_AreDefaultContextMenusEnabled(TRUE);
        settings->put_AreDevToolsEnabled(FALSE);
        settings->put_IsStatusBarEnabled(FALSE);
        settings->put_IsBuiltInErrorPageEnabled(TRUE);
        settings->Release();
    }

    // Network filter for No-Img / No-CSS / AdBlock
    g_wv->AddWebResourceRequestedFilter(L"*", COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL);
    EventRegistrationToken tokReq{};
    g_wv->add_WebResourceRequested(
        MAKE_CB(ICoreWebView2WebResourceRequestedEventHandler,
            [](ICoreWebView2*, ICoreWebView2WebResourceRequestedEventArgs* args) -> HRESULT {
                COREWEBVIEW2_WEB_RESOURCE_CONTEXT ctx = COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL;
                args->get_ResourceContext(&ctx);
                bool block = false;
                bool emptyCss = false;
                if (g_noImg && (ctx == COREWEBVIEW2_WEB_RESOURCE_CONTEXT_IMAGE || ctx == COREWEBVIEW2_WEB_RESOURCE_CONTEXT_MEDIA)) {
                    block = true;
                } else if (g_noCSS && ctx == COREWEBVIEW2_WEB_RESOURCE_CONTEXT_STYLESHEET) {
                    emptyCss = true;
                } else if (g_noCSS && ctx == COREWEBVIEW2_WEB_RESOURCE_CONTEXT_FONT) {
                    block = true;
                } else if (g_adBlock) {
                    ICoreWebView2WebResourceRequest* req = nullptr;
                    if (SUCCEEDED(args->get_Request(&req)) && req) {
                        LPWSTR uri = nullptr;
                        if (SUCCEEDED(req->get_Uri(&uri)) && uri) {
                            if (IsBlockedAdUrl(ToLowerAscii(WideToUtf8(uri)))) block = true;
                            CoTaskMemFree(uri);
                        }
                        req->Release();
                    }
                }
                if ((block || emptyCss) && g_wvEnv) {
                    ICoreWebView2WebResourceResponse* resp = nullptr;
                    if (emptyCss) {
                        g_wvEnv->CreateWebResourceResponse(nullptr, 200, L"OK", L"Content-Type: text/css", &resp);
                    } else {
                        g_wvEnv->CreateWebResourceResponse(nullptr, 204, L"No Content", L"", &resp);
                    }
                    if (resp) {
                        args->put_Response(resp);
                        resp->Release();
                    }
                }
                return S_OK;
            }), &tokReq);

    // Keep regular links in same tab, allow OAuth/login popups natively
    EventRegistrationToken tokWin{};
    g_wv->add_NewWindowRequested(
        MAKE_CB(ICoreWebView2NewWindowRequestedEventHandler,
            [](ICoreWebView2*, ICoreWebView2NewWindowRequestedEventArgs* args) -> HRESULT {
                LPWSTR uri = nullptr;
                if (SUCCEEDED(args->get_Uri(&uri)) && uri) {
                    std::string low = ToLowerAscii(WideToUtf8(uri));
                    if (!IsAuthPopupUrl(low)) {
                        args->put_Handled(TRUE);
                        if (g_wv) g_wv->Navigate(uri);
                    }
                    CoTaskMemFree(uri);
                }
                return S_OK;
            }), &tokWin);

    // Forward hotkeys even when focus is inside Pixiv inputs/frames
    EventRegistrationToken tokKey{};
    g_wvCtrl->add_AcceleratorKeyPressed(
        MAKE_CB(ICoreWebView2AcceleratorKeyPressedEventHandler,
            [](ICoreWebView2Controller*, ICoreWebView2AcceleratorKeyPressedEventArgs* args) -> HRESULT {
                COREWEBVIEW2_KEY_EVENT_KIND kind{};
                args->get_KeyEventKind(&kind);
                if (kind != COREWEBVIEW2_KEY_EVENT_KIND_KEY_DOWN && kind != COREWEBVIEW2_KEY_EVENT_KIND_SYSTEM_KEY_DOWN) {
                    return S_OK;
                }
                UINT vk = 0;
                args->get_VirtualKey(&vk);
                bool alt = (GetKeyState(VK_MENU) & 0x8000) != 0;
                bool ctrl = (GetKeyState(VK_CONTROL) & 0x8000) != 0;
                if (alt && !ctrl) {
                    if (vk == 'Q') {
                        args->put_Handled(TRUE);
                        g_wantVisible = false;
                        SyncBounds();
                        EmitJsonLine("{\"event\":\"boss-key\"}");
                    } else if (vk == 'Z') {
                        args->put_Handled(TRUE);
                        EmitJsonLine("{\"event\":\"zen\"}");
                    } else if (vk == VK_LEFT && g_wv) {
                        args->put_Handled(TRUE);
                        g_wv->GoBack();
                    } else if (vk == VK_RIGHT && g_wv) {
                        args->put_Handled(TRUE);
                        g_wv->GoForward();
                    }
                }
                return S_OK;
            }), &tokKey);

    EventRegistrationToken tokStart{}, tokDone{}, tokSrc{}, tokMsg{};
    g_wv->add_NavigationStarting(
        MAKE_CB(ICoreWebView2NavigationStartingEventHandler,
            [](ICoreWebView2*, ICoreWebView2NavigationStartingEventArgs* args) -> HRESULT {
                LPWSTR uri = nullptr;
                args->get_Uri(&uri);
                std::string u = uri ? WideToUtf8(uri) : "";
                if (uri) CoTaskMemFree(uri);
                EmitJsonLine("{\"event\":\"nav-start\",\"url\":" + JsonEsc(u) + "}");
                return S_OK;
            }), &tokStart);

    g_wv->add_NavigationCompleted(
        MAKE_CB(ICoreWebView2NavigationCompletedEventHandler,
            [](ICoreWebView2*, ICoreWebView2NavigationCompletedEventArgs*) -> HRESULT {
                EmitNavState("nav-done");
                if (!g_restoreUrl.empty() && g_restoreY > 0 && g_wv) {
                    LPWSTR cur = nullptr;
                    if (SUCCEEDED(g_wv->get_Source(&cur)) && cur) {
                        std::string curU = WideToUtf8(cur);
                        CoTaskMemFree(cur);
                        if (curU == g_restoreUrl) {
                            std::wstring js = L"window.scrollTo(0," + std::to_wstring(g_restoreY) + L");";
                            g_wv->ExecuteScript(js.c_str(), nullptr);
                            g_restoreUrl.clear();
                            g_restoreY = 0;
                        }
                    }
                }
                return S_OK;
            }), &tokDone);

    g_wv->add_SourceChanged(
        MAKE_CB(ICoreWebView2SourceChangedEventHandler,
            [](ICoreWebView2*, ICoreWebView2SourceChangedEventArgs*) -> HRESULT {
                EmitNavState("nav-done");
                return S_OK;
            }), &tokSrc);

    g_wv->add_WebMessageReceived(
        MAKE_CB(ICoreWebView2WebMessageReceivedEventHandler,
            [](ICoreWebView2*, ICoreWebView2WebMessageReceivedEventArgs* args) -> HRESULT {
                LPWSTR raw = nullptr;
                if (SUCCEEDED(args->TryGetWebMessageAsString(&raw)) && raw) {
                    JsonVal j;
                    if (JsonParser(WideToUtf8(raw)).parse(j)) {
                        if (auto* tp = j.get("type"); tp && tp->asStr() == "scroll") {
                            std::string u = j.get("url") ? j.get("url")->asStr() : "";
                            int y = j.get("y") ? j.get("y")->asInt(0) : 0;
                            EmitJsonLine("{\"event\":\"scroll\",\"url\":" + JsonEsc(u) + ",\"y\":" + std::to_string(std::max(0, y)) + "}");
                        }
                    }
                    CoTaskMemFree(raw);
                }
                return S_OK;
            }), &tokMsg);

    ApplyDocumentScript();
    if (!g_pendingExts.empty()) SyncExtensions(g_pendingExts);
    g_wvReady = true;
    EmitJsonLine("{\"event\":\"ready\",\"extensionsSupported\":true}");
    if (!g_pendingUrl.empty()) {
        std::wstring u = Utf8ToWide(g_pendingUrl);
        g_pendingUrl.clear();
        g_wv->Navigate(u.c_str());
    }
}

void InitWebView(const std::wstring& userDataDir) {
    if (g_wvEnv || g_wv) return;
    SHCreateDirectoryExW(nullptr, userDataDir.c_str(), nullptr);
    auto* opts = new WebViewEnvOptions();
    HRESULT hr = CreateWebViewEnvironmentDirect(userDataDir, static_cast<ICoreWebView2EnvironmentOptions*>(opts),
        MAKE_CB(ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler,
            [](HRESULT envHr, ICoreWebView2Environment* env) -> HRESULT {
                if (FAILED(envHr) || !env) {
                    EmitError("CreateCoreWebView2Environment failed (hr=" + FormatHr(envHr) + ")");
                    PostQuitMessage(1);
                    return S_OK;
                }
                g_wvEnv = env;
                g_wvEnv->AddRef();
                g_wvEnv->CreateCoreWebView2Controller(g_hwnd,
                    MAKE_CB(ICoreWebView2CreateCoreWebView2ControllerCompletedHandler,
                        [](HRESULT ctrlHr, ICoreWebView2Controller* ctrl) -> HRESULT {
                            if (FAILED(ctrlHr) || !ctrl) {
                                EmitError("CreateCoreWebView2Controller failed (hr=" + FormatHr(ctrlHr) + ")");
                                PostQuitMessage(1);
                                return S_OK;
                            }
                            g_wvCtrl = ctrl;
                            g_wvCtrl->AddRef();
                            g_wvCtrl->get_CoreWebView2(&g_wv);
                            SyncBounds();
                            WireWebViewEvents();
                            return S_OK;
                        }));
                return S_OK;
            }));
    opts->Release();
    if (FAILED(hr)) {
        EmitError("Edge WebView2 Runtime unavailable (hr=" + FormatHr(hr) + ")");
        PostQuitMessage(1);
    }
}

std::vector<ExtSpec> ParseExtSpecs(const JsonVal* arrVal) {
    std::vector<ExtSpec> out;
    if (!arrVal || arrVal->type != JsonVal::Arr) return out;
    for (const auto& item : arrVal->arr) {
        if (item.type != JsonVal::Obj) continue;
        ExtSpec sp;
        if (auto* v = item.get("id")) sp.id = v->asStr();
        if (auto* v = item.get("name")) sp.name = v->asStr();
        if (auto* v = item.get("dir")) sp.dir = v->asStr();
        if (auto* v = item.get("enabled")) sp.enabled = v->asBool(true);
        if (auto* v = item.get("popupPath")) sp.popupPath = v->asStr();
        if (!sp.id.empty()) out.push_back(std::move(sp));
    }
    return out;
}

void HandleCommand(const std::string& line) {
    JsonVal j;
    if (!JsonParser(line).parse(j) || j.type != JsonVal::Obj) return;
    std::string cmd = j.get("cmd") ? j.get("cmd")->asStr() : "";

    if (cmd == "init") {
        if (auto* v = j.get("ownerHwnd")) g_ownerHwnd = reinterpret_cast<HWND>(static_cast<uintptr_t>(v->asNum(0)));
        if (auto* v = j.get("ownerPid")) g_ownerPid = static_cast<DWORD>(v->asNum(0));
        if (g_ownerHwnd) {
            SetWindowLongPtrW(g_hwnd, GWLP_HWNDPARENT, reinterpret_cast<LONG_PTR>(g_ownerHwnd));
        }
        if (g_ownerPid && !g_winHook) {
            g_winHook = SetWinEventHook(EVENT_OBJECT_LOCATIONCHANGE, EVENT_OBJECT_LOCATIONCHANGE,
                                        nullptr, OnOwnerMoved, g_ownerPid, 0, WINEVENT_OUTOFCONTEXT);
        }
        if (auto* ex = j.get("extensions")) g_pendingExts = ParseExtSpecs(ex);
        if (auto* ab = j.get("adBlockHosts"); ab && ab->type == JsonVal::Arr) {
            g_adBlockHosts.clear();
            for (const auto& item : ab->arr) {
                std::string h = ToLowerAscii(item.asStr());
                if (!h.empty()) g_adBlockHosts.push_back(std::move(h));
            }
        }
        std::wstring udd = L".\\wv2-profile";
        if (auto* v = j.get("userDataDir"); v && !v->asStr().empty()) udd = Utf8ToWide(v->asStr());
        InitWebView(udd);
        SyncBounds();
    } else if (cmd == "set-bounds") {
        if (auto* v = j.get("x")) g_relX = v->asInt(g_relX);
        if (auto* v = j.get("y")) g_relY = v->asInt(g_relY);
        if (auto* v = j.get("w")) g_relW = v->asInt(g_relW);
        if (auto* v = j.get("h")) g_relH = v->asInt(g_relH);
        if (auto* v = j.get("visible")) g_wantVisible = v->asBool(false);
        SyncBounds();
    } else if (cmd == "navigate") {
        std::string url = j.get("url") ? j.get("url")->asStr() : "";
        if (url.empty()) return;
        if (g_wv) g_wv->Navigate(Utf8ToWide(url).c_str());
        else g_pendingUrl = url;
    } else if (cmd == "back") {
        if (g_wv) g_wv->GoBack();
    } else if (cmd == "forward") {
        if (g_wv) g_wv->GoForward();
    } else if (cmd == "reload") {
        if (g_wv) g_wv->Reload();
    } else if (cmd == "set-opts") {
        if (auto* v = j.get("noImg")) g_noImg = v->asBool(g_noImg);
        if (auto* v = j.get("noCSS")) g_noCSS = v->asBool(g_noCSS);
        if (auto* v = j.get("adBlock")) g_adBlock = v->asBool(g_adBlock);
        ApplyDocumentScript();
    } else if (cmd == "set-style") {
        if (auto* v = j.get("noImg")) g_noImg = v->asBool(g_noImg);
        if (auto* v = j.get("noCSS")) g_noCSS = v->asBool(g_noCSS);
        if (auto* v = j.get("adBlock")) g_adBlock = v->asBool(g_adBlock);
        if (auto* v = j.get("readerCss")) g_readerCss = v->asBool(g_readerCss);
        if (auto* v = j.get("theme")) g_theme = v->asStr("ide");
        if (auto* v = j.get("fontSize")) g_fontSize = v->asInt(14);
        if (auto* v = j.get("contrast")) g_contrast = v->asNum(1.0);
        ApplyDocumentScript();
    } else if (cmd == "restore-scroll") {
        g_restoreUrl = j.get("url") ? j.get("url")->asStr() : "";
        g_restoreY = j.get("y") ? j.get("y")->asInt(0) : 0;
    } else if (cmd == "sync-extensions") {
        SyncExtensions(ParseExtSpecs(j.get("extensions")));
    } else if (cmd == "open-ext-popup") {
        OpenExtPopup(
            j.get("id") ? j.get("id")->asStr() : "",
            j.get("popupPath") ? j.get("popupPath")->asStr() : "",
            j.get("x") ? j.get("x")->asInt(0) : 0,
            j.get("y") ? j.get("y")->asInt(0) : 0,
            j.get("w") ? j.get("w")->asInt(360) : 360,
            j.get("h") ? j.get("h")->asInt(480) : 480);
    } else if (cmd == "close-ext-popup") {
        HidePopup();
    } else if (cmd == "clear-data") {
        if (g_wv) {
            ICoreWebView2_13* wv13 = nullptr;
            if (SUCCEEDED(g_wv->QueryInterface(IID_ICoreWebView2_13, reinterpret_cast<void**>(&wv13))) && wv13) {
                ICoreWebView2Profile* prof = nullptr;
                if (SUCCEEDED(wv13->get_Profile(&prof)) && prof) {
                    ICoreWebView2Profile2* prof2 = nullptr;
                    if (SUCCEEDED(prof->QueryInterface(IID_ICoreWebView2Profile2, reinterpret_cast<void**>(&prof2))) && prof2) {
                        prof2->ClearBrowsingDataAll(
                            MAKE_CB(ICoreWebView2ClearBrowsingDataCompletedHandler,
                                [](HRESULT) -> HRESULT {
                                    EmitJsonLine("{\"event\":\"data-cleared\"}");
                                    return S_OK;
                                }));
                        prof2->Release();
                    }
                    prof->Release();
                }
                wv13->Release();
            }
        }
    } else if (cmd == "hide") {
        g_wantVisible = false;
        SyncBounds();
    } else if (cmd == "quit") {
        HidePopup();
        DestroyWindow(g_hwnd);
        PostQuitMessage(0);
    }
}

void DrainCommands() {
    std::vector<std::string> batch;
    {
        std::lock_guard<std::mutex> lk(g_cmdMu);
        while (!g_cmdQueue.empty()) {
            batch.push_back(std::move(g_cmdQueue.front()));
            g_cmdQueue.pop_front();
        }
    }
    for (const auto& line : batch) HandleCommand(line);
}

LRESULT CALLBACK HostWndProc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    switch (msg) {
        case WM_HOST_CMD:
            DrainCommands();
            return 0;
        case WM_SIZE:
            if (g_wvCtrl) {
                RECT rc{};
                GetClientRect(hwnd, &rc);
                g_wvCtrl->put_Bounds(rc);
            }
            return 0;
        case WM_TIMER:
            if (wp == TIMER_WATCH) SyncBounds();
            return 0;
        case WM_DESTROY:
            PostQuitMessage(0);
            return 0;
    }
    return DefWindowProcW(hwnd, msg, wp, lp);
}

void EnableDpiAwareness() {
    HMODULE u32 = GetModuleHandleW(L"user32.dll");
    if (u32) {
        using PFN_SetDpiCtx = BOOL(WINAPI*)(HANDLE);
        auto pfn = reinterpret_cast<PFN_SetDpiCtx>(reinterpret_cast<void*>(GetProcAddress(u32, "SetProcessDpiAwarenessContext")));
        if (pfn && pfn(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2)) return;
    }
    SetProcessDPIAware();
}

} // namespace

int WINAPI wWinMain(HINSTANCE hInst, HINSTANCE, LPWSTR, int) {
    g_hInst = hInst;
    EnableDpiAwareness();
    CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
    _setmode(_fileno(stdin), _O_BINARY);
    _setmode(_fileno(stdout), _O_BINARY);

    WNDCLASSEXW wc{};
    wc.cbSize = sizeof(wc);
    wc.lpfnWndProc = HostWndProc;
    wc.hInstance = hInst;
    wc.hbrBackground = reinterpret_cast<HBRUSH>(COLOR_WINDOW + 1);
    wc.lpszClassName = HOST_CLASS;
    RegisterClassExW(&wc);

    g_hwnd = CreateWindowExW(
        WS_EX_TOOLWINDOW, HOST_CLASS, L"AzurSQL Reader",
        WS_POPUP | WS_CLIPCHILDREN,
        0, 0, 100, 100, nullptr, nullptr, hInst, nullptr);
    if (!g_hwnd) return 1;

    SetTimer(g_hwnd, TIMER_WATCH, 250, nullptr);

    std::thread reader([hwnd = g_hwnd]() {
        HANDLE hIn = GetStdHandle(STD_INPUT_HANDLE);
        std::string buf;
        char chunk[4096];
        while (hIn && hIn != INVALID_HANDLE_VALUE) {
            DWORD bytesRead = 0;
            BOOL ok = ReadFile(hIn, chunk, sizeof(chunk), &bytesRead, nullptr);
            if (!ok || bytesRead == 0) break;
            buf.append(chunk, static_cast<size_t>(bytesRead));
            size_t nl;
            while ((nl = buf.find('\n')) != std::string::npos) {
                std::string line = buf.substr(0, nl);
                buf.erase(0, nl + 1);
                if (!line.empty() && line.back() == '\r') line.pop_back();
                if (!line.empty()) {
                    {
                        std::lock_guard<std::mutex> lk(g_cmdMu);
                        g_cmdQueue.push_back(std::move(line));
                    }
                    PostMessageW(hwnd, WM_HOST_CMD, 0, 0);
                }
            }
        }
        PostMessageW(hwnd, WM_QUIT, 0, 0);
    });
    reader.detach();

    MSG msg{};
    while (GetMessageW(&msg, nullptr, 0, 0) > 0) {
        TranslateMessage(&msg);
        DispatchMessageW(&msg);
    }

    KillTimer(g_hwnd, TIMER_WATCH);
    if (g_winHook) { UnhookWinEvent(g_winHook); g_winHook = nullptr; }
    if (g_popupCtrl) { g_popupCtrl->Close(); g_popupCtrl->Release(); g_popupCtrl = nullptr; }
    if (g_popupWv) { g_popupWv->Release(); g_popupWv = nullptr; }
    if (g_popupHwnd) { DestroyWindow(g_popupHwnd); g_popupHwnd = nullptr; }
    if (g_wvCtrl) { g_wvCtrl->Close(); g_wvCtrl->Release(); g_wvCtrl = nullptr; }
    if (g_wv) { g_wv->Release(); g_wv = nullptr; }
    if (g_wvEnv) { g_wvEnv->Release(); g_wvEnv = nullptr; }
    CoUninitialize();
    return 0;
}
