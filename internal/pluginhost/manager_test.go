package pluginhost

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
