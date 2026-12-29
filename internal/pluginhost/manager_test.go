package pluginhost

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"azursql/internal/applog"
)

func TestPluginDiscoveryAndTraversalProtection(t *testing.T) {
	pluginsDir := t.TempDir()
	dataDir := t.TempDir()

	pDir := filepath.Join(pluginsDir, "mini-web")
	if err := os.MkdirAll(pDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "manifest.json"), []byte(`{
		"id":"mini-web","name":"Mini Web Reader","tabTitle":"SQL Notes","version":"2.0.0","entry":"index.html"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pDir, "index.html"), []byte(`<html><head></head><body>OK</body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(pluginsDir, dataDir)
	defer mgr.Close()

	list, err := mgr.ListPlugins()
	if err != nil || len(list) != 1 || list[0].TabTitle != "SQL Notes" {
		t.Fatalf("unexpected plugin list: err=%v list=%+v", err, list)
	}

	_, entryURL, err := mgr.PluginEntryURL("mini-web")
	if err != nil || !strings.Contains(entryURL, "/plugin/mini-web/index.html") {
		t.Fatalf("PluginEntryURL failed: err=%v url=%q", err, entryURL)
	}

	resp, err := http.Get(entryURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "__AZUR_PLUGIN_CFG__") {
		t.Fatalf("unexpected plugin entry response %d: %s", resp.StatusCode, string(body))
	}

	if _, ok := resolveUnder(pDir, "../secret.txt"); ok {
		t.Fatal("expected traversal rejection for ../secret.txt")
	}
}

func TestExtensionsDiscoveryPatternAndRealTranslatorManifest(t *testing.T) {
	pluginsDir := t.TempDir()
	dataDir := t.TempDir()

	srcExt := t.TempDir()
	if err := os.MkdirAll(filepath.Join(srcExt, "src", "inject"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcExt, "manifest.json"), []byte(`{
		"name":"Demo Translator",
		"version":"2.1.0",
		"manifest_version":3,
		"content_scripts":[{"matches":["<all_urls>"],"all_frames":true,"js":["src/inject/inject.js"]}],
		"background":{"service_worker":"src/inject/background.js"},
		"action":{"default_popup":"popup.html"}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcExt, "src", "inject", "inject.js"), []byte(`console.log("hi");`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcExt, "src", "inject", "background.js"), []byte(`console.log("bg");`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcExt, "popup.html"), []byte(`<html><head></head><body>Popup</body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(pluginsDir, dataDir)
	defer mgr.Close()

	info, err := mgr.InstallExtensionDir("mini-web", srcExt)
	if err != nil {
		t.Fatalf("InstallExtensionDir failed: %v", err)
	}
	if !info.Enabled || !info.HasBackground || info.PopupPath != "popup.html" {
		t.Fatalf("unexpected ExtensionInfo: %+v", info)
	}

	if err := mgr.SetExtensionEnabled("mini-web", info.ID, false); err != nil {
		t.Fatal(err)
	}
	list, err := mgr.ListExtensions("mini-web")
	if err != nil || len(list) != 1 || list[0].Enabled {
		t.Fatalf("expected disabled extension after toggle, got err=%v list=%+v", err, list)
	}

	if !matchURLPattern("<all_urls>", "https://sangtacviet.com/truyen/123/") {
		t.Fatal("<all_urls> should match")
	}
	if !matchURLPattern("https://*.sangtacviet.com/*", "https://sangtacviet.com/abc") {
		t.Fatal("*.sangtacviet.com should match apex domain")
	}
	if matchURLPattern("https://*.sangtacviet.com/*", "https://example.org/abc") {
		t.Fatal("*.sangtacviet.com should not match example.org")
	}

	// Verify real external translator manifest on disk parses cleanly if present
	realTrans := "/home/v25050017/project/Javascript/stv-realtime-translator-2.1.0"
	if _, err := os.Stat(filepath.Join(realTrans, "manifest.json")); err == nil {
		extReal, err := parseExtensionDir("stv", realTrans, true)
		if err != nil || extReal.BackgroundScript == "" || extReal.PopupPath == "" || len(extReal.ContentScripts) == 0 {
			t.Fatalf("parseExtensionDir failed on real stv-realtime-translator: err=%v ext=%+v", err, extReal)
		}
	}
}

func TestAdBlockMediaAndHTMLProxyInjection(t *testing.T) {
	if !isBlockedAdHost("pagead2.googlesyndication.com", "/pagead/js/adsbygoogle.js") {
		t.Fatal("expected ad host to be blocked")
	}
	if isBlockedAdHost("sangtacviet.com", "/truyen/abc/") {
		t.Fatal("expected novel site not to be blocked")
	}
	if !isMediaURLOrType("/banner/cover.webp?v=1", "") || !isMediaURLOrType("/x", "image/jpeg") {
		t.Fatal("expected image detection")
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<html><head><title>Novel</title></head><body><a href="/chap/2">Next</a><img src="/a.jpg"></body></html>`)
	}))
	defer upstream.Close()

	pluginsDir := t.TempDir()
	dataDir := t.TempDir()
	extDir := filepath.Join(pluginsDir, "mini-web", "extensions", "demo")
	_ = os.MkdirAll(extDir, 0o755)
	_ = os.WriteFile(filepath.Join(extDir, "manifest.json"), []byte(`{
		"name":"Demo","version":"1.0","manifest_version":3,
		"content_scripts":[{"matches":["<all_urls>"],"js":["inj.js"]}]
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(extDir, "inj.js"), []byte(`window.__DEMO_RAN__ = true;`), 0o644)

	mgr := NewManager(pluginsDir, dataDir)
	defer mgr.Close()
	base, err := mgr.EnsureStarted()
	if err != nil {
		t.Fatal(err)
	}

	// Verify ext storage PUT/GET
	putReq, _ := http.NewRequest(http.MethodPut, base+"/api/ext-storage/mini-web/demo/sync?token="+mgr.token, bytes.NewBufferString(`{"enable":"true"}`))
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode != 200 {
		t.Fatalf("storage PUT failed: err=%v resp=%+v", err, putResp)
	}
	putResp.Body.Close()

	getResp, err := http.Get(base + "/api/ext-storage/mini-web/demo/sync?token=" + mgr.token)
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]string
	_ = json.NewDecoder(getResp.Body).Decode(&st)
	getResp.Body.Close()
	if st["enable"] != "true" {
		t.Fatalf("unexpected storage roundtrip: %+v", st)
	}

	// Verify HTML proxy strips X-Frame-Options, rewrites href, and injects page-bridge + content_script
	u, _ := url.Parse(upstream.URL)
	proxyURL := base + "/p/mini-web/http/" + u.Host + "/chap/1"
	resp, err := http.Get(proxyURL)
	if err != nil {
		t.Fatal(err)
	}
	htmlBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.Header.Get("X-Frame-Options") != "" {
		t.Fatalf("expected X-Frame-Options stripped, got %q", resp.Header.Get("X-Frame-Options"))
	}
	htmlOut := string(htmlBytes)
	if !strings.Contains(htmlOut, "/runtime/page-bridge.js") ||
		!strings.Contains(htmlOut, "/ext-content/mini-web/demo/inj.js") ||
		!strings.Contains(htmlOut, "/p/mini-web/http/"+u.Host+"/chap/2") {
		t.Fatalf("proxy HTML rewrite/injection missing expected markers:\n%s", htmlOut)
	}
}

func TestWindowsProxyStringAndBypass(t *testing.T) {
	if got := parseWindowsProxyString("127.0.0.1:8080", "https"); got != "http://127.0.0.1:8080" {
		t.Fatalf("unexpected simple proxy: %q", got)
	}
	if got := parseWindowsProxyString("http=p1:8080;https=p2:8443", "https"); got != "http://p2:8443" {
		t.Fatalf("unexpected per-protocol proxy: %q", got)
	}
	if got := parseWindowsProxyString("PROXY corp-proxy:3128; DIRECT", "https"); got != "http://corp-proxy:3128" {
		t.Fatalf("unexpected PAC proxy: %q", got)
	}
	if got := parseWindowsProxyString("DIRECT", "https"); got != "" {
		t.Fatalf("expected DIRECT to yield empty string, got %q", got)
	}

	uLocal, _ := url.Parse("http://intranet/home")
	uCorp, _ := url.Parse("https://api.corp.local/v1")
	uExt, _ := url.Parse("https://example.com/")
	bypass := "*.corp.local;<local>"
	if !shouldBypassProxy(uLocal, bypass) {
		t.Fatal("expected <local> to bypass intranet")
	}
	if !shouldBypassProxy(uCorp, bypass) {
		t.Fatal("expected *.corp.local to bypass api.corp.local")
	}
	if shouldBypassProxy(uExt, bypass) {
		t.Fatal("did not expect example.com to be bypassed")
	}
}

func TestPluginLogAndErrorHTML(t *testing.T) {
	if strings.Contains(pageBridgeJS, "miniweb:eval-nav") {
		t.Fatal("expected sangtacviet-specific miniweb:eval-nav to be removed from pageBridgeJS")
	}

	logDir := t.TempDir()
	if _, err := applog.Init(logDir); err != nil {
		t.Fatal(err)
	}
	defer applog.Close()

	mgr := NewManager(t.TempDir(), t.TempDir())
	defer mgr.Close()
	base, err := mgr.EnsureStarted()
	if err != nil {
		t.Fatal(err)
	}

	// Token required for /api/log/mini-web
	unauthResp, err := http.Post(base+"/api/log/mini-web", "application/json", bytes.NewBufferString(`{"level":"INFO","message":"test"}`))
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", unauthResp.StatusCode)
	}

	logResp, err := http.Post(base+"/api/log/mini-web?token="+mgr.token, "application/json", bytes.NewBufferString(`{"level":"ERROR","message":"frame failed","detail":"timeout"}`))
	if err != nil {
		t.Fatal(err)
	}
	logResp.Body.Close()
	if logResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with token, got %d", logResp.StatusCode)
	}

	entries, err := os.ReadDir(logDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected log file written in %s, err=%v", logDir, err)
	}
	logBytes, err := os.ReadFile(filepath.Join(logDir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logBytes), "[UI:MINIWEB] frame failed | timeout") {
		t.Fatalf("expected client miniweb log line in file, got:\n%s", string(logBytes))
	}

	// Unreachable port triggers styled 502 error HTML with miniweb:error postMessage
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := ln.Addr().String()
	_ = ln.Close()

	errResp, err := http.Get(base + "/p/mini-web/http/" + deadAddr + "/")
	if err != nil {
		t.Fatal(err)
	}
	errHTML, _ := io.ReadAll(errResp.Body)
	errResp.Body.Close()
	if errResp.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected 502 for dead upstream, got %d", errResp.StatusCode)
	}
	if !strings.Contains(string(errHTML), "miniweb:error") || !strings.Contains(string(errHTML), "Cannot load page (HTTP 502)") {
		t.Fatalf("expected styled error page with miniweb:error postMessage, got:\n%s", string(errHTML))
	}
}

func TestProxyNoCSSOption(t *testing.T) {
	if !isCSSURLOrType("/a/main.css?v=2", "") {
		t.Fatal("expected .css path to match isCSSURLOrType")
	}
	if !isCSSURLOrType("/style", "text/css; charset=utf-8") {
		t.Fatal("expected text/css MIME to match isCSSURLOrType")
	}
	if isCSSURLOrType("/app.js", "application/javascript") {
		t.Fatal("did not expect application/javascript to match isCSSURLOrType")
	}

	hits := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = io.WriteString(w, "body{color:red}")
	}))
	defer upstream.Close()

	mgr := NewManager(t.TempDir(), t.TempDir())
	defer mgr.Close()
	base, err := mgr.EnsureStarted()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(upstream.URL)
	cssProxyURL := base + "/p/mini-web/http/" + u.Host + "/site.css"

	putOpts := func(noCSS bool) {
		payload := `{"noImg":false,"noCSS":false,"adBlock":true}`
		if noCSS {
			payload = `{"noImg":false,"noCSS":true,"adBlock":true}`
		}
		req, _ := http.NewRequest(http.MethodPut, base+"/api/proxy-opts/mini-web?token="+mgr.token, bytes.NewBufferString(payload))
		req.Header.Set("Content-Type", "application/json")
		resp, reqErr := http.DefaultClient.Do(req)
		if reqErr != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("PUT proxy-opts failed: err=%v resp=%+v", reqErr, resp)
		}
		resp.Body.Close()
	}

	putOpts(true)
	resp, err := http.Get(cssProxyURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/css") || len(body) != 0 {
		t.Fatalf("expected empty 200 text/css when noCSS=true, got status=%d ct=%q body=%q", resp.StatusCode, resp.Header.Get("Content-Type"), string(body))
	}
	if hits != 0 {
		t.Fatalf("expected 0 upstream hits when noCSS=true, got %d", hits)
	}

	putOpts(false)
	resp2, err := http.Get(cssProxyURL)
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || !strings.Contains(string(body2), "body{color:red}") {
		t.Fatalf("expected original CSS when noCSS=false, got status=%d body=%q", resp2.StatusCode, string(body2))
	}
	if hits != 1 {
		t.Fatalf("expected 1 upstream hit when noCSS=false, got %d", hits)
	}
}

func TestProxySkipsInjectionForAjaxAndFragments(t *testing.T) {
	const fullDoc = `<!doctype html><html><head><title>T</title></head><body>ok</body></html>`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/index.php":
			_, _ = io.WriteString(w, "captcha")
		case "/frag":
			_, _ = io.WriteString(w, "<div>hello</div>")
		case "/doc":
			_, _ = io.WriteString(w, fullDoc)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	mgr := NewManager(t.TempDir(), t.TempDir())
	defer mgr.Close()
	base, err := mgr.EnsureStarted()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(upstream.URL)
	getWithHeaders := func(path string, headers map[string]string) string {
		req, _ := http.NewRequest(http.MethodGet, base+"/p/mini-web/http/"+u.Host+path, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, reqErr := http.DefaultClient.Do(req)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return string(body)
	}

	if got := getWithHeaders("/index.php", nil); got != "captcha" {
		t.Fatalf("expected raw 'captcha' without injection, got %q", got)
	}
	if got := getWithHeaders("/frag", nil); got != "<div>hello</div>" {
		t.Fatalf("expected raw HTML fragment without injection, got %q", got)
	}
	if got := getWithHeaders("/doc", map[string]string{"Sec-Fetch-Dest": "empty"}); got != fullDoc {
		t.Fatalf("expected untouched doc for Sec-Fetch-Dest=empty, got %q", got)
	}
	if got := getWithHeaders("/doc", map[string]string{"X-Requested-With": "XMLHttpRequest"}); got != fullDoc {
		t.Fatalf("expected untouched doc for X-Requested-With=XMLHttpRequest, got %q", got)
	}
	if got := getWithHeaders("/doc", map[string]string{"Sec-Fetch-Dest": "iframe"}); !strings.Contains(got, "/runtime/page-bridge.js") {
		t.Fatalf("expected injected page-bridge.js for Sec-Fetch-Dest=iframe, got %q", got)
	}
}

func TestRewriteHTMLPreservesScriptsAndRewritesUnquotedAttrs(t *testing.T) {
	mgr := NewManager(t.TempDir(), t.TempDir())
	defer mgr.Close()

	target, _ := url.Parse("https://sangtacviet.com/truyen/fanqie/1/123/456/")
	rawHTML := `<!doctype html><html><head>` +
		`<meta charset="gbk">` +
		`<link rel="stylesheet" href="/a.css" integrity="sha384-xxx">` +
		`<script src=/js/app.js></script>` +
		`</head><body>` +
		`<div data-src="fanqie">ok</div>` +
		`<a href="/chap/2">Next</a>` +
		`<script>var src = "fanqie"; var action = "readchapter"; var s = '<script src="' + u + '">';</script>` +
		`</body></html>`

	outBytes, _ := mgr.rewriteAndInjectHTML("mini-web", target, rawHTML)
	out := string(outBytes)

	if !strings.Contains(out, `var src = "fanqie"; var action = "readchapter"; var s = '<script src="' + u + '">';`) {
		t.Fatalf("inline script body was mutated:\n%s", out)
	}
	if !strings.Contains(out, `<div data-src="fanqie">ok</div>`) {
		t.Fatalf("data-src attribute should not be rewritten:\n%s", out)
	}
	if !strings.Contains(out, `/p/mini-web/https/sangtacviet.com/js/app.js`) {
		t.Fatalf("unquoted script src was not rewritten:\n%s", out)
	}
	if !strings.Contains(out, `/p/mini-web/https/sangtacviet.com/chap/2`) {
		t.Fatalf("anchor href was not rewritten:\n%s", out)
	}
	if !strings.Contains(out, `/p/mini-web/https/sangtacviet.com/a.css`) || strings.Contains(out, `integrity="sha384-xxx"`) {
		t.Fatalf("stylesheet href should be rewritten and integrity stripped:\n%s", out)
	}
	if !strings.Contains(out, `charset="utf-8"`) {
		t.Fatalf("expected meta charset normalized to utf-8:\n%s", out)
	}
}

func TestProxyRefererHeadersAndCookieSync(t *testing.T) {
	var seenReferer, seenCustom, seenCookie, seenSecFetch, seenAcceptLang string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenReferer = r.Header.Get("Referer")
		seenCustom = r.Header.Get("X-Custom-Token")
		seenCookie = r.Header.Get("Cookie")
		seenSecFetch = r.Header.Get("Sec-Fetch-Dest")
		seenAcceptLang = r.Header.Get("Accept-Language")
		http.SetCookie(w, &http.Cookie{Name: "js_pref", Value: "dark", Path: "/", HttpOnly: false})
		http.SetCookie(w, &http.Cookie{Name: "secret_sid", Value: "xyz", Path: "/", HttpOnly: true})
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	dataDir := t.TempDir()
	mgr := NewManager(t.TempDir(), dataDir)
	defer mgr.Close()
	base, err := mgr.EnsureStarted()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(upstream.URL)

	// Seed a jar cookie to verify browser Cookie header merges with jar cookies
	pc := mgr.getProxyClient("mini-web")
	pc.jar.SetCookies(u, []*http.Cookie{{Name: "jar_tok", Value: "abc"}})

	req, _ := http.NewRequest(http.MethodGet, base+"/p/mini-web/http/"+u.Host+"/api/chapter", nil)
	req.Header.Set("Referer", base+"/p/mini-web/http/"+u.Host+"/truyen/book/123/")
	req.Header.Set("X-Custom-Token", "tok-99")
	req.Header.Set("Sec-Fetch-Dest", "empty")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.AddCookie(&http.Cookie{Name: "browser_flag", Value: "1"})

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	wantRef := upstream.URL + "/truyen/book/123/"
	if seenReferer != wantRef {
		t.Fatalf("expected mapped Referer %q, got %q", wantRef, seenReferer)
	}
	if seenCustom != "tok-99" {
		t.Fatalf("expected forwarded X-Custom-Token, got %q", seenCustom)
	}
	if seenSecFetch != "" {
		t.Fatalf("expected sec-fetch-* header stripped, got %q", seenSecFetch)
	}
	const wantLang = "vi-VN,vi;q=0.9,zh-CN;q=0.8,en;q=0.7"
	if seenAcceptLang != wantLang {
		t.Fatalf("expected Accept-Language %q, got %q", wantLang, seenAcceptLang)
	}
	if !strings.Contains(seenCookie, "jar_tok=abc") || !strings.Contains(seenCookie, "browser_flag=1") {
		t.Fatalf("expected merged cookies sent upstream, got %q", seenCookie)
	}

	var gotJS, gotHTTPOnly bool
	wantPath := "/p/mini-web/http/" + u.Host
	for _, c := range resp.Cookies() {
		if c.Name == "js_pref" {
			gotJS = true
			if c.Path != wantPath || c.Value != "dark" || c.HttpOnly {
				t.Fatalf("unexpected mirrored cookie: %+v", c)
			}
		}
		if c.Name == "secret_sid" {
			gotHTTPOnly = true
		}
	}
	if !gotJS || gotHTTPOnly {
		t.Fatalf("expected only non-HttpOnly cookie mirrored: gotJS=%v gotHTTPOnly=%v", gotJS, gotHTTPOnly)
	}

	// Second request to a different path without sending browser_flag header should still receive it from root-scoped jar
	seenCookie = ""
	resp2, err := http.Get(base + "/p/mini-web/http/" + u.Host + "/other/path")
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if !strings.Contains(seenCookie, "browser_flag=1") {
		t.Fatalf("expected root-scoped browser_flag cookie on /other/path, got %q", seenCookie)
	}
	cookieFile := filepath.Join(dataDir, "plugins", "mini-web", "cookies.json")
	cookieBytes, err := os.ReadFile(cookieFile)
	if err != nil || !strings.Contains(string(cookieBytes), "browser_flag") {
		t.Fatalf("expected persisted browser_flag in cookies.json, err=%v content=%q", err, string(cookieBytes))
	}
}

func TestRootFallbackProxyAndRedirect(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/js/dyn.js":
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = io.WriteString(w, "window.__DYN__=1;")
		case "/index.php":
			body, _ := io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, r.Method+"|"+r.URL.RawQuery+"|"+string(body))
		case "/truyen/next":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<html><body>next</body></html>")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	mgr := NewManager(t.TempDir(), t.TempDir())
	defer mgr.Close()
	base, err := mgr.EnsureStarted()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(upstream.URL)
	proxiedRef := base + "/p/mini-web/http/" + u.Host + "/truyen/1/"

	// 1. Dynamic JS GET via fallback
	reqJS, _ := http.NewRequest(http.MethodGet, base+"/js/dyn.js", nil)
	reqJS.Header.Set("Referer", proxiedRef)
	reqJS.Header.Set("Sec-Fetch-Dest", "script")
	respJS, err := http.DefaultClient.Do(reqJS)
	if err != nil {
		t.Fatal(err)
	}
	jsBody, _ := io.ReadAll(respJS.Body)
	respJS.Body.Close()
	if respJS.StatusCode != 200 || string(jsBody) != "window.__DYN__=1;" {
		t.Fatalf("fallback JS failed: status=%d body=%q", respJS.StatusCode, string(jsBody))
	}

	// 2. AJAX POST with query & body via fallback
	reqPost, _ := http.NewRequest(http.MethodPost, base+"/index.php?sajax=readchapter", strings.NewReader("id=42"))
	reqPost.Header.Set("Referer", proxiedRef)
	reqPost.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPost.Header.Set("X-Requested-With", "XMLHttpRequest")
	respPost, err := http.DefaultClient.Do(reqPost)
	if err != nil {
		t.Fatal(err)
	}
	postBody, _ := io.ReadAll(respPost.Body)
	respPost.Body.Close()
	if respPost.StatusCode != 200 || string(postBody) != "POST|sajax=readchapter|id=42" {
		t.Fatalf("fallback POST failed: status=%d body=%q", respPost.StatusCode, string(postBody))
	}

	// 3. Document navigation GET redirects to /p/...
	noRedir := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	reqNav, _ := http.NewRequest(http.MethodGet, base+"/truyen/next", nil)
	reqNav.Header.Set("Referer", proxiedRef)
	reqNav.Header.Set("Sec-Fetch-Dest", "iframe")
	respNav, err := noRedir.Do(reqNav)
	if err != nil {
		t.Fatal(err)
	}
	respNav.Body.Close()
	wantLoc := "/p/mini-web/http/" + u.Host + "/truyen/next"
	if respNav.StatusCode != http.StatusFound || respNav.Header.Get("Location") != wantLoc {
		t.Fatalf("expected 302 to %q, got status=%d loc=%q", wantLoc, respNav.StatusCode, respNav.Header.Get("Location"))
	}

	// 4. Unmatched local request without proxied Referer returns 404
	resp404, err := http.Get(base + "/does-not-exist.js")
	if err != nil {
		t.Fatal(err)
	}
	resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 without proxied Referer, got %d", resp404.StatusCode)
	}
}

func TestPageBridgePatchesDynamicURLsAndErrorHook(t *testing.T) {
	for _, marker := range []string{
		"trimmed === proxyOrigin",
		"proxyOrigin + '/'",
		"patchUrlProp(window.HTMLScriptElement, 'src')",
		"Element.prototype.setAttribute",
		"navigator.sendBeacon",
		"reportPageError",
		"unhandledrejection",
		"cookieScopePath",
		"Document.prototype",
		"miniweb:scroll",
		"miniweb:restore-scroll",
		"navId",
		"cancelPendingRestore",
		"expectedUrl",
		"scrollRestoration",
	} {
		if !strings.Contains(pageBridgeJS, marker) {
			t.Fatalf("expected pageBridgeJS to contain %q", marker)
		}
	}
}

func TestPreferredPortFallback(t *testing.T) {
	m1 := NewManager(t.TempDir(), t.TempDir())
	defer m1.Close()
	m2 := NewManager(t.TempDir(), t.TempDir())
	defer m2.Close()

	u1, err := m1.EnsureStarted()
	if err != nil {
		t.Fatalf("first manager failed to start: %v", err)
	}
	u2, err := m2.EnsureStarted()
	if err != nil {
		t.Fatalf("second manager failed to fall back to ephemeral port: %v", err)
	}
	if u1 == u2 {
		t.Fatalf("expected distinct listen URLs when preferred port is busy, both got %q", u1)
	}
}

func TestLocalHTMLFileGrantAndServe(t *testing.T) {
	parent := t.TempDir()
	docDir := filepath.Join(parent, "docs")
	if err := os.MkdirAll(docDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(parent, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	cssPath := filepath.Join(docDir, "style.css")
	if err := os.WriteFile(cssPath, []byte("body { color: teal; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	htmlPath := filepath.Join(docDir, "report.html")
	rawHTML := `<!doctype html><html><head><link rel="stylesheet" href="style.css"></head><body><a href="https://example.com/page">ext</a><h1>Hello Local</h1></body></html>`
	if err := os.WriteFile(htmlPath, []byte(rawHTML), 0o644); err != nil {
		t.Fatal(err)
	}

	m := NewManager(t.TempDir(), t.TempDir())
	defer m.Close()
	baseURL, err := m.EnsureStarted()
	if err != nil {
		t.Fatalf("EnsureStarted: %v", err)
	}

	// Missing token must be rejected.
	noTokResp, err := http.Post(baseURL+"/api/local-file/mini-web", "application/json", strings.NewReader(`{"path":"`+filepath.ToSlash(htmlPath)+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = noTokResp.Body.Close()
	if noTokResp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing token status = %d, want 403", noTokResp.StatusCode)
	}

	// Non-HTML file must be rejected.
	badResp, err := http.Post(baseURL+"/api/local-file/mini-web?token="+url.QueryEscape(m.token), "application/json", strings.NewReader(`{"path":"`+filepath.ToSlash(secretPath)+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-HTML status = %d, want 400", badResp.StatusCode)
	}

	// Valid HTML (wrapped in quotes like Windows "Copy as path") must succeed.
	payload, _ := json.Marshal(map[string]string{"path": `"` + htmlPath + `"`})
	okResp, err := http.Post(baseURL+"/api/local-file/mini-web?token="+url.QueryEscape(m.token), "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("valid HTML grant status = %d, want 200", okResp.StatusCode)
	}
	var granted struct {
		OK       bool   `json:"ok"`
		URL      string `json:"url"`
		FileURL  string `json:"fileUrl"`
		FileName string `json:"fileName"`
	}
	if err := json.NewDecoder(okResp.Body).Decode(&granted); err != nil {
		t.Fatalf("decode grant response: %v", err)
	}
	if !granted.OK || !strings.HasPrefix(granted.URL, "/local/mini-web/") || !strings.HasPrefix(granted.FileURL, "file://") || granted.FileName != "report.html" {
		t.Fatalf("unexpected grant response: %+v", granted)
	}

	// Serve HTML: must inject page-bridge.js, keep relative stylesheet, rewrite external link.
	pageResp, err := http.Get(baseURL + granted.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer pageResp.Body.Close()
	body, _ := io.ReadAll(pageResp.Body)
	bodyStr := string(body)
	if pageResp.StatusCode != http.StatusOK {
		t.Fatalf("serve HTML status = %d, want 200", pageResp.StatusCode)
	}
	for _, want := range []string{"__AZUR_PAGE_CFG__", "/runtime/page-bridge.js", `href="style.css"`, `/p/mini-web/https/example.com/page`, "Hello Local"} {
		if !strings.Contains(bodyStr, want) {
			t.Fatalf("served HTML missing %q in:\n%s", want, bodyStr)
		}
	}

	// Sibling CSS must load cleanly.
	cssURL := strings.TrimSuffix(granted.URL, "report.html") + "style.css"
	cssResp, err := http.Get(baseURL + cssURL)
	if err != nil {
		t.Fatal(err)
	}
	defer cssResp.Body.Close()
	cssBody, _ := io.ReadAll(cssResp.Body)
	if cssResp.StatusCode != http.StatusOK || !strings.Contains(string(cssBody), "teal") {
		t.Fatalf("sibling CSS status=%d body=%q", cssResp.StatusCode, string(cssBody))
	}

	// Encoded traversal must be blocked.
	travURL := strings.TrimSuffix(granted.URL, "report.html") + "%2e%2e%2fsecret.txt"
	travResp, err := http.Get(baseURL + travURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = travResp.Body.Close()
	if travResp.StatusCode != http.StatusForbidden && travResp.StatusCode != http.StatusNotFound {
		t.Fatalf("traversal status = %d, want 403 or 404", travResp.StatusCode)
	}
}

func TestNativeWebStatusAndAuth(t *testing.T) {
	pluginsDir := t.TempDir()
	m := NewManager(pluginsDir, t.TempDir())
	defer m.Close()
	baseURL, err := m.EnsureStarted()
	if err != nil {
		t.Fatalf("EnsureStarted: %v", err)
	}

	// Missing token must be rejected.
	noTok, err := http.Get(baseURL + "/api/native-web/mini-web/status")
	if err != nil {
		t.Fatal(err)
	}
	_ = noTok.Body.Close()
	if noTok.StatusCode != http.StatusForbidden {
		t.Fatalf("missing token status = %d, want 403", noTok.StatusCode)
	}

	// Absent webview-host.exe -> available: false.
	resp, err := http.Get(baseURL + "/api/native-web/mini-web/status?token=" + url.QueryEscape(m.token))
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Available bool `json:"available"`
		Running   bool `json:"running"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		_ = resp.Body.Close()
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if st.Available || st.Running {
		t.Fatalf("expected unavailable when exe missing, got %+v", st)
	}

	// Present webview-host.exe -> available: true.
	mwDir := filepath.Join(pluginsDir, "mini-web")
	if err := os.MkdirAll(mwDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mwDir, "webview-host.exe"), []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	resp2, err := http.Get(baseURL + "/api/native-web/mini-web/status?token=" + url.QueryEscape(m.token))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(resp2.Body).Decode(&st); err != nil {
		_ = resp2.Body.Close()
		t.Fatal(err)
	}
	_ = resp2.Body.Close()
	if !st.Available {
		t.Fatalf("expected available=true when exe exists, got %+v", st)
	}
}
